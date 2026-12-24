package notideus

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

const whatsAppMessageJSON = `{"id":"wm-1","conversation_id":"wc-1","status":"queued","type":"template",` +
	`"created_at":"2026-12-22T09:14:03.512Z","delivered_at":null,"read_at":null}`

type recordedRequest struct {
	method, path, idempotencyKey, body string
}

// recordingClient answers with the given responses in turn, then repeats the
// last one, and records what was asked.
func recordingClient(t *testing.T, answers ...func(http.ResponseWriter)) (*Client, *[]recordedRequest) {
	t.Helper()
	var asked []recordedRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if got := r.Header.Get("Authorization"); got != "Bearer nt_live_k" {
			t.Errorf("authorization = %q", got)
		}
		asked = append(asked, recordedRequest{r.Method, r.URL.EscapedPath(), r.Header.Get("Idempotency-Key"), string(body)})
		answers[min(len(asked), len(answers))-1](w)
	}))
	t.Cleanup(srv.Close)
	return New("nt_live_k", WithBaseURL(srv.URL), WithMaxRetries(1)), &asked
}

func answer(status int, body string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
}

func sameJSON(t *testing.T, got, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal([]byte(got), &g); err != nil {
		t.Fatalf("body %q: %v", got, err)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("want %q: %v", want, err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("body = %s\nwant   %s", got, want)
	}
}

func TestWhatsAppSendTemplate(t *testing.T) {
	c, asked := recordingClient(t, answer(202, whatsAppMessageJSON))
	m, err := c.WhatsApp.Messages.Send(context.Background(), SendWhatsAppMessageParams{
		To: "+33612345678", Name: "Jane Doe",
		Template: &WhatsAppTemplate{Name: "order_shipped", Language: "en", Variables: map[string]string{"order_number": "1042"},
			Media: &WhatsAppFile{URL: "https://acme.com/1042.pdf"}},
		IdempotencyKey: Ptr("order-1042-shipped"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != "wm-1" || m.ConversationID != "wc-1" || m.Status != WhatsAppQueued || m.Type != "template" || m.DeliveredAt != nil || m.Error != nil {
		t.Errorf("message = %+v", m)
	}
	r := (*asked)[0]
	if r.method != "POST" || r.path != "/v1/whatsapp/messages" || r.idempotencyKey != "order-1042-shipped" {
		t.Errorf("request = %+v", r)
	}
	sameJSON(t, r.body, `{"to":"+33612345678","name":"Jane Doe","template":{"name":"order_shipped","language":"en",
		"variables":{"order_number":"1042"},"media":{"url":"https://acme.com/1042.pdf"}}}`)
}

func TestWhatsAppSendEveryKind(t *testing.T) {
	to := "+33612345678"
	for name, tc := range map[string]struct {
		params SendWhatsAppMessageParams
		want   string
	}{
		"text": {SendWhatsAppMessageParams{To: to, From: "+33700000000", ReplyTo: "wm-0", Text: "Hi"},
			`{"to":"+33612345678","from":"+33700000000","reply_to":"wm-0","text":"Hi"}`},
		"buttons": {SendWhatsAppMessageParams{To: to, Text: "When?", Image: NewWhatsAppFile("", []byte("hello"), "image/png"), Buttons: []string{"Today", "Tomorrow"}},
			`{"to":"+33612345678","text":"When?","image":{"content":"aGVsbG8=","content_type":"image/png"},"buttons":["Today","Tomorrow"]}`},
		"link": {SendWhatsAppMessageParams{To: to, Text: "See", Link: &WhatsAppLink{Text: "Open", URL: "https://acme.com"}},
			`{"to":"+33612345678","text":"See","link":{"text":"Open","url":"https://acme.com"}}`},
		"form":             {SendWhatsAppMessageParams{To: to, Text: "Book", FormID: "wf-1"}, `{"to":"+33612345678","text":"Book","form_id":"wf-1"}`},
		"location request": {SendWhatsAppMessageParams{To: to, Text: "Where?", RequestLocation: true}, `{"to":"+33612345678","text":"Where?","request_location":true}`},
		"video": {SendWhatsAppMessageParams{To: to, Video: &WhatsAppFile{URL: "https://acme.com/a.mp4", Caption: "Look"}},
			`{"to":"+33612345678","video":{"url":"https://acme.com/a.mp4","caption":"Look"}}`},
		"document": {SendWhatsAppMessageParams{To: to, Document: &WhatsAppFile{URL: "https://acme.com/1", Filename: "Facture.pdf"}},
			`{"to":"+33612345678","document":{"url":"https://acme.com/1","filename":"Facture.pdf"}}`},
		"voice": {SendWhatsAppMessageParams{To: to, Audio: &WhatsAppFile{URL: "https://acme.com/a.ogg", Voice: true}},
			`{"to":"+33612345678","audio":{"url":"https://acme.com/a.ogg","voice":true}}`},
		"sticker": {SendWhatsAppMessageParams{To: to, Sticker: &WhatsAppFile{URL: "https://acme.com/a.webp"}},
			`{"to":"+33612345678","sticker":{"url":"https://acme.com/a.webp"}}`},
		"location on the equator": {SendWhatsAppMessageParams{To: to, Location: &WhatsAppLocation{Longitude: 9.7, Name: "Shop"}},
			`{"to":"+33612345678","location":{"latitude":0,"longitude":9.7,"name":"Shop"}}`},
		"contacts": {SendWhatsAppMessageParams{To: to, Contacts: []WhatsAppContactCard{{Name: "Ada", Phones: []string{"+33611111111"}, Company: "Acme"}}},
			`{"to":"+33612345678","contacts":[{"name":"Ada","phones":["+33611111111"],"company":"Acme"}]}`},
	} {
		t.Run(name, func(t *testing.T) {
			c, asked := recordingClient(t, answer(202, whatsAppMessageJSON))
			if _, err := c.WhatsApp.Messages.Send(context.Background(), tc.params); err != nil {
				t.Fatal(err)
			}
			sameJSON(t, (*asked)[0].body, tc.want)
			if key := (*asked)[0].idempotencyKey; key != "" {
				t.Errorf("idempotency key = %q", key)
			}
		})
	}
}

func TestWhatsAppRetriesOnlyWhatIsSafe(t *testing.T) {
	message := SendWhatsAppMessageParams{To: "+33612345678", Text: "Hi"}
	keyed, blank := message, message
	keyed.IdempotencyKey, blank.IdempotencyKey = Ptr("k-1"), Ptr("  ")
	sale := RecordWhatsAppSaleParams{To: "+33612345678", Amount: 5, Currency: "EUR"}
	referenced := sale
	referenced.Reference = "1042"
	send := func(p SendWhatsAppMessageParams) func(*Client) error {
		return func(c *Client) error {
			_, err := c.WhatsApp.Messages.Send(context.Background(), p)
			return err
		}
	}
	record := func(p RecordWhatsAppSaleParams) func(*Client) error {
		return func(c *Client) error {
			_, err := c.WhatsApp.Sales.Record(context.Background(), p)
			return err
		}
	}
	for name, tc := range map[string]struct {
		call     func(*Client) error
		attempts int
	}{
		"send with a key":            {send(keyed), 2},
		"send without a key":         {send(message), 1},
		"send with a blank key":      {send(blank), 1},
		"sale with a reference":      {record(referenced), 2},
		"sale without a reference":   {record(sale), 1},
		"reaction, never on its own": {func(c *Client) error { return c.WhatsApp.Messages.React(context.Background(), "wm-1", "👍") }, 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, asked := recordingClient(t, answer(503, `{}`), answer(200, `{}`))
			err := tc.call(c)
			if len(*asked) != tc.attempts || (err == nil) != (tc.attempts == 2) {
				t.Errorf("%d attempts, err = %v", len(*asked), err)
			}
			if tc.attempts == 2 && (*asked)[0] != (*asked)[1] {
				t.Errorf("the second attempt differs: %+v", *asked)
			}
		})
	}
}

func TestWhatsAppGetFailedMessage(t *testing.T) {
	c, asked := recordingClient(t, answer(200, `{"id":"wm-1","conversation_id":"wc-1","status":"failed","type":"text",
		"created_at":"2026-12-22T09:14:03.512Z","delivered_at":null,"read_at":null,
		"error":{"code":131026,"message":"This number is not on WhatsApp"}}`))
	m, err := c.WhatsApp.Messages.Get(context.Background(), "wm/1")
	if err != nil {
		t.Fatal(err)
	}
	if m.Status != WhatsAppFailed || m.Error == nil || m.Error.Code != 131026 || m.Error.Message == "" {
		t.Errorf("message = %+v, error = %+v", m, m.Error)
	}
	if r := (*asked)[0]; r.method != "GET" || r.path != "/v1/whatsapp/messages/wm%2F1" {
		t.Errorf("request = %+v", r)
	}
}

func TestWhatsAppReact(t *testing.T) {
	c, asked := recordingClient(t, answer(200, `{"id":"wm-1","emoji":""}`))
	for _, emoji := range []string{"👍", ""} {
		if err := c.WhatsApp.Messages.React(context.Background(), "wm-1", emoji); err != nil {
			t.Fatal(err)
		}
	}
	if r := (*asked)[0]; r.method != "POST" || r.path != "/v1/whatsapp/messages/wm-1/react" {
		t.Errorf("request = %+v", r)
	}
	sameJSON(t, (*asked)[0].body, `{"emoji":"👍"}`)
	sameJSON(t, (*asked)[1].body, `{"emoji":""}`)
}

func TestWhatsAppFile(t *testing.T) {
	for disposition, want := range map[string]string{
		`inline; filename*=utf-8''facture%20%C3%A9t%C3%A9.pdf`: "facture été.pdf",
		`inline; filename="Invoice 1042.pdf"`:                  "Invoice 1042.pdf",
		`inline; filename="a \"b\"; c.pdf"`:                    `a "b"; c.pdf`,
		`inline; filename=my photo.jpg`:                        "my photo.jpg",
		`inline`:                                               "",
	} {
		c, asked := recordingClient(t, func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "application/pdf")
			w.Header().Set("Content-Disposition", disposition)
			_, _ = w.Write([]byte("%PDF"))
		})
		data, filename, contentType, err := c.WhatsApp.Messages.File(context.Background(), "wm-1")
		if err != nil || string(data) != "%PDF" || contentType != "application/pdf" || filename != want {
			t.Errorf("%s: %q %q %q %v", disposition, data, filename, contentType, err)
		}
		if r := (*asked)[0]; r.method != "GET" || r.path != "/v1/whatsapp/messages/wm-1/file" {
			t.Errorf("request = %+v", r)
		}
	}
}

func TestWhatsAppErrors(t *testing.T) {
	c, _ := recordingClient(t, func(w http.ResponseWriter) {
		w.Header().Set("Retry-After", "5")
		answer(409, `{"error":{"code":"wa_media_pending","message":"soon"}}`)(w)
	})
	_, _, _, err := c.WhatsApp.Messages.File(context.Background(), "wm-1")
	var ne *NotideusError
	if !errors.As(err, &ne) || ne.Code != "wa_media_pending" || ne.RetryAfter != 5 || ne.Details != nil {
		t.Errorf("err = %+v", err)
	}

	c, _ = recordingClient(t, answer(402, `{"error":{"code":"wa_allowance_reached","message":"no","left":0,"included":250,
		"needed":1,"resets_at":"2027-01-01T00:00:00Z"}}`))
	_, err = c.WhatsApp.Messages.Send(context.Background(), SendWhatsAppMessageParams{To: "+33612345678", Text: "Hi"})
	want := map[string]any{"left": 0.0, "included": 250.0, "needed": 1.0, "resets_at": "2027-01-01T00:00:00Z"}
	if !errors.As(err, &ne) || ne.Status != 402 || !reflect.DeepEqual(ne.Details, want) {
		t.Errorf("err = %+v", ne)
	}
}

func TestWhatsAppRecordSale(t *testing.T) {
	c, asked := recordingClient(t,
		answer(201, `{"sale":{"id":"ws-1","amount":89.9,"currency":"EUR","reference":"1042","note":"","person_id":"wp-1",
			"campaign_id":null,"sold_at":"2026-12-22T09:38:12Z"},"created":true}`),
		answer(200, `{"sale":null,"created":false}`))
	result, err := c.WhatsApp.Sales.Record(context.Background(), RecordWhatsAppSaleParams{
		To: "+33612345678", Amount: 89.9, Currency: "EUR", Reference: "1042",
		SoldAt: Ptr(time.Date(2026, 12, 22, 9, 38, 12, 0, time.UTC)), CampaignID: Ptr(""),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Created || result.Sale == nil || result.Sale.ID != "ws-1" || result.Sale.Amount != 89.9 || *result.Sale.PersonID != "wp-1" || result.Sale.CampaignID != nil {
		t.Errorf("result = %+v, sale = %+v", result, result.Sale)
	}
	if r := (*asked)[0]; r.method != "POST" || r.path != "/v1/whatsapp/sales" {
		t.Errorf("request = %+v", r)
	}
	sameJSON(t, (*asked)[0].body, `{"to":"+33612345678","amount":89.9,"currency":"EUR","reference":"1042",
		"sold_at":"2026-12-22T09:38:12Z","campaign_id":""}`)

	result, err = c.WhatsApp.Sales.Record(context.Background(), RecordWhatsAppSaleParams{To: "+33612345678", Amount: 5, Currency: "XOF"})
	if err != nil || result.Created || result.Sale != nil {
		t.Errorf("unknown buyer: %+v, %v", result, err)
	}
	sameJSON(t, (*asked)[1].body, `{"to":"+33612345678","amount":5,"currency":"XOF"}`)
}
