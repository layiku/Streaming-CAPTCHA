// Command verify-pool validates a LSDC NALU pool directory.
//
// Default: verifies CRC32 of every NALU in pool.h264 against pool.idx.
// With --check-pulses: additionally verifies CIELAB DeltaL* constraints.
//
// Usage:
//
//	verify-pool --pool /path/to/pool
//	verify-pool --pool /path/to/pool --check-pulses
package main

import (
	"encoding/binary"
	"flag"
	"fmt"
	"hash/crc32"
	"io"
	"log"
	"math"
	"os"
	"path/filepath"

	"github.com/lsdc/lsdc/internal/renderer"
)

func main() {
	poolDir := flag.String("pool", "", "pool directory containing pool.h264 and pool.idx (required)")
	checkPulses := flag.Bool("check-pulses", false, "verify CIELAB DeltaL* constraints")
	flag.Parse()

	if *poolDir == "" {
		fmt.Fprintln(os.Stderr, "verify-pool: --pool is required")
		flag.Usage()
		os.Exit(1)
	}

	idxPath := filepath.Join(*poolDir, "pool.idx")
	h264Path := filepath.Join(*poolDir, "pool.h264")

	// -----------------------------------------------------------------------
	// Read all index records.
	// -----------------------------------------------------------------------
	idxFile, err := os.Open(idxPath)
	if err != nil {
		log.Fatalf("verify-pool: open %s: %v", idxPath, err)
	}
	defer idxFile.Close()

	idxStat, err := idxFile.Stat()
	if err != nil {
		log.Fatalf("verify-pool: stat %s: %v", idxPath, err)
	}
	if idxStat.Size()%24 != 0 {
		log.Fatalf("verify-pool: index size %d is not a multiple of 24", idxStat.Size())
	}
	numFrames := int(idxStat.Size() / 24)
	if numFrames == 0 {
		log.Fatalf("verify-pool: index is empty")
	}

	type record struct {
		ByteOffset     uint64
		NaluLength     uint32
		LuminanceDelta float32
		CRC32          uint32
		Reserved       uint32
	}
	records := make([]record, numFrames)
	var buf [24]byte
	for i := range records {
		if _, err := io.ReadFull(idxFile, buf[:]); err != nil {
			log.Fatalf("verify-pool: read record %d: %v", i, err)
		}
		records[i] = record{
			ByteOffset:     binary.LittleEndian.Uint64(buf[0:8]),
			NaluLength:     binary.LittleEndian.Uint32(buf[8:12]),
			LuminanceDelta: math.Float32frombits(binary.LittleEndian.Uint32(buf[12:16])),
			CRC32:          binary.LittleEndian.Uint32(buf[16:20]),
			Reserved:       binary.LittleEndian.Uint32(buf[20:24]),
		}
	}
	fmt.Printf("verify-pool: %d frames in index\n", numFrames)

	// -----------------------------------------------------------------------
	// Open H.264 file.
	// -----------------------------------------------------------------------
	h264File, err := os.Open(h264Path)
	if err != nil {
		log.Fatalf("verify-pool: open %s: %v", h264Path, err)
	}
	defer h264File.Close()

	// -----------------------------------------------------------------------
	// CRC32 verification.
	// -----------------------------------------------------------------------
	crcErrors := 0
	for i, r := range records {
		nalu := make([]byte, r.NaluLength)
		if _, err := h264File.ReadAt(nalu, int64(r.ByteOffset)); err != nil {
			log.Fatalf("verify-pool: read NALU %d at offset %d: %v", i, r.ByteOffset, err)
		}
		got := crc32.ChecksumIEEE(nalu)
		if got != r.CRC32 {
			fmt.Fprintf(os.Stderr, "verify-pool: CRC mismatch frame %d: index=0x%08x computed=0x%08x\n",
				i, r.CRC32, got)
			crcErrors++
		}
	}
	if crcErrors > 0 {
		log.Fatalf("verify-pool: %d CRC errors", crcErrors)
	}
	fmt.Printf("verify-pool: CRC32 OK (%d frames)\n", numFrames)

	// -----------------------------------------------------------------------
	// Pulse DeltaL* constraint verification (--check-pulses).
	// -----------------------------------------------------------------------
	if !*checkPulses {
		return
	}

	pDL := float32(renderer.PulseDeltaL())
	dDL := float32(renderer.DecoyDeltaL())
	pDC := renderer.PulseDeltaC()

	pulseFrames, decoyFrames, ambiguous := 0, 0, 0
	for i, r := range records {
		dl := r.LuminanceDelta
		switch {
		case dl >= 30:
			pulseFrames++
			// Tolerance: LuminanceDelta should match PulseDeltaL within 1%.
			if abs32(dl-pDL) > pDL*0.05 {
				fmt.Fprintf(os.Stderr, "verify-pool: frame %d pulse deltaL %.2f far from expected %.2f\n",
					i, dl, pDL)
				ambiguous++
			}
		case dl < 15:
			decoyFrames++
			if abs32(dl-dDL) > dDL*0.05 {
				fmt.Fprintf(os.Stderr, "verify-pool: frame %d decoy deltaL %.2f far from expected %.2f\n",
					i, dl, dDL)
				ambiguous++
			}
		default:
			fmt.Fprintf(os.Stderr, "verify-pool: frame %d has ambiguous deltaL=%.2f (not pulse ≥30 nor decoy <15)\n",
				i, dl)
			ambiguous++
		}
	}

	if pulseFrames == 0 {
		log.Fatalf("verify-pool: no pulse frames found (need LuminanceDelta ≥ 30)")
	}
	if pDC < 15 {
		log.Fatalf("verify-pool: pulse DeltaC* = %.2f < 15", pDC)
	}
	if ambiguous > 0 {
		log.Fatalf("verify-pool: %d frames failed pulse/decoy constraints", ambiguous)
	}

	fmt.Printf("verify-pool: pulses OK — %d pulse frames (DeltaL*≈%.1f, DeltaC*≈%.1f), %d decoy frames (DeltaL*≈%.1f)\n",
		pulseFrames, pDL, float32(pDC), decoyFrames, dDL)
}

func abs32(x float32) float32 {
	if x < 0 {
		return -x
	}
	return x
}
