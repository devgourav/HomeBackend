package pocketbase

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

var (
	ErrUnavailable = errors.New("pocketbase db unreachable")
	ErrNotFound    = errors.New("pocketbase record not found")
	ErrAuthFailed  = errors.New("pocketbase authentication failed")
)

// Record represents a generic PocketBase collection record.
type Record struct {
	ID             string         `json:"id"`
	CollectionID   string         `json:"collectionId,omitempty"`
	CollectionName string         `json:"collectionName,omitempty"`
	Created        string         `json:"created,omitempty"`
	Updated        string         `json:"updated,omitempty"`
	Raw            map[string]any `json:"-"`
}

func (r *Record) UnmarshalJSON(b []byte) error {
	type Alias Record
	aux := struct {
		Alias
	}{}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	*r = Record(aux.Alias)

	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	r.Raw = raw
	return nil
}

// GetString retrieves a string attribute from the record.
func (r *Record) GetString(key string) string {
	if r.Raw == nil {
		return ""
	}
	if val, ok := r.Raw[key].(string); ok {
		return val
	}
	return ""
}

// AuthResponse holds the token and record returned upon successful authentication.
type AuthResponse struct {
	Token  string  `json:"token"`
	Record *Record `json:"record"`
}

// Client defines the interface for communicating with PocketBase DB.
type Client interface {
	BaseURL() string
	Token() string
	SetToken(token string)
	SetAuthCredentials(collection, identity, password string)
	EnsureAuth(ctx context.Context) error
	Ping(ctx context.Context) error
	AuthWithPassword(ctx context.Context, collection, identity, password string) (*AuthResponse, error)
	AuthenticateWithPassword(ctx context.Context, collection, identity, password string) (*AuthResponse, error)
	CreateRecord(ctx context.Context, collection string, data any) (*Record, error)
	UpdateRecord(ctx context.Context, collection, id string, data any) (*Record, error)
	DeleteRecord(ctx context.Context, collection, id string) error
	ListRecords(ctx context.Context, collection string) ([]Record, error)
}

// HTTPClient is the standard HTTP implementation of Client.
type HTTPClient struct {
	baseURL        string
	tokenMu        sync.RWMutex
	token          string
	authMu         sync.Mutex
	authCollection string
	authIdentity   string
	authPassword   string
	httpClient     *http.Client
}

// NewClient initializes a new PocketBase HTTP client.
func NewClient(baseURL, token string, timeout time.Duration) *HTTPClient {
	trimmed := strings.TrimRight(baseURL, "/")
	if trimmed == "" {
		trimmed = "http://127.0.0.1:8090"
	}
	if timeout <= 0 {
		timeout = 5 * time.Second
	}

	return &HTTPClient{
		baseURL: trimmed,
		token:   token,
		httpClient: &http.Client{
			Timeout: timeout,
		},
	}
}

// NewClientWithAuth initializes a PocketBase client configured for automatic authentication.
func NewClientWithAuth(baseURL, collection, identity, password string, timeout time.Duration) *HTTPClient {
	client := NewClient(baseURL, "", timeout)
	client.SetAuthCredentials(collection, identity, password)
	return client
}

func (c *HTTPClient) BaseURL() string {
	return c.baseURL
}

// Token returns the current bearer token.
func (c *HTTPClient) Token() string {
	c.tokenMu.RLock()
	defer c.tokenMu.RUnlock()
	return c.token
}

// SetToken updates the bearer token used for authenticated requests.
func (c *HTTPClient) SetToken(token string) {
	c.tokenMu.Lock()
	defer c.tokenMu.Unlock()
	c.token = token
}

// SetAuthCredentials configures credentials for automatic background authentication.
func (c *HTTPClient) SetAuthCredentials(collection, identity, password string) {
	c.authMu.Lock()
	defer c.authMu.Unlock()
	c.authCollection = strings.TrimSpace(collection)
	if c.authCollection == "" {
		c.authCollection = "users"
	}
	c.authIdentity = strings.TrimSpace(identity)
	c.authPassword = strings.TrimSpace(password)
}

func (c *HTTPClient) hasCredentials() bool {
	c.authMu.Lock()
	defer c.authMu.Unlock()
	return c.authIdentity != "" && c.authPassword != ""
}

// EnsureAuth guarantees that the client has an active token if credentials are configured.
func (c *HTTPClient) EnsureAuth(ctx context.Context) error {
	c.authMu.Lock()
	defer c.authMu.Unlock()

	if c.authIdentity == "" || c.authPassword == "" {
		return nil
	}

	c.tokenMu.RLock()
	hasToken := c.token != ""
	c.tokenMu.RUnlock()
	if hasToken {
		return nil
	}

	authRes, err := c.AuthWithPassword(ctx, c.authCollection, c.authIdentity, c.authPassword)
	if err != nil {
		return fmt.Errorf("auto-auth failed: %w", err)
	}

	if authRes.Token != "" {
		c.tokenMu.Lock()
		c.token = authRes.Token
		c.tokenMu.Unlock()
	}

	return nil
}

// Ping checks whether PocketBase is online and responding.
func (c *HTTPClient) Ping(ctx context.Context) error {
	endpoint := c.baseURL + "/api/health"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}

	c.setHeaders(req)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%w: returned status %d", ErrUnavailable, resp.StatusCode)
	}
	return nil
}

// AuthWithPassword authenticates an identity (username or email) and password against an auth collection.
// If collection is empty, "users" is used by default.
func (c *HTTPClient) AuthWithPassword(ctx context.Context, collection, identity, password string) (*AuthResponse, error) {
	col := strings.TrimSpace(collection)
	if col == "" {
		col = "users"
	}

	var endpoint string
	if col == "admins" || col == "admin" || col == "_superusers" {
		endpoint = fmt.Sprintf("%s/api/collections/_superusers/auth-with-password", c.baseURL)
	} else {
		endpoint = fmt.Sprintf("%s/api/collections/%s/auth-with-password", c.baseURL, col)
	}

	payload := map[string]string{
		"identity": identity,
		"password": password,
	}
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("failed to encode auth payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payloadBytes))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%w (status %d): %s", ErrAuthFailed, resp.StatusCode, string(bodyBytes))
	}

	var authRes AuthResponse
	if err := json.Unmarshal(bodyBytes, &authRes); err != nil {
		return nil, fmt.Errorf("failed to parse auth response: %w", err)
	}

	return &authRes, nil
}

// AuthenticateWithPassword authenticates and automatically saves the returned token for subsequent requests.
func (c *HTTPClient) AuthenticateWithPassword(ctx context.Context, collection, identity, password string) (*AuthResponse, error) {
	authRes, err := c.AuthWithPassword(ctx, collection, identity, password)
	if err != nil {
		return nil, err
	}

	if authRes.Token != "" {
		c.SetToken(authRes.Token)
	}
	return authRes, nil
}

// doRequest performs an authenticated HTTP request, automatically authenticating first if needed
// and seamlessly refreshing the token on 401 Unauthorized if credentials are configured.
func (c *HTTPClient) doRequest(ctx context.Context, method, endpoint string, body []byte) (*http.Response, error) {
	// Automatically ensure client is authenticated before making request
	if err := c.EnsureAuth(ctx); err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	c.setHeaders(req)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}

	// If 401 Unauthorized occurs and credentials are configured, re-authenticate and retry once
	if resp.StatusCode == http.StatusUnauthorized && c.hasCredentials() {
		_ = resp.Body.Close()

		// Clear expired token
		c.SetToken("")

		// Re-authenticate
		if err := c.EnsureAuth(ctx); err != nil {
			return nil, fmt.Errorf("token refresh failed: %w", err)
		}

		retryReq, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		c.setHeaders(retryReq)
		if body != nil {
			retryReq.Header.Set("Content-Type", "application/json")
		}

		resp, err = c.httpClient.Do(retryReq)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
		}
	}

	return resp, nil
}

// CreateRecord creates a record in the specified collection, auto-authenticating if necessary.
func (c *HTTPClient) CreateRecord(ctx context.Context, collection string, data any) (*Record, error) {
	endpoint := fmt.Sprintf("%s/api/collections/%s/records", c.baseURL, collection)

	payloadBytes, err := json.Marshal(data)
	if err != nil {
		return nil, fmt.Errorf("failed to encode payload: %w", err)
	}

	resp, err := c.doRequest(ctx, http.MethodPost, endpoint, payloadBytes)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("pocketbase permission error (status 403): %s (Hint: Collection '%s' API rules in PocketBase Admin UI are locked to superusers only. Either authenticate with a superuser account (POCKETBASE_AUTH_COLLECTION=_superusers) or update the collection's API Rules in PocketBase Admin UI to '@request.auth.id != \"\"' or unlocked)", string(bodyBytes), collection)
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("pocketbase collection '%s' not found (status 404): %s (Hint: Ensure the collection '%s' exists in PocketBase Admin UI)", collection, string(bodyBytes), collection)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("pocketbase error (status %d): %s", resp.StatusCode, string(bodyBytes))
	}

	var rec Record
	if err := json.Unmarshal(bodyBytes, &rec); err != nil {
		return nil, fmt.Errorf("failed to parse pocketbase record: %w", err)
	}

	return &rec, nil
}

// UpdateRecord updates an existing record in the specified collection using PATCH.
func (c *HTTPClient) UpdateRecord(ctx context.Context, collection, id string, data any) (*Record, error) {
	endpoint := fmt.Sprintf("%s/api/collections/%s/records/%s", c.baseURL, collection, id)

	payloadBytes, err := json.Marshal(data)
	if err != nil {
		return nil, fmt.Errorf("failed to encode payload: %w", err)
	}

	resp, err := c.doRequest(ctx, http.MethodPatch, endpoint, payloadBytes)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("%w: record '%s' in collection '%s'", ErrNotFound, id, collection)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("pocketbase error (status %d): %s", resp.StatusCode, string(bodyBytes))
	}

	var rec Record
	if err := json.Unmarshal(bodyBytes, &rec); err != nil {
		return nil, fmt.Errorf("failed to parse pocketbase record: %w", err)
	}

	return &rec, nil
}

// DeleteRecord deletes a record by ID from the specified collection.
func (c *HTTPClient) DeleteRecord(ctx context.Context, collection, id string) error {
	endpoint := fmt.Sprintf("%s/api/collections/%s/records/%s", c.baseURL, collection, id)

	resp, err := c.doRequest(ctx, http.MethodDelete, endpoint, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("%w: record '%s' in collection '%s'", ErrNotFound, id, collection)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("pocketbase error (status %d): %s", resp.StatusCode, string(bodyBytes))
	}

	return nil
}

type listResponse struct {
	Page       int      `json:"page"`
	PerPage    int      `json:"perPage"`
	TotalItems int      `json:"totalItems"`
	TotalPages int      `json:"totalPages"`
	Items      []Record `json:"items"`
}

// ListRecords queries records from the specified collection, auto-authenticating if necessary.
func (c *HTTPClient) ListRecords(ctx context.Context, collection string) ([]Record, error) {
	endpoint := fmt.Sprintf("%s/api/collections/%s/records?page=1&perPage=100", c.baseURL, collection)

	resp, err := c.doRequest(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("pocketbase permission error (status 403): %s (Hint: Collection '%s' API rules in PocketBase Admin UI are locked to superusers only. Either authenticate with a superuser account (POCKETBASE_AUTH_COLLECTION=_superusers) or update the collection's API Rules in PocketBase Admin UI to '@request.auth.id != \"\"' or unlocked)", string(bodyBytes), collection)
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("pocketbase collection '%s' not found (status 404): %s (Hint: Ensure the collection '%s' exists in PocketBase Admin UI)", collection, string(bodyBytes), collection)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("pocketbase error (status %d): %s", resp.StatusCode, string(bodyBytes))
	}

	var listRes listResponse
	if err := json.Unmarshal(bodyBytes, &listRes); err != nil {
		return nil, fmt.Errorf("failed to parse pocketbase records list: %w", err)
	}

	if listRes.Items == nil {
		listRes.Items = make([]Record, 0)
	}
	return listRes.Items, nil
}

func (c *HTTPClient) setHeaders(req *http.Request) {
	c.tokenMu.RLock()
	tok := c.token
	c.tokenMu.RUnlock()

	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
}
