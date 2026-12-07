package notideus

import (
	"context"
	"net/url"
	"strconv"
)

// List is a set of contacts chosen one by one (the dashboard's groups).
type List struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	ContactCount int    `json:"contact_count"`
	CreatedAt    string `json:"created_at"`
}

// ListParams is the POST/PATCH /v1/lists payload.
type ListParams struct {
	Name string `json:"name"` // 1–100 characters, unique per team
}

// ListMembersParams pages through a list's contacts; nil fields are skipped.
type ListMembersParams struct {
	Cursor *string
	Limit  *int
	Status *string // subscribed, unsubscribed, bounced or complained
}

// ListsService manages lists and their members. Reads need the
// contacts:read scope, changes contacts:write.
type ListsService struct{ client *Client }

// List returns every list of the team (GET /v1/lists; not paginated).
func (s *ListsService) List(ctx context.Context) ([]List, error) {
	var res struct {
		Data []List `json:"data"`
	}
	if err := s.client.do(ctx, apiRequest{method: "GET", path: "/v1/lists"}, &res); err != nil {
		return nil, err
	}
	return res.Data, nil
}

// Create adds an empty list → 201; 409 list_exists when the name is taken.
func (s *ListsService) Create(ctx context.Context, params ListParams) (*List, error) {
	var list List
	if err := s.client.do(ctx, apiRequest{method: "POST", path: "/v1/lists", body: params}, &list); err != nil {
		return nil, err
	}
	return &list, nil
}

// Get fetches one list with its current contact count (404 list_not_found).
func (s *ListsService) Get(ctx context.Context, id string) (*List, error) {
	var list List
	if err := s.client.do(ctx, apiRequest{method: "GET", path: listPath(id)}, &list); err != nil {
		return nil, err
	}
	return &list, nil
}

// Update renames a list.
func (s *ListsService) Update(ctx context.Context, id string, params ListParams) (*List, error) {
	var list List
	if err := s.client.do(ctx, apiRequest{method: "PATCH", path: listPath(id), body: params}, &list); err != nil {
		return nil, err
	}
	return &list, nil
}

// Delete removes a list → 204. Its contacts are kept.
func (s *ListsService) Delete(ctx context.Context, id string) error {
	return s.client.do(ctx, apiRequest{method: "DELETE", path: listPath(id)}, nil)
}

// ListContacts pages through the list's members, newest first.
func (s *ListsService) ListContacts(ctx context.Context, id string, params ListMembersParams) (*ContactsPage, error) {
	q := url.Values{}
	if params.Cursor != nil {
		q.Set("cursor", *params.Cursor)
	}
	if params.Limit != nil {
		q.Set("limit", strconv.Itoa(*params.Limit))
	}
	if params.Status != nil {
		q.Set("status", *params.Status)
	}
	var page ContactsPage
	if err := s.client.do(ctx, apiRequest{method: "GET", path: listPath(id) + "/contacts", query: q}, &page); err != nil {
		return nil, err
	}
	return &page, nil
}

// AddContacts adds existing contacts to the list by address, up to 1000 per
// call. Results come per address: an address with no contact fails alone
// with contact_not_found. Adding a member twice is a no-op.
func (s *ListsService) AddContacts(ctx context.Context, id string, emails []string) ([]BatchItemResult, error) {
	var res struct {
		Data []BatchItemResult `json:"data"`
	}
	body := map[string]any{"emails": emails}
	if err := s.client.do(ctx, apiRequest{method: "POST", path: listPath(id) + "/contacts", body: body}, &res); err != nil {
		return nil, err
	}
	return res.Data, nil
}

// RemoveContact takes one contact out of the list → 204; the contact is kept.
func (s *ListsService) RemoveContact(ctx context.Context, id, email string) error {
	return s.client.do(ctx, apiRequest{method: "DELETE", path: listPath(id) + "/contacts/" + url.PathEscape(email)}, nil)
}

func listPath(id string) string {
	return "/v1/lists/" + url.PathEscape(id)
}
