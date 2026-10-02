package pocketbase_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"home-backend/internal/pocketbase"
)

func TestPocketBaseClient(t *testing.T) {
	// Mock PocketBase HTTP server
	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/health":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"code": 200, "message": "API is healthy."}`))

		case r.Method == http.MethodPost && r.URL.Path == "/api/collections/names/records":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			name, _ := body["name"].(string)

			resp := map[string]any{
				"id":             "rec_12345",
				"collectionId":   "col_names",
				"collectionName": "names",
				"created":        "2026-09-30 17:00:00.000Z",
				"updated":        "2026-09-30 17:00:00.000Z",
				"name":           name,
			}
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(resp)

		case r.Method == http.MethodPatch && r.URL.Path == "/api/collections/names/records/rec_12345":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			name, _ := body["name"].(string)

			resp := map[string]any{
				"id":             "rec_12345",
				"collectionId":   "col_names",
				"collectionName": "names",
				"created":        "2026-09-30 17:00:00.000Z",
				"updated":        "2026-09-30 18:00:00.000Z",
				"name":           name,
			}
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(resp)

		case r.Method == http.MethodDelete && r.URL.Path == "/api/collections/names/records/rec_12345":
			w.WriteHeader(http.StatusNoContent)

		case r.Method == http.MethodGet && r.URL.Path == "/api/collections/names/records":
			resp := map[string]any{
				"page":       1,
				"perPage":    50,
				"totalItems": 1,
				"totalPages": 1,
				"items": []map[string]any{
					{
						"id":             "rec_12345",
						"collectionId":   "col_names",
						"collectionName": "names",
						"created":        "2026-09-30 17:00:00.000Z",
						"updated":        "2026-09-30 17:00:00.000Z",
						"name":           "Primary Fund",
					},
				},
			}
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(resp)

		case r.Method == http.MethodPost && r.URL.Path == "/api/collections/users/auth-with-password":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["identity"] == "admin@example.com" && body["password"] == "correct_pass" {
				w.WriteHeader(http.StatusOK)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"token": "jwt_auth_token_123",
					"record": map[string]any{
						"id":             "usr_abc",
						"collectionId":   "col_users",
						"collectionName": "users",
						"email":          body["identity"],
					},
				})
			} else {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"code": 400, "message": "Failed to authenticate."}`))
			}

		default:
			http.NotFound(w, r)
		}
	}))
	defer mockServer.Close()

	client := pocketbase.NewClient(mockServer.URL, "test-token", 2*time.Second)
	ctx := context.Background()

	t.Run("Ping Success", func(t *testing.T) {
		if err := client.Ping(ctx); err != nil {
			t.Fatalf("expected ping to succeed, got: %v", err)
		}
	})

	t.Run("CreateRecord", func(t *testing.T) {
		rec, err := client.CreateRecord(ctx, "names", map[string]any{"name": "Investment Portfolio"})
		if err != nil {
			t.Fatalf("failed to create record: %v", err)
		}
		if rec.ID != "rec_12345" {
			t.Errorf("expected ID rec_12345, got %s", rec.ID)
		}
		if rec.GetString("name") != "Investment Portfolio" {
			t.Errorf("expected name 'Investment Portfolio', got '%s'", rec.GetString("name"))
		}
	})

	t.Run("UpdateRecord", func(t *testing.T) {
		rec, err := client.UpdateRecord(ctx, "names", "rec_12345", map[string]any{"name": "Updated Portfolio"})
		if err != nil {
			t.Fatalf("failed to update record: %v", err)
		}
		if rec.ID != "rec_12345" {
			t.Errorf("expected ID rec_12345, got %s", rec.ID)
		}
		if rec.GetString("name") != "Updated Portfolio" {
			t.Errorf("expected name 'Updated Portfolio', got '%s'", rec.GetString("name"))
		}
	})

	t.Run("DeleteRecord", func(t *testing.T) {
		err := client.DeleteRecord(ctx, "names", "rec_12345")
		if err != nil {
			t.Fatalf("failed to delete record: %v", err)
		}
	})

	t.Run("ListRecords", func(t *testing.T) {
		records, err := client.ListRecords(ctx, "names")
		if err != nil {
			t.Fatalf("failed to list records: %v", err)
		}
		if len(records) != 1 {
			t.Fatalf("expected 1 record, got %d", len(records))
		}
		if records[0].GetString("name") != "Primary Fund" {
			t.Errorf("expected 'Primary Fund', got '%s'", records[0].GetString("name"))
		}
	})

	t.Run("AuthWithPassword Success", func(t *testing.T) {
		authRes, err := client.AuthWithPassword(ctx, "users", "admin@example.com", "correct_pass")
		if err != nil {
			t.Fatalf("auth failed: %v", err)
		}
		if authRes.Token != "jwt_auth_token_123" {
			t.Errorf("expected token 'jwt_auth_token_123', got '%s'", authRes.Token)
		}
		if authRes.Record.ID != "usr_abc" {
			t.Errorf("expected user ID 'usr_abc', got '%s'", authRes.Record.ID)
		}
	})

	t.Run("AuthenticateWithPassword Updates Client Token", func(t *testing.T) {
		freshClient := pocketbase.NewClient(mockServer.URL, "", 2*time.Second)
		if freshClient.Token() != "" {
			t.Fatalf("expected empty token initially, got: %s", freshClient.Token())
		}
		authRes, err := freshClient.AuthenticateWithPassword(ctx, "users", "admin@example.com", "correct_pass")
		if err != nil {
			t.Fatalf("authenticate failed: %v", err)
		}
		if freshClient.Token() != "jwt_auth_token_123" {
			t.Errorf("expected client token to be updated, got '%s'", freshClient.Token())
		}
		if authRes.Token != freshClient.Token() {
			t.Errorf("token mismatch")
		}
	})

	t.Run("AuthWithPassword Invalid Credentials", func(t *testing.T) {
		_, err := client.AuthWithPassword(ctx, "users", "admin@example.com", "wrong_pass")
		if err == nil {
			t.Fatalf("expected error for wrong credentials, got nil")
		}
	})

	t.Run("AutoAuthenticationOnDataRequest", func(t *testing.T) {
		// Fresh client configured with credentials but NO token
		autoClient := pocketbase.NewClientWithAuth(mockServer.URL, "users", "admin@example.com", "correct_pass", 2*time.Second)
		if autoClient.Token() != "" {
			t.Fatalf("expected initial token to be empty")
		}

		// When creating a record, client must automatically authenticate first
		rec, err := autoClient.CreateRecord(ctx, "names", map[string]any{"name": "Automatic Auth Test"})
		if err != nil {
			t.Fatalf("CreateRecord with auto-auth failed: %v", err)
		}
		if rec.GetString("name") != "Automatic Auth Test" {
			t.Errorf("expected name 'Automatic Auth Test', got '%s'", rec.GetString("name"))
		}
		if autoClient.Token() != "jwt_auth_token_123" {
			t.Errorf("expected token to be auto-populated on client, got '%s'", autoClient.Token())
		}
	})

	t.Run("Ping Unreachable", func(t *testing.T) {
		deadClient := pocketbase.NewClient("http://127.0.0.1:59999", "", 100*time.Millisecond)
		if err := deadClient.Ping(ctx); err == nil {
			t.Errorf("expected error for dead server, got nil")
		}
	})
}
