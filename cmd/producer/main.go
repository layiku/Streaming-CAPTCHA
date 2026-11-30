// Command producer generates an LSDC NALU pool: a .h264 file plus a .idx
// index file.  It renders 320×240 RGBA frames with 3D Perlin noise, encodes
// them to H.264 via ffmpeg, and writes one IndexRecord per frame.
//
// Render and encode are pipelined: a goroutine renders frames into a bounded
// channel while the main goroutine streams the pixels to ffmpeg stdin
// concurrently.  Peak RAM is bounded to renderBufSize frames of raw pixels
// (~9 MB) plus the encoded H.264 output, instead of holding all rendered
// frames in memory before encoding begins.
//
// Usage:
//
//	producer --frames 360 --out /tmp/my-pool [--seed 0]
package main

import (
	"bytes"
	"flag"
	"fmt"
	"hash/crc32"
	"log"
	"os"
	"path/filepath"

	"github.com/lsdc/lsdc/internal/encoder"
	"github.com/lsdc/lsdc/internal/pool"
	"github.com/lsdc/lsdc/internal/renderer"
)

// renderBufSize is the number of rendered frames buffered ahead of the encoder.
// 32 frames × 320×240×4 bytes ≈ 9 MB lookahead.
const renderBufSize = 32

type renderedFrame struct {
	index      uint32
	pixels     []byte
	deltaL     float32
	pulseAngle uint32
}

func main() {
	frames := flag.Int("frames", 360, "number of frames to generate")
	out := flag.String("out", "", "output directory for pool.h264 and pool.idx (required)")
	seed := flag.Uint64("seed", 0, "Perlin noise seed (0 = default)")
	flag.Parse()

	if *out == "" {
		fmt.Fprintln(os.Stderr, "producer: --out is required")
		flag.Usage()
		os.Exit(1)
	}
	if *frames <= 0 {
		fmt.Fprintln(os.Stderr, "producer: --frames must be > 0")
		os.Exit(1)
	}
	if !encoder.Available() {
		fmt.Fprintln(os.Stderr, "producer: ffmpeg not found in PATH — install ffmpeg first")
		os.Exit(1)
	}

	if err := generate(*out, uint32(*frames), *seed); err != nil {
		log.Fatalf("producer: %v", err)
	}
}

// generate renders n frames with the given seed and writes pool.h264 and
// pool.idx into outDir.  It is extracted from main so tests can call it
// directly without exec.
func generate(outDir string, n uint32, seed uint64) error {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", outDir, err)
	}

	log.Printf("producer: rendering %d frames (seed=%d) [pipelined]…", n, seed)

	records := make([]pool.IndexRecord, n)

	// -----------------------------------------------------------------------
	// Start ffmpeg. Stdout accumulates Annex-B output; we split it after Wait.
	// -----------------------------------------------------------------------
	var h264Buf bytes.Buffer
	stdin, cmd, err := encoder.EncodeStream(renderer.Width, renderer.Height, 10, &h264Buf)
	if err != nil {
		return fmt.Errorf("start encoder: %w", err)
	}

	// -----------------------------------------------------------------------
	// Render goroutine: produces frames into a bounded channel.
	// Runs concurrently with the encoder write loop below.
	// -----------------------------------------------------------------------
	renderCh := make(chan renderedFrame, renderBufSize)
	go func() {
		defer close(renderCh)
		for i := uint32(0); i < n; i++ {
			pixels, deltaL, angle := renderer.Frame(i, seed, n)
			renderCh <- renderedFrame{i, pixels, deltaL, angle}
			if i > 0 && i%100 == 0 {
				log.Printf("producer: rendered %d/%d frames", i, n)
			}
		}
	}()

	// -----------------------------------------------------------------------
	// Encoder write loop: drains the render channel and pipes pixels to ffmpeg.
	// -----------------------------------------------------------------------
	for rf := range renderCh {
		records[rf.index].LuminanceDelta = rf.deltaL
		records[rf.index].Reserved = rf.pulseAngle
		if _, err := stdin.Write(rf.pixels); err != nil {
			_ = stdin.Close()
			_ = cmd.Process.Kill()
			return fmt.Errorf("write frame %d to encoder: %w", rf.index, err)
		}
	}
	if err := stdin.Close(); err != nil {
		return fmt.Errorf("close encoder stdin: %w", err)
	}

	log.Printf("producer: all frames rendered, waiting for encoder…")
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("ffmpeg: %w", err)
	}

	// -----------------------------------------------------------------------
	// Split encoded output into per-frame NALUs and build the index.
	// -----------------------------------------------------------------------
	nalus, err := encoder.SplitAnnexB(h264Buf.Bytes())
	if err != nil {
		return fmt.Errorf("split: %w", err)
	}
	if len(nalus) != int(n) {
		return fmt.Errorf("expected %d NALUs from encoder, got %d", n, len(nalus))
	}
	log.Printf("producer: encoded %d NALUs, writing pool…", n)

	// -----------------------------------------------------------------------
	// Compute byte offsets and CRC32 for each NALU, then write pool files.
	// -----------------------------------------------------------------------
	h264Path := filepath.Join(outDir, "pool.h264")
	idxPath := filepath.Join(outDir, "pool.idx")

	var offset uint64
	for i, nalu := range nalus {
		records[i].ByteOffset = offset
		records[i].NaluLength = uint32(len(nalu))
		records[i].CRC32 = crc32.ChecksumIEEE(nalu)
		offset += uint64(len(nalu))
	}

	if err := os.WriteFile(h264Path, h264Buf.Bytes(), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", h264Path, err)
	}

	idxFile, err := os.Create(idxPath)
	if err != nil {
		return fmt.Errorf("create %s: %w", idxPath, err)
	}
	if err := pool.WriteIndex(idxFile, records); err != nil {
		_ = idxFile.Close()
		return fmt.Errorf("write index: %w", err)
	}
	if err := idxFile.Close(); err != nil {
		return fmt.Errorf("close index: %w", err)
	}

	log.Printf("producer: done — %s (%d bytes), %s (%d bytes)",
		h264Path, h264Buf.Len(),
		idxPath, int(n)*24)
	return nil
}
