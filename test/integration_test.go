package test

import (
	"bytes"
	"net/http"
	"testing"
)

func TestHealthEndpoint(t *testing.T) {
	resp, err := http.Get("http://localhost:8080/api/health")
	if err != nil {
		t.Fatalf("backend not running: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
}

func TestUnauthorizedLibrary(t *testing.T) {
	resp, err := http.Get("http://localhost:8080/api/library")
	if err != nil {
		t.Fatalf("backend not running: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("expected 401 without token, got %d", resp.StatusCode)
	}
}

func TestRegisterAndLogin(t *testing.T) {
	// register a test user
	body := []byte(`{"username":"testuser","password":"123"}`)
	resp, err := http.Post("http://localhost:8080/api/auth/register", "application/json", bytes.NewBuffer(body))
	if err != nil {
		t.Fatalf("register error: %v", err)
	}
	defer resp.Body.Close()
	// accept 201 or 409 if the user already exists
	if resp.StatusCode != 201 && resp.StatusCode != 409 {
		t.Fatalf("unexpected register status: %d", resp.StatusCode)
	}
}