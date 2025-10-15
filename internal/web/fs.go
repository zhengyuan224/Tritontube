// Lab 7: Implement a local filesystem video content service

package web

// FSVideoContentService implements VideoContentService using the local filesystem.
import (
	"fmt"
	"os"
	"path/filepath"
)

type FSVideoContentService struct {
	baseDir string
}

func NewFSContentService(baseDir string) *FSVideoContentService {
	return &FSVideoContentService{baseDir: baseDir}
}

func (s *FSVideoContentService) Write(videoId string, filename string, data []byte) error {
	dirPath := filepath.Join(s.baseDir, videoId)
	if err := os.MkdirAll(dirPath, 0755); err != nil {
		return fmt.Errorf("failed to create directory: %v", err)
	}

	filePath := filepath.Join(dirPath, filename)
	return os.WriteFile(filePath, data, 0644)
}

func (s *FSVideoContentService) Read(videoId string, filename string) ([]byte, error) {
	filePath := filepath.Join(s.baseDir, videoId, filename)
	return os.ReadFile(filePath)
}

// Uncomment the following line to ensure FSVideoContentService implements VideoContentService
// var _ VideoContentService = (*FSVideoContentService)(nil)
