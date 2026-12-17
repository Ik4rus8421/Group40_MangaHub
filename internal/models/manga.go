package models

type Manga struct {
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	Author        string   `json:"author"`
	Genres        []string `json:"genres"`
	Status        string   `json:"status"` // ongoing, completed
	TotalChapters int32    `json:"total_chapters"`
	Description   string   `json:"description"`
}