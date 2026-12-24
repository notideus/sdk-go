package notideus

import (
	"context"
	"encoding/base64"
	"net/url"
	"strings"
	"time"
)

// SendWhatsAppMessageParams is one message, holding one thing to send: a
// Template, a Text, a file, a Location or Contacts. Only a template can leave
// more than 24 hours after the person's last message.
//
// Field-for-field parity with POST /v1/whatsapp/messages, except for
// IdempotencyKey, which travels in the Idempotency-Key header.
type SendWhatsAppMessageParams struct {
	// To is the person's phone number with its country code ("+33612345678").
	To string `json:"to"`
	// From is one of your connected numbers, or its id; empty for the default one.
	From string `json:"from,omitempty"`
	// Name is kept only when the person is not in your WhatsApp audience yet.
	Name string `json:"name,omitempty"`
	// ReplyTo is the id of a message of the same conversation, which yours quotes.
	ReplyTo string `json:"reply_to,omitempty"`

	Template *WhatsAppTemplate `json:"template,omitempty"`

	// Text has 4,096 characters at most, or 1,024 with something under it: one
	// of Buttons, Link, FormID and RequestLocation.
	Text string `json:"text,omitempty"`
	// Buttons are answers to tap: one to three make buttons, four to ten a list.
	Buttons []string `json:"buttons,omitempty"`
	// Link is one button that opens a page.
	Link *WhatsAppLink `json:"link,omitempty"`
	// FormID is one button that opens a form published in the console.
	FormID string `json:"form_id,omitempty"`
	// RequestLocation is one button that sends you where the person is.
	RequestLocation bool `json:"request_location,omitempty"`

	// An Image, a Video or a Document goes alone, or above Buttons (three at
	// most) or a Link; the message is then written in Text, not in Caption.
	Image    *WhatsAppFile `json:"image,omitempty"`
	Video    *WhatsAppFile `json:"video,omitempty"`
	Document *WhatsAppFile `json:"document,omitempty"`
	Audio    *WhatsAppFile `json:"audio,omitempty"`
	Sticker  *WhatsAppFile `json:"sticker,omitempty"`

	Location *WhatsAppLocation `json:"location,omitempty"`
	// Contacts holds one to 20 contact cards.
	Contacts []WhatsAppContactCard `json:"contacts,omitempty"`

	// IdempotencyKey has 200 characters at most. The same key returns the first
	// message and sends nothing, even if that message failed.
	IdempotencyKey *string `json:"-"`
}

// WhatsAppTemplate names an approved template and fills its blanks.
type WhatsAppTemplate struct {
	// Name is the technical name of the template ("order_shipped").
	Name string `json:"name"`
	// Language ("en") may be left empty: an approved version is then picked.
	Language string `json:"language,omitempty"`
	// Variables gives a value to each blank, by name.
	Variables map[string]string `json:"variables,omitempty"`
	// Media replaces the photo, video or document of the template, for this
	// message only.
	Media *WhatsAppFile `json:"media,omitempty"`
}

// WhatsAppLink is a button that opens a page.
type WhatsAppLink struct {
	Text string `json:"text"`
	URL  string `json:"url"`
}

// WhatsAppFile is a file given by its address or inside the request: set URL
// or Content, not both. NewWhatsAppFile encodes raw bytes.
type WhatsAppFile struct {
	// URL starts with https://, opens without signing in and answers within 15
	// seconds.
	URL string `json:"url,omitempty"`
	// Content is the standard base64 of the file. A request weighs 8 MB at most:
	// give a URL for a file over 5 MB.
	Content string `json:"content,omitempty"`
	// ContentType is worked out from the address, the name or the file when empty.
	ContentType string `json:"content_type,omitempty"`
	// Filename is the name shown on a document.
	Filename string `json:"filename,omitempty"`
	// Caption goes under an image, a video or a document: 1,024 characters at most.
	Caption string `json:"caption,omitempty"`
	// Voice plays an audio file like a voice message: an OGG recorded with Opus.
	Voice bool `json:"voice,omitempty"`
}

// NewWhatsAppFile base64-encodes data into a WhatsAppFile. Pass an empty
// contentType to let the API work it out from the filename or the file.
func NewWhatsAppFile(filename string, data []byte, contentType string) *WhatsAppFile {
	return &WhatsAppFile{
		Filename:    filename,
		Content:     base64.StdEncoding.EncodeToString(data),
		ContentType: contentType,
	}
}

// WhatsAppLocation is a point on the map.
type WhatsAppLocation struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Name      string  `json:"name,omitempty"`
	Address   string  `json:"address,omitempty"`
}

// WhatsAppContactCard is someone to add to an address book, with one to five
// phone numbers.
type WhatsAppContactCard struct {
	Name    string   `json:"name"`
	Phones  []string `json:"phones"`
	Email   string   `json:"email,omitempty"`
	Company string   `json:"company,omitempty"`
	URL     string   `json:"url,omitempty"`
}

// WhatsAppMessageStatus is how far a message went.
type WhatsAppMessageStatus string

const (
	WhatsAppQueued    WhatsAppMessageStatus = "queued"
	WhatsAppSending   WhatsAppMessageStatus = "sending"
	WhatsAppSent      WhatsAppMessageStatus = "sent"
	WhatsAppDelivered WhatsAppMessageStatus = "delivered"
	WhatsAppRead      WhatsAppMessageStatus = "read"
	WhatsAppFailed    WhatsAppMessageStatus = "failed"
)

// WhatsAppMessage is a message the workspace sent.
type WhatsAppMessage struct {
	ID             string                `json:"id"`
	ConversationID string                `json:"conversation_id"`
	Status         WhatsAppMessageStatus `json:"status"`
	Type           string                `json:"type"` // "template", "text", "image", "interactive", …
	CreatedAt      string                `json:"created_at"`
	DeliveredAt    *string               `json:"delivered_at"`
	ReadAt         *string               `json:"read_at"`
	// Error is set only when Status is WhatsAppFailed.
	Error *WhatsAppMessageError `json:"error,omitempty"`
}

// WhatsAppMessageError says why a message was not delivered. Code is a number,
// such as 131026 when the person is not on WhatsApp.
type WhatsAppMessageError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// WhatsAppService groups the WhatsApp endpoints.
type WhatsAppService struct {
	Messages *WhatsAppMessagesService
	Sales    *WhatsAppSalesService
}

// WhatsAppMessagesService sends messages one at a time, follows them, and
// opens the files customers send.
type WhatsAppMessagesService struct{ client *Client }

// Send queues one message (POST /v1/whatsapp/messages, scope whatsapp:send).
// The API accepted it, WhatsApp has not delivered it yet: follow it with Get
// or a webhook.
func (s *WhatsAppMessagesService) Send(ctx context.Context, params SendWhatsAppMessageParams) (*WhatsAppMessage, error) {
	req := apiRequest{method: "POST", path: "/v1/whatsapp/messages", body: params}
	if params.IdempotencyKey != nil {
		req.idempotencyKey = *params.IdempotencyKey
	}
	var message WhatsAppMessage
	if err := s.client.do(ctx, req, &message); err != nil {
		return nil, err
	}
	return &message, nil
}

// Get returns a message the workspace sent, with its current status (GET
// /v1/whatsapp/messages/:id, scope whatsapp:send).
func (s *WhatsAppMessagesService) Get(ctx context.Context, id string) (*WhatsAppMessage, error) {
	var message WhatsAppMessage
	if err := s.client.do(ctx, apiRequest{method: "GET", path: whatsAppMessagePath(id)}, &message); err != nil {
		return nil, err
	}
	return &message, nil
}

// React puts an emoji on a message a customer sent (POST
// /v1/whatsapp/messages/:id/react, scope whatsapp:send). An empty emoji takes
// the reaction back.
func (s *WhatsAppMessagesService) React(ctx context.Context, id, emoji string) error {
	body := map[string]string{"emoji": emoji}
	return s.client.do(ctx, apiRequest{method: "POST", path: whatsAppMessagePath(id) + "/react", body: body}, nil)
}

// File downloads the photo, video, sound or document of a message (GET
// /v1/whatsapp/messages/:id/file, scope whatsapp:read), with its name when it
// has one. A file that just arrived may fail with 409 wa_media_pending: call
// again after NotideusError.RetryAfter seconds.
func (s *WhatsAppMessagesService) File(ctx context.Context, id string) (data []byte, filename string, contentType string, err error) {
	return s.client.doBinary(ctx, apiRequest{method: "GET", path: whatsAppMessagePath(id) + "/file"})
}

func whatsAppMessagePath(id string) string {
	return "/v1/whatsapp/messages/" + url.PathEscape(id)
}

// RecordWhatsAppSaleParams is what someone bought.
type RecordWhatsAppSaleParams struct {
	// To is the buyer's phone number, with its country code.
	To     string  `json:"to"`
	Amount float64 `json:"amount"`
	// Currency has three letters, such as EUR or XOF.
	Currency string `json:"currency"`
	// Reference is your order number: the same one is recorded only once.
	Reference string `json:"reference,omitempty"`
	Note      string `json:"note,omitempty"`
	// SoldAt is within the last 12 months; nil for now.
	SoldAt *time.Time `json:"sold_at,omitempty"`
	// CampaignID is the campaign behind the sale. Nil gives the credit to the
	// last one the person received in the week before, Ptr("") to none.
	CampaignID *string `json:"campaign_id,omitempty"`
}

// WhatsAppSale is a recorded sale.
type WhatsAppSale struct {
	ID         string  `json:"id"`
	Amount     float64 `json:"amount"`
	Currency   string  `json:"currency"`
	Reference  string  `json:"reference"`
	Note       string  `json:"note"`
	PersonID   *string `json:"person_id"`
	CampaignID *string `json:"campaign_id"`
	SoldAt     string  `json:"sold_at"`
}

// RecordWhatsAppSaleResult says what became of a sale. Sale is nil when the
// buyer is not in your WhatsApp audience: nothing is kept. Created is also
// false when the reference was already recorded.
type RecordWhatsAppSaleResult struct {
	Sale    *WhatsAppSale `json:"sale"`
	Created bool          `json:"created"`
}

// WhatsAppSalesService tells what people bought, so that the results show what
// each campaign brings in.
type WhatsAppSalesService struct{ client *Client }

// Record records one sale (POST /v1/whatsapp/sales, scope whatsapp:send). With
// a Reference it is recorded only once, so the request is safe to repeat.
func (s *WhatsAppSalesService) Record(ctx context.Context, params RecordWhatsAppSaleParams) (*RecordWhatsAppSaleResult, error) {
	req := apiRequest{method: "POST", path: "/v1/whatsapp/sales", body: params, idempotent: strings.TrimSpace(params.Reference) != ""}
	var result RecordWhatsAppSaleResult
	if err := s.client.do(ctx, req, &result); err != nil {
		return nil, err
	}
	return &result, nil
}
