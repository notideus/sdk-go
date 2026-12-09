package notideus

import (
	"context"
	"encoding/base64"
)

// SendEmailParams is the single-send (and batch item) payload. Field-for-
// field parity with POST /v1/emails in notideus-api/docs/public-api.md.
type SendEmailParams struct {
	From           string            `json:"from"`
	To             []string          `json:"to"`
	CC             []string          `json:"cc,omitempty"`
	BCC            []string          `json:"bcc,omitempty"`
	Subject        string            `json:"subject"`
	HTML           string            `json:"html,omitempty"`
	Text           string            `json:"text,omitempty"`
	TemplateID     *string           `json:"template_id,omitempty"`
	Variables      map[string]string `json:"variables,omitempty"`
	Tags           []string          `json:"tags,omitempty"`
	Headers        map[string]string `json:"headers,omitempty"`
	ReplyTo        string            `json:"reply_to,omitempty"`
	Attachments    []Attachment      `json:"attachments,omitempty"`
	IdempotencyKey *string           `json:"idempotency_key,omitempty"`
	TrackOpens     bool              `json:"track_opens,omitempty"`
	TrackClicks    bool              `json:"track_clicks,omitempty"`
}

// Attachment is one file attached to a send: at most 10 per email, 10 MiB
// of decoded bytes in total. Content is the standard (padded) base64 of the
// file's bytes; use NewAttachment to encode raw bytes. ContentType is
// optional: when empty the API derives it from the filename extension.
type Attachment struct {
	Filename    string `json:"filename"`
	Content     string `json:"content"`
	ContentType string `json:"content_type,omitempty"`
}

// NewAttachment base64-encodes data into an Attachment. Pass an empty
// contentType to let the API derive it from the filename extension.
func NewAttachment(filename string, data []byte, contentType string) Attachment {
	return Attachment{
		Filename:    filename,
		Content:     base64.StdEncoding.EncodeToString(data),
		ContentType: contentType,
	}
}

// Email is the stored email row returned by sends.
type Email struct {
	ID               string            `json:"id"`
	TeamID           string            `json:"team_id"`
	DomainID         string            `json:"domain_id"`
	TemplateID       *string           `json:"template_id"`
	FromAddress      string            `json:"from_address"`
	ToEmails         []string          `json:"to_emails"`
	CcEmails         []string          `json:"cc_emails"`
	BccEmails        []string          `json:"bcc_emails"`
	Subject          string            `json:"subject"`
	HTML             string            `json:"html"`
	SizeKb           float64           `json:"size_kb"`
	Tags             []string          `json:"tags"`
	Status           string            `json:"status"`
	IdempotencyKey   *string           `json:"idempotency_key"`
	CreatedAt        string            `json:"created_at"`
	RequeuedAt       *string           `json:"requeued_at"`
	SesMessageID     *string           `json:"ses_message_id"`
	BroadcastID      *string           `json:"broadcast_id"`
	ContactID        *string           `json:"contact_id"`
	UnsubscribeToken *string           `json:"unsubscribe_token"`
	BodyText         string            `json:"body_text"`
	Headers          map[string]string `json:"headers"`
	ReplyTo          string            `json:"reply_to"`
}

// BatchItemError is the per-item failure of a batch call.
type BatchItemError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// BatchItemResult is one item's outcome: ID on success, Error on failure.
type BatchItemResult struct {
	Index int
	ID    string
	Error *BatchItemError
}

// EmailsService sends single emails and batches.
type EmailsService struct{ client *Client }

// Send enqueues one email (POST /v1/emails).
func (s *EmailsService) Send(ctx context.Context, params SendEmailParams) (*Email, error) {
	var email Email
	err := s.client.do(ctx, apiRequest{method: "POST", path: "/v1/emails", body: params}, &email)
	if err != nil {
		return nil, err
	}
	return &email, nil
}

// SendBatch enqueues up to 100 emails; per-item results are returned, never
// thrown. Only whole-batch failures (401/402/400) return an error.
func (s *EmailsService) SendBatch(ctx context.Context, emails []SendEmailParams) ([]BatchItemResult, error) {
	var res struct {
		Data []BatchItemResult `json:"data"`
	}
	err := s.client.do(ctx, apiRequest{method: "POST", path: "/v1/emails/batch", body: map[string]any{"emails": emails}}, &res)
	if err != nil {
		return nil, err
	}
	return res.Data, nil
}
