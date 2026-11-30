package pool

import (
	"errors"
	"hash/crc32"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

// makeTestPool creates a temporary pool directory containing one .h264 and
// one .idx file whose records are derived from nalus. CRC32 fields are
// computed from the actual NALU bytes.
func makeTestPool(t *testing.T, nalus [][]byte) string {
	t.Helper()
	dir := t.TempDir()

	h264Path := filepath.Join(dir, "pool.h264")
	idxPath := filepath.Join(dir, "pool.idx")

	h264F, err := os.Create(h264Path)
	if err != nil {
		t.Fatal(err)
	}
	idxF, err := os.Create(idxPath)
	if err != nil {
		t.Fatal(err)
	}
	defer h264F.Close()
	defer idxF.Close()

	var offset uint64
	records := make([]IndexRecord, len(nalus))
	for i, nalu := range nalus {
		records[i] = IndexRecord{
			ByteOffset: offset,
			NaluLength: uint32(len(nalu)),
			CRC32:      crc32.ChecksumIEEE(nalu),
		}
		if _, err := h264F.Write(nalu); err != nil {
			t.Fatal(err)
		}
		offset += uint64(len(nalu))
	}

	if err := WriteIndex(idxF, records); err != nil {
		t.Fatal(err)
	}
	return dir
}

func testNALUs() [][]byte {
	return [][]byte{
		{0x00, 0x00, 0x00, 0x01, 0x65, 0xAA, 0xBB, 0xCC},
		{0x00, 0x00, 0x00, 0x01, 0x41, 0x11, 0x22, 0x33},
		{0x00, 0x00, 0x00, 0x01, 0x41, 0xFF, 0xEE, 0xDD},
	}
}

// waitEpoch spins (with gosched) until hc.CurrentEpoch() == want or times out.
func waitEpoch(t *testing.T, hc *HotColdPool, want uint64) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if hc.CurrentEpoch() == want {
			return
		}
		runtime.Gosched()
	}
	t.Fatalf("timed out waiting for epoch %d (current=%d)", want, hc.CurrentEpoch())
}

// ---- IndexRecord ------------------------------------------------------------

func TestIndexRecord_WriteRead(t *testing.T) {
	in := []IndexRecord{
		{ByteOffset: 0, NaluLength: 8, LuminanceDelta: 15.5, CRC32: 0xDEADBEEF},
		{ByteOffset: 8, NaluLength: 16, LuminanceDelta: -3.0, CRC32: 0xCAFEBABE},
	}

	var buf [48]byte
	bw := byteWriter(buf[:])
	if err := WriteIndex(&bw, in); err != nil {
		t.Fatal(err)
	}

	br := byteReader(buf[:])
	out, err := ReadIndex(&br, len(in))
	if err != nil {
		t.Fatal(err)
	}

	for i := range in {
		if in[i] != out[i] {
			t.Errorf("record %d: got %+v, want %+v", i, out[i], in[i])
		}
	}
}

func TestIndexRecord_RoundTrip_LuminanceDelta(t *testing.T) {
	want := float32(-42.75)
	in := []IndexRecord{{LuminanceDelta: want}}
	var buf [24]byte
	bw := byteWriter(buf[:])
	WriteIndex(&bw, in)             //nolint:errcheck
	br := byteReader(buf[:])
	out, _ := ReadIndex(&br, 1)
	if out[0].LuminanceDelta != want {
		t.Errorf("LuminanceDelta: got %v, want %v", out[0].LuminanceDelta, want)
	}
}

// ---- NaluPool ---------------------------------------------------------------

func TestNaluPool_Load(t *testing.T) {
	p, err := Load(makeTestPool(t, testNALUs()))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	defer p.Close()

	if p.FrameCount() != 3 {
		t.Errorf("FrameCount: got %d, want 3", p.FrameCount())
	}
}

func TestNaluPool_Read(t *testing.T) {
	nalus := testNALUs()
	p, err := Load(makeTestPool(t, nalus))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	for i, want := range nalus {
		got, err := p.Read(uint32(i))
		if err != nil {
			t.Errorf("Read(%d): %v", i, err)
			continue
		}
		if string(got) != string(want) {
			t.Errorf("Read(%d): got %v, want %v", i, got, want)
		}
	}
}

func TestNaluPool_Read_OutOfRange(t *testing.T) {
	p, err := Load(makeTestPool(t, testNALUs()))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	_, err = p.Read(99)
	if !errors.Is(err, ErrFrameOutOfRange) {
		t.Errorf("expected ErrFrameOutOfRange, got %v", err)
	}
}

func TestNaluPool_Load_CRCMismatch(t *testing.T) {
	dir := t.TempDir()
	nalu := []byte{0x00, 0x00, 0x00, 0x01, 0x65, 0xAA}
	os.WriteFile(filepath.Join(dir, "pool.h264"), nalu, 0o644) //nolint:errcheck

	bad := []IndexRecord{{ByteOffset: 0, NaluLength: uint32(len(nalu)), CRC32: 0xBADC0DE0}}
	f, _ := os.Create(filepath.Join(dir, "pool.idx"))
	WriteIndex(f, bad) //nolint:errcheck
	f.Close()

	_, err := Load(dir)
	if !errors.Is(err, ErrCRCMismatch) {
		t.Errorf("expected ErrCRCMismatch, got %v", err)
	}
}

func TestNaluPool_Load_NoFiles(t *testing.T) {
	_, err := Load(t.TempDir())
	if !errors.Is(err, ErrNoPoolFiles) {
		t.Errorf("expected ErrNoPoolFiles, got %v", err)
	}
}

func TestNaluPool_LuminanceDelta(t *testing.T) {
	dir := t.TempDir()
	nalu := []byte{0x00, 0x00, 0x00, 0x01, 0x41}
	os.WriteFile(filepath.Join(dir, "pool.h264"), nalu, 0o644) //nolint:errcheck
	rec := []IndexRecord{{
		ByteOffset:     0,
		NaluLength:     uint32(len(nalu)),
		LuminanceDelta: 42.5,
		CRC32:          crc32.ChecksumIEEE(nalu),
	}}
	f, _ := os.Create(filepath.Join(dir, "pool.idx"))
	WriteIndex(f, rec) //nolint:errcheck
	f.Close()

	p, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	ld, err := p.LuminanceDelta(0)
	if err != nil {
		t.Fatal(err)
	}
	if ld != 42.5 {
		t.Errorf("LuminanceDelta: got %v, want 42.5", ld)
	}
}

// ---- HotColdPool ------------------------------------------------------------

func TestHotColdPool_Acquire(t *testing.T) {
	p, _ := Load(makeTestPool(t, testNALUs()))
	hc := NewHotColdPool(p)
	defer hc.Close()

	pool, release := hc.Acquire()
	if pool == nil {
		t.Fatal("Acquire returned nil pool")
	}
	nalu, err := pool.Read(0)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(nalu) == 0 {
		t.Error("Read returned empty NALU")
	}
	release()
}

func TestHotColdPool_EpochStartsAtZero(t *testing.T) {
	p, _ := Load(makeTestPool(t, testNALUs()))
	hc := NewHotColdPool(p)
	defer hc.Close()

	if hc.CurrentEpoch() != 0 {
		t.Errorf("initial epoch: want 0, got %d", hc.CurrentEpoch())
	}
}

func TestHotColdPool_Swap(t *testing.T) {
	dir1 := makeTestPool(t, testNALUs())
	dir2 := makeTestPool(t, [][]byte{
		{0x00, 0x00, 0x00, 0x01, 0x67, 0x01, 0x02, 0x03, 0x04},
	})

	p1, _ := Load(dir1)
	hc := NewHotColdPool(p1)
	defer hc.Close()

	if err := hc.RequestSwap(dir2); err != nil {
		t.Fatalf("RequestSwap: %v", err)
	}

	waitEpoch(t, hc, 1)

	pool, release := hc.Acquire()
	defer release()
	if pool.FrameCount() != 1 {
		t.Errorf("frame count after swap: want 1, got %d", pool.FrameCount())
	}
}

func TestHotColdPool_SwapBadPath(t *testing.T) {
	p, _ := Load(makeTestPool(t, testNALUs()))
	hc := NewHotColdPool(p)
	defer hc.Close()

	// Swap to a non-existent directory — epoch should stay 0.
	hc.RequestSwap("/nonexistent/path") //nolint:errcheck
	time.Sleep(100 * time.Millisecond)
	if hc.CurrentEpoch() != 0 {
		t.Errorf("epoch should stay 0 on failed swap, got %d", hc.CurrentEpoch())
	}
}

func TestHotColdPool_RequestSwap_Busy(t *testing.T) {
	p, _ := Load(makeTestPool(t, testNALUs()))
	hc := NewHotColdPool(p)
	defer hc.Close()

	// Fill the buffered channel.
	hc.swapCh <- "/some/path"
	err := hc.RequestSwap("/another/path")
	if err == nil {
		t.Error("expected error when swap channel is full")
	}
	<-hc.swapCh // drain so Close() doesn't deadlock
}

// TestHotColdPool_Race exercises concurrent readers + swaps with -race.
func TestHotColdPool_Race(t *testing.T) {
	dir1 := makeTestPool(t, testNALUs())
	dir2 := makeTestPool(t, testNALUs())

	p1, _ := Load(dir1)
	hc := NewHotColdPool(p1)
	defer hc.Close()

	var wg sync.WaitGroup
	stop := make(chan struct{})

	// 8 concurrent readers
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					pool, release := hc.Acquire()
					pool.Read(0) //nolint:errcheck
					release()
					runtime.Gosched()
				}
			}
		}()
	}

	// trigger 3 swaps alternating between dir1 and dir2
	wg.Add(1)
	go func() {
		defer wg.Done()
		dirs := []string{dir2, dir1, dir2}
		for i, d := range dirs {
			hc.RequestSwap(d) //nolint:errcheck
			waitEpoch(t, hc, uint64(i+1))
		}
	}()

	time.Sleep(200 * time.Millisecond)
	close(stop)
	wg.Wait()
}

// ---- helpers ----------------------------------------------------------------

type byteWriter []byte

func (b *byteWriter) Write(p []byte) (int, error) {
	copy(*b, p)
	*b = (*b)[len(p):]
	return len(p), nil
}

type byteReader []byte

func (b *byteReader) Read(p []byte) (int, error) {
	n := copy(p, *b)
	*b = (*b)[n:]
	return n, nil
}
