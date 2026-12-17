package models

import "time"

type LibraryEntry struct {
	UserID         int64     `json:"user_id"`
	MangaID        string    `json:"manga_id"`
	Status         string    `json:"status"` // plan-to-read, reading, completed
	CurrentChapter int32     `json:"current_chapter"`
	UpdatedAt      time.Time `json:"updated_at"`
	Version        int64     `json:"version"`
}