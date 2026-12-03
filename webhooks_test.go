package superslice

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"testing"
	"time"
)

const (
	whSecret = "whsec_test"
	whBody   = `{"event":"test","event_id":"evt_1","created_at":"2026-12-03T10:00:00Z","data":{}}`
	whT      = 1764756000
)

func sign(secret string, t int64, body string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(strconv.FormatInt(t, 10) + "." + body))
	return hex.EncodeToString(m.Sum(nil))
}

func at(sec int64) WebhookOption {
	return func(c *webhookConfig) { c.now = func() time.Time { return time.Unix(sec, 0) } }
}

func TestVerifyMatchesReference(t *testing.T) {
	// Signature produced by receiver-reference.mjs for the same inputs.
	const ref = "05e833aa771ee3f2336e8f1ea03a02f205befb31bc6fdebbb8f57da623239d59"
	if sign(whSecret, whT, whBody) != ref {
		t.Fatal("test helper disagrees with the reference signature")
	}
	ev, err := VerifyWebhook(whSecret, "t=1764756000,v1="+ref, []byte(whBody), at(whT))
	if err != nil || ev.Event != "test" || ev.EventID != "evt_1" {
		t.Fatalf("%v %+v", err, ev)
	}
}

func TestVerifyRejects(t *testing.T) {
	good := sign(whSecret, whT, whBody)
	hdr := "t=" + strconv.Itoa(whT) + ",v1=" + good
	cases := map[string]struct {
		secret, header, body string
		now                  int64
	}{
		"tampered body": {whSecret, hdr, whBody + " ", whT},
		"wrong secret":  {"other", hdr, whBody, whT},
		"old timestamp": {whSecret, hdr, whBody, whT + 301},
		"future":        {whSecret, hdr, whBody, whT - 301},
		"empty header":  {whSecret, "", whBody, whT},
		"no v1":         {whSecret, "t=" + strconv.Itoa(whT), whBody, whT},
		"short v1":      {whSecret, "t=" + strconv.Itoa(whT) + ",v1=abc", whBody, whT},
	}
	for name, c := range cases {
		_, err := VerifyWebhook(c.secret, c.header, []byte(c.body), at(c.now))
		var se *SignatureError
		if !errors.As(err, &se) {
			t.Errorf("%s: want SignatureError, got %v", name, err)
		}
	}
}

func TestVerifyAcceptsAnyV1AndTolerance(t *testing.T) {
	good := sign(whSecret, whT, whBody)
	hdr := "t=" + strconv.Itoa(whT) + ",v1=" + sign("old", whT, whBody) + ",v1=" + good
	if _, err := VerifyWebhook(whSecret, hdr, []byte(whBody), at(whT+300)); err != nil {
		t.Fatalf("two v1 values: %v", err)
	}
	if _, err := VerifyWebhook(whSecret, hdr, []byte(whBody), at(whT+400), WithTolerance(10*time.Minute)); err != nil {
		t.Fatalf("custom tolerance: %v", err)
	}
}

func TestEventSlice(t *testing.T) {
	body := `{"event":"slice.completed","event_id":"e","created_at":"2026-12-03T10:00:04Z","data":` + sliceJSON + `}`
	ev, err := (&WebhooksService{}).Verify(whSecret, "t="+strconv.Itoa(whT)+",v1="+sign(whSecret, whT, body), []byte(body), at(whT))
	if err != nil {
		t.Fatal(err)
	}
	s, err := ev.Slice()
	if err != nil || s.ID != "job_1" {
		t.Fatalf("%v %+v", err, s)
	}
}
