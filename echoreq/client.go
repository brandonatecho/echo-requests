// Package echoreq is a small client for the parts of the Echo platform API that deal with
// artifact requests and catalog lookups: exchanging an access key for a JWT, looking a
// package up in the catalog, and filing, listing and following artifact requests.
//
// It is built from Echo's published OpenAPI spec (https://api.echohq.com/swagger/v2-json);
// see testdata/ and the contract test for how it is kept in step with it.
package echoreq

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

// DefaultBase is the Echo platform API.
const DefaultBase = "https://api.echohq.com"

// Client authenticates with an Echo access key (key name + secret) and caches the JWT it
// gets for it. It is safe for concurrent use.
type Client struct {
	Base    string // API base URL; DefaultBase when created with New
	KeyName string
	Key     string
	HTTP    *http.Client
	// MaxBody caps how much of a response is read (default 128 MiB: image SBOMs are large).
	MaxBody int64

	mu  sync.Mutex
	jwt string
}

// New returns a client for the Echo platform API.
func New(keyName, key string) *Client {
	return &Client{Base: DefaultBase, KeyName: keyName, Key: key, HTTP: &http.Client{Timeout: 2 * time.Minute}, MaxBody: 128 << 20}
}

// APIError is a non-2xx answer from the API.
type APIError struct {
	Status  int
	Path    string
	Message string
	// Invalid is set on a 400 from POST /api/v2/requests that refused values: nothing was filed.
	Invalid []InvalidItem
}

func (e *APIError) Error() string {
	switch e.Status {
	case http.StatusForbidden:
		return fmt.Sprintf("echo api %s: HTTP 403: the access key's role lacks the permission this needs", e.Path)
	case http.StatusUnauthorized:
		return fmt.Sprintf("echo api %s: HTTP 401: the access key was rejected", e.Path)
	}
	if e.Message != "" {
		return fmt.Sprintf("echo api %s: HTTP %d: %s", e.Path, e.Status, e.Message)
	}
	return fmt.Sprintf("echo api %s: HTTP %d", e.Path, e.Status)
}

// IsStatus reports whether err is an *APIError with the given HTTP status.
func IsStatus(err error, status int) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Status == status
}

func (c *Client) base() string { return strings.TrimRight(c.Base, "/") }

func (c *Client) limit() int64 {
	if c.MaxBody > 0 {
		return c.MaxBody
	}
	return 128 << 20
}

// Token returns the cached JWT, exchanging the access key for one on first use or when
// refresh is set (GET /api/v2/auth/token with the key as HTTP Basic credentials).
func (c *Client) Token(ctx context.Context, refresh bool) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.jwt != "" && !refresh {
		return c.jwt, nil
	}
	const path = "/api/v2/auth/token"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base()+path, http.NoBody)
	if err != nil {
		return "", err
	}
	req.SetBasicAuth(c.KeyName, c.Key)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("token exchange: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("token exchange: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("token exchange: %w", &APIError{Status: resp.StatusCode, Path: path})
	}
	var tok struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(b, &tok); err != nil || tok.Token == "" {
		return "", errors.New("token exchange returned no token")
	}
	c.jwt = tok.Token
	return c.jwt, nil
}

// Do sends an authenticated request and returns the body of a 2xx answer. body, when not
// nil, is sent as JSON. If the cached JWT has expired, the key is exchanged again once. A
// non-2xx answer is returned as an *APIError.
func (c *Client) Do(ctx context.Context, method, path string, body any) ([]byte, error) {
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return nil, err
		}
	}
	for attempt := 0; ; attempt++ {
		tok, err := c.Token(ctx, attempt > 0)
		if err != nil {
			return nil, err
		}
		var rd io.Reader = http.NoBody
		if payload != nil {
			rd = bytes.NewReader(payload)
		}
		req, err := http.NewRequestWithContext(ctx, method, c.base()+path, rd)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Accept", "application/json")
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := c.HTTP.Do(req)
		if err != nil {
			return nil, err
		}
		b, rerr := io.ReadAll(io.LimitReader(resp.Body, c.limit()))
		_ = resp.Body.Close()
		if rerr != nil {
			return nil, rerr
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			continue // expired JWT: exchange again once
		}
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			ae := &APIError{Status: resp.StatusCode, Path: path}
			var e struct {
				Message      string        `json:"message"`
				InvalidItems []InvalidItem `json:"invalidItems"`
			}
			if json.Unmarshal(b, &e) == nil {
				ae.Message, ae.Invalid = e.Message, e.InvalidItems
			}
			return nil, ae
		}
		return b, nil
	}
}
