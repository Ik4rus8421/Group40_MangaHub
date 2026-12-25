# MangaHub - Net-Centric Programming Project

**Course:** IT096IU - Net-Centric Programming  
**Group:** 40  
**Team:** 1 student - Nguyen The Duc Anh (ITITIU24001)
**Stack:** Go, Gin, tview, SQLite, gRPC, WebSocket, TCP, UDP

---

## 1. Prerequisites

- **Go** 1.25 or later (tested with Go 1.27.1)
- **GCC / MinGW-w64** (required for go-sqlite3 CGO compilation)
- **protoc** (Protocol Buffers compiler)
- **sqlite3** CLI (optional, for inspecting the databases)
- **Redis** (optional, only if the caching extension is implemented)

Install Go dependencies:

```bash
go mod tidy
```

Generate gRPC code (already committed, run only if .proto changes):

```bash
protoc --go_out=. --go_opt=paths=source_relative ^
       --go-grpc_out=. --go-grpc_opt=paths=source_relative ^
       internal/proto/catalog.proto
```

---

## 2. Build

```bash
go build -o catalog.exe ./cmd/catalog
go build -o backend.exe ./cmd/backend
go build -o tui.exe ./cmd/tui
```

On Linux/macOS use ./catalog, ./backend, ./tui instead of .exe.

---

## 3. Running the System

Three independent processes must be started. Open three terminals at the project root.

### Terminal 1 - gRPC Catalog Service

```bash
./catalog.exe
```

- Listens on gRPC port **9092**
- Uses ./data/catalog.db
- On first run, seeds at least 30 manga records from ./seed/manga_seed.json

### Terminal 2 - Gin Backend

```bash
./backend.exe
```

- HTTP + WebSocket: **8080**
- TCP progress hub: **9090**
- UDP notification listener: **9091**
- Uses ./data/backend.db
- Connects to the gRPC Catalog Service at localhost:9092

### Terminal 3 - TUI Client

```bash
./tui.exe
```

- Connects to HTTP localhost:8080, TCP localhost:9090, UDP localhost:9091
- Run multiple instances for multi-client tests (same or different accounts)

---

### Admin Chapter Release

get token:
curl -X POST http://localhost:8080/api/auth/login -H "Content-Type: application/json" -d "{\"username\":\"alice\",\"password\":\"123\"}"

notify using token
curl -X POST http://localhost:8080/api/admin/manga/one-piece/release -H "Authorization: Bearer eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJ1c2VyX2lkIjoxLCJ1c2VybmFtZSI6ImFsaWNlIiwiZXhwIjoxNzk4MjU5NzkzLCJpYXQiOjE3OTgxNzMzOTN9.KWoyEQ84XVIxiE-UzuxFWy_9aFaSf9Oz914VnMd9dQo" -H "Content-Type: application/json" -d "{\"total_chapters\":1101}"

notify without token
curl -i -X POST http://localhost:8080/api/admin/manga/one-piece/release -H "Content-Type: application/json" -d "{\"total_chapters\":1101}"

## 4. Ports and Configuration

All values can be overridden with environment variables (see configs/.env.example):

| Variable        | Default           | Purpose                       |
|-----------------|-------------------|-------------------------------|
| HTTP_PORT       | 8080              | Gin REST + WebSocket          |
| TCP_PORT        | 9090              | TCP progress synchronization  |
| UDP_PORT        | 9091              | UDP new-chapter notifications |
| GRPC_PORT       | 9092              | gRPC Catalog Service          |
| BACKEND_DB_PATH | ./data/backend.db | Users & library SQLite        |
| CATALOG_DB_PATH | ./data/catalog.db | Manga catalog SQLite          |
| JWT_SECRET      | secret_key        | JWT signing key (demo value)  |
| REDIS_ADDR      | localhost:6379    | Optional Redis cache          |

Example (Windows CMD):

```cmd
set HTTP_PORT=8080
set JWT_SECRET=secret_key
.\backend.exe
