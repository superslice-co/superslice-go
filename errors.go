package superslice

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// FieldError is one bad field reported in an invalid_request error.
type FieldError struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// APIError is the base of every error the API returns as application/problem+json.
// Each family below embeds it, so errors.As works with the family type or with *APIError.
type APIError struct {
	Status     int           // HTTP status
	Code       string        // stable machine code, for example "not_found"
	Title      string        // human readable summary
	Type       string        // problem type URL
	Errors     []FieldError  // per-field details, if any
	RetryAfter time.Duration // from the Retry-After header, zero when absent
	Body       []byte        // raw response body
}

func (e *APIError) Error() string {
	s := fmt.Sprintf("superslice: %d %s", e.Status, e.Code)
	if e.Title != "" {
		s += ": " + e.Title
	}
	if len(e.Errors) > 0 {
		parts := make([]string, len(e.Errors))
		for i, f := range e.Errors {
			parts[i] = f.Path + " " + f.Message
		}
		s += " (" + strings.Join(parts, "; ") + ")"
	}
	return s
}

// One type per family. All unwrap to *APIError.
type (
	AuthenticationError struct{ *APIError } // 401
	PermissionError     struct{ *APIError } // 403
	NotFoundError       struct{ *APIError } // 404
	ConflictError       struct{ *APIError } // 409
	RateLimitError      struct{ *APIError } // 429
	InvalidRequestError struct{ *APIError } // 400, 413
	PlanLimitError      struct{ *APIError } // 402
	ServerError         struct{ *APIError } // 5xx

	// RetiredError is 410: the slicer version named, or every version the organisation picked, has retired. Pick a newer version.
	RetiredError struct{ *APIError }
)

func (e *AuthenticationError) Unwrap() error { return e.APIError }
func (e *PermissionError) Unwrap() error     { return e.APIError }
func (e *NotFoundError) Unwrap() error       { return e.APIError }
func (e *ConflictError) Unwrap() error       { return e.APIError }
func (e *RateLimitError) Unwrap() error      { return e.APIError }
func (e *InvalidRequestError) Unwrap() error { return e.APIError }
func (e *PlanLimitError) Unwrap() error      { return e.APIError }
func (e *RetiredError) Unwrap() error        { return e.APIError }
func (e *ServerError) Unwrap() error         { return e.APIError }

// ConnectionError means the request never got a response.
type ConnectionError struct{ Err error }

func (e *ConnectionError) Error() string { return "superslice: connection error: " + e.Err.Error() }
func (e *ConnectionError) Unwrap() error { return e.Err }

// TimeoutError means a request, or a Slices.Wait call, ran out of time.
type TimeoutError struct{ Err error }

func (e *TimeoutError) Error() string { return "superslice: timeout: " + e.Err.Error() }
func (e *TimeoutError) Unwrap() error { return e.Err }
func (e *TimeoutError) Timeout() bool { return true }

// SignatureError means a webhook failed verification.
type SignatureError struct{ Reason string }

func (e *SignatureError) Error() string { return "superslice: invalid webhook signature: " + e.Reason }

func newAPIError(status int, h http.Header, body []byte) error {
	base := &APIError{Status: status, Body: body}
	var p struct {
		Type   string       `json:"type"`
		Title  string       `json:"title"`
		Code   string       `json:"code"`
		Errors []FieldError `json:"errors"`
	}
	if json.Unmarshal(body, &p) == nil {
		base.Type, base.Title, base.Code, base.Errors = p.Type, p.Title, p.Code, p.Errors
	}
	if base.Title == "" {
		base.Title = http.StatusText(status)
	}
	if v := h.Get("Retry-After"); v != "" {
		if secs, err := strconv.ParseFloat(v, 64); err == nil && secs >= 0 {
			base.RetryAfter = time.Duration(secs * float64(time.Second))
		}
	}
	switch {
	case status == 401:
		return &AuthenticationError{base}
	case status == 402:
		return &PlanLimitError{base}
	case status == 403:
		return &PermissionError{base}
	case status == 404:
		return &NotFoundError{base}
	case status == 409:
		return &ConflictError{base}
	case status == 410:
		return &RetiredError{base}
	case status == 429:
		return &RateLimitError{base}
	case status == 400 || status == 413:
		return &InvalidRequestError{base}
	case status >= 500:
		return &ServerError{base}
	}
	return base
}
