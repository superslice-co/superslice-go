package superslice

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// WebhooksService is client.Webhooks. It needs no network.
type WebhooksService struct{}

// WebhookEvent is a callback Superslice sent. Event is slice.completed, slice.failed or test.
type WebhookEvent struct {
	Event     string          `json:"event"`
	EventID   string          `json:"event_id"`
	CreatedAt time.Time       `json:"created_at"`
	Data      json.RawMessage `json:"data"`
}

// Slice decodes Data for slice.completed and slice.failed events.
func (e *WebhookEvent) Slice() (*Slice, error) {
	var s Slice
	if err := json.Unmarshal(e.Data, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// WebhookOption tunes Verify.
type WebhookOption func(*webhookConfig)

type webhookConfig struct {
	tolerance time.Duration
	now       func() time.Time
}

// WithTolerance sets how far the signature timestamp may be from now. Default 5 minutes.
func WithTolerance(d time.Duration) WebhookOption { return func(c *webhookConfig) { c.tolerance = d } }

// Verify checks the Superslice-Signature header against the raw request body (the bytes as
// received, before any JSON parsing) and returns the parsed event, or a *SignatureError.
func (*WebhooksService) Verify(secret, signatureHeader string, rawBody []byte, opts ...WebhookOption) (*WebhookEvent, error) {
	return VerifyWebhook(secret, signatureHeader, rawBody, opts...)
}

// VerifyWebhook is Webhooks.Verify without a client.
func VerifyWebhook(secret, signatureHeader string, rawBody []byte, opts ...WebhookOption) (*WebhookEvent, error) {
	cfg := webhookConfig{tolerance: 5 * time.Minute, now: time.Now}
	for _, o := range opts {
		o(&cfg)
	}
	var t int64
	haveT := false
	var sigs []string
	for _, p := range strings.Split(signatureHeader, ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(p), "=")
		switch k {
		case "t":
			if n, err := strconv.ParseUint(v, 10, 63); err == nil {
				t, haveT = int64(n), true
			}
		case "v1":
			if v != "" {
				sigs = append(sigs, v)
			}
		}
	}
	if !haveT || len(sigs) == 0 {
		return nil, &SignatureError{"missing or malformed header"}
	}
	age := cfg.now().Sub(time.Unix(t, 0))
	if age < 0 {
		age = -age
	}
	if age > cfg.tolerance {
		return nil, &SignatureError{"timestamp outside tolerance"}
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(strconv.FormatInt(t, 10) + "."))
	mac.Write(rawBody)
	expected := []byte(hex.EncodeToString(mac.Sum(nil)))
	ok := false
	for _, s := range sigs {
		if hmac.Equal([]byte(s), expected) { // constant time; false on length mismatch
			ok = true
		}
	}
	if !ok {
		return nil, &SignatureError{"no matching signature"}
	}
	var ev WebhookEvent
	if err := json.Unmarshal(rawBody, &ev); err != nil {
		return nil, err
	}
	return &ev, nil
}
