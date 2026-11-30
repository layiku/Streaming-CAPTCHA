package pool

import (
	"errors"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"syscall"
)

// Sentinel errors.
var (
	ErrCRCMismatch     = errors.New("pool: CRC32 mismatch")
	ErrFrameOutOfRange = errors.New("pool: frame index out of range")
	ErrNoPoolFiles     = errors.New("pool: no .h264/.idx pair found in directory")
)

// NaluPool provides zero-copy random-access reads of NAL units from a
// memory-mapped .h264 file. The paired .idx file supplies byte offsets,
// lengths, and CRC32 checksums.
type NaluPool struct {
	data    []byte        // mmap region of the .h264 file (nil for empty pool)
	records []IndexRecord // decoded .idx records; len == frame count
	dir     string        // source directory (for diagnostics)
}

// Load opens and mmaps the first .h264/.idx pair found in dir.
// All CRC32 checksums are verified on load.
func Load(dir string) (*NaluPool, error) {
	matches, err := filepath.Glob(filepath.Join(dir, "*.h264"))
	if err != nil || len(matches) == 0 {
		return nil, fmt.Errorf("%w: %s", ErrNoPoolFiles, dir)
	}

	h264Path := matches[0]
	idxPath := h264Path[:len(h264Path)-len(".h264")] + ".idx"

	// --- load index ---
	idxFile, err := os.Open(idxPath)
	if err != nil {
		return nil, fmt.Errorf("pool: open idx %q: %w", idxPath, err)
	}
	defer idxFile.Close()

	idxStat, err := idxFile.Stat()
	if err != nil {
		return nil, fmt.Errorf("pool: stat idx: %w", err)
	}
	frameCount := int(idxStat.Size() / 24)

	records, err := ReadIndex(idxFile, frameCount)
	if err != nil {
		return nil, fmt.Errorf("pool: read idx: %w", err)
	}

	// --- mmap .h264 ---
	h264File, err := os.Open(h264Path)
	if err != nil {
		return nil, fmt.Errorf("pool: open h264 %q: %w", h264Path, err)
	}
	defer h264File.Close()

	h264Stat, err := h264File.Stat()
	if err != nil {
		return nil, fmt.Errorf("pool: stat h264: %w", err)
	}

	var data []byte
	if h264Stat.Size() > 0 {
		data, err = syscall.Mmap(
			int(h264File.Fd()), 0, int(h264Stat.Size()),
			syscall.PROT_READ, syscall.MAP_SHARED,
		)
		if err != nil {
			return nil, fmt.Errorf("pool: mmap: %w", err)
		}
	}

	// --- verify all CRC32s on load ---
	for i, rec := range records {
		end := rec.ByteOffset + uint64(rec.NaluLength)
		if end > uint64(len(data)) {
			if len(data) > 0 {
				syscall.Munmap(data) //nolint:errcheck
			}
			return nil, fmt.Errorf("pool: record %d: offset %d+%d out of bounds (%d bytes)",
				i, rec.ByteOffset, rec.NaluLength, len(data))
		}
		got := crc32.ChecksumIEEE(data[rec.ByteOffset:end])
		if got != rec.CRC32 {
			syscall.Munmap(data) //nolint:errcheck
			return nil, fmt.Errorf("pool: record %d: %w (want %08x got %08x)",
				i, ErrCRCMismatch, rec.CRC32, got)
		}
	}

	return &NaluPool{data: data, records: records, dir: dir}, nil
}

// Read returns a zero-copy sub-slice of the mmap region for frameIndex.
// The slice is valid only while the pool is open (until Close is called).
// Returns ErrCRCMismatch if the in-memory checksum no longer matches.
func (p *NaluPool) Read(frameIndex uint32) ([]byte, error) {
	if int(frameIndex) >= len(p.records) {
		return nil, ErrFrameOutOfRange
	}
	rec := p.records[frameIndex]
	end := rec.ByteOffset + uint64(rec.NaluLength)
	nalu := p.data[rec.ByteOffset:end]

	// Re-verify CRC on each read (defence in depth against mmap corruption).
	if got := crc32.ChecksumIEEE(nalu); got != rec.CRC32 {
		return nil, ErrCRCMismatch
	}
	return nalu, nil
}

// FrameCount returns the total number of frames in this pool.
func (p *NaluPool) FrameCount() uint32 { return uint32(len(p.records)) }

// LuminanceDelta returns the CIELAB DeltaL* stored for frameIndex.
func (p *NaluPool) LuminanceDelta(frameIndex uint32) (float32, error) {
	if int(frameIndex) >= len(p.records) {
		return 0, ErrFrameOutOfRange
	}
	return p.records[frameIndex].LuminanceDelta, nil
}

// FrameInfo returns the luminance delta and pulse angle (Reserved field) for
// frameIndex.  Satisfies the validator.PoolReader.FrameInfo interface.
func (p *NaluPool) FrameInfo(frameIndex uint32) (luminanceDelta float32, pulseAngle uint32, err error) {
	if int(frameIndex) >= len(p.records) {
		return 0, 0, ErrFrameOutOfRange
	}
	r := p.records[frameIndex]
	return r.LuminanceDelta, r.Reserved, nil
}

// Close releases the mmap region.
func (p *NaluPool) Close() error {
	if len(p.data) == 0 {
		return nil
	}
	return syscall.Munmap(p.data)
}
