package superslice

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

// Runs only when SUPERSLICE_API_KEY and SUPERSLICE_BASE_URL are set.
// SUPERSLICE_CUBE overrides the path of the test model (default testdata/cube.stl).
func TestLive(t *testing.T) {
	key, base := os.Getenv("SUPERSLICE_API_KEY"), os.Getenv("SUPERSLICE_BASE_URL")
	if key == "" || base == "" {
		t.Skip("SUPERSLICE_API_KEY and SUPERSLICE_BASE_URL not set")
	}
	ctx := context.Background()
	c := NewClient(WithAPIKey(key), WithBaseURL(base))

	engines, err := c.Engines.List(ctx)
	if err != nil || len(engines) == 0 {
		t.Fatalf("engines: %v (%d)", err, len(engines))
	}
	var release string
	for _, e := range engines {
		if e.Slicer == SlicerBambuStudio && e.Status == "active" {
			release = e.ID
			break
		}
	}
	if release == "" {
		t.Fatal("no active bambu-studio release")
	}
	printers, err := c.Engines.Printers(ctx, release)
	if err != nil || len(printers) == 0 {
		t.Fatalf("printers for %s: %v (%d)", release, err, len(printers))
	}
	t.Logf("release %s, %d printers", release, len(printers))

	if sl, err := c.Slicers.List(ctx); err != nil || len(sl) == 0 {
		t.Fatalf("slicers: %v", err)
	}
	if _, err := c.Slices.List(ctx, &ListParams{Limit: 5}); err != nil {
		t.Fatalf("list slices: %v", err)
	}

	_, err = c.Slices.Get(ctx, "job_does_not_exist")
	var nf *NotFoundError
	if !errors.As(err, &nf) {
		t.Fatalf("want NotFoundError, got %T %v", err, err)
	}

	// Pick the first printer that has a default process and filament.
	var pr *Printer
	for i := range printers {
		if printers[i].DefaultProcess != nil && printers[i].DefaultFilament != nil && printers[i].Unsupported == nil {
			pr = &printers[i]
			break
		}
	}
	if pr == nil {
		t.Fatal("no printer with defaults")
	}
	p := &SliceParams{
		Slicer:  SlicerBambuStudio, // no EngineRelease: the org default applies; the first active release may be disallowed for the org
		Printer: PresetName(pr.Name), Process: PresetName(*pr.DefaultProcess), Filament: PresetName(*pr.DefaultFilament),
	}
	if pr.PlateTypes != nil && len(*pr.PlateTypes) > 0 {
		p.PlateType = (*pr.PlateTypes)[0]
	}
	p.FilePath = os.Getenv("SUPERSLICE_CUBE")
	if p.FilePath == "" {
		p.FilePath = "testdata/cube.stl"
	}
	key1 := "go-smoke-" + strings.ReplaceAll(t.Name(), "/", "-")
	s, err := c.Slices.Create(ctx, p, WithIdempotencyKey(key1))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := c.Slices.Get(ctx, s.ID)
	if err != nil || got.ID != s.ID {
		t.Fatalf("get created slice: %v", err)
	}
	t.Logf("slice %s status %s", got.ID, got.Status)
}
