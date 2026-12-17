package main

import (
	"context"
	"encoding/json"
	"log"
	"net"
	"os"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "mangahub/internal/proto"
	"mangahub/internal/db"
)

type catalogServer struct {
	pb.UnimplementedCatalogServiceServer
	catalogDB *db.CatalogDB
}

func (s *catalogServer) SearchManga(ctx context.Context, req *pb.SearchRequest) (*pb.SearchResponse, error) {
	query := "%" + req.Query + "%"
	rows, err := s.catalogDB.DB.Query(
		`SELECT id, title, author, genres, status, total_chapters, description 
		 FROM manga WHERE title LIKE ? OR author LIKE ? OR description LIKE ?`,
		query, query, query,
	)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "query failed: %v", err)
	}
	defer rows.Close()

	var results []*pb.Manga
	for rows.Next() {
		var m pb.Manga
		var genresJSON string
		if err := rows.Scan(&m.Id, &m.Title, &m.Author, &genresJSON, &m.Status, &m.TotalChapters, &m.Description); err != nil {
			continue
		}
		_ = json.Unmarshal([]byte(genresJSON), &m.Genres)
		results = append(results, &m)
	}
	return &pb.SearchResponse{Results: results}, nil
}

func (s *catalogServer) GetManga(ctx context.Context, req *pb.GetRequest) (*pb.Manga, error) {
	var m pb.Manga
	var genresJSON string
	err := s.catalogDB.DB.QueryRow(
		`SELECT id, title, author, genres, status, total_chapters, description FROM manga WHERE id = ?`,
		req.Id,
	).Scan(&m.Id, &m.Title, &m.Author, &genresJSON, &m.Status, &m.TotalChapters, &m.Description)
	if err != nil {
		return nil, status.Errorf(codes.NotFound, "manga not found: %v", err)
	}
	_ = json.Unmarshal([]byte(genresJSON), &m.Genres)
	return &m, nil
}

func (s *catalogServer) UpdateChapters(ctx context.Context, req *pb.UpdateRequest) (*pb.UpdateResponse, error) {
	res, err := s.catalogDB.DB.Exec(
		`UPDATE manga SET total_chapters = ? WHERE id = ?`,
		req.NewTotalChapters, req.Id,
	)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "update failed: %v", err)
	}
	rows, _ := res.RowsAffected()
	if rows == 0 {
		return nil, status.Errorf(codes.NotFound, "manga not found")
	}
	return &pb.UpdateResponse{Success: true}, nil
}

func main() {
	dbPath := os.Getenv("CATALOG_DB_PATH")
	if dbPath == "" {
		dbPath = "./data/catalog.db"
	}
	seedPath := os.Getenv("SEED_PATH")
	if seedPath == "" {
		seedPath = "./seed/manga_seed.json"
	}
	grpcPort := os.Getenv("GRPC_PORT")
	if grpcPort == "" {
		grpcPort = "9092"
	}

	catalogDB, err := db.InitCatalogDB(dbPath, seedPath)
	if err != nil {
		log.Fatalf("failed to init catalog db: %v", err)
	}
	defer catalogDB.DB.Close()

	lis, err := net.Listen("tcp", ":"+grpcPort)
	if err != nil {
		log.Fatalf("failed to listen: %v", err)
	}

	grpcServer := grpc.NewServer()
	pb.RegisterCatalogServiceServer(grpcServer, &catalogServer{catalogDB: catalogDB})

	log.Printf("Catalog gRPC Service listening on :%s", grpcPort)
	if err := grpcServer.Serve(lis); err != nil {
		log.Fatalf("failed to serve: %v", err)
	}
}