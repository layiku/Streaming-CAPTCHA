package main

import (
	"os"
	"testing"

	"github.com/lsdc/lsdc/internal/encoder"
	"github.com/lsdc/lsdc/internal/pool"
)

// requireFFmpeg skips the test if ffmpeg is not installed.
func requireFFmpeg(t *testing.T) {
	t.Helper()
	if !encoder.Available() {
		t.Skip("ffmpeg not found in PATH — skipping producer test")
	}
}

// TestPipelinedProducer_Output verifies that generate() produces valid pool
// files that can be loaded by pool.Load.
func TestPipelinedProducer_Output(t *testing.T) {
	requireFFmpeg(t)

	outDir := t.TempDir()
	const frames = 30

	if err := generate(outDir, frames, 0); err != nil {
		t.Fatalf("generate: %v", err)
	}

	// Verify files exist.
	for _, name := range []string{"pool.h264", "pool.idx"} {
		info, err := os.Stat(outDir + "/" + name)
		if err != nil {
			t.Fatalf("missing output file %s: %v", name, err)
		}
		if info.Size() == 0 {
			t.Errorf("%s is empty", name)
		}
	}

	// pool.Load validates CRC32 on every record — use it as the correctness gate.
	p, err := pool.Load(outDir)
	if err != nil {
		t.Fatalf("pool.Load: %v", err)
	}
	if p.FrameCount() != frames {
		t.Errorf("FrameCount = %d, want %d", p.FrameCount(), frames)
	}
}

// TestPipelinedProducer_DeterministicSeed verifies that the same seed produces
// identical pool.h264 output on two consecutive runs.
func TestPipelinedProducer_DeterministicSeed(t *testing.T) {
	requireFFmpeg(t)

	const (
		frames = 20
		seed   = uint64(42)
	)

	dir1 := t.TempDir()
	dir2 := t.TempDir()

	if err := generate(dir1, frames, seed); err != nil {
		t.Fatalf("generate run 1: %v", err)
	}
	if err := generate(dir2, frames, seed); err != nil {
		t.Fatalf("generate run 2: %v", err)
	}

	b1, err := os.ReadFile(dir1 + "/pool.h264")
	if err != nil {
		t.Fatal(err)
	}
	b2, err := os.ReadFile(dir2 + "/pool.h264")
	if err != nil {
		t.Fatal(err)
	}
	if len(b1) != len(b2) {
		t.Fatalf("pool.h264 size mismatch: run1=%d bytes, run2=%d bytes", len(b1), len(b2))
	}
	for i := range b1 {
		if b1[i] != b2[i] {
			t.Fatalf("pool.h264 differs at byte %d", i)
		}
	}
}
