// Lab 7: Implement a web server

package web

import (
	"bytes"
	"fmt"
	"html/template"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type server struct {
	Addr string
	Port int

	metadataService VideoMetadataService
	contentService  VideoContentService

	mux *http.ServeMux
}

func NewServer(metadataService VideoMetadataService, contentService VideoContentService) *server {
	return &server{
		metadataService: metadataService,
		contentService:  contentService,
	}
}

func (s *server) Start(lis net.Listener) error {
	s.mux = http.NewServeMux()
	s.mux.HandleFunc("/upload", s.handleUpload)
	s.mux.HandleFunc("/videos/", s.handleVideo)
	s.mux.HandleFunc("/content/", s.handleVideoContent)

	// Add support for /stream/{videoId}/{filename}
	s.mux.HandleFunc("/stream/", func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/stream/")
		parts := strings.SplitN(path, "/", 2)
		if len(parts) != 2 {
			http.Error(w, "Invalid stream path", http.StatusBadRequest)
			return
		}
		videoId := parts[0]
		filename := parts[1]

		data, err := s.contentService.Read(videoId, filename)
		if err != nil {
			http.Error(w, "Stream file not found: "+err.Error(), http.StatusNotFound)
			return
		}

		if strings.HasSuffix(filename, ".mpd") {
			w.Header().Set("Content-Type", "application/dash+xml")
		} else if strings.HasSuffix(filename, ".m4s") {
			w.Header().Set("Content-Type", "video/iso.segment")
		}
		w.Write(data)
	})

	s.mux.HandleFunc("/", s.handleIndex)
	return http.Serve(lis, s.mux)
}

// GET /
func (s *server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	videos, err := s.metadataService.List()
	if err != nil {
		fmt.Println("❌ metadataService.List() error:", err)
		http.Error(w, "Failed to list videos", http.StatusInternalServerError)
		return
	}
	type VideoView struct {
		Id         string
		EscapedId  string
		UploadTime string
	}

	var list []VideoView
	for _, v := range videos {
		list = append(list, VideoView{
			Id:         v.Id,
			EscapedId:  template.URLQueryEscaper(v.Id),
			UploadTime: v.UploadedAt.Format("2006-01-02 15:04:05"),
		})
	}
	tmpl := template.Must(template.New("index").Parse(indexHTML))
	tmpl.Execute(w, list)
}

func (s *server) handleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil || header == nil || header.Filename == "" {
		http.Error(w, "No file uploaded", http.StatusBadRequest)
		return
	}
	defer file.Close()

	videoId := strings.TrimSuffix(header.Filename, filepath.Ext(header.Filename))
	if meta, _ := s.metadataService.Read(videoId); meta != nil {
		http.Error(w, "Video ID already exists", http.StatusConflict)
		return
	}
	tmpDir, err := os.MkdirTemp("", "upload-*")
	if err != nil {
		http.Error(w, "Internal error (mkdir)", http.StatusInternalServerError)
		return
	}
	defer os.RemoveAll(tmpDir)

	inputPath := filepath.Join(tmpDir, header.Filename)
	buf := bytes.NewBuffer(nil)
	io.Copy(buf, file)
	os.WriteFile(inputPath, buf.Bytes(), 0644)

	manifestPath := filepath.Join(tmpDir, "manifest.mpd")
	cmd := exec.Command("ffmpeg", "-i", inputPath, "-c:v", "libx264", "-c:a", "aac", "-bf", "1", "-keyint_min", "120", "-g", "120", "-sc_threshold", "0", "-b:v", "3000k", "-b:a", "128k", "-f", "dash", "-use_timeline", "1", "-use_template", "1", "-init_seg_name", "init-$RepresentationID$.m4s", "-media_seg_name", "chunk-$RepresentationID$-$Number%05d$.m4s", "-seg_duration", "4", manifestPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		http.Error(w, "FFmpeg error: "+string(out), http.StatusInternalServerError)
		return
	}

	files, _ := os.ReadDir(tmpDir)
	for _, f := range files {
		if f.IsDir() {
			continue
		}
		if !strings.HasSuffix(f.Name(), ".mpd") && !strings.HasSuffix(f.Name(), ".m4s") {
			continue
		}
		data, _ := os.ReadFile(filepath.Join(tmpDir, f.Name()))
		s.contentService.Write(videoId, f.Name(), data)
	}

	s.metadataService.Create(videoId, time.Now().UTC())
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *server) handleVideo(w http.ResponseWriter, r *http.Request) {
	escapedId := strings.TrimPrefix(r.URL.Path, "/videos/")
	videoId, err := url.QueryUnescape(escapedId)
	if err != nil {
		http.Error(w, "Invalid video ID", http.StatusBadRequest)
		return
	}
	log.Println("\U0001f449 Decoded videoId:", videoId)
	video, err := s.metadataService.Read(videoId)
	if err != nil {
		http.Error(w, "Failed to read video metadata", http.StatusInternalServerError)
		return
	}
	if video == nil {
		http.Error(w, "Video not found", http.StatusNotFound)
		return
	}
	data := struct {
		Id         string
		UploadedAt string
	}{
		Id:         video.Id,
		UploadedAt: video.UploadedAt.Format("2006-01-02 15:04:05"),
	}
	tmpl := template.Must(template.New("video").Parse(videoHTML))
	tmpl.Execute(w, data)
}

func (s *server) handleVideoContent(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/content/")
	parts := strings.SplitN(path, "/", 2)
	if len(parts) != 2 {
		http.Error(w, "Invalid content path", http.StatusBadRequest)
		return
	}
	videoId := parts[0]
	filename := parts[1]
	data, err := s.contentService.Read(videoId, filename)
	if err != nil {
		http.Error(w, "Content not found", http.StatusNotFound)
		return
	}
	http.ServeContent(w, r, filename, time.Now(), bytes.NewReader(data))
}
