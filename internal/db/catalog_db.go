package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"

	_ "github.com/mattn/go-sqlite3"
	"mangahub/internal/models"
)

type CatalogDB struct {
	DB *sql.DB
}

func InitCatalogDB(dbPath string, seedPath string) (*CatalogDB, error) {
	db, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		return nil, err
	}

	// Create schema
	schema := `
	CREATE TABLE IF NOT EXISTS manga (
		id TEXT PRIMARY KEY,
		title TEXT NOT NULL,
		author TEXT NOT NULL,
		genres TEXT NOT NULL,
		status TEXT NOT NULL,
		total_chapters INTEGER NOT NULL,
		description TEXT NOT NULL
	);
	`
	if _, err := db.Exec(schema); err != nil {
		return nil, err
	}

	// Check whether the table already contains data
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM manga").Scan(&count); err != nil {
		return nil, err
	}

	// If empty, seed data from the JSON file
	if count == 0 && seedPath != "" {
		if err := seedCatalogDB(db, seedPath); err != nil {
			return nil, err
		}
	}

	return &CatalogDB{DB: db}, nil
}

func seedCatalogDB(db *sql.DB, seedPath string) error {
	data, err := os.ReadFile(seedPath)
	if err != nil {
		return fmt.Errorf("reading seed file: %w", err)
	}

	var mangas []models.Manga
	if err := json.Unmarshal(data, &mangas); err != nil {
		return fmt.Errorf("parsing seed JSON: %w", err)
	}

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`INSERT INTO manga (id, title, author, genres, status, total_chapters, description) VALUES (?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, m := range mangas {
		genresJSON, _ := json.Marshal(m.Genres)
		if _, err := stmt.Exec(m.ID, m.Title, m.Author, string(genresJSON), m.Status, m.TotalChapters, m.Description); err != nil {
			return err
		}
	}

	return tx.Commit()
}