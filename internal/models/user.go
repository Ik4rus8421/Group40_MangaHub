package models

import "time"

type User struct {
	ID           int64     `json:"id"`
	Username     string    `json:"username"`
	PasswordHash string    `json:"-"` // never returned to the client
	CreatedAt    time.Time `json:"created_at"`
}