package superslice

import (
	"encoding/json"
	"errors"
	"io"
	"time"
)

// Slicer names. Any string the API adds later also works.
const (
	SlicerBambuStudio   = "bambu-studio"
	SlicerCrealityPrint = "creality-print"
	SlicerElegooSlicer  = "elegoo-slicer"
	SlicerOrcaSlicer    = "orca-slicer"
	SlicerPrusaSlicer   = "prusa-slicer"
)

// Slice statuses.
const (
	StatusAwaitingModel = "awaiting_model"
	StatusQueued        = "queued"
	StatusProcessing    = "processing"
	StatusSucceeded     = "succeeded"
	StatusFailed        = "failed"
)

// PresetRef names a system preset, or points at one of your own presets by id.
// Set exactly one field.
type PresetRef struct {
	Name     string // a system preset name
	PresetID string // a partner preset, pst_...
}

// PresetName refers to a system preset by name.
func PresetName(name string) PresetRef { return PresetRef{Name: name} }

// PresetID refers to one of your own presets.
func PresetID(id string) PresetRef { return PresetRef{PresetID: id} }

func (p PresetRef) MarshalJSON() ([]byte, error) {
	if p.PresetID != "" {
		return json.Marshal(struct {
			PresetID string `json:"preset_id"`
		}{p.PresetID})
	}
	return json.Marshal(p.Name)
}

func (p *PresetRef) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*p = PresetRef{Name: s}
		return nil
	}
	var o struct {
		PresetID string `json:"preset_id"`
	}
	if err := json.Unmarshal(b, &o); err != nil {
		return err
	}
	*p = PresetRef{PresetID: o.PresetID}
	return nil
}

// ModelRef points the slice at an already uploaded model (ID) or a URL to fetch (SourceURL).
type ModelRef struct {
	ID        string `json:"id,omitempty"`
	SourceURL string `json:"source_url,omitempty"`
	Filename  string `json:"filename,omitempty"`
}

// Supports are the support-structure settings.
type Supports struct {
	Enabled        bool   `json:"enabled"`
	Type           string `json:"type,omitempty"`
	BuildPlateOnly *bool  `json:"build_plate_only,omitempty"`
}

// SliceParams are the inputs to Slices.Create.
//
// Give the model one of three ways: File or FilePath (sent as a multipart upload),
// or Model (JSON body with a model id or a source URL).
type SliceParams struct {
	Slicer        string            `json:"slicer"`
	EngineRelease string            `json:"engine_release,omitempty"`
	Printer       PresetRef         `json:"printer"`
	Process       PresetRef         `json:"process"`
	Filament      PresetRef         `json:"filament"`
	ModelSettings string            `json:"model_settings,omitempty"` // preset, model or both
	PlateType     string            `json:"plate_type,omitempty"`
	Scale         float64           `json:"scale,omitempty"`  // percent, 10 to 1000; not on creality-print
	Orient        bool              `json:"orient,omitempty"` // bambu-studio, elegoo-slicer and orca-slicer only
	Supports      *Supports         `json:"supports,omitempty"`
	Overrides     map[string]string `json:"overrides,omitempty"`
	CallbackURL   string            `json:"callback_url,omitempty"`
	Metadata      map[string]any    `json:"metadata,omitempty"`
	Model         *ModelRef         `json:"model,omitempty"`

	// File upload. Use File (any reader) with Filename, or FilePath to read from disk.
	File     io.Reader `json:"-"`
	Filename string    `json:"-"`
	FilePath string    `json:"-"`
}

// Slice is one slicing job.
type Slice struct {
	ID             string            `json:"id"`
	Status         string            `json:"status"`
	Model          SliceModel        `json:"model"`
	Engine         SliceEngine       `json:"engine"`
	Preset         SlicePreset       `json:"preset"`
	Overrides      map[string]string `json:"overrides"`
	Scale          *float64          `json:"scale"` // nil when sliced as uploaded
	Orient         bool              `json:"orient"`
	Result         *SliceResult      `json:"result"`
	Error          *SliceError       `json:"error"`
	Price          *Price            `json:"price"`
	SettingsSource *string           `json:"settings_source"`
	PairedSlice    *PairedSlice      `json:"paired_slice"`
	Metadata       map[string]any    `json:"metadata"`
	CreatedAt      time.Time         `json:"created_at"`
	FinishedAt     *time.Time        `json:"finished_at"`
}

// Done reports whether the slice has finished, successfully or not.
func (s *Slice) Done() bool { return s.Status == StatusSucceeded || s.Status == StatusFailed }

type SliceModel struct {
	ID       string `json:"id"`
	Filename string `json:"filename"`
	Bytes    *int64 `json:"bytes"`
}

type SliceEngine struct {
	Release  string `json:"release"`
	Slicer   string `json:"slicer"`
	Version  string `json:"version"`
	Profiles string `json:"profiles"`
}

type SlicePreset struct {
	Printer  string  `json:"printer"`
	Process  string  `json:"process"`
	Filament string  `json:"filament"`
	Plate    *string `json:"plate"`
}

type SliceError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type PairedSlice struct {
	ID string `json:"id"`
}

type SliceResult struct {
	PrintTimeS  int64             `json:"print_time_s"`
	ModelTimeS  *int64            `json:"model_time_s"`
	SilentTimeS *int64            `json:"silent_time_s"`
	FilamentG   float64           `json:"filament_g"`
	FilamentMM  float64           `json:"filament_mm"`
	Support     SupportResult     `json:"support"`
	Plates      []PlateResult     `json:"plates"`
	Applied     map[string]string `json:"applied"`
}

type SupportResult struct {
	Enabled        bool     `json:"enabled"`
	Type           *string  `json:"type"`
	BuildPlateOnly *bool    `json:"build_plate_only"`
	FilamentG      *float64 `json:"filament_g"`
	PrintTimeS     *float64 `json:"print_time_s"`
}

type PlateResult struct {
	Index            int      `json:"index"`
	PrintTimeS       float64  `json:"print_time_s"`
	ModelTimeS       *float64 `json:"model_time_s"`
	SilentTimeS      *float64 `json:"silent_time_s"`
	FilamentG        float64  `json:"filament_g"`
	FilamentMM       float64  `json:"filament_mm"`
	SupportFilamentG *float64 `json:"support_filament_g"`
}

// Price comes from your pricing rules. Money is in minor units (cents), never floats.
type Price struct {
	Currency               string      `json:"currency"`
	TotalMinor             int64       `json:"total_minor"`
	Lines                  []PriceLine `json:"lines"`
	MinimumAdjustmentMinor int64       `json:"minimum_adjustment_minor"`
}

type PriceLine struct {
	Name        string `json:"name"`
	Basis       string `json:"basis"` // gram, hour, order or percent
	Amount      string `json:"amount"`
	AmountMinor int64  `json:"amount_minor"`
}

// SliceList is one page of slices.
type SliceList struct {
	Data       []Slice `json:"data"`
	NextCursor *string `json:"next_cursor"`
}

// ListParams selects a page. Nil or zero values use the API defaults.
type ListParams struct {
	Limit  int
	Cursor string
}

// Model is an uploaded model file.
type Model struct {
	ID        string      `json:"id"`
	Status    string      `json:"status"`
	Filename  string      `json:"filename"`
	Format    string      `json:"format"`
	Bytes     *int64      `json:"bytes"`
	SHA256    *string     `json:"sha256"`
	SourceURL *string     `json:"source_url"`
	Error     *ModelError `json:"error"`
	CreatedAt time.Time   `json:"created_at"`
	ExpiresAt *time.Time  `json:"expires_at"`
}

type ModelError struct {
	Code    string  `json:"code"`
	Message *string `json:"message"`
}

// Engine is one slicer release.
type Engine struct {
	ID         string         `json:"id"`
	Slicer     string         `json:"slicer"`
	Version    string         `json:"version"`
	Profiles   string         `json:"profiles"`
	Status     string         `json:"status"` // active, deprecated or retired
	Supports   EngineSupports `json:"supports"`
	ReleasedAt *time.Time     `json:"released_at"`
	// AppReleasedAt is when this app version came out. Releases sort by it, newest first.
	AppReleasedAt *time.Time `json:"app_released_at"`
	RetiresAt     *time.Time `json:"retires_at"`
	// Notes are the vendor's change notes for this release.
	Notes *string `json:"notes"`
}

type EngineSupports struct {
	Types []string `json:"types"`
}

type Printer struct {
	Name            string    `json:"name"`
	Vendor          string    `json:"vendor"`
	PrinterModel    *string   `json:"printer_model"`
	PlateTypes      *[]string `json:"plate_types"`
	DefaultProcess  *string   `json:"default_process"`
	DefaultFilament *string   `json:"default_filament"`
	Unsupported     *string   `json:"unsupported"`
}

type Process struct {
	Name   string `json:"name"`
	Vendor string `json:"vendor"`
}

type Filament struct {
	Name       string    `json:"name"`
	Vendor     string    `json:"vendor"`
	PlateTypes *[]string `json:"plate_types"`
	Density    *float64  `json:"density"`
}

// Preset is a preset you uploaded.
type Preset struct {
	ID            string          `json:"id"`
	Slicer        string          `json:"slicer"`
	Kind          string          `json:"kind"` // machine, process or filament
	Name          string          `json:"name"`
	Base          string          `json:"base"`
	Settings      map[string]any  `json:"settings"` // string or []string values
	Status        string          `json:"status"`   // validating, ready or failed
	Releases      []PresetRelease `json:"releases"`
	UsedInPricing []string        `json:"used_in_pricing"`
	CreatedAt     time.Time       `json:"created_at"`
}

type PresetRelease struct {
	EngineRelease string      `json:"engine_release"`
	Status        string      `json:"status"`
	Error         *SliceError `json:"error"`
	ValidatedAt   *time.Time  `json:"validated_at"`
}

// PresetCreateParams are the inputs to Presets.Create. Slicer is needed except for .ini files.
type PresetCreateParams struct {
	File     io.Reader
	Filename string
	FilePath string
	Slicer   string
}

// PricingRules are your saved pricing rules.
type PricingRules struct {
	Enabled   bool          `json:"enabled"`
	Currency  string        `json:"currency"`
	Minimum   string        `json:"minimum"`
	Lines     []PricingLine `json:"lines"`
	UpdatedAt time.Time     `json:"updated_at"`
}

type PricingLine struct {
	Name       string             `json:"name"`
	Basis      string             `json:"basis"`
	Amount     string             `json:"amount"`
	Variations []PricingVariation `json:"variations"`
}

// PricingVariation is a different amount for a line when a slice matches it; the first match wins.
// Kind is filament, machine or process (Slicer and Preset), supports (Value "on" or "off"),
// setting (Slicer, Key and Value) or metadata (Key and Value).
type PricingVariation struct {
	Kind         string  `json:"kind"`
	Slicer       string  `json:"slicer"`
	Amount       string  `json:"amount"`
	Preset       string  `json:"preset"`
	PresetID     *string `json:"preset_id"`
	PresetStatus *string `json:"preset_status"`
	Key          string  `json:"key"`
	Value        string  `json:"value"`
}

// PricingInput is the body of Pricing.Set. Amounts are decimal strings in major units.
type PricingInput struct {
	Enabled  bool               `json:"enabled"`
	Currency string             `json:"currency"`
	Minimum  string             `json:"minimum"`
	Lines    []PricingLineInput `json:"lines"`
}

type PricingLineInput struct {
	Name       string                  `json:"name"`
	Basis      string                  `json:"basis"`
	Amount     string                  `json:"amount"`
	Variations []PricingVariationInput `json:"variations"`
}

// PricingVariationInput sets one variation; fill the fields its Kind uses, as on PricingVariation.
type PricingVariationInput struct {
	Kind     string `json:"kind"`
	Slicer   string `json:"slicer,omitempty"`
	Amount   string `json:"amount"`
	Preset   string `json:"preset,omitempty"`
	PresetID string `json:"preset_id,omitempty"`
	Key      string `json:"key,omitempty"`
	Value    string `json:"value,omitempty"`
}

// Slicer is your org's setting for one slicer.
type Slicer struct {
	Slicer               string          `json:"slicer"`
	Mode                 string          `json:"mode"` // off, latest or pick
	EngineReleases       []string        `json:"engine_releases"`
	DefaultEngineRelease *string         `json:"default_engine_release"`
	Versions             []SlicerVersion `json:"versions"`
}

// SlicerVersion is one app version picked in mode "pick".
type SlicerVersion struct {
	AppVersion string `json:"app_version"`
	// Presets is "latest", or the preset version this app version stays on.
	Presets string `json:"presets"`
	// EngineRelease is the release it resolves to now, nil if none is available.
	EngineRelease *string `json:"engine_release"`
}

// SlicerUpdate is the body of Slicers.Update. Versions is needed for mode "pick".
type SlicerUpdate struct {
	Mode     string                `json:"mode"`
	Versions []SlicerVersionChoice `json:"versions,omitempty"`
}

// SlicerVersionChoice picks one app version. Presets is "latest" (the default when empty) or a preset version.
type SlicerVersionChoice struct {
	AppVersion string `json:"app_version"`
	Presets    string `json:"presets,omitempty"`
}

var errNoModel = errors.New("superslice: give the model as File, FilePath or Model")
