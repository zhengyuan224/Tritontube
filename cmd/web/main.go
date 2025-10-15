package main

import (
	"flag"
	"fmt"
	"net"
	"tritontube/internal/web"
)

func printUsage() {
	fmt.Println("Usage: ./program [OPTIONS] METADATA_TYPE METADATA_OPTIONS CONTENT_TYPE CONTENT_OPTIONS")
	fmt.Println()
	fmt.Println("Arguments:")
	fmt.Println("  METADATA_TYPE         Metadata service type (sqlite, etcd)")
	fmt.Println("  METADATA_OPTIONS      Options for metadata service (e.g., db path)")
	fmt.Println("  CONTENT_TYPE          Content service type (fs, nw)")
	fmt.Println("  CONTENT_OPTIONS       Options for content service (e.g., base dir, network addresses)")
	fmt.Println()
	fmt.Println("Options:")
	flag.PrintDefaults()
	fmt.Println()
	fmt.Println("Example: ./program sqlite db.db fs /path/to/videos")
}

func main() {
	// Define flags
	port := flag.Int("port", 8080, "Port number for the web server")
	host := flag.String("host", "localhost", "Host address for the web server")

	flag.Usage = printUsage

	flag.Parse()

	if len(flag.Args()) != 4 {
		fmt.Println("Error: Incorrect number of arguments")
		printUsage()
		return
	}

	metadataServiceType := flag.Arg(0)
	metadataServiceOptions := flag.Arg(1)
	contentServiceType := flag.Arg(2)
	contentServiceOptions := flag.Arg(3)

	if *port <= 0 {
		fmt.Println("Error: Invalid port number:", *port)
		printUsage()
		return
	}

	var metadataService web.VideoMetadataService
	fmt.Println("Creating metadata service of type", metadataServiceType, "with options", metadataServiceOptions)
	if metadataServiceType == "sqlite" {
		svc, err := web.NewSQLiteMetadataService(metadataServiceOptions)
		if err != nil {
			fmt.Println("Error creating SQLite metadata service:", err)
			return
		}
		metadataService = svc
	} else {
		fmt.Println("Unsupported metadata type:", metadataServiceType)
		return
	}

	var contentService web.VideoContentService
	fmt.Println("Creating content service of type", contentServiceType, "with options", contentServiceOptions)
	if contentServiceType == "fs" {
		svc := web.NewFSContentService(contentServiceOptions)
		contentService = svc
	} else if contentServiceType == "nw" {
		svc, err := web.NewNetworkVideoContentService(contentServiceOptions, metadataService)
		if err != nil {
			fmt.Println("Error creating network content service:", err)
			return
		}
		contentService = svc
	} else {
		fmt.Println("Unsupported content type:", contentServiceType)
		return
	}

	server := web.NewServer(metadataService, contentService)
	listenAddr := fmt.Sprintf("%s:%d", *host, *port)
	lis, err := net.Listen("tcp", listenAddr)
	if err != nil {
		fmt.Println("Error starting listener:", err)
		return
	}
	defer lis.Close()

	fmt.Println("Starting web server on", listenAddr)
	err = server.Start(lis)
	if err != nil {
		fmt.Println("Error starting server:", err)
		return
	}
}
