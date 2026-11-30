// Package metrics provides a thread-safe metrics collector for LSDC.
//
// LEAF-NODE CONSTRAINT: this package MUST NOT import any other internal/ package.
// It is imported by many packages (validator, console, WebRTC server) and must
// remain dependency-free to avoid import cycles.
package metrics

import (
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// ValidationResult is the outcome of a single CAPTCHA validation.
type ValidationResult string

const (
	ValidationPass     ValidationResult = "pass"
	ValidationFail     ValidationResult = "fail"
	ValidationEscalate ValidationResult = "escalate"
)

// SessionEvent describes a session lifecycle transition.
type SessionEvent string

const (
	SessionCreated    SessionEvent = "created"
	SessionCompleted  SessionEvent = "completed"
	SessionExpired    SessionEvent = "expired"
	SessionTerminated SessionEvent = "terminated"
)

// MetricsSnapshot is a point-in-time, read-only view of collected metrics.
type MetricsSnapshot struct {
	ActiveSessions  int64
	TotalSessions   int64
	PassRate        float64 // fraction of validations that passed [0, 1]
	FailRate        float64 // fraction that failed
	EscalateRate    float64 // fraction that were escalated
	FraudScoreP50   float64
	FraudScoreP95   float64
	FraudScoreP99   float64
	PoolEpoch       uint64
	PoolAge         time.Duration // time since last pool swap
	Uptime          time.Duration // time since collector creation
	Timestamp       int64         // Unix milliseconds
}

// fraudBufSize is the maximum number of fraud scores retained for percentile
// computation.  Older entries are overwritten in circular fashion.
const fraudBufSize = 1024

// MetricsCollector accumulates counters and gauges for LSDC telemetry.
// Hot-path fields use sync/atomic; fraud-score history uses a mutex-guarded
// circular buffer.
type MetricsCollector struct {
	// Atomic counters — aligned to 64-bit boundary (safe on 32-bit too via sync/atomic).
	activeSessions  atomic.Int64
	totalSessions   atomic.Int64
	totalPassed     atomic.Int64
	totalFailed     atomic.Int64
	totalEscalated  atomic.Int64
	poolEpoch       atomic.Uint64
	poolSwappedAt   atomic.Int64 // Unix nanoseconds of last pool swap (0 = never)

	startedAt time.Time

	// Fraud-score circular buffer.
	fraudMu  sync.Mutex
	fraudBuf [fraudBufSize]float64
	fraudPos int // next write position (mod fraudBufSize)
	fraudLen int // number of valid entries (capped at fraudBufSize)
}

// NewCollector returns a ready-to-use MetricsCollector.
func NewCollector() *MetricsCollector {
	return &MetricsCollector{startedAt: time.Now()}
}

// RecordValidation records the outcome of one CAPTCHA validation and the
// associated fraud score.  fraudScore is expected in [0, 1].
func (m *MetricsCollector) RecordValidation(result ValidationResult, fraudScore float64) {
	switch result {
	case ValidationPass:
		m.totalPassed.Add(1)
	case ValidationFail:
		m.totalFailed.Add(1)
	case ValidationEscalate:
		m.totalEscalated.Add(1)
	}

	m.fraudMu.Lock()
	m.fraudBuf[m.fraudPos] = fraudScore
	m.fraudPos = (m.fraudPos + 1) % fraudBufSize
	if m.fraudLen < fraudBufSize {
		m.fraudLen++
	}
	m.fraudMu.Unlock()
}

// RecordSession updates the active-session and total-session counters.
func (m *MetricsCollector) RecordSession(event SessionEvent) {
	switch event {
	case SessionCreated:
		m.activeSessions.Add(1)
		m.totalSessions.Add(1)
	case SessionCompleted, SessionExpired, SessionTerminated:
		m.activeSessions.Add(-1)
	}
}

// TotalFailed returns the cumulative count of failed validations.
func (m *MetricsCollector) TotalFailed() int64 { return m.totalFailed.Load() }

// RecordPoolSwap records a hot/cold pool swap.  epoch is the new pool epoch.
func (m *MetricsCollector) RecordPoolSwap(epoch uint64) {
	m.poolEpoch.Store(epoch)
	m.poolSwappedAt.Store(time.Now().UnixNano())
}

// Snapshot returns a consistent point-in-time view of current metrics.
func (m *MetricsCollector) Snapshot() MetricsSnapshot {
	now := time.Now()

	passed := m.totalPassed.Load()
	failed := m.totalFailed.Load()
	escalated := m.totalEscalated.Load()
	total := passed + failed + escalated

	var passRate, failRate, escalateRate float64
	if total > 0 {
		tf := float64(total)
		passRate = float64(passed) / tf
		failRate = float64(failed) / tf
		escalateRate = float64(escalated) / tf
	}

	p50, p95, p99 := m.fraudPercentiles()

	swappedAt := m.poolSwappedAt.Load()
	var poolAge time.Duration
	if swappedAt > 0 {
		poolAge = now.Sub(time.Unix(0, swappedAt))
	}

	return MetricsSnapshot{
		ActiveSessions:  m.activeSessions.Load(),
		TotalSessions:   m.totalSessions.Load(),
		PassRate:        passRate,
		FailRate:        failRate,
		EscalateRate:    escalateRate,
		FraudScoreP50:   p50,
		FraudScoreP95:   p95,
		FraudScoreP99:   p99,
		PoolEpoch:       m.poolEpoch.Load(),
		PoolAge:         poolAge,
		Uptime:          now.Sub(m.startedAt),
		Timestamp:       now.UnixMilli(),
	}
}

// fraudPercentiles computes the P50/P95/P99 of the retained fraud score buffer.
// Returns zeros if no data has been recorded yet.
func (m *MetricsCollector) fraudPercentiles() (p50, p95, p99 float64) {
	m.fraudMu.Lock()
	n := m.fraudLen
	if n == 0 {
		m.fraudMu.Unlock()
		return 0, 0, 0
	}
	// Copy only the valid slice.
	tmp := make([]float64, n)
	if m.fraudLen < fraudBufSize {
		copy(tmp, m.fraudBuf[:n])
	} else {
		// Buffer is full and has wrapped: newest entry is at fraudPos-1,
		// oldest at fraudPos.  Reconstruct chronological order.
		head := m.fraudBuf[m.fraudPos:]
		tail := m.fraudBuf[:m.fraudPos]
		copy(tmp, head)
		copy(tmp[len(head):], tail)
	}
	m.fraudMu.Unlock()

	sort.Float64s(tmp)
	p50 = percentile(tmp, 50)
	p95 = percentile(tmp, 95)
	p99 = percentile(tmp, 99)
	return p50, p95, p99
}

// percentile returns the p-th percentile of a sorted slice.
// Uses the nearest-rank method; p must be in [0, 100].
func percentile(sorted []float64, p int) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := (p * len(sorted)) / 100
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}
