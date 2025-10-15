package web

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"net"
	"sort"
	"strings"
	"sync"

	adminpb "tritontube/internal/proto"
	contentpb "tritontube/internal/proto"

	"google.golang.org/grpc"
)

var _ VideoContentService = (*NetworkVideoContentService)(nil)
var _ adminpb.VideoContentAdminServiceServer = (*NetworkVideoContentService)(nil)

type NetworkVideoContentService struct {
	adminpb.UnimplementedVideoContentAdminServiceServer

	mu              sync.RWMutex
	hashRing        []uint64
	hashToAddr      map[uint64]string
	addrToClient    map[string]contentpb.VideoContentServiceClient
	adminServer     *grpc.Server
	metadataService VideoMetadataService
}

func NewNetworkVideoContentService(contentOpts string, meta VideoMetadataService) (*NetworkVideoContentService, error) {
	parts := strings.Split(contentOpts, ",")
	if len(parts) < 2 {
		return nil, fmt.Errorf("invalid content options: %s", contentOpts)
	}

	adminAddr := parts[0]
	nodeAddrs := parts[1:]

	svc := &NetworkVideoContentService{
		hashToAddr:      make(map[uint64]string),
		addrToClient:    make(map[string]contentpb.VideoContentServiceClient),
		metadataService: meta,
	}

	for _, addr := range nodeAddrs {
		if err := svc.addNodeInternal(addr); err != nil {
			return nil, err
		}
	}

	go func() {
		lis, err := net.Listen("tcp", adminAddr)
		if err != nil {
			panic(fmt.Sprintf("Failed to listen on %s: %v", adminAddr, err))
		}
		grpcServer := grpc.NewServer()
		adminpb.RegisterVideoContentAdminServiceServer(grpcServer, svc)
		svc.adminServer = grpcServer
		grpcServer.Serve(lis)
	}()

	return svc, nil
}

func hashStringToUint64(s string) uint64 {
	sum := sha256.Sum256([]byte(s))
	return binary.BigEndian.Uint64(sum[:8])
}

func (s *NetworkVideoContentService) addNodeInternal(addr string) error {
	conn, err := grpc.Dial(addr, grpc.WithInsecure())
	if err != nil {
		return fmt.Errorf("failed to dial storage node %s: %w", addr, err)
	}
	client := contentpb.NewVideoContentServiceClient(conn)
	h := hashStringToUint64(addr)

	s.mu.Lock()
	defer s.mu.Unlock()

	s.hashRing = append(s.hashRing, h)
	sort.Slice(s.hashRing, func(i, j int) bool {
		return s.hashRing[i] < s.hashRing[j]
	})
	s.hashToAddr[h] = addr
	s.addrToClient[addr] = client
	return nil
}

func (s *NetworkVideoContentService) removeNodeInternal(addr string) {
	h := hashStringToUint64(addr)

	s.mu.Lock()
	defer s.mu.Unlock()

	newRing := make([]uint64, 0, len(s.hashRing)-1)
	for _, hash := range s.hashRing {
		if hash != h {
			newRing = append(newRing, hash)
		}
	}
	s.hashRing = newRing
	delete(s.hashToAddr, h)
	delete(s.addrToClient, addr)
}

func (s *NetworkVideoContentService) pickNode(videoId, filename string) string {
	key := fmt.Sprintf("%s/%s", videoId, filename)
	h := hashStringToUint64(key)

	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, hash := range s.hashRing {
		if h <= hash {
			return s.hashToAddr[hash]
		}
	}
	return s.hashToAddr[s.hashRing[0]]
}

func (s *NetworkVideoContentService) Write(videoId, filename string, data []byte) error {
	addr := s.pickNode(videoId, filename)
	fmt.Printf("[WRITE] %s/%s => %s\n", videoId, filename, addr)

	s.mu.RLock()
	client := s.addrToClient[addr]
	s.mu.RUnlock()

	_, err := client.WriteFile(context.Background(), &contentpb.WriteFileRequest{
		VideoId:  videoId,
		Filename: filename,
		Data:     data,
	})
	return err
}

func (s *NetworkVideoContentService) Read(videoId, filename string) ([]byte, error) {
	addr := s.pickNode(videoId, filename)
	fmt.Printf("[READ ] %s/%s => %s\n", videoId, filename, addr)

	s.mu.RLock()
	client := s.addrToClient[addr]
	s.mu.RUnlock()

	resp, err := client.ReadFile(context.Background(), &contentpb.ReadFileRequest{
		VideoId:  videoId,
		Filename: filename,
	})
	if err != nil {
		return nil, err
	}
	return resp.Data, nil
}

func (s *NetworkVideoContentService) AddNode(ctx context.Context, req *adminpb.AddNodeRequest) (*adminpb.AddNodeResponse, error) {

	if err := s.addNodeInternal(req.NodeAddress); err != nil {
		return nil, err
	}

	s.mu.RLock()
	newClient, ok := s.addrToClient[req.NodeAddress]
	if !ok {
		s.mu.RUnlock()
		return nil, fmt.Errorf("client for new node not found: %s", req.NodeAddress)
	}

	oldNodeAddrs := []string{}
	for addr := range s.addrToClient {
		if addr != req.NodeAddress {
			oldNodeAddrs = append(oldNodeAddrs, addr)
		}
	}
	s.mu.RUnlock()

	migratedCount := 0

	metas, err := s.metadataService.List()
	if err != nil {
		return nil, err
	}

	for _, meta := range metas {
		videoId := meta.Id

		for _, srcAddr := range oldNodeAddrs {
			s.mu.RLock()
			srcClient, ok := s.addrToClient[srcAddr]
			s.mu.RUnlock()
			if !ok {
				continue
			}
			listResp, err := srcClient.ListFiles(context.Background(), &contentpb.ListFilesRequest{
				VideoId: videoId,
			})
			if err != nil {
				continue
			}
			for _, fname := range listResp.Filenames {

				target := s.pickNode(videoId, fname)

				if target == req.NodeAddress {

					resp, err := srcClient.ReadFile(context.Background(), &contentpb.ReadFileRequest{
						VideoId:  videoId,
						Filename: fname,
					})
					if err != nil {
						continue
					}

					_, err = newClient.WriteFile(context.Background(), &contentpb.WriteFileRequest{
						VideoId:  videoId,
						Filename: fname,
						Data:     resp.Data,
					})
					if err == nil {

						_, delErr := srcClient.DeleteFile(context.Background(), &contentpb.DeleteFileRequest{
							VideoId:  videoId,
							Filename: fname,
						})
						if delErr != nil {
							fmt.Printf("[WARN] Delete failed %s/%s: %v\n", videoId, fname, delErr)
						}
						fmt.Printf("[MIGRATE] %s/%s: %s -> %s, deleted from %s\n", videoId, fname, srcAddr, req.NodeAddress, srcAddr)
						migratedCount++
					}
				}
			}
		}
	}

	return &adminpb.AddNodeResponse{MigratedFileCount: int32(migratedCount)}, nil
}

func (s *NetworkVideoContentService) RemoveNode(ctx context.Context, req *adminpb.RemoveNodeRequest) (*adminpb.RemoveNodeResponse, error) {
	nodeAddr := req.NodeAddress
	fmt.Printf("[ADMIN] Removing node: %s\n", nodeAddr)

	s.mu.RLock()
	client, ok := s.addrToClient[nodeAddr]
	if !ok {
		s.mu.RUnlock()
		return nil, fmt.Errorf("node not found: %s", nodeAddr)
	}
	s.mu.RUnlock()

	s.removeNodeInternal(nodeAddr)

	metas, err := s.metadataService.List()
	if err != nil {
		return nil, err
	}

	migratedCount := 0

	for _, meta := range metas {
		videoId := meta.Id

		listResp, err := client.ListFiles(context.Background(), &contentpb.ListFilesRequest{
			VideoId: videoId,
		})
		if err != nil {
			fmt.Printf("[WARN] ListFiles failed for video %s: %v\n", videoId, err)
			continue
		}
		filenames := listResp.Filenames

		for _, fname := range filenames {
			target := s.pickNode(videoId, fname)

			if target == nodeAddr {
				continue
			}

			s.mu.RLock()
			targetClient, ok := s.addrToClient[target]
			s.mu.RUnlock()
			if !ok {
				fmt.Printf("[WARN] No client for target %s\n", target)
				continue
			}

			resp, err := client.ReadFile(context.Background(), &contentpb.ReadFileRequest{
				VideoId:  videoId,
				Filename: fname,
			})
			if err != nil {
				fmt.Printf("[WARN] Read failed %s/%s: %v\n", videoId, fname, err)
				continue
			}

			_, err = targetClient.WriteFile(context.Background(), &contentpb.WriteFileRequest{
				VideoId:  videoId,
				Filename: fname,
				Data:     resp.Data,
			})
			if err != nil {
				fmt.Printf("[WARN] Write failed %s/%s: %v\n", videoId, fname, err)
				continue
			}

			_, delErr := client.DeleteFile(context.Background(), &contentpb.DeleteFileRequest{
				VideoId:  videoId,
				Filename: fname,
			})
			if delErr != nil {
				fmt.Printf("[WARN] Delete failed %s/%s: %v\n", videoId, fname, delErr)
			}

			fmt.Printf("[MIGRATE] %s/%s => %s, deleted from %s\n", videoId, fname, target, nodeAddr)
			migratedCount++
		}
	}

	return &adminpb.RemoveNodeResponse{
		MigratedFileCount: int32(migratedCount),
	}, nil
}

func (s *NetworkVideoContentService) ListNodes(ctx context.Context, _ *adminpb.ListNodesRequest) (*adminpb.ListNodesResponse, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var result []string
	for _, h := range s.hashRing {
		result = append(result, s.hashToAddr[h])
	}
	return &adminpb.ListNodesResponse{Nodes: result}, nil
}
