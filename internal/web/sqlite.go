// Lab 7: Implement a SQLite video metadata service

package web

import (
	"database/sql"
	"fmt"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

type SQLiteVideoMetadataService struct {
	db *sql.DB
}

func NewSQLiteMetadataService(dbPath string) (*SQLiteVideoMetadataService, error) {
	db, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		return nil, err
	}

	createTableQuery := `
	CREATE TABLE IF NOT EXISTS videos (
		id TEXT PRIMARY KEY,
		uploaded_at DATETIME
	);`
	_, err = db.Exec(createTableQuery)
	if err != nil {
		return nil, err
	}

	return &SQLiteVideoMetadataService{db: db}, nil
}

func (s *SQLiteVideoMetadataService) Create(videoId string, uploadedAt time.Time) error {
	_, err := s.db.Exec("INSERT INTO videos (id, uploaded_at) VALUES (?, ?)", videoId, uploadedAt.Format("2006-01-02 15:04:05"))
	return err
}

func (s *SQLiteVideoMetadataService) List() ([]VideoMetadata, error) {
	fmt.Println("📥 List() called")

	rows, err := s.db.Query("SELECT id, uploaded_at FROM videos ORDER BY uploaded_at DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var videos []VideoMetadata
	for rows.Next() {
		var v VideoMetadata
		var ts string
		if err := rows.Scan(&v.Id, &ts); err != nil {
			return nil, err
		}
		v.UploadedAt, err = time.Parse(time.RFC3339, ts)
		if err != nil {
			return nil, err
		}
		videos = append(videos, v)
		fmt.Println("📦 row:", v.Id, ts)

	}
	return videos, nil
}

func (s *SQLiteVideoMetadataService) Read(videoId string) (*VideoMetadata, error) {
	row := s.db.QueryRow("SELECT id, uploaded_at FROM videos WHERE id = ?", videoId)
	var v VideoMetadata
	var ts string
	err := row.Scan(&v.Id, &ts)
	if err == sql.ErrNoRows {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	v.UploadedAt, err = time.Parse(time.RFC3339, ts)
	if err != nil {
		return nil, err
	}
	return &v, nil
}

// Uncomment the following line to ensure SQLiteVideoMetadataService implements VideoMetadataService
// var _ VideoMetadataService = (*SQLiteVideoMetadataService)(nil)
