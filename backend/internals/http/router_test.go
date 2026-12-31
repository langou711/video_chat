package http

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

func TestHealthz(t *testing.T) {
	// NewRouter requires both dependencies, but /healthz does not use them.
	redisClient := redis.NewClient(&redis.Options{})
	defer redisClient.Close()
	router, err := NewRouter(&gorm.DB{}, redisClient, []byte("test-signing-key"))
	if err != nil {
		t.Fatalf("create router: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}

	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response JSON: %v", err)
	}
	if body["health"] != "ok" {
		t.Fatalf("health = %q, want %q", body["health"], "ok")
	}
}
