# sdk-go

Official Go SDK for the [Notideus](https://notideus.io) email and WhatsApp API.
MIT licensed.

Requires Go 1.22+. Zero runtime dependencies — the client is built on
`net/http` and the params/responses mirror the
[API reference](https://notideus.io/docs) 1:1 (snake_case JSON).

## Install

```bash
go get github.com/notideus/sdk-go
```

## Quickstart

```go
package main

import (
	"context"
	"fmt"
	"os"

	notideus "github.com/notideus/sdk-go"
)

func main() {
	client := notideus.New(os.Getenv("NT_KEY"))

	email, err := client.Emails.Send(context.Background(), notideus.SendEmailParams{
		From:    "Acme Inc <noreply@acme.com>",
		To:      []string{"jane@example.com"},
		Subject: "Welcome",
		HTML:    "<p>Hi {{name}}</p>",
		Variables: map[string]string{
			"name": "Jane",
		},
		Tags:           []string{"welcome"},
		IdempotencyKey: notideus.Ptr("req-123"),
	})
	if err != nil {
		// handle *notideus.NotideusError (see Error handling)
		panic(err)
	}
	fmt.Println(email.ID)
}
```

## Configuration

```go
client := notideus.New(apiKey, notideus.WithBaseURL(...), ...)
```

| Option            | Type            | Default                   | Notes                        |
| ----------------- | --------------- | ------------------------- | ---------------------------- |
| `apiKey`          | `string` (1st arg) | `""`                   | omit for unauthenticated resources |
| `WithBaseURL`     | `string`        | `https://api.notideus.io` | override for self-hosting    |
| `WithTimeout`     | `time.Duration` | `30s`                     | per-attempt HTTP timeout     |
| `WithMaxRetries`  | `int`           | `2`                       | see Retry behavior below     |
| `WithHTTPClient`  | `*http.Client`  | `http.DefaultClient`-ish  | inject a custom transport    |

The key may be empty: `Plans` and `Unsubscribe` work without one. Calling an
authenticated resource without a key surfaces the API's 401 as a
`*notideus.NotideusError`.

Use `notideus.Ptr(v)` for any optional pointer field (`*string`, `*int`, …).

## Resources

Params and responses use snake_case exactly like the API.

### Emails

```go
client.Emails.Send(ctx, notideus.SendEmailParams{
	From: "Acme Inc <noreply@acme.com>", To: []string{"jane@example.com"},
	Subject: "Welcome", HTML: "…", Text: "…",
	TemplateID: notideus.Ptr("tpl-1"), Variables: map[string]string{…},
	Tags: []string{…}, Headers: map[string]string{…}, ReplyTo: "…",
	IdempotencyKey: notideus.Ptr("req-123"),
})
client.Emails.SendBatch(ctx, []notideus.SendEmailParams{…}) // up to 100
```

Attach files with `Attachments` — at most 10 per email, 10 MiB in total.
`NewAttachment` base64-encodes the bytes; pass `""` as the content type to
let the API derive it from the filename extension:

```go
pdf, _ := os.ReadFile("facture.pdf")
client.Emails.Send(ctx, notideus.SendEmailParams{
	From: "Acme Inc <noreply@acme.com>", To: []string{"jane@example.com"},
	Subject: "Your invoice", HTML: "<p>Your invoice is attached.</p>",
	Attachments: []notideus.Attachment{
		notideus.NewAttachment("facture.pdf", pdf, "application/pdf"),
	},
})
```

A rejected attachment returns a 400 `*notideus.NotideusError` whose `Code`
(also in `ne.Fields["attachments"]`) is `too_many`, `too_large`, `empty`,
`invalid_filename`, `blocked_type` or `invalid_content`. When the error is about
one file, `ne.Filename` names it and `ne.Index` (an `*int`, nil otherwise) is its
position in `Attachments`.

### Automation events

Send a custom event to start every active automation that matches its name. Set exactly one recipient: `Email` or `ContactID`. The `202 Accepted` response confirms asynchronous dispatch, not email delivery.

```go
result, err := client.Events.Send(ctx, notideus.SendEventParams{
    Event: "user.created",
    Email: "ada@example.com", // or: ContactID: "contact-uuid"
    Payload: map[string]any{"first_name": "Ada", "plan": "Pro"},
    IdempotencyKey: notideus.Ptr("signup-42"),
})
```

Top-level payload fields fill matching template variables; `{{email}}` and `{{event_name}}` are built in. Replaying an `IdempotencyKey` returns the same event with `Created: false` and never creates a duplicate run.

### Contacts

```go
client.Contacts.Create(ctx, notideus.CreateContactParams{
	Email: "jane@example.com", Properties: map[string]string{…},
	ListIDs: []string{…}, TopicIDs: []string{…},
})
client.Contacts.Get(ctx, "jane@example.com")
client.Contacts.Update(ctx, "jane@example.com", notideus.UpdateContactParams{
	Properties: map[string]string{"plan": "pro"},
	ListIDs:    &[]string{listID}, // replaces the lists; &[]string{} removes them all; nil keeps them
})
client.Contacts.Delete(ctx, "jane@example.com")
client.Contacts.Unsubscribe(ctx, "jane@example.com")
client.Contacts.Resubscribe(ctx, "jane@example.com")
client.Contacts.Bulk(ctx, []notideus.BulkContactInput{{Email: "…", ListIDs: []string{listID}}, …}) // up to 1000; list_ids only adds

page, err := client.Contacts.List(ctx, notideus.ListContactsParams{
	Limit: notideus.Ptr(100), Status: notideus.Ptr("subscribed"),
})
if page.NextCursor != nil {
	next, err := client.Contacts.List(ctx, notideus.ListContactsParams{
		Cursor: page.NextCursor,
	})
	_ = next
}
```

### Lists

Contacts you group by hand. Scopes: `contacts:read` / `contacts:write`.

```go
list, err := client.Lists.Create(ctx, notideus.ListParams{Name: "Beta testers"}) // 409 list_exists if taken
lists, err := client.Lists.List(ctx)                                             // all lists, with contact_count
client.Lists.Get(ctx, list.ID)
client.Lists.Update(ctx, list.ID, notideus.ListParams{Name: "Beta"})
client.Lists.Delete(ctx, list.ID) // contacts are kept

// Add existing contacts by address (up to 1000); results come per address.
results, err := client.Lists.AddContacts(ctx, list.ID, []string{"jane@example.com", "john@example.com"})
client.Lists.RemoveContact(ctx, list.ID, "jane@example.com")
page, err := client.Lists.ListContacts(ctx, list.ID, notideus.ListMembersParams{Status: notideus.Ptr("subscribed")})
```

### Segments

Audiences defined by rules, evaluated live each time they are read or a
broadcast goes out. Scopes: `contacts:read` / `contacts:write`.

```go
seg, err := client.Segments.Create(ctx, notideus.SegmentParams{
	Name:  "Pro customers in France",
	Match: notideus.SegmentMatchAll, // or SegmentMatchAny; default all
	Conditions: []notideus.SegmentCondition{
		{Field: "properties.plan", Operator: notideus.OpEquals, Value: "pro"},
		{Field: "properties.country", Operator: notideus.OpEquals, Value: "FR"},
		{Field: "lists", Operator: notideus.OpNotContains, Value: list.ID},
	},
})
seg, err = client.Segments.Get(ctx, seg.ID) // *seg.ContactCount, *seg.SubscribedCount counted now
page, err := client.Segments.ListContacts(ctx, seg.ID, notideus.PageParams{Limit: notideus.Ptr(100)})
client.Segments.Update(ctx, seg.ID, params) // replaces the whole definition
client.Segments.Delete(ctx, seg.ID)        // also removed from broadcasts not sent yet
```

Fields: `email`, `status`, `created_at`, `lists`, `topics`, `properties.<key>`.
Operators: `OpEquals`, `OpNotEquals`, `OpContains`, `OpNotContains`,
`OpExists`, `OpNotExists`, `OpGreaterThan`, `OpGreaterOrEqual`, `OpLessThan`,
`OpLessOrEqual` — see the API reference for which field takes which. An
invalid definition fails with 400 `invalid_segment`; `NotideusError.Fields`
names the faulty part.

### Broadcasts

Campaigns to any mix of lists, segments and topics; each subscribed contact
gets it once. Scopes: `broadcasts:read` (list, get, stats),
`broadcasts:write` (drafts) and `broadcasts:send` (send, schedule,
unschedule, cancel, test, and any change to a scheduled broadcast).

```go
b, err := client.Broadcasts.Create(ctx, notideus.CreateBroadcastParams{
	Name:       "December newsletter",
	Subject:    "What's new in December",
	From:       "Acme <news@acme.com>",
	HTML:       `<p>Hello {{first_name}}</p><a href="{{unsubscribe_url}}">Unsubscribe</a>`,
	ListIDs:    []string{list.ID},
	SegmentIDs: []string{seg.ID},
})
client.Broadcasts.Test(ctx, b.ID, "me@acme.com")         // up to 5 addresses, "[Test]" subject
client.Broadcasts.Update(ctx, b.ID, notideus.UpdateBroadcastParams{
	Subject:      notideus.Ptr("What's new this December"),
	ClearReplyTo: true, // sends null
})
b, err = client.Broadcasts.Send(ctx, b.ID) // 202; b.Status == "sending"
// or: client.Broadcasts.Schedule(ctx, b.ID, time.Now().Add(24*time.Hour))
//     client.Broadcasts.Unschedule(ctx, b.ID) / Cancel(ctx, b.ID)

stats, err := client.Broadcasts.Stats(ctx, b.ID) // delivered, opens, clicks, rates, links, daily
page, err := client.Broadcasts.List(ctx, notideus.ListBroadcastsParams{Status: notideus.Ptr("sent")})
```

`{{<property>}}` inserts a contact property and `{{unsubscribe_url}}` the
recipient's unsubscribe link, which every broadcast must contain. Before a
broadcast leaves (send, schedule, a scheduled create or an edit of a
scheduled broadcast) the API checks it and fails with 422
`broadcast_not_ready`, listing the problems in `NotideusError.Issues`
(`no_audience`, `sender_domain_unverified`, `content_empty`,
`missing_unsubscribe_link`, `template_deleted`).

### Webhooks

```go
created, err := client.Webhooks.Create(ctx, notideus.CreateWebhookParams{
	Name: "Production API", URL: "https://example.com/hook", Events: []string{"email.delivered"},
})
// created.Secret — whsec_…, shown once
_, err = client.Webhooks.Update(ctx, created.Endpoint.ID, notideus.UpdateWebhookParams{
	Name: "Production API", URL: "https://example.com/hook",
	Events: []string{"email.delivered"}, Status: notideus.WebhookEndpointDisabled,
})
log, err := client.Webhooks.Deliveries.List(ctx, notideus.WebhookDeliveryListParams{
	EndpointID: notideus.Ptr(created.Endpoint.ID),
})
_, err = client.Webhooks.Deliveries.Redeliver(ctx, log.Data[0].ID)
events, err := client.Webhooks.Events(ctx)
```

### Inbound email

```go
routes, err := client.Inbound.Routes.List(ctx)
_, err = client.Inbound.Routes.Create(ctx, notideus.CreateInboundRouteParams{
	DomainID: domainID, Recipient: "support", Store: true,
})
inbox, err := client.Inbound.Messages.List(ctx, notideus.InboundMessageListParams{
	Q: notideus.Ptr("billing"),
})
mime, filename, contentType, err := client.Inbound.Messages.Raw(ctx, inbox.Data[0].ID)
```

### WhatsApp

Messages go one at a time from a WhatsApp number connected to your workspace.
The key needs `whatsapp:send`, and `whatsapp:read` to open files.

```go
message, err := client.WhatsApp.Messages.Send(ctx, notideus.SendWhatsAppMessageParams{
	To: "+33612345678",
	Template: &notideus.WhatsAppTemplate{
		Name: "order_shipped", Language: "en",
		Variables: map[string]string{"order_number": "1042"},
	},
	IdempotencyKey: notideus.Ptr("order-1042-shipped"), // sent as the Idempotency-Key header
})
message, err = client.WhatsApp.Messages.Get(ctx, message.ID) // message.Status: WhatsAppSent, WhatsAppRead…

// Within 24 hours of the person's last message, one of:
text := notideus.SendWhatsAppMessageParams{To: to, Text: "Your parcel arrives tomorrow."}
document := notideus.SendWhatsAppMessageParams{To: to, Document: &notideus.WhatsAppFile{
	URL: "https://acme.com/1042.pdf", Filename: "Invoice 1042.pdf", Caption: "Your invoice",
}}
image := notideus.SendWhatsAppMessageParams{To: to, Image: notideus.NewWhatsAppFile("shoe.png", png, "")}
voice := notideus.SendWhatsAppMessageParams{To: to, Audio: &notideus.WhatsAppFile{URL: "https://acme.com/hello.ogg", Voice: true}}
buttons := notideus.SendWhatsAppMessageParams{To: to, Text: "When do you want it?", Buttons: []string{"Today", "Tomorrow"}}
link := notideus.SendWhatsAppMessageParams{To: to, Text: "Follow your parcel", Link: &notideus.WhatsAppLink{Text: "Open", URL: "https://acme.com/track/1042"}}
place := notideus.SendWhatsAppMessageParams{To: to, Location: &notideus.WhatsAppLocation{Latitude: 4.05, Longitude: 9.7, Name: "Our shop"}}
cards := notideus.SendWhatsAppMessageParams{To: to, Contacts: []notideus.WhatsAppContactCard{{Name: "Ada Lovelace", Phones: []string{"+33611111111"}}}}
```

A message holds one thing to send: a `Template`, a `Text`, a file, a `Location`
or `Contacts`. Only a template can leave more than 24 hours after the person's
last message; anything else then fails with 409 `wa_window_closed`. The
[API reference](https://notideus.io/docs/api-reference/whatsapp-messages) lists
the fields, the files WhatsApp accepts and the error codes.

`id` in the `whatsapp.message.received` webhook lets you react to what a
customer sent, or open its file:

```go
err = client.WhatsApp.Messages.React(ctx, id, "👍") // "" takes the reaction back

data, filename, contentType, err := client.WhatsApp.Messages.File(ctx, id)
var ne *notideus.NotideusError
if errors.As(err, &ne) && ne.Code == "wa_media_pending" {
	// still on its way from WhatsApp: try again in ne.RetryAfter seconds
}
```

Send your orders to see what each campaign brings in. `Sale` is nil when the
buyer is not in your WhatsApp audience, and a `Reference` is recorded only once:

```go
result, err := client.WhatsApp.Sales.Record(ctx, notideus.RecordWhatsAppSaleParams{
	To: "+33612345678", Amount: 89.9, Currency: "EUR", Reference: "1042",
}) // result.Sale, result.Created
```

### Hosted unsubscribe (token-based, unauthenticated)

```go
info, err := client.Unsubscribe.Info(ctx, token)
err = client.Unsubscribe.Unsubscribe(ctx, token)             // whole contact
err = client.Unsubscribe.Unsubscribe(ctx, token, topicIDs…)  // specific topics
err = client.Unsubscribe.Preferences(ctx, token, topicIDs)   // desired subscribed set
```

### Plans (unauthenticated)

```go
catalog, err := client.Plans.List(ctx, notideus.Ptr("fr")) // locale optional
```

## Error handling

Request-level failures return `*notideus.NotideusError`:

```go
_, err := client.Emails.Send(ctx, params)
var ne *notideus.NotideusError
if errors.As(err, &ne) {
	if ne.Code == "from_domain_not_verified" { /* … */ }
	if ne.Code == "rate_limited" {
		_ = ne.RetryAfter // seconds to wait
	}
	_ = ne.Status // HTTP status; 0 for transport failures (code "network_error")
	_ = ne.Reason // optional admin note on account_suspended
	_ = ne.Fields // request field → code on validation errors, e.g. invalid_segment
	_ = ne.Issues // what blocks a broadcast on broadcast_not_ready
	_ = ne.Details // anything else, by name: "left", "resets_at"… on wa_allowance_reached
}
```

Batch sends never fail per item — inspect the results instead:

```go
results, err := client.Emails.SendBatch(ctx, batch) // err only on whole-batch failure
for _, r := range results {
	if r.Error != nil {
		log.Printf("%d %s %s", r.Index, r.Error.Code, r.Error.Message)
	} else {
		log.Printf("%d %s", r.Index, r.ID)
	}
}
```

A whole-batch failure (401, 402 `quota_exceeded`, 400 `batch_too_large`)
still returns an error.

## Retry behavior

The SDK retries network errors, 5xx and 429 (honoring `Retry-After`) with
exponential backoff — but only idempotent requests: non-POST calls, POSTs that
carry an `IdempotencyKey` (matching the API's replay semantics, so a retried
send never double-sends), and WhatsApp sales that have a `Reference`. Set
`WithMaxRetries(0)` to disable. Downloads are never retried.

## Self-hosting / local development

```go
client := notideus.New(os.Getenv("NT_KEY"), notideus.WithBaseURL("http://localhost:8080"))
```

## Development

```bash
go test ./... -race   # mocked http.Client — no infra needed
go vet ./...
gofmt -l .
```

## Releasing

1. Merge the change set to `main`.
2. Create a GitHub Release with a `v<major>.<minor>.<patch>` tag (Go module
   semver) — e.g. `v1.0.0`. The `publish` workflow validates the tag shape
   and runs the full gate (`gofmt`, `vet`, `test -race`); it fails otherwise.
3. There is no publish step and **no secrets at all**: the tag IS the release,
   and the Go module proxy ingests it automatically.
4. Consumers upgrade with `go get github.com/notideus/sdk-go@v1.0.0`.
