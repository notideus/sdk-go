package notideus

import (
	"context"
	"net/url"
	"strconv"
)

// Segment match modes.
const (
	SegmentMatchAll = "all" // every condition holds (default)
	SegmentMatchAny = "any" // at least one condition holds
)

// Segment condition operators. Which ones a field accepts is listed in the
// API reference: email and properties.<key> take the text operators (plus
// the ordered ones for properties), status takes equals/not_equals,
// created_at the ordered ones, lists and topics contains/not_contains.
const (
	OpEquals         = "equals"
	OpNotEquals      = "not_equals"
	OpContains       = "contains"
	OpNotContains    = "not_contains"
	OpExists         = "exists"
	OpNotExists      = "not_exists"
	OpGreaterThan    = "greater_than"
	OpGreaterOrEqual = "greater_or_equal"
	OpLessThan       = "less_than"
	OpLessOrEqual    = "less_or_equal"
)

// SegmentCondition is one rule. Field is "email", "status", "created_at",
// "lists", "topics" or "properties.<key>"; Value is always a string (a list
// or topic id, a status, an RFC 3339 time…) and is left empty for exists /
// not_exists.
type SegmentCondition struct {
	Field    string `json:"field"`
	Operator string `json:"operator"`
	Value    string `json:"value,omitempty"`
}

// Segment is an audience defined by rules on contact data, evaluated live.
// ContactCount and SubscribedCount are only set by Get.
type Segment struct {
	ID              string             `json:"id"`
	Name            string             `json:"name"`
	Match           string             `json:"match"`
	Conditions      []SegmentCondition `json:"conditions"`
	ContactCount    *int               `json:"contact_count,omitempty"`
	SubscribedCount *int               `json:"subscribed_count,omitempty"`
	CreatedAt       string             `json:"created_at"`
	UpdatedAt       string             `json:"updated_at"`
}

// SegmentParams is the POST/PATCH /v1/segments payload: a PATCH replaces the
// whole definition. Match defaults to "all"; 1 to 20 conditions.
type SegmentParams struct {
	Name       string             `json:"name"`
	Match      string             `json:"match,omitempty"`
	Conditions []SegmentCondition `json:"conditions"`
}

// PageParams pages through a collection; nil fields are skipped.
type PageParams struct {
	Cursor *string
	Limit  *int
}

// SegmentsService manages segments. Reads need the contacts:read scope,
// changes contacts:write. Invalid definitions fail with 400 invalid_segment,
// whose NotideusError.Fields names the faulty part.
type SegmentsService struct{ client *Client }

// List returns every segment of the team, newest first, without counts.
func (s *SegmentsService) List(ctx context.Context) ([]Segment, error) {
	var res struct {
		Data []Segment `json:"data"`
	}
	if err := s.client.do(ctx, apiRequest{method: "GET", path: "/v1/segments"}, &res); err != nil {
		return nil, err
	}
	return res.Data, nil
}

// Create adds a segment → 201; 409 segment_exists when the name is taken.
func (s *SegmentsService) Create(ctx context.Context, params SegmentParams) (*Segment, error) {
	var seg Segment
	if err := s.client.do(ctx, apiRequest{method: "POST", path: "/v1/segments", body: params}, &seg); err != nil {
		return nil, err
	}
	return &seg, nil
}

// Get fetches a segment with ContactCount and SubscribedCount counted now.
func (s *SegmentsService) Get(ctx context.Context, id string) (*Segment, error) {
	var seg Segment
	if err := s.client.do(ctx, apiRequest{method: "GET", path: segmentPath(id)}, &seg); err != nil {
		return nil, err
	}
	return &seg, nil
}

// Update replaces the whole definition: name, match and conditions.
func (s *SegmentsService) Update(ctx context.Context, id string, params SegmentParams) (*Segment, error) {
	var seg Segment
	if err := s.client.do(ctx, apiRequest{method: "PATCH", path: segmentPath(id), body: params}, &seg); err != nil {
		return nil, err
	}
	return &seg, nil
}

// Delete removes a segment → 204 and takes it out of every broadcast not
// sent yet. Contacts are untouched.
func (s *SegmentsService) Delete(ctx context.Context, id string) error {
	return s.client.do(ctx, apiRequest{method: "DELETE", path: segmentPath(id)}, nil)
}

// ListContacts pages through the contacts matching the segment now, in any
// status.
func (s *SegmentsService) ListContacts(ctx context.Context, id string, params PageParams) (*ContactsPage, error) {
	q := url.Values{}
	if params.Cursor != nil {
		q.Set("cursor", *params.Cursor)
	}
	if params.Limit != nil {
		q.Set("limit", strconv.Itoa(*params.Limit))
	}
	var page ContactsPage
	if err := s.client.do(ctx, apiRequest{method: "GET", path: segmentPath(id) + "/contacts", query: q}, &page); err != nil {
		return nil, err
	}
	return &page, nil
}

func segmentPath(id string) string {
	return "/v1/segments/" + url.PathEscape(id)
}
