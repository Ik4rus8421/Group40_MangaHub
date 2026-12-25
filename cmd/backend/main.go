package main

import (
	"context"
	"log"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"mangahub/internal/auth"
	"mangahub/internal/db"
	pb "mangahub/internal/proto"
	tcphub "mangahub/internal/tcp"
	udpnotifier "mangahub/internal/udp"
	wshub "mangahub/internal/ws"
)

type App struct {
	backendDB *db.BackendDB
	catalog   pb.CatalogServiceClient
	tcpHub    *tcphub.Hub
	udpNotif  *udpnotifier.Notifier
	udpConn   *net.UDPConn
	wsHub     *wshub.Hub
	upgrader  websocket.Upgrader
}

func main() {
	httpPort := envOr("HTTP_PORT", "8080")
	tcpPort := envOr("TCP_PORT", "9090")
	udpPort := envOr("UDP_PORT", "9091")
	grpcPort := envOr("GRPC_PORT", "9092")
	grpcAddr := "localhost:" + grpcPort
	backendDBPath := envOr("BACKEND_DB_PATH", "./data/backend.db")
	jwtSecret := envOr("JWT_SECRET", "secret_key")

	auth.SetJWTSecret(jwtSecret)

	bdb, err := db.InitBackendDB(backendDBPath)
	if err != nil {
		log.Fatalf("init backend db: %v", err)
	}
	defer bdb.DB.Close()

	conn, err := grpc.Dial(grpcAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatalf("dial gRPC catalog: %v", err)
	}
	defer conn.Close()
	catalogClient := pb.NewCatalogServiceClient(conn)

	app := &App{
		backendDB: bdb,
		catalog:   catalogClient,
		tcpHub:    tcphub.NewHub(),
		udpNotif:  udpnotifier.NewNotifier(),
		wsHub:     wshub.NewHub(),
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool { return true },
		},
	}

	go app.startTCPListener(tcpPort)
	go app.startUDPListener(udpPort)

	gin.SetMode(gin.ReleaseMode)
	r := gin.Default()
	app.registerRoutes(r)

	log.Printf("Gin Backend HTTP+WS listening on :%s", httpPort)
	if err := r.Run(":" + httpPort); err != nil {
		log.Fatalf("http server: %v", err)
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func (a *App) startTCPListener(port string) {
	lis, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatalf("TCP listen: %v", err)
	}
	log.Printf("TCP progress hub listening on :%s", port)
	for {
		conn, err := lis.Accept()
		if err != nil {
			log.Printf("TCP accept: %v", err)
			continue
		}
		go a.tcpHub.HandleConnection(conn)
	}
}

func (a *App) startUDPListener(port string) {
	addr, err := net.ResolveUDPAddr("udp", ":"+port)
	if err != nil {
		log.Fatalf("UDP resolve: %v", err)
	}
	conn, err := net.ListenUDP("udp", addr)
	if err != nil {
		log.Fatalf("UDP listen: %v", err)
	}
	a.udpConn = conn
	log.Printf("UDP notifier listening on :%s", port)

	buf := make([]byte, 4096)
	for {
		n, remote, err := conn.ReadFromUDP(buf)
		if err != nil {
			log.Printf("UDP read: %v", err)
			continue
		}
		a.udpNotif.HandlePacket(buf[:n], remote)
	}
}

func (a *App) registerRoutes(r *gin.Engine) {
	r.POST("/api/auth/register", a.handleRegister)
	r.POST("/api/auth/login", a.handleLogin)
	r.GET("/api/health", a.handleHealth)
	r.Static("/web", "./web")

	authGroup := r.Group("/api", a.authMiddleware())
	{
		authGroup.GET("/manga", a.handleSearchManga)
		authGroup.GET("/manga/:id", a.handleGetManga)
		authGroup.GET("/library", a.handleListLibrary)
		authGroup.POST("/library", a.handleAddLibrary)
		authGroup.PUT("/library/:mangaId/progress", a.handleUpdateProgress)
		authGroup.POST("/admin/manga/:id/release", a.handleReleaseChapter)
	}

	r.GET("/ws", a.handleWebSocket)
}

func (a *App) handleRegister(c *gin.Context) {
	var req struct {
		Username string `json:"username" binding:"required"`
		Password string `json:"password" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid input"})
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "hash failed"})
		return
	}
	res, err := a.backendDB.DB.Exec(
		`INSERT INTO users (username, password_hash) VALUES (?, ?)`,
		req.Username, hash,
	)
	if err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": "username already exists"})
		return
	}
	id, _ := res.LastInsertId()
	c.JSON(http.StatusCreated, gin.H{"id": id, "username": req.Username})
}

func (a *App) handleLogin(c *gin.Context) {
	var req struct {
		Username string `json:"username" binding:"required"`
		Password string `json:"password" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid input"})
		return
	}
	var id int64
	var hash string
	err := a.backendDB.DB.QueryRow(
		`SELECT id, password_hash FROM users WHERE username = ?`, req.Username,
	).Scan(&id, &hash)
	if err != nil || !auth.CheckPasswordHash(req.Password, hash) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
		return
	}
	token, err := auth.GenerateToken(id, req.Username)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "token generation failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"token": token, "user_id": id, "username": req.Username})
}

func (a *App) handleHealth(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

func (a *App) authMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		token := c.GetHeader("Authorization")
		if len(token) > 7 && token[:7] == "Bearer " {
			token = token[7:]
		}
		if token == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "missing token"})
			c.Abort()
			return
		}
		claims, err := auth.ValidateToken(token)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid token"})
			c.Abort()
			return
		}
		c.Set("user_id", claims.UserID)
		c.Set("username", claims.Username)
		c.Next()
	}
}

func (a *App) handleSearchManga(c *gin.Context) {
	q := c.Query("q")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	resp, err := a.catalog.SearchManga(ctx, &pb.SearchRequest{Query: q})
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "catalog unavailable"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"results": resp.Results})
}

func (a *App) handleGetManga(c *gin.Context) {
	id := c.Param("id")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	manga, err := a.catalog.GetManga(ctx, &pb.GetRequest{Id: id})
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "manga not found"})
		return
	}
	c.JSON(http.StatusOK, manga)
}

func (a *App) handleListLibrary(c *gin.Context) {
	userID := c.GetInt64("user_id")
	rows, err := a.backendDB.DB.Query(
		`SELECT manga_id, status, current_chapter, updated_at, version FROM user_library WHERE user_id = ?`,
		userID,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "query failed"})
		return
	}
	defer rows.Close()

	var entries []gin.H
	for rows.Next() {
		var mangaID, status string
		var chapter int32
		var version int64
		var updatedAt string
		if err := rows.Scan(&mangaID, &status, &chapter, &updatedAt, &version); err != nil {
			continue
		}
		entries = append(entries, gin.H{
			"manga_id":        mangaID,
			"status":          status,
			"current_chapter": chapter,
			"updated_at":      updatedAt,
			"version":         version,
		})
	}
	c.JSON(http.StatusOK, gin.H{"library": entries})
}

func (a *App) handleAddLibrary(c *gin.Context) {
	userID := c.GetInt64("user_id")
	var req struct {
		MangaID string `json:"manga_id" binding:"required"`
		Status  string `json:"status"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid input"})
		return
	}
	if req.Status == "" {
		req.Status = "plan-to-read"
	}
	_, err := a.backendDB.DB.Exec(
		`INSERT INTO user_library (user_id, manga_id, status, current_chapter, version) VALUES (?, ?, ?, 0, 1)
		 ON CONFLICT(user_id, manga_id) DO UPDATE SET status = excluded.status`,
		userID, req.MangaID, req.Status,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "insert failed"})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"status": "added"})
}

func (a *App) handleUpdateProgress(c *gin.Context) {
	userID := c.GetInt64("user_id")
	mangaID := c.Param("mangaId")
	var req struct {
		CurrentChapter int32 `json:"current_chapter" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid input"})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	manga, err := a.catalog.GetManga(ctx, &pb.GetRequest{Id: mangaID})
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "manga not found"})
		return
	}
	if req.CurrentChapter < 0 || req.CurrentChapter > manga.TotalChapters {
		c.JSON(http.StatusBadRequest, gin.H{"error": "chapter out of range"})
		return
	}

	res, err := a.backendDB.DB.Exec(
		`UPDATE user_library SET current_chapter = ?, version = version + 1, updated_at = CURRENT_TIMESTAMP
		 WHERE user_id = ? AND manga_id = ?`,
		req.CurrentChapter, userID, mangaID,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update failed"})
		return
	}
	rows, _ := res.RowsAffected()
	if rows == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "manga not in library"})
		return
	}

	var version int64
	_ = a.backendDB.DB.QueryRow(
		`SELECT version FROM user_library WHERE user_id = ? AND manga_id = ?`,
		userID, mangaID,
	).Scan(&version)

	a.tcpHub.BroadcastToUser(userID, tcphub.ProgressEvent{
		Type:    "progress_updated",
		MangaID: mangaID,
		Chapter: req.CurrentChapter,
		Version: version,
	}, nil)

	c.JSON(http.StatusOK, gin.H{"status": "updated", "version": version})
}

func (a *App) handleReleaseChapter(c *gin.Context) {
	mangaID := c.Param("id")
	var req struct {
		NewTotalChapters int32 `json:"total_chapters" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid input"})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, err := a.catalog.UpdateChapters(ctx, &pb.UpdateRequest{
		Id:               mangaID,
		NewTotalChapters: req.NewTotalChapters,
	})
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "catalog update failed"})
		return
	}

	if a.udpConn != nil {
		a.udpNotif.BroadcastNewChapter(mangaID, req.NewTotalChapters, a.udpConn)
	}

	c.JSON(http.StatusOK, gin.H{"status": "released"})
}

func (a *App) handleWebSocket(c *gin.Context) {
	token := c.Query("token")
	claims, err := auth.ValidateToken(token)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid token"})
		return
	}

	conn, err := a.upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}

	client := &wshub.Client{
		UserID:   claims.UserID,
		Username: claims.Username,
		Conn:     conn,
		Send:     make(chan []byte, 256),
	}
	a.wsHub.Register(client)

	go a.wsHub.WritePump(client)
	go a.wsHub.ReadPump(client)
}