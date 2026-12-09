package notideus

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEmailsSend(t *testing.T) {
	var path, method string
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, method = r.URL.Path, r.Method
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"9c2e","from_address":"noreply@acme.com","subject":"Welcome","status":"queued"}`))
	}))
	defer srv.Close()

	c := New("nt_live_k", WithBaseURL(srv.URL))
	email, err := c.Emails.Send(context.Background(), SendEmailParams{
		From:           "Acme Inc <noreply@acme.com>",
		To:             []string{"jane@example.com"},
		CC:             []string{"copy@example.com"},
		BCC:            []string{"archive@example.com"},
		Subject:        "Welcome",
		HTML:           "<p>Hi {{name}}</p>",
		Variables:      map[string]string{"name": "Jane"},
		Tags:           []string{"welcome"},
		IdempotencyKey: Ptr("req-123"),
	})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if email.ID != "9c2e" {
		t.Fatalf("id = %q", email.ID)
	}
	if path != "/v1/emails" || method != "POST" {
		t.Fatalf("%s %s", method, path)
	}
	if body["from"] != "Acme Inc <noreply@acme.com>" || body["idempotency_key"] != "req-123" ||
		body["cc"].([]any)[0] != "copy@example.com" || body["bcc"].([]any)[0] != "archive@example.com" {
		t.Fatalf("body = %v", body)
	}
}

func TestEmailsSendCarriesAttachments(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"9c2e","status":"queued"}`))
	}))
	defer srv.Close()

	c := New("nt_live_k", WithBaseURL(srv.URL))
	_, err := c.Emails.Send(context.Background(), SendEmailParams{
		From:    "Acme Inc <noreply@acme.com>",
		To:      []string{"jane@example.com"},
		Subject: "Your invoice",
		HTML:    "<p>Attached.</p>",
		Attachments: []Attachment{
			NewAttachment("facture.pdf", []byte("%PDF-1.4"), "application/pdf"),
			{Filename: "notes.txt", Content: "aGVsbG8="},
		},
	})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	atts, ok := body["attachments"].([]any)
	if !ok || len(atts) != 2 {
		t.Fatalf("attachments = %v", body["attachments"])
	}
	first := atts[0].(map[string]any)
	if first["filename"] != "facture.pdf" || first["content"] != "JVBERi0xLjQ=" || first["content_type"] != "application/pdf" {
		t.Fatalf("attachments[0] = %v", first)
	}
	second := atts[1].(map[string]any)
	if _, has := second["content_type"]; has || second["filename"] != "notes.txt" || second["content"] != "aGVsbG8=" {
		t.Fatalf("attachments[1] = %v", second)
	}
}

func TestEmailsSendOmitsAttachmentsWhenUnset(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"9c2e","status":"queued"}`))
	}))
	defer srv.Close()

	c := New("nt_live_k", WithBaseURL(srv.URL))
	if _, err := c.Emails.Send(context.Background(), SendEmailParams{
		From: "a@b.co", To: []string{"j@x.co"}, Subject: "s", HTML: "<p>h</p>",
	}); err != nil {
		t.Fatalf("send: %v", err)
	}
	if _, has := body["attachments"]; has {
		t.Fatalf("body = %v", body)
	}
}

func TestEmailsSendBatchReturnsPerItemResults(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		_, _ = w.Write([]byte(`{"data":[{"index":0,"id":"9c2e"},{"index":1,"error":{"code":"from_domain_not_verified","message":"no verified domain matches the from address"}}]}`))
	}))
	defer srv.Close()

	c := New("nt_live_k", WithBaseURL(srv.URL))
	results, err := c.Emails.SendBatch(context.Background(), []SendEmailParams{
		{From: "a@b.co", To: []string{"j@x.co"}, Subject: "one", HTML: "<p>1</p>"},
		{From: "a@b.co", To: []string{"k@x.co"}, Subject: "two", HTML: "<p>2</p>"},
	})
	if err != nil {
		t.Fatalf("batch: %v", err)
	}
	if len(results) != 2 || results[0].ID != "9c2e" || results[0].Error != nil {
		t.Fatalf("results[0] = %+v", results[0])
	}
	if results[1].Error == nil || results[1].Error.Code != "from_domain_not_verified" {
		t.Fatalf("results[1] = %+v", results[1])
	}
	if body["emails"] == nil {
		t.Fatalf("body = %v", body)
	}
}

func TestEmailsSendBatchWholeFailureThrows(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusPaymentRequired)
		_, _ = w.Write([]byte(`{"error":{"code":"quota_exceeded","message":"allowance reached"}}`))
	}))
	defer srv.Close()

	c := New("nt_live_k", WithBaseURL(srv.URL), WithMaxRetries(0))
	_, err := c.Emails.SendBatch(context.Background(), []SendEmailParams{
		{From: "a@b.co", To: []string{"j@x.co"}, Subject: "s", HTML: "<p>h</p>"},
	})
	var ne *NotideusError
	if !errors.As(err, &ne) || ne.Code != "quota_exceeded" {
		t.Fatalf("err = %v", err)
	}
}

func TestEmailsSendAttachmentErrorNamesTheFile(t *testing.T) {
	c, _ := fakeAPI(t, http.StatusBadRequest,
		`{"error":{"code":"blocked_type","message":"attachments with the .exe extension are not accepted","fields":{"attachments":"blocked_type"},"filename":"setup.exe","index":1}}`)
	_, err := c.Emails.Send(context.Background(), SendEmailParams{From: "a@b.co", To: []string{"c@d.co"}, Subject: "s", HTML: "<p>x</p>"})
	var ne *NotideusError
	if !errors.As(err, &ne) || ne.Code != "blocked_type" || ne.Fields["attachments"] != "blocked_type" ||
		ne.Filename != "setup.exe" || ne.Index == nil || *ne.Index != 1 {
		t.Fatalf("err = %#v", err)
	}

	// Index 0 is a file too; an error about no file leaves both unset.
	c, _ = fakeAPI(t, http.StatusBadRequest, `{"error":{"code":"empty","message":"attachment a.txt is empty","filename":"a.txt","index":0}}`)
	_, err = c.Emails.Send(context.Background(), SendEmailParams{From: "a@b.co", To: []string{"c@d.co"}, Subject: "s", HTML: "<p>x</p>"})
	if !errors.As(err, &ne) || ne.Index == nil || *ne.Index != 0 {
		t.Fatalf("index 0 lost: %#v", err)
	}
	c, _ = fakeAPI(t, http.StatusBadRequest, `{"error":{"code":"too_many","message":"an email carries 10 attachments at most","max":10}}`)
	_, err = c.Emails.Send(context.Background(), SendEmailParams{From: "a@b.co", To: []string{"c@d.co"}, Subject: "s", HTML: "<p>x</p>"})
	if !errors.As(err, &ne) || ne.Filename != "" || ne.Index != nil {
		t.Fatalf("err = %#v", err)
	}
}
