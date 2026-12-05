package superslice

import (
	"context"
	"net/http"
	"net/url"
)

// ModelsService is client.Models.
type ModelsService struct{ c *Client }

func (m *ModelsService) Get(ctx context.Context, id string) (*Model, error) {
	var out Model
	if err := m.c.getJSON(ctx, "/v1/models/"+esc(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Delete removes a model and returns it with status "deleted".
func (m *ModelsService) Delete(ctx context.Context, id string) (*Model, error) {
	var out Model
	if err := m.c.do(ctx, &request{method: http.MethodDelete, path: "/v1/models/" + esc(id)}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// EnginesService is client.Engines: the catalogue of releases, printers and presets.
type EnginesService struct{ c *Client }

func (e *EnginesService) List(ctx context.Context) ([]Engine, error) {
	var out struct{ Data []Engine }
	err := e.c.getJSON(ctx, "/v1/engines", nil, &out)
	return out.Data, err
}

// ListAll also returns retired releases, for a changelog.
func (e *EnginesService) ListAll(ctx context.Context) ([]Engine, error) {
	var out struct{ Data []Engine }
	err := e.c.getJSON(ctx, "/v1/engines", url.Values{"status": {"all"}}, &out)
	return out.Data, err
}

func (e *EnginesService) Printers(ctx context.Context, release string) ([]Printer, error) {
	var out struct{ Data []Printer }
	err := e.c.getJSON(ctx, "/v1/engines/"+esc(release)+"/printers", nil, &out)
	return out.Data, err
}

func (e *EnginesService) Processes(ctx context.Context, release, printer string) ([]Process, error) {
	var out struct{ Data []Process }
	err := e.c.getJSON(ctx, "/v1/engines/"+esc(release)+"/processes", url.Values{"printer": {printer}}, &out)
	return out.Data, err
}

func (e *EnginesService) Filaments(ctx context.Context, release, printer string) ([]Filament, error) {
	var out struct{ Data []Filament }
	err := e.c.getJSON(ctx, "/v1/engines/"+esc(release)+"/filaments", url.Values{"printer": {printer}}, &out)
	return out.Data, err
}

func (e *EnginesService) PlateTypes(ctx context.Context, release, printer string) ([]string, error) {
	var out struct{ Data []string }
	err := e.c.getJSON(ctx, "/v1/engines/"+esc(release)+"/plate-types", url.Values{"printer": {printer}}, &out)
	return out.Data, err
}

// PresetsService is client.Presets: your own uploaded presets.
type PresetsService struct{ c *Client }

// Create uploads a preset file. One file can hold several presets, so it returns a list.
func (p *PresetsService) Create(ctx context.Context, params *PresetCreateParams) ([]Preset, error) {
	name, data, err := readUpload(params.File, params.Filename, params.FilePath)
	if err != nil {
		return nil, err
	}
	var parts []part
	if params.Slicer != "" {
		parts = append(parts, part{name: "slicer", value: params.Slicer})
	}
	body, ct, err := multipartBody(name, data, parts)
	if err != nil {
		return nil, err
	}
	var out struct{ Data []Preset }
	// A POST without an idempotency key is never retried.
	err = p.c.do(ctx, &request{method: http.MethodPost, path: "/v1/presets", body: body, contentType: ct}, &out)
	return out.Data, err
}

func (p *PresetsService) List(ctx context.Context) ([]Preset, error) {
	var out struct{ Data []Preset }
	err := p.c.getJSON(ctx, "/v1/presets", nil, &out)
	return out.Data, err
}

func (p *PresetsService) Get(ctx context.Context, id string) (*Preset, error) {
	var out Preset
	if err := p.c.getJSON(ctx, "/v1/presets/"+esc(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// PresetUpdate is the body of Presets.Update.
type PresetUpdate struct {
	Name string `json:"name"`
}

// Update renames a preset. It is checked again on every release.
func (p *PresetsService) Update(ctx context.Context, id string, u PresetUpdate) (*Preset, error) {
	var out Preset
	if err := p.c.sendJSON(ctx, http.MethodPatch, "/v1/presets/"+esc(id), u, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (p *PresetsService) Delete(ctx context.Context, id string) error {
	return p.c.do(ctx, &request{method: http.MethodDelete, path: "/v1/presets/" + esc(id)}, nil)
}

// PricingService is client.Pricing.
type PricingService struct{ c *Client }

// Get returns the pricing rules, or nil when none are set.
func (p *PricingService) Get(ctx context.Context) (*PricingRules, error) {
	var out struct{ Data *PricingRules }
	err := p.c.getJSON(ctx, "/v1/pricing", nil, &out)
	return out.Data, err
}

// Set replaces the pricing rules.
func (p *PricingService) Set(ctx context.Context, rules PricingInput) (*PricingRules, error) {
	for i := range rules.Lines {
		if rules.Lines[i].Variations == nil {
			rules.Lines[i].Variations = []PricingVariationInput{}
		}
	}
	if rules.Lines == nil {
		rules.Lines = []PricingLineInput{}
	}
	var out struct{ Data *PricingRules }
	err := p.c.sendJSON(ctx, http.MethodPut, "/v1/pricing", rules, &out)
	return out.Data, err
}

func (p *PricingService) Delete(ctx context.Context) error {
	return p.c.do(ctx, &request{method: http.MethodDelete, path: "/v1/pricing"}, nil)
}

// SlicersService is client.Slicers: which slicers and releases your org allows.
type SlicersService struct{ c *Client }

func (s *SlicersService) List(ctx context.Context) ([]Slicer, error) {
	var out struct{ Data []Slicer }
	err := s.c.getJSON(ctx, "/v1/slicers", nil, &out)
	return out.Data, err
}

// Update sets the mode for one slicer: off, latest or pick (with Versions).
func (s *SlicersService) Update(ctx context.Context, slicer string, u SlicerUpdate) (*Slicer, error) {
	var out Slicer
	if err := s.c.sendJSON(ctx, http.MethodPut, "/v1/slicers/"+esc(slicer), u, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
