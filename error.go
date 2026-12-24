// Package notideus is the official Go SDK for the Notideus email and WhatsApp API.
package notideus

// NotideusError is returned for request-level failures: the whole call was
// rejected (including whole-batch failures). Batch item errors are NOT
// NotideusError — they arrive per item in the result slice.
type NotideusError struct {
	Code       string // API error code, e.g. "from_domain_not_verified"; "network_error" with Status 0 for transport failures
	Message    string
	Status     int    // HTTP status; 0 for transport failures
	RetryAfter int    // seconds from the Retry-After header; 0 when absent
	Reason     string // admin-provided note, present on account_suspended errors; empty otherwise
	// Fields maps request fields to a stable code ("required", "invalid",
	// …) on validation errors, e.g. {"conditions[0].operator": "invalid"}
	// on invalid_segment. Nil when absent.
	Fields map[string]string
	// Issues lists what keeps a broadcast from leaving on
	// broadcast_not_ready ("no_audience", "missing_unsubscribe_link", …).
	// Nil when absent.
	Issues []string
	// Filename and Index name the rejected file of an attachment error
	// (blocked_type, empty, invalid_filename, invalid_content, too_large):
	// its filename and its 0-based position in SendEmailParams.Attachments.
	// Empty and nil when the error names no file.
	Filename string
	Index    *int
	// Details holds anything else the API says about the error, by name:
	// "left", "included", "needed" and "resets_at" on wa_allowance_reached,
	// for example. Numbers are float64. Nil when absent.
	Details map[string]any
}

func (e *NotideusError) Error() string {
	return e.Code + ": " + e.Message
}
