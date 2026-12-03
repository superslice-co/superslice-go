package superslice

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// SlicesService is client.Slices.
type SlicesService struct{ c *Client }

// Create starts a slice. With File or FilePath it sends a multipart upload; otherwise a JSON body
// with params.Model. Pass WithIdempotencyKey to make a retry safe: without a key a failed
// create is never retried, because a retry could slice twice.
func (s *SlicesService) Create(ctx context.Context, params *SliceParams, opts ...RequestOption) (*Slice, error) {
	if params == nil {
		return nil, errors.New("superslice: params is nil")
	}
	r := &request{method: http.MethodPost, path: "/v1/slices"}
	for _, o := range opts {
		o(r)
	}
	name, data, err := readUpload(params.File, params.Filename, params.FilePath)
	if err != nil {
		return nil, err
	}
	p := *params
	if params.File != nil || params.FilePath != "" {
		if p.Model != nil {
			return nil, errors.New("superslice: give either a file or Model, not both")
		}
		settings, err := json.Marshal(p)
		if err != nil {
			return nil, err
		}
		r.body, r.contentType, err = multipartBody(name, data, []part{{"request", "application/json", string(settings)}})
		if err != nil {
			return nil, err
		}
	} else {
		if p.Model == nil {
			return nil, errNoModel
		}
		if r.body, err = json.Marshal(p); err != nil {
			return nil, err
		}
		r.contentType = "application/json"
	}
	var out Slice
	if err := s.c.do(ctx, r, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Get fetches one slice.
func (s *SlicesService) Get(ctx context.Context, id string) (*Slice, error) {
	var out Slice
	if err := s.c.getJSON(ctx, "/v1/slices/"+esc(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// List fetches one page. params may be nil.
func (s *SlicesService) List(ctx context.Context, params *ListParams) (*SliceList, error) {
	q := url.Values{}
	if params != nil {
		if params.Limit > 0 {
			q.Set("limit", strconv.Itoa(params.Limit))
		}
		if params.Cursor != "" {
			q.Set("cursor", params.Cursor)
		}
	}
	var out SliceList
	if err := s.c.getJSON(ctx, "/v1/slices", q, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SliceIterator walks every slice across pages.
//
//	it := client.Slices.ListAll(ctx, nil)
//	for it.Next() { use(it.Slice()) }
//	if err := it.Err(); err != nil { ... }
type SliceIterator struct {
	s      *SlicesService
	ctx    context.Context
	params ListParams
	page   []Slice
	cur    *Slice
	more   bool
	err    error
}

// ListAll returns an iterator over all slices. params may be nil; Limit sets the page size.
func (s *SlicesService) ListAll(ctx context.Context, params *ListParams) *SliceIterator {
	it := &SliceIterator{s: s, ctx: ctx, more: true}
	if params != nil {
		it.params = *params
	}
	return it
}

// Next advances to the next slice. It returns false at the end or on error; check Err.
func (it *SliceIterator) Next() bool {
	for len(it.page) == 0 {
		if !it.more || it.err != nil {
			return false
		}
		list, err := it.s.List(it.ctx, &it.params)
		if err != nil {
			it.err = err
			return false
		}
		it.page = list.Data
		if list.NextCursor != nil && *list.NextCursor != "" {
			it.params.Cursor = *list.NextCursor
		} else {
			it.more = false
		}
	}
	it.cur = &it.page[0]
	it.page = it.page[1:]
	return true
}

// Slice is the current slice, valid after Next returned true.
func (it *SliceIterator) Slice() *Slice { return it.cur }

// Err is the error that stopped the iteration, if any.
func (it *SliceIterator) Err() error { return it.err }

// WaitOptions tunes Slices.Wait. Zero values use the defaults.
type WaitOptions struct {
	Interval time.Duration // default 2 seconds
	Timeout  time.Duration // default 10 minutes
}

// Wait polls until the slice is succeeded or failed and returns it. A failed slice is not an
// error: read its Error field. It returns a *TimeoutError when the time runs out.
func (s *SlicesService) Wait(ctx context.Context, id string, opts *WaitOptions) (*Slice, error) {
	interval, timeout := 2*time.Second, 10*time.Minute
	if opts != nil {
		if opts.Interval > 0 {
			interval = opts.Interval
		}
		if opts.Timeout > 0 {
			timeout = opts.Timeout
		}
	}
	deadline := time.Now().Add(timeout)
	for {
		sl, err := s.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		if sl.Done() {
			return sl, nil
		}
		left := time.Until(deadline)
		if left <= 0 {
			return nil, &TimeoutError{Err: errors.New("slice " + id + " still " + sl.Status + " after " + timeout.String())}
		}
		if left < interval {
			interval = left
		}
		if err := sleep(ctx, interval); err != nil {
			return nil, err
		}
	}
}
