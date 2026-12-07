package notideus

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"time"
)

// Broadcast is a marketing email sent to lists, segments and topics.
// Status is draft, scheduled, sending, sent, cancelled or failed.
type Broadcast struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Subject        string   `json:"subject"`
	From           *string  `json:"from"`
	ReplyTo        *string  `json:"reply_to"`
	HTML           *string  `json:"html"`
	TemplateID     *string  `json:"template_id"`
	ListIDs        []string `json:"list_ids"`
	SegmentIDs     []string `json:"segment_ids"`
	TopicIDs       []string `json:"topic_ids"`
	Status         string   `json:"status"`
	ScheduledAt    *string  `json:"scheduled_at"` // nil for a draft
	TrackOpens     bool     `json:"track_opens"`
	TrackClicks    bool     `json:"track_clicks"`
	RecipientCount int      `json:"recipient_count"`
	SentCount      int      `json:"sent_count"`
	FailedCount    int      `json:"failed_count"`
	CreatedAt      string   `json:"created_at"`
	UpdatedAt      string   `json:"updated_at"`
}

// BroadcastsPage is one page of the broadcasts collection.
type BroadcastsPage struct {
	Data       []Broadcast `json:"data"`
	NextCursor *string     `json:"next_cursor"`
}

// ListBroadcastsParams filters the broadcasts collection; nil fields are
// skipped.
type ListBroadcastsParams struct {
	Cursor *string
	Limit  *int
	Status *string
}

// CreateBroadcastParams is the POST /v1/broadcasts payload. A draft may be
// incomplete; Subject, From, an audience and content carrying
// {{unsubscribe_url}} are needed to send. From is "news@acme.com" or
// "Acme <news@acme.com>". Set HTML or TemplateID, not both. TrackOpens and
// TrackClicks default to true. ScheduledAt creates the broadcast already
// scheduled, which needs the broadcasts:send scope.
type CreateBroadcastParams struct {
	Name        string     `json:"name,omitempty"`
	Subject     string     `json:"subject,omitempty"`
	From        string     `json:"from,omitempty"`
	ReplyTo     string     `json:"reply_to,omitempty"`
	HTML        string     `json:"html,omitempty"`
	TemplateID  string     `json:"template_id,omitempty"`
	ListIDs     []string   `json:"list_ids,omitempty"`
	SegmentIDs  []string   `json:"segment_ids,omitempty"`
	TopicIDs    []string   `json:"topic_ids,omitempty"`
	TrackOpens  *bool      `json:"track_opens,omitempty"`
	TrackClicks *bool      `json:"track_clicks,omitempty"`
	ScheduledAt *time.Time `json:"scheduled_at,omitempty"`
}

// UpdateBroadcastParams is the PATCH /v1/broadcasts/:id payload: only non-nil
// fields change. Setting HTML drops the template and setting TemplateID drops
// the HTML. The Clear flags send null to empty a field. The target slices,
// when non-nil, replace the current targets (an empty slice removes them).
// The send time changes through Schedule.
type UpdateBroadcastParams struct {
	Name        *string
	Subject     *string
	From        *string
	ReplyTo     *string
	HTML        *string
	TemplateID  *string
	ListIDs     *[]string
	SegmentIDs  *[]string
	TopicIDs    *[]string
	TrackOpens  *bool
	TrackClicks *bool

	ClearReplyTo    bool
	ClearHTML       bool
	ClearTemplateID bool
}

// MarshalJSON sends only the fields set, and null for the cleared ones.
func (p UpdateBroadcastParams) MarshalJSON() ([]byte, error) {
	m := map[string]any{}
	set := func(key string, v any, ok bool) {
		if ok {
			m[key] = v
		}
	}
	set("name", p.Name, p.Name != nil)
	set("subject", p.Subject, p.Subject != nil)
	set("from", p.From, p.From != nil)
	set("reply_to", p.ReplyTo, p.ReplyTo != nil)
	set("html", p.HTML, p.HTML != nil)
	set("template_id", p.TemplateID, p.TemplateID != nil)
	set("list_ids", p.ListIDs, p.ListIDs != nil)
	set("segment_ids", p.SegmentIDs, p.SegmentIDs != nil)
	set("topic_ids", p.TopicIDs, p.TopicIDs != nil)
	set("track_opens", p.TrackOpens, p.TrackOpens != nil)
	set("track_clicks", p.TrackClicks, p.TrackClicks != nil)
	set("reply_to", nil, p.ClearReplyTo)
	set("html", nil, p.ClearHTML)
	set("template_id", nil, p.ClearTemplateID)
	return json.Marshal(m)
}

// BroadcastStats is the delivery and engagement of a broadcast. Opens and
// Clicks count distinct recipients; the rates divide them by Delivered.
type BroadcastStats struct {
	RecipientCount int                  `json:"recipient_count"`
	SentCount      int                  `json:"sent_count"`
	FailedCount    int                  `json:"failed_count"`
	Total          int                  `json:"total"`
	Sent           int                  `json:"sent"`
	Delivered      int                  `json:"delivered"`
	Bounced        int                  `json:"bounced"`
	Complained     int                  `json:"complained"`
	Opens          int                  `json:"opens"`
	Clicks         int                  `json:"clicks"`
	Unsubscribes   int                  `json:"unsubscribes"`
	OpenRate       float64              `json:"open_rate"`
	ClickRate      float64              `json:"click_rate"`
	Links          []BroadcastLinkStat  `json:"links"`
	Daily          []BroadcastDailyStat `json:"daily"`
}

// BroadcastLinkStat is the click volume of one URL.
type BroadcastLinkStat struct {
	URL    string `json:"url"`
	Clicks int    `json:"clicks"`
}

// BroadcastDailyStat is one day of opens and clicks.
type BroadcastDailyStat struct {
	Day    string `json:"day"`
	Opens  int    `json:"opens"`
	Clicks int    `json:"clicks"`
}

// BroadcastsService manages campaigns. Scopes: broadcasts:read (list, get,
// stats), broadcasts:write (create, edit and delete drafts) and
// broadcasts:send (send, schedule, unschedule, cancel, test, and any change
// to a scheduled broadcast).
//
// Send, Schedule and a scheduled Create fail with 422 broadcast_not_ready
// when the broadcast has no audience, its sender domain is not verified, or
// its content lacks {{unsubscribe_url}}; NotideusError.Issues lists them.
type BroadcastsService struct{ client *Client }

// List lists broadcasts, newest first, filtered by the non-nil params.
func (s *BroadcastsService) List(ctx context.Context, params ListBroadcastsParams) (*BroadcastsPage, error) {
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
	var page BroadcastsPage
	if err := s.client.do(ctx, apiRequest{method: "GET", path: "/v1/broadcasts", query: q}, &page); err != nil {
		return nil, err
	}
	return &page, nil
}

// Create adds a draft (or a scheduled broadcast with ScheduledAt) → 201.
func (s *BroadcastsService) Create(ctx context.Context, params CreateBroadcastParams) (*Broadcast, error) {
	return s.call(ctx, "POST", "/v1/broadcasts", params)
}

// Get fetches one broadcast (404 broadcast_not_found).
func (s *BroadcastsService) Get(ctx context.Context, id string) (*Broadcast, error) {
	return s.call(ctx, "GET", broadcastPath(id), nil)
}

// Update changes the fields set in params. Only drafts and scheduled
// broadcasts can be edited; a scheduled one stays scheduled.
func (s *BroadcastsService) Update(ctx context.Context, id string, params UpdateBroadcastParams) (*Broadcast, error) {
	return s.call(ctx, "PATCH", broadcastPath(id), params)
}

// Delete removes a draft or scheduled broadcast → 204.
func (s *BroadcastsService) Delete(ctx context.Context, id string) error {
	return s.client.do(ctx, apiRequest{method: "DELETE", path: broadcastPath(id)}, nil)
}

// Send starts sending now → 202 with the broadcast, now "sending". Each
// subscribed contact of the lists, segments and topics receives it once.
func (s *BroadcastsService) Send(ctx context.Context, id string) (*Broadcast, error) {
	return s.call(ctx, "POST", broadcastPath(id)+"/send", nil)
}

// Schedule schedules a draft, or moves a scheduled broadcast, to at (which
// must be in the future).
func (s *BroadcastsService) Schedule(ctx context.Context, id string, at time.Time) (*Broadcast, error) {
	body := map[string]string{"scheduled_at": at.UTC().Format(time.RFC3339)}
	return s.call(ctx, "POST", broadcastPath(id)+"/schedule", body)
}

// Unschedule puts a scheduled broadcast back to draft (409 not_scheduled
// otherwise).
func (s *BroadcastsService) Unschedule(ctx context.Context, id string) (*Broadcast, error) {
	return s.call(ctx, "POST", broadcastPath(id)+"/unschedule", nil)
}

// Cancel cancels a draft or scheduled broadcast for good.
func (s *BroadcastsService) Cancel(ctx context.Context, id string) (*Broadcast, error) {
	return s.call(ctx, "POST", broadcastPath(id)+"/cancel", nil)
}

// Test sends the broadcast to up to 5 addresses with a "[Test]" subject
// → 204. Test sends count toward the daily sending limit.
func (s *BroadcastsService) Test(ctx context.Context, id string, to ...string) error {
	body := map[string]any{"to": to}
	return s.client.do(ctx, apiRequest{method: "POST", path: broadcastPath(id) + "/test", body: body}, nil)
}

// Stats returns delivery and engagement figures.
func (s *BroadcastsService) Stats(ctx context.Context, id string) (*BroadcastStats, error) {
	var stats BroadcastStats
	if err := s.client.do(ctx, apiRequest{method: "GET", path: broadcastPath(id) + "/stats"}, &stats); err != nil {
		return nil, err
	}
	return &stats, nil
}

func (s *BroadcastsService) call(ctx context.Context, method, path string, body any) (*Broadcast, error) {
	var b Broadcast
	if err := s.client.do(ctx, apiRequest{method: method, path: path, body: body}, &b); err != nil {
		return nil, err
	}
	return &b, nil
}

func broadcastPath(id string) string {
	return "/v1/broadcasts/" + url.PathEscape(id)
}
