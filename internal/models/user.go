package models

import "time"

type User struct {
	ID           int64     `json:"id"`
	Username     string    `json:"username"`
	PasswordHash string    `json:"-"` // không bao giờ trả về client
	CreatedAt    time.Time `json:"created_at"`
}