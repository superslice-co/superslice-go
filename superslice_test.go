package superslice

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const sliceJSON = `{"id":"job_1","status":"queued","model":{"id":"mdl_1","filename":"cube.stl","bytes":1207},
"engine":{"release":"r","slicer":"bambu-studio","version":"v","profiles":"p"},
"preset":{"printer":"a","process":"b","filament":"c","plate":null},"overrides":{},"result":null,"error":null,
"price":null,"settings_source":null,"paired_slice":null,"metadata":null,"created_at":"2026-12-03T10:00:00Z","finished_at":null,"future_field":1}`

func newTest(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := NewClient(WithAPIKey("ss_test"), WithBaseURL(srv.URL))
	c.backoff = time.Millisecond
	c.defaultRetryAfter = time.Millisecond
	return c
}

func problem(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"type": "https://docs.superslice.co/errors/" + code, "title": "t " + code, "status": status, "code": code})
}

func params() *SliceParams {
	return &SliceParams{Slicer: SlicerBambuStudio, Printer: PresetName("P"), Process: PresetName("Q"), Filament: PresetName("F")}
}

func TestNewRequiresKey(t *testing.T) {
	t.Setenv("SUPERSLICE_API_KEY", "")
	if _, err := New(); err == nil || !strings.Contains(err.Error(), "SUPERSLICE_API_KEY") {
		t.Fatalf("want missing key error, got %v", err)
	}
	t.Setenv("SUPERSLICE_API_KEY", "from_env")
	c, err := New()
	if err != nil || c.apiKey != "from_env" {
		t.Fatalf("env key not used: %v", err)
	}
}

func TestHeadersAndUnknownFields(t *testing.T) {
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer ss_test" {
			t.Errorf("auth header %q", r.Header.Get("Authorization"))
		}
		if r.Header.Get("User-Agent") != "superslice-go/"+Version {
			t.Errorf("user agent %q", r.Header.Get("User-Agent"))
		}
		io.WriteString(w, sliceJSON)
	})
	s, err := c.Slices.Get(context.Background(), "job_1")
	if err != nil || s.ID != "job_1" || s.Model.Bytes == nil || *s.Model.Bytes != 1207 {
		t.Fatalf("get: %v %+v", err, s)
	}
}

func TestMultipartCreate(t *testing.T) {
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/slices" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Idempotency-Key") != "k1" {
			t.Errorf("idempotency key %q", r.Header.Get("Idempotency-Key"))
		}
		mt, p, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if mt != "multipart/form-data" {
			t.Fatalf("content type %s", mt)
		}
		mr := multipart.NewReader(r.Body, p["boundary"])
		got := map[string]string{}
		types := map[string]string{}
		for {
			part, err := mr.NextPart()
			if err != nil {
				break
			}
			b, _ := io.ReadAll(part)
			got[part.FormName()] = string(b)
			types[part.FormName()] = part.Header.Get("Content-Type")
			if part.FormName() == "file" && part.FileName() != "cube.stl" {
				t.Errorf("filename %q", part.FileName())
			}
		}
		if got["file"] != "solid x" {
			t.Errorf("file part %q", got["file"])
		}
		if types["request"] != "application/json" {
			t.Errorf("request part type %q", types["request"])
		}
		var req map[string]any
		if err := json.Unmarshal([]byte(got["request"]), &req); err != nil {
			t.Fatal(err)
		}
		if req["printer"] != "P" || req["slicer"] != "bambu-studio" {
			t.Errorf("settings %v", req)
		}
		if _, has := req["model"]; has {
			t.Errorf("model must not be in the multipart request part")
		}
		w.WriteHeader(202)
		io.WriteString(w, sliceJSON)
	})
	p := params()
	p.File, p.Filename = strings.NewReader("solid x"), "cube.stl"
	if _, err := c.Slices.Create(context.Background(), p, WithIdempotencyKey("k1")); err != nil {
		t.Fatal(err)
	}
}

func TestJSONCreateAndPresetID(t *testing.T) {
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("content type %q", r.Header.Get("Content-Type"))
		}
		b, _ := io.ReadAll(r.Body)
		var req struct {
			Printer  map[string]string `json:"printer"`
			Filament string            `json:"filament"`
			Model    map[string]string `json:"model"`
		}
		json.Unmarshal(b, &req)
		if req.Printer["preset_id"] != "pst_1" || req.Filament != "F" || req.Model["source_url"] != "https://x/y.stl" {
			t.Errorf("body %s", b)
		}
		w.WriteHeader(202)
		io.WriteString(w, sliceJSON)
	})
	p := params()
	p.Printer = PresetID("pst_1")
	p.Model = &ModelRef{SourceURL: "https://x/y.stl"}
	if _, err := c.Slices.Create(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Slices.Create(context.Background(), params()); err == nil {
		t.Fatal("want error without a model")
	}
}

func TestURLEncodingOfRelease(t *testing.T) {
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		want := "/v1/engines/bambu-studio@2.6.1+1/processes?printer=Bambu+Lab+X1+Carbon+0.4+nozzle"
		_ = want
		if r.URL.EscapedPath() != "/v1/engines/bambu-studio%402.6.1%2B1/processes" {
			t.Errorf("escaped path %q", r.URL.EscapedPath())
		}
		if r.URL.Path != "/v1/engines/bambu-studio@2.6.1+1/processes" {
			t.Errorf("decoded path %q", r.URL.Path)
		}
		if r.URL.Query().Get("printer") != "Bambu Lab X1 & Co+" {
			t.Errorf("printer %q", r.URL.Query().Get("printer"))
		}
		io.WriteString(w, `{"data":[{"name":"p","vendor":"v","extra":true}]}`)
	})
	out, err := c.Engines.Processes(context.Background(), "bambu-studio@2.6.1+1", "Bambu Lab X1 & Co+")
	if err != nil || len(out) != 1 || out[0].Name != "p" {
		t.Fatalf("%v %v", err, out)
	}
}

func TestErrorMapping(t *testing.T) {
	cases := []struct {
		status int
		check  func(error) bool
	}{
		{401, func(e error) bool { var x *AuthenticationError; return errors.As(e, &x) }},
		{402, func(e error) bool { var x *PlanLimitError; return errors.As(e, &x) }},
		{410, func(e error) bool { var x *RetiredError; return errors.As(e, &x) }},
		{403, func(e error) bool { var x *PermissionError; return errors.As(e, &x) }},
		{404, func(e error) bool { var x *NotFoundError; return errors.As(e, &x) }},
		{409, func(e error) bool { var x *ConflictError; return errors.As(e, &x) }},
		{429, func(e error) bool { var x *RateLimitError; return errors.As(e, &x) }},
		{400, func(e error) bool { var x *InvalidRequestError; return errors.As(e, &x) }},
		{413, func(e error) bool { var x *InvalidRequestError; return errors.As(e, &x) }},
		{500, func(e error) bool { var x *ServerError; return errors.As(e, &x) }},
		{503, func(e error) bool { var x *ServerError; return errors.As(e, &x) }},
	}
	for _, tc := range cases {
		c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", "0")
			problem(w, tc.status, "some_code")
		})
		c.maxRetries = 0
		_, err := c.Slices.Get(context.Background(), "x")
		var base *APIError
		if err == nil || !tc.check(err) || !errors.As(err, &base) || base.Status != tc.status || base.Code != "some_code" || base.Title != "t some_code" {
			t.Errorf("status %d: %#v", tc.status, err)
		}
		if base != nil && len(base.Body) == 0 {
			t.Errorf("status %d: raw body missing", tc.status)
		}
	}
}

func TestInvalidRequestFieldErrors(t *testing.T) {
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(400)
		io.WriteString(w, `{"type":"t","title":"bad","status":400,"code":"invalid_request","errors":[{"path":"printer","message":"required"}]}`)
	})
	_, err := c.Slices.Get(context.Background(), "x")
	var ir *InvalidRequestError
	if !errors.As(err, &ir) || len(ir.Errors) != 1 || ir.Errors[0].Path != "printer" || !strings.Contains(err.Error(), "printer required") {
		t.Fatalf("%v", err)
	}
}

func TestConnectionError(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	c := NewClient(WithAPIKey("k"), WithBaseURL(url), WithMaxRetries(0))
	_, err := c.Slices.Get(context.Background(), "x")
	var ce *ConnectionError
	if !errors.As(err, &ce) {
		t.Fatalf("want ConnectionError, got %T %v", err, err)
	}
}

func TestTimeoutError(t *testing.T) {
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) { time.Sleep(200 * time.Millisecond) })
	c.timeout, c.maxRetries = 30*time.Millisecond, 0
	_, err := c.Slices.Get(context.Background(), "x")
	var te *TimeoutError
	if !errors.As(err, &te) {
		t.Fatalf("want TimeoutError, got %T %v", err, err)
	}
}

func TestRetryAfterHonoured(t *testing.T) {
	var n int32
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&n, 1) == 1 {
			w.Header().Set("Retry-After", "1")
			problem(w, 429, "rate_limited")
			return
		}
		io.WriteString(w, sliceJSON)
	})
	start := time.Now()
	if _, err := c.Slices.Get(context.Background(), "x"); err != nil {
		t.Fatal(err)
	}
	if n != 2 || time.Since(start) < 900*time.Millisecond {
		t.Fatalf("calls %d, waited %v", n, time.Since(start))
	}
}

func TestRetry5xxThenGiveUp(t *testing.T) {
	var n int32
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&n, 1)
		problem(w, 503, "internal_error")
	})
	_, err := c.Slices.Get(context.Background(), "x")
	var se *ServerError
	if !errors.As(err, &se) || n != 3 {
		t.Fatalf("calls %d err %v", n, err)
	}
}

func TestCreateRetryRules(t *testing.T) {
	for _, tc := range []struct {
		key   string
		calls int32
	}{{"", 1}, {"k", 3}} {
		var n int32
		c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
			atomic.AddInt32(&n, 1)
			problem(w, 500, "internal_error")
		})
		p := params()
		p.Model = &ModelRef{ID: "mdl_1"}
		var opts []RequestOption
		if tc.key != "" {
			opts = append(opts, WithIdempotencyKey(tc.key))
		}
		if _, err := c.Slices.Create(context.Background(), p, opts...); err == nil {
			t.Fatal("want error")
		}
		if n != tc.calls {
			t.Errorf("key %q: %d calls, want %d", tc.key, n, tc.calls)
		}
	}
}

func TestDeleteRetriesFreely(t *testing.T) {
	var n int32
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&n, 1) < 3 {
			problem(w, 502, "internal_error")
			return
		}
		w.WriteHeader(204)
	})
	if err := c.Presets.Delete(context.Background(), "pst_1"); err != nil || n != 3 {
		t.Fatalf("%v calls %d", err, n)
	}
}

func TestPagination(t *testing.T) {
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("limit") != "2" {
			t.Errorf("limit %q", r.URL.Query().Get("limit"))
		}
		s := func(id string) string { return strings.Replace(sliceJSON, "job_1", id, 1) }
		switch r.URL.Query().Get("cursor") {
		case "":
			io.WriteString(w, `{"data":[`+s("a")+","+s("b")+`],"next_cursor":"c1"}`)
		case "c1":
			io.WriteString(w, `{"data":[`+s("c")+`],"next_cursor":null}`)
		default:
			t.Errorf("unexpected cursor")
		}
	})
	it := c.Slices.ListAll(context.Background(), &ListParams{Limit: 2})
	var ids []string
	for it.Next() {
		ids = append(ids, it.Slice().ID)
	}
	if it.Err() != nil || strings.Join(ids, ",") != "a,b,c" {
		t.Fatalf("%v %v", ids, it.Err())
	}
}

func TestWait(t *testing.T) {
	var n int32
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		switch atomic.AddInt32(&n, 1) {
		case 1:
			io.WriteString(w, sliceJSON)
		case 2:
			io.WriteString(w, strings.Replace(sliceJSON, `"queued"`, `"processing"`, 1))
		default:
			io.WriteString(w, strings.Replace(strings.Replace(sliceJSON, `"queued"`, `"failed"`, 1),
				`"error":null`, `"error":{"code":"model_unreadable","message":"bad"}`, 1))
		}
	})
	s, err := c.Slices.Wait(context.Background(), "job_1", &WaitOptions{Interval: time.Millisecond})
	if err != nil || n != 3 || s.Status != "failed" || s.Error == nil || s.Error.Code != "model_unreadable" {
		t.Fatalf("%v calls %d %+v", err, n, s)
	}
}

func TestWaitTimeout(t *testing.T) {
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, sliceJSON) })
	_, err := c.Slices.Wait(context.Background(), "job_1", &WaitOptions{Interval: time.Millisecond, Timeout: 20 * time.Millisecond})
	var te *TimeoutError
	if !errors.As(err, &te) {
		t.Fatalf("want TimeoutError, got %v", err)
	}
}

func TestPresetCreateMultipart(t *testing.T) {
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		_, p, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		mr := multipart.NewReader(r.Body, p["boundary"])
		got := map[string]string{}
		for {
			part, err := mr.NextPart()
			if err != nil {
				break
			}
			b, _ := io.ReadAll(part)
			got[part.FormName()] = string(b)
		}
		if got["file"] != "{}" || got["slicer"] != "bambu-studio" {
			t.Errorf("parts %v", got)
		}
		w.WriteHeader(201)
		io.WriteString(w, `{"data":[]}`)
	})
	if _, err := c.Presets.Create(context.Background(), &PresetCreateParams{File: strings.NewReader("{}"), Filename: "p.json", Slicer: SlicerBambuStudio}); err != nil {
		t.Fatal(err)
	}
}

func TestPricingSetAndNull(t *testing.T) {
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			io.WriteString(w, `{"data":null}`)
			return
		}
		b, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(b), `"variations":[]`) {
			t.Errorf("variations must be sent as an empty list: %s", b)
		}
		io.WriteString(w, `{"data":{"enabled":true,"currency":"USD","minimum":"1","lines":[],"updated_at":"2026-12-03T10:00:00Z"}}`)
	})
	if r, err := c.Pricing.Get(context.Background()); err != nil || r != nil {
		t.Fatalf("want nil rules: %v %v", r, err)
	}
	r, err := c.Pricing.Set(context.Background(), PricingInput{Enabled: true, Currency: "USD", Minimum: "1",
		Lines: []PricingLineInput{{Name: "Filament", Basis: "gram", Amount: "0.05"}}})
	if err != nil || r.Currency != "USD" {
		t.Fatal(err)
	}
}
