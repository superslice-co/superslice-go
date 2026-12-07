// Package superslice is the official Go client for the Superslice API.
//
//	client := superslice.NewClient(superslice.WithAPIKey("ss_..."))
//	slice, err := client.Slices.Create(ctx, &superslice.SliceParams{...})
package superslice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Version is the library version, sent in the User-Agent header.
const Version = "1.1.2"

// DefaultBaseURL is the production API.
const DefaultBaseURL = "https://api.superslice.co"

// Client talks to the Superslice API. Create one with NewClient or New and share it.
type Client struct {
	Slices   *SlicesService
	Models   *ModelsService
	Engines  *EnginesService
	Presets  *PresetsService
	Pricing  *PricingService
	Slicers  *SlicersService
	Webhooks *WebhooksService

	apiKey     string
	baseURL    string
	timeout    time.Duration
	maxRetries int
	httpClient *http.Client

	// Delays, fields so tests can shrink them.
	backoff           time.Duration // first retry delay for 5xx and network errors, doubles each time
	defaultRetryAfter time.Duration // used when a 429 has no Retry-After
}

// Option configures a Client.
type Option func(*Client)

// WithAPIKey sets the API key. Without it, SUPERSLICE_API_KEY is read.
func WithAPIKey(key string) Option { return func(c *Client) { c.apiKey = key } }

// WithBaseURL overrides the API origin. Default https://api.superslice.co.
func WithBaseURL(u string) Option { return func(c *Client) { c.baseURL = strings.TrimRight(u, "/") } }

// WithTimeout sets the time allowed for each HTTP attempt. Default 60 seconds.
func WithTimeout(d time.Duration) Option { return func(c *Client) { c.timeout = d } }

// WithMaxRetries sets how many times a failed request is retried. Default 2.
func WithMaxRetries(n int) Option { return func(c *Client) { c.maxRetries = n } }

// WithHTTPClient supplies your own http.Client (proxies, transports).
func WithHTTPClient(h *http.Client) Option { return func(c *Client) { c.httpClient = h } }

// New builds a Client. It returns an error when no API key is available.
func New(opts ...Option) (*Client, error) {
	c := &Client{
		baseURL:           DefaultBaseURL,
		timeout:           60 * time.Second,
		maxRetries:        2,
		backoff:           500 * time.Millisecond,
		defaultRetryAfter: time.Second,
	}
	for _, o := range opts {
		o(c)
	}
	if c.apiKey == "" {
		c.apiKey = os.Getenv("SUPERSLICE_API_KEY")
	}
	if c.apiKey == "" {
		return nil, errors.New("superslice: no API key: pass WithAPIKey or set SUPERSLICE_API_KEY")
	}
	if c.httpClient == nil {
		c.httpClient = &http.Client{}
	}
	c.Slices = &SlicesService{c}
	c.Models = &ModelsService{c}
	c.Engines = &EnginesService{c}
	c.Presets = &PresetsService{c}
	c.Pricing = &PricingService{c}
	c.Slicers = &SlicersService{c}
	c.Webhooks = &WebhooksService{}
	return c, nil
}

// NewClient is New that panics when no API key is available, like regexp.MustCompile.
func NewClient(opts ...Option) *Client {
	c, err := New(opts...)
	if err != nil {
		panic(err)
	}
	return c
}

// RequestOption changes a single call.
type RequestOption func(*request)

// WithIdempotencyKey sends an Idempotency-Key header. It also makes POST /v1/slices safe to retry.
func WithIdempotencyKey(key string) RequestOption { return func(r *request) { r.idemKey = key } }

type request struct {
	method      string
	path        string
	query       url.Values
	body        []byte
	contentType string
	idemKey     string
}

// esc encodes one path segment. Releases contain @ and +, which become %40 and %2B.
func esc(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }

// do sends the request with retries and decodes a 2xx JSON body into out (if non-nil).
func (c *Client) do(ctx context.Context, r *request, out any) error {
	canRetry := r.method != http.MethodPost || r.idemKey != ""
	for attempt := 0; ; attempt++ {
		err := c.once(ctx, r, out)
		if err == nil {
			return nil
		}
		var rl *RateLimitError
		var se *ServerError
		var ce *ConnectionError
		var te *TimeoutError
		isRL := errors.As(err, &rl)
		if !canRetry || attempt >= c.maxRetries ||
			!(isRL || errors.As(err, &se) || errors.As(err, &ce) || errors.As(err, &te)) {
			return err
		}
		wait := c.backoff << attempt
		if isRL {
			wait = c.defaultRetryAfter
			if rl.RetryAfter > 0 {
				wait = rl.RetryAfter
			}
		}
		if err := sleep(ctx, wait); err != nil {
			return err
		}
	}
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (c *Client) once(ctx context.Context, r *request, out any) error {
	u := c.baseURL + r.path
	if len(r.query) > 0 {
		u += "?" + r.query.Encode()
	}
	actx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	var body io.Reader
	if r.body != nil {
		body = bytes.NewReader(r.body)
	}
	req, err := http.NewRequestWithContext(actx, r.method, u, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("User-Agent", "superslice-go/"+Version)
	req.Header.Set("Accept", "application/json")
	if r.contentType != "" {
		req.Header.Set("Content-Type", r.contentType)
	}
	if r.idemKey != "" {
		req.Header.Set("Idempotency-Key", r.idemKey)
	}
	resp, err := c.httpClient.Do(req)
	var data []byte
	if err == nil {
		data, err = io.ReadAll(resp.Body)
		resp.Body.Close()
	}
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var ne net.Error
		if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
			return &TimeoutError{Err: err}
		}
		return &ConnectionError{Err: err}
	}
	if resp.StatusCode >= 300 {
		return newAPIError(resp.StatusCode, resp.Header, data)
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("superslice: decoding response: %w", err)
		}
	}
	return nil
}

func (c *Client) getJSON(ctx context.Context, path string, q url.Values, out any) error {
	return c.do(ctx, &request{method: http.MethodGet, path: path, query: q}, out)
}

func (c *Client) sendJSON(ctx context.Context, method, path string, in, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return c.do(ctx, &request{method: method, path: path, body: b, contentType: "application/json"}, out)
}
