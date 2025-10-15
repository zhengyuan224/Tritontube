// cmd/storage/main.go
package main

import (
	"flag"
	"fmt"
	"log"
	"net"

	"tritontube/internal/proto"
	"tritontube/internal/storage"

	"google.golang.org/grpc"
)

func main() {
	host := flag.String("host", "localhost", "Host address")
	port := flag.Int("port", 8090, "Port number")
	flag.Parse()

	if flag.NArg() < 1 {
		fmt.Println("Usage: storage [OPTIONS] <baseDir>")
		return
	}
	baseDir := flag.Arg(0)

	addr := fmt.Sprintf("%s:%d", *host, *port)
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("Failed to listen on %s: %v", addr, err)
	}

	grpcServer := grpc.NewServer()
	proto.RegisterVideoContentServiceServer(grpcServer, storage.NewServer(baseDir))

	fmt.Printf("Storage server running at %s (baseDir=%s)\n", addr, baseDir)
	if err := grpcServer.Serve(lis); err != nil {
		log.Fatalf("Failed to serve: %v", err)
	}
}
