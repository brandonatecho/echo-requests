package echoreq

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// MaxRequestValues is the most values one POST /api/v2/requests call is given. The API
// accepts 500; stay well under it.
const MaxRequestValues = 200

// RequestValue is the string form Echo stores for a library request: source/name=version.
func RequestValue(source, name, version string) string {
	return source + "/" + name + "=" + version
}

// ParseRequestValue splits source/name=version. The name may itself contain "/" and ":"
// (npm scopes, Go module paths, Maven group:artifact).
func ParseRequestValue(v string) (source, name, version string, ok bool) {
	v = strings.TrimSpace(v)
	source, rest, found := strings.Cut(v, "/")
	if !found {
		return "", "", "", false
	}
	i := strings.LastIndex(rest, "=")
	if i < 1 || i == len(rest)-1 {
		return "", "", "", false
	}
	return source, rest[:i], rest[i+1:], source != ""
}

// RequestItem is one value in the tenant's existing artifact requests.
type RequestItem struct {
	RequestID      int    `json:"requestId"`
	ID             int    `json:"id"`
	ArtifactType   string `json:"artifactType"`
	RequestedValue string `json:"requestedValue"`
	IsLive         bool   `json:"isLive"`
}

// InvalidItem is one value Echo refused when filing a request.
type InvalidItem struct {
	Index   int    `json:"index"`
	Value   string `json:"value"`
	Reason  string `json:"reason"`
	Example string `json:"example"`
}

// ListRequests returns every value the tenant has already requested (GET /api/v2/requests).
func (c *Client) ListRequests(ctx context.Context) ([]RequestItem, error) {
	b, err := c.Do(ctx, http.MethodGet, "/api/v2/requests", nil)
	if err != nil {
		return nil, err
	}
	var list []RequestItem
	if json.Unmarshal(b, &list) == nil {
		return list, nil
	}
	// Tolerate an {"items": [...]} wrapper in case the response is ever paginated.
	var wrapped struct {
		Items []RequestItem `json:"items"`
	}
	if err := json.Unmarshal(b, &wrapped); err != nil {
		return nil, fmt.Errorf("parse requests: %w", err)
	}
	return wrapped.Items, nil
}

// CreateLibraryRequest files one request for the given library values, each
// source/name=version with an exact version (POST /api/v2/requests; needs the
// image_requests.write permission). Echo refuses the whole call if any value is malformed:
// the *APIError then lists them in Invalid. It returns the request id.
func (c *Client) CreateLibraryRequest(ctx context.Context, values []string) (int, error) {
	if len(values) == 0 {
		return 0, errors.New("no values to request")
	}
	if len(values) > MaxRequestValues {
		return 0, fmt.Errorf("at most %d values per request", MaxRequestValues)
	}
	b, err := c.Do(ctx, http.MethodPost, "/api/v2/requests", map[string]any{"type": "library", "requestedValues": values})
	if err != nil {
		return 0, err
	}
	var out struct {
		ID int `json:"id"`
	}
	if err := json.Unmarshal(b, &out); err != nil || out.ID == 0 {
		return 0, errors.New("echo accepted the request but returned no id")
	}
	return out.ID, nil
}

// StatusItem is the progress of one value of a request.
type StatusItem struct {
	ID             int    `json:"id"`
	RequestedValue string `json:"requestedValue"`
	Status         string `json:"status"` // pending | accepted | completed | failed
	FailureReason  string `json:"failureReason,omitempty"`
}

// RequestStatus is the progress of one request.
type RequestStatus struct {
	RequestID    int          `json:"requestId"`
	ArtifactType string       `json:"artifactType"`
	Status       string       `json:"status"` // pending | accepted | completed | failed
	Items        []StatusItem `json:"items"`
}

// Status returns one request's progress (GET /api/v2/requests/status/{requestId}). The id
// is the one CreateLibraryRequest returned.
func (c *Client) Status(ctx context.Context, requestID int) (*RequestStatus, error) {
	b, err := c.Do(ctx, http.MethodGet, "/api/v2/requests/status/"+strconv.Itoa(requestID), nil)
	if err != nil {
		return nil, err
	}
	var st RequestStatus
	if err := json.Unmarshal(b, &st); err != nil {
		return nil, fmt.Errorf("parse request status: %w", err)
	}
	return &st, nil
}

// ErrNoUser means the access key belongs to the organization rather than a user, so there is no
// person to name (GET /api/v2/auth/me answers 403 for such keys).
var ErrNoUser = errors.New("the access key belongs to the organization, not to a user")

// Me is the user behind the access key.
type Me struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

// Whoami names the user a request will be filed for (GET /api/v2/auth/me): the key's owner for a
// personal key. An organization-owned key has no user and returns ErrNoUser.
func (c *Client) Whoami(ctx context.Context) (*Me, error) {
	b, err := c.Do(ctx, http.MethodGet, "/api/v2/auth/me", nil)
	switch {
	case IsStatus(err, http.StatusForbidden):
		return nil, ErrNoUser
	case err != nil:
		return nil, err
	}
	var m Me
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("parse auth/me: %w", err)
	}
	return &m, nil
}

// FilingAs words who requests are filed for, for showing next to the button that files them. It is
// best effort and never an error: "" when it cannot be told.
func FilingAs(ctx context.Context, c interface {
	Whoami(ctx context.Context) (*Me, error)
}) string {
	m, err := c.Whoami(ctx)
	switch {
	case errors.Is(err, ErrNoUser):
		return "your organization (this access key belongs to the organization, not to a user)"
	case err != nil || m == nil:
		return ""
	case m.Name != "" && m.Email != "":
		return m.Name + " <" + m.Email + ">"
	}
	return m.Email + m.Name
}
