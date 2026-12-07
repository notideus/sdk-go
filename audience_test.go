package notideus

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"testing"
	"time"
)

// recorded is one request as the fake API saw it.
type recorded struct {
	method, path string
	query        url.Values
	body         map[string]any
	rawBody      string
}

// fakeAPI answers every request with status and reply, recording it.
func fakeAPI(t *testing.T, status int, reply string) (*Client, *recorded) {
	t.Helper()
	rec := &recorded{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.method, rec.path, rec.query = r.Method, r.URL.EscapedPath(), r.URL.Query()
		b, _ := io.ReadAll(r.Body)
		rec.rawBody = string(b)
		rec.body = nil
		_ = json.Unmarshal(b, &rec.body)
		w.WriteHeader(status)
		if reply != "" {
			_, _ = w.Write([]byte(reply))
		}
	}))
	t.Cleanup(srv.Close)
	return New("nt_live_k", WithBaseURL(srv.URL), WithMaxRetries(0)), rec
}

func (r *recorded) expect(t *testing.T, method, path string) {
	t.Helper()
	if r.method != method || r.path != path {
		t.Fatalf("request = %s %s, want %s %s", r.method, r.path, method, path)
	}
}

const testList = `{"id":"l1","name":"Beta testers","contact_count":2,"created_at":"2026-12-07T16:53:48Z"}`

func TestListsCRUD(t *testing.T) {
	ctx := context.Background()

	c, rec := fakeAPI(t, http.StatusOK, `{"data":[`+testList+`]}`)
	lists, err := c.Lists.List(ctx)
	if err != nil || len(lists) != 1 || lists[0].Name != "Beta testers" || lists[0].ContactCount != 2 {
		t.Fatalf("list: %+v %v", lists, err)
	}
	rec.expect(t, "GET", "/v1/lists")

	c, rec = fakeAPI(t, http.StatusCreated, testList)
	if _, err := c.Lists.Create(ctx, ListParams{Name: "Beta testers"}); err != nil {
		t.Fatal(err)
	}
	rec.expect(t, "POST", "/v1/lists")
	if rec.body["name"] != "Beta testers" {
		t.Fatalf("body = %v", rec.body)
	}

	c, rec = fakeAPI(t, http.StatusOK, testList)
	if _, err := c.Lists.Get(ctx, "l1"); err != nil {
		t.Fatal(err)
	}
	rec.expect(t, "GET", "/v1/lists/l1")

	c, rec = fakeAPI(t, http.StatusOK, testList)
	if _, err := c.Lists.Update(ctx, "l1", ListParams{Name: "Beta"}); err != nil {
		t.Fatal(err)
	}
	rec.expect(t, "PATCH", "/v1/lists/l1")

	c, rec = fakeAPI(t, http.StatusNoContent, "")
	if err := c.Lists.Delete(ctx, "l1"); err != nil {
		t.Fatal(err)
	}
	rec.expect(t, "DELETE", "/v1/lists/l1")
}

func TestListsMembers(t *testing.T) {
	ctx := context.Background()

	c, rec := fakeAPI(t, http.StatusOK, `{"data":[`+testContact+`],"next_cursor":"1"}`)
	page, err := c.Lists.ListContacts(ctx, "l1", ListMembersParams{Limit: Ptr(1), Status: Ptr("subscribed")})
	if err != nil || len(page.Data) != 1 || page.NextCursor == nil || *page.NextCursor != "1" {
		t.Fatalf("members: %+v %v", page, err)
	}
	rec.expect(t, "GET", "/v1/lists/l1/contacts")
	if rec.query.Get("limit") != "1" || rec.query.Get("status") != "subscribed" || rec.query.Has("cursor") {
		t.Fatalf("query = %v", rec.query)
	}

	c, rec = fakeAPI(t, http.StatusOK, `{"data":[{"index":0,"id":"c1"},{"index":1,"error":{"code":"contact_not_found","message":"contact not found"}}]}`)
	res, err := c.Lists.AddContacts(ctx, "l1", []string{"ada@example.com", "nobody@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	rec.expect(t, "POST", "/v1/lists/l1/contacts")
	if !reflect.DeepEqual(rec.body["emails"], []any{"ada@example.com", "nobody@example.com"}) {
		t.Fatalf("body = %v", rec.body)
	}
	if len(res) != 2 || res[0].ID != "c1" || res[1].Error == nil || res[1].Error.Code != "contact_not_found" {
		t.Fatalf("results = %+v", res)
	}

	c, rec = fakeAPI(t, http.StatusNoContent, "")
	if err := c.Lists.RemoveContact(ctx, "l1", "a+b@example.com"); err != nil {
		t.Fatal(err)
	}
	rec.expect(t, "DELETE", "/v1/lists/l1/contacts/a+b@example.com")
}

func TestContactsListIDs(t *testing.T) {
	ctx := context.Background()

	c, rec := fakeAPI(t, http.StatusCreated, testContact)
	if _, err := c.Contacts.Create(ctx, CreateContactParams{Email: "jane@example.com", ListIDs: []string{"l1"}}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rec.body["list_ids"], []any{"l1"}) {
		t.Fatalf("create body = %v", rec.body)
	}

	// Update: nil keeps the lists, an empty slice clears them.
	c, rec = fakeAPI(t, http.StatusOK, testContact)
	if _, err := c.Contacts.Update(ctx, "jane@example.com", UpdateContactParams{Properties: map[string]string{"plan": "pro"}}); err != nil {
		t.Fatal(err)
	}
	if _, ok := rec.body["list_ids"]; ok {
		t.Fatalf("nil ListIDs must be omitted: %s", rec.rawBody)
	}
	c, rec = fakeAPI(t, http.StatusOK, testContact)
	if _, err := c.Contacts.Update(ctx, "jane@example.com", UpdateContactParams{ListIDs: &[]string{}}); err != nil {
		t.Fatal(err)
	}
	if v, ok := rec.body["list_ids"]; !ok || len(v.([]any)) != 0 {
		t.Fatalf("empty ListIDs must be sent as []: %s", rec.rawBody)
	}

	c, rec = fakeAPI(t, http.StatusOK, `{"data":[{"index":0,"id":"c1"}]}`)
	if _, err := c.Contacts.Bulk(ctx, []BulkContactInput{{Email: "a@example.com", ListIDs: []string{"l1"}}}); err != nil {
		t.Fatal(err)
	}
	items := rec.body["contacts"].([]any)
	if !reflect.DeepEqual(items[0].(map[string]any)["list_ids"], []any{"l1"}) {
		t.Fatalf("bulk body = %s", rec.rawBody)
	}

	var contact Contact
	_ = json.Unmarshal([]byte(`{"id":"c1","list_ids":["l1","l2"]}`), &contact)
	if !reflect.DeepEqual(contact.ListIDs, []string{"l1", "l2"}) {
		t.Fatalf("contact list_ids = %v", contact.ListIDs)
	}
}

const testSegment = `{"id":"s1","name":"Pro in France","match":"all","conditions":[` +
	`{"field":"properties.plan","operator":"equals","value":"pro"}],` +
	`"contact_count":3,"subscribed_count":2,"created_at":"2026-12-07T16:53:48Z","updated_at":"2026-12-07T16:53:48Z"}`

func TestSegments(t *testing.T) {
	ctx := context.Background()

	c, rec := fakeAPI(t, http.StatusCreated, testSegment)
	seg, err := c.Segments.Create(ctx, SegmentParams{
		Name: "Pro in France",
		Conditions: []SegmentCondition{
			{Field: "properties.plan", Operator: OpEquals, Value: "pro"},
			{Field: "properties.vip", Operator: OpExists},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	rec.expect(t, "POST", "/v1/segments")
	conds := rec.body["conditions"].([]any)
	if _, hasValue := conds[1].(map[string]any)["value"]; hasValue || rec.body["match"] != nil {
		t.Fatalf("exists sends no value and match defaults server-side: %s", rec.rawBody)
	}
	if seg.ContactCount == nil || *seg.ContactCount != 3 || *seg.SubscribedCount != 2 || seg.Conditions[0].Value != "pro" {
		t.Fatalf("segment = %+v", seg)
	}

	c, rec = fakeAPI(t, http.StatusOK, testSegment)
	if _, err := c.Segments.Update(ctx, "s1", SegmentParams{Name: "x", Match: SegmentMatchAny, Conditions: []SegmentCondition{{Field: "lists", Operator: OpContains, Value: "l1"}}}); err != nil {
		t.Fatal(err)
	}
	rec.expect(t, "PATCH", "/v1/segments/s1")
	if rec.body["match"] != "any" {
		t.Fatalf("body = %v", rec.body)
	}

	c, rec = fakeAPI(t, http.StatusOK, `{"data":[`+testSegment+`]}`)
	if segs, err := c.Segments.List(ctx); err != nil || len(segs) != 1 {
		t.Fatalf("list: %v %v", segs, err)
	}
	rec.expect(t, "GET", "/v1/segments")

	c, rec = fakeAPI(t, http.StatusOK, testSegment)
	if _, err := c.Segments.Get(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	rec.expect(t, "GET", "/v1/segments/s1")

	c, rec = fakeAPI(t, http.StatusOK, `{"data":[]}`)
	if _, err := c.Segments.ListContacts(ctx, "s1", PageParams{Cursor: Ptr("20"), Limit: Ptr(20)}); err != nil {
		t.Fatal(err)
	}
	rec.expect(t, "GET", "/v1/segments/s1/contacts")
	if rec.query.Get("cursor") != "20" || rec.query.Get("limit") != "20" {
		t.Fatalf("query = %v", rec.query)
	}

	c, rec = fakeAPI(t, http.StatusNoContent, "")
	if err := c.Segments.Delete(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	rec.expect(t, "DELETE", "/v1/segments/s1")

	// Validation errors carry the faulty field.
	c, _ = fakeAPI(t, http.StatusBadRequest, `{"error":{"code":"invalid_segment","message":"bad operator","fields":{"conditions[0].operator":"invalid"}}}`)
	_, err = c.Segments.Create(ctx, SegmentParams{Name: "x"})
	var ne *NotideusError
	if !errors.As(err, &ne) || ne.Code != "invalid_segment" || ne.Fields["conditions[0].operator"] != "invalid" {
		t.Fatalf("err = %#v", err)
	}
}

const testBroadcast = `{"id":"b1","name":"December","subject":"News","from":"Acme <news@acme.com>","reply_to":null,` +
	`"html":"<a href=\"{{unsubscribe_url}}\">u</a>","template_id":null,"list_ids":["l1"],"segment_ids":["s1"],"topic_ids":[],` +
	`"status":"draft","scheduled_at":null,"track_opens":true,"track_clicks":true,"recipient_count":0,"sent_count":0,` +
	`"failed_count":0,"created_at":"2026-12-07T16:53:48Z","updated_at":"2026-12-07T16:53:48Z"}`

func TestBroadcastsCreateAndUpdate(t *testing.T) {
	ctx := context.Background()

	c, rec := fakeAPI(t, http.StatusCreated, testBroadcast)
	at := time.Date(2030, 1, 15, 9, 0, 0, 0, time.UTC)
	b, err := c.Broadcasts.Create(ctx, CreateBroadcastParams{
		Subject: "News", From: "Acme <news@acme.com>", HTML: "<p>x</p>",
		ListIDs: []string{"l1"}, SegmentIDs: []string{"s1"}, TrackClicks: Ptr(false), ScheduledAt: &at,
	})
	if err != nil {
		t.Fatal(err)
	}
	rec.expect(t, "POST", "/v1/broadcasts")
	if rec.body["track_clicks"] != false || rec.body["scheduled_at"] != "2030-01-15T09:00:00Z" ||
		!reflect.DeepEqual(rec.body["segment_ids"], []any{"s1"}) {
		t.Fatalf("body = %s", rec.rawBody)
	}
	for _, k := range []string{"name", "reply_to", "template_id", "topic_ids", "track_opens"} {
		if _, ok := rec.body[k]; ok {
			t.Fatalf("unset %s must be omitted: %s", k, rec.rawBody)
		}
	}
	if b.From == nil || *b.From != "Acme <news@acme.com>" || b.ScheduledAt != nil || b.ListIDs[0] != "l1" {
		t.Fatalf("broadcast = %+v", b)
	}

	// Update sends only what is set, and null for cleared fields.
	c, rec = fakeAPI(t, http.StatusOK, testBroadcast)
	_, err = c.Broadcasts.Update(ctx, "b1", UpdateBroadcastParams{
		Subject:      Ptr("New subject"),
		SegmentIDs:   &[]string{},
		ClearReplyTo: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	rec.expect(t, "PATCH", "/v1/broadcasts/b1")
	var raw map[string]json.RawMessage
	_ = json.Unmarshal([]byte(rec.rawBody), &raw)
	if len(raw) != 3 || string(raw["reply_to"]) != "null" || string(raw["segment_ids"]) != "[]" || string(raw["subject"]) != `"New subject"` {
		t.Fatalf("patch body = %s", rec.rawBody)
	}
}

func TestBroadcastsLifecycle(t *testing.T) {
	ctx := context.Background()

	c, rec := fakeAPI(t, http.StatusOK, `{"data":[`+testBroadcast+`],"next_cursor":"1"}`)
	page, err := c.Broadcasts.List(ctx, ListBroadcastsParams{Limit: Ptr(1), Status: Ptr("draft")})
	if err != nil || len(page.Data) != 1 || *page.NextCursor != "1" {
		t.Fatalf("list: %+v %v", page, err)
	}
	rec.expect(t, "GET", "/v1/broadcasts")
	if rec.query.Get("status") != "draft" || rec.query.Get("limit") != "1" {
		t.Fatalf("query = %v", rec.query)
	}

	c, rec = fakeAPI(t, http.StatusOK, testBroadcast)
	if _, err := c.Broadcasts.Get(ctx, "b1"); err != nil {
		t.Fatal(err)
	}
	rec.expect(t, "GET", "/v1/broadcasts/b1")

	c, rec = fakeAPI(t, http.StatusAccepted, testBroadcast)
	if _, err := c.Broadcasts.Send(ctx, "b1"); err != nil {
		t.Fatal(err)
	}
	rec.expect(t, "POST", "/v1/broadcasts/b1/send")

	c, rec = fakeAPI(t, http.StatusOK, testBroadcast)
	paris := time.FixedZone("CET", 3600)
	if _, err := c.Broadcasts.Schedule(ctx, "b1", time.Date(2030, 1, 15, 10, 0, 0, 0, paris)); err != nil {
		t.Fatal(err)
	}
	rec.expect(t, "POST", "/v1/broadcasts/b1/schedule")
	if rec.body["scheduled_at"] != "2030-01-15T09:00:00Z" {
		t.Fatalf("schedule body = %s", rec.rawBody)
	}

	for _, step := range []struct {
		path string
		call func(*Client) error
	}{
		{"/unschedule", func(c *Client) error { _, err := c.Broadcasts.Unschedule(ctx, "b1"); return err }},
		{"/cancel", func(c *Client) error { _, err := c.Broadcasts.Cancel(ctx, "b1"); return err }},
	} {
		c, rec = fakeAPI(t, http.StatusOK, testBroadcast)
		if err := step.call(c); err != nil {
			t.Fatal(err)
		}
		rec.expect(t, "POST", "/v1/broadcasts/b1"+step.path)
	}

	c, rec = fakeAPI(t, http.StatusNoContent, "")
	if err := c.Broadcasts.Test(ctx, "b1", "qa@acme.com", "ceo@acme.com"); err != nil {
		t.Fatal(err)
	}
	rec.expect(t, "POST", "/v1/broadcasts/b1/test")
	if !reflect.DeepEqual(rec.body["to"], []any{"qa@acme.com", "ceo@acme.com"}) {
		t.Fatalf("test body = %s", rec.rawBody)
	}

	c, rec = fakeAPI(t, http.StatusOK, `{"recipient_count":10,"delivered":8,"opens":4,"open_rate":0.5,"links":[{"url":"https://acme.com","clicks":2}],"daily":[{"day":"2026-12-08T00:00:00Z","opens":4,"clicks":2}]}`)
	stats, err := c.Broadcasts.Stats(ctx, "b1")
	if err != nil {
		t.Fatal(err)
	}
	rec.expect(t, "GET", "/v1/broadcasts/b1/stats")
	if stats.OpenRate != 0.5 || stats.Links[0].Clicks != 2 || stats.Daily[0].Opens != 4 {
		t.Fatalf("stats = %+v", stats)
	}

	c, rec = fakeAPI(t, http.StatusNoContent, "")
	if err := c.Broadcasts.Delete(ctx, "b1"); err != nil {
		t.Fatal(err)
	}
	rec.expect(t, "DELETE", "/v1/broadcasts/b1")
}

func TestBroadcastNotReadyIssues(t *testing.T) {
	c, _ := fakeAPI(t, http.StatusUnprocessableEntity,
		`{"error":{"code":"broadcast_not_ready","message":"the broadcast cannot be sent yet: no_audience, missing_unsubscribe_link","issues":["no_audience","missing_unsubscribe_link"]}}`)
	_, err := c.Broadcasts.Send(context.Background(), "b1")
	var ne *NotideusError
	if !errors.As(err, &ne) || ne.Status != 422 || ne.Code != "broadcast_not_ready" ||
		!reflect.DeepEqual(ne.Issues, []string{"no_audience", "missing_unsubscribe_link"}) {
		t.Fatalf("err = %#v", err)
	}
}
