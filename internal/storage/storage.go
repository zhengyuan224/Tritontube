// internal/storage/storage.go
package storage

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	pb "tritontube/internal/proto"
)

type Server struct {
	pb.UnimplementedVideoContentServiceServer
	BaseDir string
}

func NewServer(baseDir string) *Server {
	return &Server{BaseDir: baseDir}
}

func (s *Server) WriteFile(ctx context.Context, req *pb.WriteFileRequest) (*pb.WriteFileResponse, error) {
	dir := filepath.Join(s.BaseDir, req.VideoId)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}
	fullPath := filepath.Join(dir, req.Filename)
	if err := os.WriteFile(fullPath, req.Data, 0644); err != nil {
		return nil, err
	}
	fmt.Printf("[WRITE] %s/%s\n", req.VideoId, req.Filename)
	return &pb.WriteFileResponse{}, nil
}

func (s *Server) ReadFile(ctx context.Context, req *pb.ReadFileRequest) (*pb.ReadFileResponse, error) {
	fullPath := filepath.Join(s.BaseDir, req.VideoId, req.Filename)
	data, err := os.ReadFile(fullPath)
	if err != nil {
		return nil, err
	}
	fmt.Printf("[READ ] %s/%s\n", req.VideoId, req.Filename)
	return &pb.ReadFileResponse{Data: data}, nil
}

func (s *Server) ListFiles(ctx context.Context, req *pb.ListFilesRequest) (*pb.ListFilesResponse, error) {
	dir := filepath.Join(s.BaseDir, req.VideoId)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	var filenames []string
	for _, entry := range entries {
		if !entry.IsDir() {
			filenames = append(filenames, entry.Name())
		}
	}
	return &pb.ListFilesResponse{Filenames: filenames}, nil
}

func (s *Server) DeleteFile(ctx context.Context, req *pb.DeleteFileRequest) (*pb.DeleteFileResponse, error) {
	filePath := filepath.Join(s.BaseDir, req.VideoId, req.Filename)
	err := os.Remove(filePath)
	if err != nil {
		return nil, err
	}
	fmt.Printf("[DELETE] %s/%s\n", req.VideoId, req.Filename)
	return &pb.DeleteFileResponse{}, nil
}
