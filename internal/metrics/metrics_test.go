package metrics

import (
	"sync"
	"testing"
	"time"
)

func TestNewCollector(t *testing.T) {
	m := NewCollector()
	if m == nil {
		t.Fatal("NewCollector returned nil")
	}
	snap := m.Snapshot()
	if snap.ActiveSessions != 0 || snap.TotalSessions != 0 {
		t.Errorf("fresh collector has non-zero session counts: %+v", snap)
	}
	if snap.PassRate != 0 || snap.FailRate != 0 || snap.EscalateRate != 0 {
		t.Errorf("fresh collector has non-zero rates")
	}
}

func TestRecordSession_ActiveCount(t *testing.T) {
	m := NewCollector()
	m.RecordSession(SessionCreated)
	m.RecordSession(SessionCreated)
	m.RecordSession(SessionCreated)
	m.RecordSession(SessionCompleted)

	snap := m.Snapshot()
	if snap.ActiveSessions != 2 {
		t.Errorf("ActiveSessions = %d, want 2", snap.ActiveSessions)
	}
	if snap.TotalSessions != 3 {
		t.Errorf("TotalSessions = %d, want 3", snap.TotalSessions)
	}
}

func TestRecordSession_AllTerminations(t *testing.T) {
	m := NewCollector()
	for _, ev := range []SessionEvent{SessionCompleted, SessionExpired, SessionTerminated} {
		m.RecordSession(SessionCreated)
		m.RecordSession(ev)
	}
	snap := m.Snapshot()
	if snap.ActiveSessions != 0 {
		t.Errorf("ActiveSessions = %d, want 0", snap.ActiveSessions)
	}
	if snap.TotalSessions != 3 {
		t.Errorf("TotalSessions = %d, want 3", snap.TotalSessions)
	}
}

func TestRecordValidation_Rates(t *testing.T) {
	m := NewCollector()
	// 6 pass, 3 fail, 1 escalate → total 10
	for i := 0; i < 6; i++ {
		m.RecordValidation(ValidationPass, 0.1)
	}
	for i := 0; i < 3; i++ {
		m.RecordValidation(ValidationFail, 0.9)
	}
	m.RecordValidation(ValidationEscalate, 0.5)

	snap := m.Snapshot()
	if snap.PassRate < 0.59 || snap.PassRate > 0.61 {
		t.Errorf("PassRate = %.3f, want ≈0.60", snap.PassRate)
	}
	if snap.FailRate < 0.29 || snap.FailRate > 0.31 {
		t.Errorf("FailRate = %.3f, want ≈0.30", snap.FailRate)
	}
	if snap.EscalateRate < 0.09 || snap.EscalateRate > 0.11 {
		t.Errorf("EscalateRate = %.3f, want ≈0.10", snap.EscalateRate)
	}
}

func TestRecordValidation_FraudPercentiles(t *testing.T) {
	m := NewCollector()
	// Record 100 values in [0.0, 0.99] so we can predict percentiles.
	for i := 0; i < 100; i++ {
		m.RecordValidation(ValidationPass, float64(i)/100.0)
	}
	snap := m.Snapshot()
	// P50 should be around 0.50, P95 around 0.95, P99 around 0.99.
	if snap.FraudScoreP50 < 0.45 || snap.FraudScoreP50 > 0.55 {
		t.Errorf("P50 = %.3f, want ≈0.50", snap.FraudScoreP50)
	}
	if snap.FraudScoreP95 < 0.90 || snap.FraudScoreP95 > 1.00 {
		t.Errorf("P95 = %.3f, want ≈0.95", snap.FraudScoreP95)
	}
}

func TestRecordPoolSwap(t *testing.T) {
	m := NewCollector()
	m.RecordPoolSwap(42)

	snap := m.Snapshot()
	if snap.PoolEpoch != 42 {
		t.Errorf("PoolEpoch = %d, want 42", snap.PoolEpoch)
	}
	if snap.PoolAge < 0 || snap.PoolAge > 5*time.Second {
		t.Errorf("PoolAge = %v, want small positive value", snap.PoolAge)
	}
}

func TestUptime(t *testing.T) {
	m := NewCollector()
	time.Sleep(10 * time.Millisecond)
	snap := m.Snapshot()
	if snap.Uptime < 10*time.Millisecond {
		t.Errorf("Uptime = %v, want ≥ 10ms", snap.Uptime)
	}
}

func TestSnapshot_Timestamp(t *testing.T) {
	m := NewCollector()
	before := time.Now().UnixMilli()
	snap := m.Snapshot()
	after := time.Now().UnixMilli()
	if snap.Timestamp < before || snap.Timestamp > after {
		t.Errorf("Timestamp %d not in [%d, %d]", snap.Timestamp, before, after)
	}
}

// TestConcurrent verifies the collector is race-free under concurrent access.
func TestConcurrent(t *testing.T) {
	m := NewCollector()
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(3)
		go func() {
			defer wg.Done()
			m.RecordSession(SessionCreated)
			m.RecordSession(SessionCompleted)
		}()
		go func() {
			defer wg.Done()
			m.RecordValidation(ValidationPass, 0.2)
			m.RecordValidation(ValidationFail, 0.8)
		}()
		go func() {
			defer wg.Done()
			_ = m.Snapshot()
		}()
	}
	wg.Wait()
}

// TestFraudBuf_Wrap verifies circular buffer wraps correctly.
func TestFraudBuf_Wrap(t *testing.T) {
	m := NewCollector()
	// Overflow the buffer twice.
	for i := 0; i < fraudBufSize*2+1; i++ {
		m.RecordValidation(ValidationPass, float64(i%100)/100.0)
	}
	snap := m.Snapshot()
	// Percentiles should be valid (not NaN or negative).
	for _, v := range []float64{snap.FraudScoreP50, snap.FraudScoreP95, snap.FraudScoreP99} {
		if v < 0 || v > 1 {
			t.Errorf("percentile out of range: %v", v)
		}
	}
}

// TestLeafNode_NoInternalImports is a compile-time guarantee enforced by G7-3.
// This test exists as documentation; the actual check is done by grep in the gate.
func TestLeafNode_NoInternalImports(_ *testing.T) {
	// If this package compiles, it means no import cycle was introduced.
	// The grep gate (G7-3) independently verifies the source text.
}
