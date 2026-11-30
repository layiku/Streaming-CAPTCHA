package encoder

import (
	"testing"
)

func TestAvailable(t *testing.T) {
	if !Available() {
		t.Skip("ffmpeg not found — skipping encoder tests")
	}
}

// TestEncodeFrames_Single encodes one 4×4 RGBA frame and verifies the output
// is non-empty and begins with an Annex-B start code.
func TestEncodeFrames_Single(t *testing.T) {
	if !Available() {
		t.Skip("ffmpeg not found")
	}

	// 4×4 solid red RGBA frame.
	frame := make([]byte, 4*4*4)
	for i := 0; i < len(frame); i += 4 {
		frame[i] = 255   // R
		frame[i+1] = 0   // G
		frame[i+2] = 0   // B
		frame[i+3] = 255 // A
	}

	nalus, err := EncodeFrames([][]byte{frame}, 4, 4, 10)
	if err != nil {
		t.Fatalf("EncodeFrames: %v", err)
	}
	if len(nalus) != 1 {
		t.Fatalf("got %d NALUs, want 1", len(nalus))
	}
	nalu := nalus[0]
	if len(nalu) < 5 {
		t.Fatalf("NALU too short: %d bytes", len(nalu))
	}
	// Must start with a 3- or 4-byte Annex-B start code.
	has4 := nalu[0] == 0 && nalu[1] == 0 && nalu[2] == 0 && nalu[3] == 1
	has3 := nalu[0] == 0 && nalu[1] == 0 && nalu[2] == 1
	if !has4 && !has3 {
		t.Fatalf("NALU does not start with Annex-B start code: %02x %02x %02x %02x",
			nalu[0], nalu[1], nalu[2], nalu[3])
	}
}

// TestEncodeFrames_Multiple encodes 3 frames and verifies one output per input.
func TestEncodeFrames_Multiple(t *testing.T) {
	if !Available() {
		t.Skip("ffmpeg not found")
	}

	const n = 3
	frames := make([][]byte, n)
	for i := range frames {
		f := make([]byte, 8*8*4)
		for j := 0; j < len(f); j += 4 {
			f[j] = uint8(i * 80)
			f[j+3] = 255
		}
		frames[i] = f
	}

	nalus, err := EncodeFrames(frames, 8, 8, 10)
	if err != nil {
		t.Fatalf("EncodeFrames: %v", err)
	}
	if len(nalus) != n {
		t.Fatalf("got %d NALUs, want %d", len(nalus), n)
	}
	for i, nalu := range nalus {
		if len(nalu) == 0 {
			t.Errorf("NALU %d is empty", i)
		}
	}
}

// TestSplitAnnexB_Empty verifies that empty input returns an error.
func TestSplitAnnexB_Empty(t *testing.T) {
	_, err := SplitAnnexB([]byte{})
	if err == nil {
		t.Fatal("expected error for empty input")
	}
}

// TestEncodeFrames_Empty verifies that encoding zero frames returns nil, nil.
func TestEncodeFrames_Empty(t *testing.T) {
	if !Available() {
		t.Skip("ffmpeg not found")
	}
	nalus, err := EncodeFrames(nil, 320, 240, 10)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if nalus != nil {
		t.Fatalf("expected nil nalus for empty input")
	}
}
