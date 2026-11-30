package pool

import (
	"fmt"
	"sync"
	"sync/atomic"
)

// HotColdPool manages two NaluPool instances (hot and cold) and provides
// an atomic swap so in-flight sessions are never interrupted.
//
// Concurrency model:
//   - Readers call Acquire() which takes an RLock and returns the hot pool
//     plus a release func. Readers MUST call release after consuming their NALU.
//   - The swapper goroutine calls doSwap() which takes the write lock, replaces
//     the hot pointer, increments the epoch, then releases the lock.
//   - Because RWMutex.Lock() waits for all current RLock holders to drain, the
//     old mmap is guaranteed to have no readers when it is closed (munmapped).
type HotColdPool struct {
	mu    sync.RWMutex
	hot   *NaluPool
	epoch atomic.Uint64

	swapCh chan string
	done   chan struct{}
	wg     sync.WaitGroup
}

// NewHotColdPool creates a HotColdPool seeded with an initial hot pool and
// starts the background swapper goroutine.
func NewHotColdPool(hot *NaluPool) *HotColdPool {
	hc := &HotColdPool{
		hot:    hot,
		swapCh: make(chan string, 1),
		done:   make(chan struct{}),
	}
	hc.wg.Add(1)
	go hc.swapper()
	return hc
}

// Acquire returns the current hot NaluPool under RLock and a release func.
// The caller MUST invoke the release func after the NALU slice is consumed
// (i.e. after the RTP write completes). Holding the release open blocks swaps.
func (hc *HotColdPool) Acquire() (*NaluPool, func()) {
	hc.mu.RLock()
	return hc.hot, hc.mu.RUnlock
}

// CurrentEpoch returns the current pool epoch (monotonically increasing uint64).
// It is safe to call without any lock.
func (hc *HotColdPool) CurrentEpoch() uint64 {
	return hc.epoch.Load()
}

// RequestSwap enqueues a swap to newPoolPath. Returns immediately; the swap
// executes asynchronously in the swapper goroutine. Returns an error if a swap
// is already queued.
func (hc *HotColdPool) RequestSwap(newPoolPath string) error {
	select {
	case hc.swapCh <- newPoolPath:
		return nil
	default:
		return fmt.Errorf("pool: swap already queued")
	}
}

// Close stops the swapper goroutine, waits for it to exit, then closes the
// hot pool and releases its mmap region.
func (hc *HotColdPool) Close() error {
	close(hc.done)
	hc.wg.Wait()

	hc.mu.Lock()
	defer hc.mu.Unlock()
	if hc.hot != nil {
		return hc.hot.Close()
	}
	return nil
}

// swapper is the long-lived background goroutine that processes swap requests.
func (hc *HotColdPool) swapper() {
	defer hc.wg.Done()
	for {
		select {
		case <-hc.done:
			return
		case newPath := <-hc.swapCh:
			hc.doSwap(newPath)
		}
	}
}

// doSwap loads a new cold pool, atomically replaces the hot pool, increments
// the epoch, then closes (munmaps) the old pool.
func (hc *HotColdPool) doSwap(newPath string) {
	cold, err := Load(newPath)
	if err != nil {
		// Cold pool failed to load — abort; hot pool remains active.
		return
	}

	hc.mu.Lock()
	old := hc.hot
	hc.hot = cold
	hc.epoch.Add(1)
	hc.mu.Unlock()

	// Safe to close old pool here: Lock() above waited for all RLock holders
	// to release, so no reader can hold a reference to old anymore.
	if old != nil {
		old.Close() //nolint:errcheck
	}
}
