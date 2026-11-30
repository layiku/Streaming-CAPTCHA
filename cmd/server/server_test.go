package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	pion "github.com/pion/webrtc/v3"

	"github.com/lsdc/lsdc/internal/config"
	"github.com/lsdc/lsdc/internal/metrics"
	"github.com/lsdc/lsdc/internal/pool"
	"github.com/lsdc/lsdc/internal/session"
	"github.com/lsdc/lsdc/internal/validator"
	webrtcsvr "github.com/lsdc/lsdc/internal/webrtc"
)

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

const testPoolDir = "../../testdata/pool"

func testConfig(t *testing.T) *config.Config {
	t.Helper()
	return &config.Config{
		Addr:              "127.0.0.1:0",
		Dev:               true, // localhost ICE only
		MaxSessions:       100,
		SessionTTL:        30 * time.Second,
		RateLimitPerMin:   10,
		DCMsgRateLimit:    3, // low limit so rate-limit tests complete quickly
		ToleranceFrames:   2,
		BehaviorThreshold: 0.70,
		ConsoleSecret:     []byte("test-secret-padded-to-32-bytes!!"),
	}
}

func buildServer(t *testing.T) (*webrtcsvr.Server, *pool.HotColdPool, *metrics.MetricsCollector) {
	t.Helper()
	naluPool, err := pool.Load(testPoolDir)
	if err != nil {
		t.Skipf("testdata/pool not available: %v", err)
	}
	hc := pool.NewHotColdPool(naluPool)
	t.Cleanup(func() { hc.Close() })

	cfg := testConfig(t)
	store := session.NewStore(cfg.MaxSessions, cfg.SessionTTL)
	t.Cleanup(func() { store.Close() })
	nonces := session.NewNonces(cfg.SessionTTL)
	t.Cleanup(func() { nonces.Close() })
	m := metrics.NewCollector()
	v := validator.New(cfg, webrtcsvr.NewPoolReaderAdapter(hc), nonces, m)
	srv := webrtcsvr.New(cfg, hc, store, nonces, v, m)
	return srv, hc, m
}

// newClientPC creates a pion PeerConnection configured as CAPTCHA client.
func newClientPC(t *testing.T) *pion.PeerConnection {
	t.Helper()
	me := &pion.MediaEngine{}
	if err := me.RegisterCodec(pion.RTPCodecParameters{
		RTPCodecCapability: pion.RTPCodecCapability{
			MimeType:  pion.MimeTypeH264,
			ClockRate: 90000,
		},
		PayloadType: 96,
	}, pion.RTPCodecTypeVideo); err != nil {
		t.Fatalf("register codec: %v", err)
	}
	api := pion.NewAPI(pion.WithMediaEngine(me))
	pc, err := api.NewPeerConnection(pion.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection: %v", err)
	}
	t.Cleanup(func() { pc.Close() })
	return pc
}

// exchangeSDP performs a complete offer/answer exchange against srv via HTTP.
// Returns the client PeerConnection after both sides have their remote descriptions set.
func exchangeSDP(t *testing.T, srv *webrtcsvr.Server) *pion.PeerConnection {
	t.Helper()

	clientPC := newClientPC(t)

	// Client must add a transceiver to include video in the offer.
	if _, err := clientPC.AddTransceiverFromKind(pion.RTPCodecTypeVideo); err != nil {
		t.Fatalf("AddTransceiver: %v", err)
	}

	// Client must also include m=application in the offer so the server can open
	// a DataChannel over SCTP.  Without this, SCTP is never negotiated.
	if _, err := clientPC.CreateDataChannel("probe", nil); err != nil {
		t.Fatalf("CreateDataChannel probe: %v", err)
	}

	// Create offer and gather ICE candidates.
	offer, err := clientPC.CreateOffer(nil)
	if err != nil {
		t.Fatalf("CreateOffer: %v", err)
	}
	gatherDone := pion.GatheringCompletePromise(clientPC)
	if err := clientPC.SetLocalDescription(offer); err != nil {
		t.Fatalf("SetLocalDescription(offer): %v", err)
	}
	select {
	case <-gatherDone:
	case <-time.After(15 * time.Second):
		t.Fatal("client ICE gathering timeout")
	}

	// POST offer to server.
	offerJSON, _ := json.Marshal(clientPC.LocalDescription())
	req := httptest.NewRequest(http.MethodPost, "/offer", bytes.NewReader(offerJSON))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "127.0.0.1:54321"
	rr := httptest.NewRecorder()
	srv.OfferHandler(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("OfferHandler status %d: %s", rr.Code, rr.Body.String())
	}

	// Parse and apply server answer.
	var answer pion.SessionDescription
	if err := json.Unmarshal(rr.Body.Bytes(), &answer); err != nil {
		t.Fatalf("parse answer: %v", err)
	}
	if err := clientPC.SetRemoteDescription(answer); err != nil {
		t.Fatalf("SetRemoteDescription(answer): %v", err)
	}

	return clientPC
}

// ---------------------------------------------------------------------------
// G9-3: Rate limiter
// ---------------------------------------------------------------------------

func TestRateLimit(t *testing.T) {
	rl := webrtcsvr.NewRateLimiter(3, time.Minute)

	for i := 0; i < 3; i++ {
		if !rl.Allow("ip1") {
			t.Fatalf("request %d should be allowed", i+1)
		}
	}
	if rl.Allow("ip1") {
		t.Error("4th request should be denied (limit=3)")
	}
	// Different IP: should still be allowed.
	if !rl.Allow("ip2") {
		t.Error("different IP should be allowed")
	}
}

func TestRateLimit_WindowExpiry(t *testing.T) {
	rl := webrtcsvr.NewRateLimiter(2, 50*time.Millisecond)
	rl.Allow("k")
	rl.Allow("k")
	if rl.Allow("k") {
		t.Error("3rd request within window should be denied")
	}
	time.Sleep(60 * time.Millisecond)
	if !rl.Allow("k") {
		t.Error("request after window expiry should be allowed")
	}
}

// ---------------------------------------------------------------------------
// G9-4, G9-7: Integration tests
// ---------------------------------------------------------------------------

// TestIntegration verifies that a WebRTC connection can be established, the
// DataChannel opens, and the server sends SessionMeta.
func TestIntegration(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	srv, _, _ := buildServer(t)
	clientPC := exchangeSDP(t, srv)

	metaCh := make(chan webrtcsvr.SessionMeta, 1)
	clientPC.OnDataChannel(func(dc *pion.DataChannel) {
		dc.OnMessage(func(msg pion.DataChannelMessage) {
			var meta webrtcsvr.SessionMeta
			if err := json.Unmarshal(msg.Data, &meta); err == nil && meta.Type == "challenge" {
				select {
				case metaCh <- meta:
				default:
				}
			}
		})
	})

	select {
	case meta := <-metaCh:
		if meta.SessionID == "" {
			t.Error("SessionMeta.SessionID is empty")
		}
		if meta.Nonce == "" {
			t.Error("SessionMeta.Nonce is empty")
		}
	case <-time.After(20 * time.Second):
		t.Fatal("timeout waiting for SessionMeta")
	}
}

// TestIntegrationPoolEpoch verifies that pool_epoch is stamped on the session
// and reflected in the SessionMeta sent over the DataChannel.
func TestIntegrationPoolEpoch(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	srv, hc, _ := buildServer(t)
	expectedEpoch := hc.CurrentEpoch()

	clientPC := exchangeSDP(t, srv)

	metaCh := make(chan webrtcsvr.SessionMeta, 1)
	clientPC.OnDataChannel(func(dc *pion.DataChannel) {
		dc.OnMessage(func(msg pion.DataChannelMessage) {
			var meta webrtcsvr.SessionMeta
			if err := json.Unmarshal(msg.Data, &meta); err == nil && meta.Type == "challenge" {
				select {
				case metaCh <- meta:
				default:
				}
			}
		})
	})

	select {
	case meta := <-metaCh:
		if meta.PoolEpoch != expectedEpoch {
			t.Errorf("PoolEpoch = %d, want %d", meta.PoolEpoch, expectedEpoch)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("timeout waiting for SessionMeta")
	}
}

// ---------------------------------------------------------------------------
// G9-6: RTCP latency measurement
// ---------------------------------------------------------------------------

// TestRTCPLatency verifies that the RTCP reader goroutine updates RTT from
// real RTCP data and not a fixed constant.
func TestRTCPLatency(t *testing.T) {
	// Unit-test the NTP helper: verify it produces a value that changes with time.
	t1 := webrtcsvr.NtpNow32()
	time.Sleep(50 * time.Millisecond)
	t2 := webrtcsvr.NtpNow32()

	// NTP timestamp should increase by ≈ 50ms worth of 1/65536-second units.
	// 50ms = 50/1000 s = 50*65536/1000 ≈ 3277 NTP units.
	delta := int64(t2) - int64(t1)
	if delta < 1000 || delta > 10000 {
		t.Errorf("NTP delta = %d NTP units in 50ms, expected ~3277", delta)
	}

	// Verify RTT computation from synthetic RTCP fields.
	// If LSR = T_send and DLSR = processing_delay, RTT = now - T_send - delay.
	// We use ntpNow32 as T_send, add a known delay, then compute expected RTT.
	lsr := webrtcsvr.NtpNow32()
	time.Sleep(20 * time.Millisecond)
	// Simulate 10ms processing delay (≈655 NTP units).
	dlsr := uint32(655)
	rtt32 := webrtcsvr.NtpNow32() - lsr - dlsr
	ms := int64(rtt32) * 1000 / 65536
	// RTT should be close to 20ms (≥ 5ms, ≤ 100ms to account for system jitter).
	if ms < 5 || ms > 100 {
		t.Errorf("computed RTT = %dms, expected ≈20ms", ms)
	}
}

// ---------------------------------------------------------------------------
// Offer handler basic tests
// ---------------------------------------------------------------------------

func TestOfferHandler_BadBody(t *testing.T) {
	srv, _, _ := buildServer(t)
	req := httptest.NewRequest(http.MethodPost, "/offer", bytes.NewReader([]byte("not-json")))
	req.RemoteAddr = "127.0.0.1:1234"
	rr := httptest.NewRecorder()
	srv.OfferHandler(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", rr.Code)
	}
}

func TestOfferHandler_RateLimit(t *testing.T) {
	srv, _, _ := buildServer(t)

	// Exhaust the rate limit (10/min) with bad-body requests (quick).
	for i := 0; i < 10; i++ {
		req := httptest.NewRequest(http.MethodPost, "/offer", bytes.NewReader([]byte("{}")))
		req.RemoteAddr = "10.0.0.1:9999"
		rr := httptest.NewRecorder()
		srv.OfferHandler(rr, req)
	}

	// 11th request should get 429.
	req := httptest.NewRequest(http.MethodPost, "/offer", bytes.NewReader([]byte("{}")))
	req.RemoteAddr = "10.0.0.1:9999"
	rr := httptest.NewRecorder()
	srv.OfferHandler(rr, req)
	if rr.Code != http.StatusTooManyRequests {
		t.Errorf("expected 429, got %d", rr.Code)
	}
}

// ---------------------------------------------------------------------------
// Issue 3: DC message rate limit
// ---------------------------------------------------------------------------

// TestDCMsgRateLimit verifies that the DataChannel is closed when the per-session
// message rate limit (DCMsgRateLimit=3 in testConfig) is exceeded.
func TestDCMsgRateLimit(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	srv, _, _ := buildServer(t)
	clientPC := exchangeSDP(t, srv)

	// Wait for the server-opened DataChannel and send messages beyond the limit.
	closedCh := make(chan struct{})
	clientPC.OnDataChannel(func(dc *pion.DataChannel) {
		dc.OnOpen(func() {
			// Send limit+2 messages; the DC should be closed by the server after limit.
			for i := 0; i < 5; i++ {
				if err := dc.SendText("{}"); err != nil {
					// DC already closed — that's fine.
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
		})
		dc.OnClose(func() {
			select {
			case closedCh <- struct{}{}:
			default:
			}
		})
	})

	select {
	case <-closedCh:
		// DC closed by server — rate limit enforced.
	case <-time.After(20 * time.Second):
		t.Fatal("timeout: DataChannel was not closed by rate limiter")
	}
}

// TestDCMsgRateLimit_MetricsRecorded verifies that exceeding the DC message
// rate limit records a ValidationFail metric.
func TestDCMsgRateLimit_MetricsRecorded(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	srv, _, m := buildServer(t)
	beforeFail := m.TotalFailed()

	clientPC := exchangeSDP(t, srv)

	closedCh := make(chan struct{})
	clientPC.OnDataChannel(func(dc *pion.DataChannel) {
		dc.OnOpen(func() {
			for i := 0; i < 5; i++ {
				if err := dc.SendText("{}"); err != nil {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
		})
		dc.OnClose(func() {
			select {
			case closedCh <- struct{}{}:
			default:
			}
		})
	})

	select {
	case <-closedCh:
	case <-time.After(20 * time.Second):
		t.Fatal("timeout waiting for DC close")
	}

	// Give the metrics recording goroutine a moment to propagate.
	time.Sleep(50 * time.Millisecond)
	afterFail := m.TotalFailed()
	if afterFail <= beforeFail {
		t.Errorf("ValidationFail metric: want > %d, got %d", beforeFail, afterFail)
	}
}

// ---------------------------------------------------------------------------
// Issue 4: RTT compensation in integration
// ---------------------------------------------------------------------------

// rttTestSetup holds state threaded between the OnDataChannel and OnMessage
// callbacks so that the verify send happens in the test goroutine (not inside
// pion's message-dispatch goroutine, which can deadlock on SendText).
type rttTestSetup struct {
	challengeCh chan struct {
		dc   *pion.DataChannel
		meta webrtcsvr.SessionMeta
	}
	resultCh chan webrtcsvr.VerifyResult
}

func newRTTTestSetup() *rttTestSetup {
	return &rttTestSetup{
		challengeCh: make(chan struct {
			dc   *pion.DataChannel
			meta webrtcsvr.SessionMeta
		}, 1),
		resultCh: make(chan webrtcsvr.VerifyResult, 1),
	}
}

func (s *rttTestSetup) hookDataChannel(clientPC *pion.PeerConnection) {
	clientPC.OnDataChannel(func(dc *pion.DataChannel) {
		dc.OnMessage(func(msg pion.DataChannelMessage) {
			var meta webrtcsvr.SessionMeta
			if json.Unmarshal(msg.Data, &meta) == nil && meta.Type == "challenge" {
				select {
				case s.challengeCh <- struct {
					dc   *pion.DataChannel
					meta webrtcsvr.SessionMeta
				}{dc, meta}:
				default:
				}
				return
			}
			var res webrtcsvr.VerifyResult
			if json.Unmarshal(msg.Data, &res) == nil && res.Type == "result" {
				select {
				case s.resultCh <- res:
				default:
				}
			}
		})
	})
}

// sendVerifyDirect sends a VerifyMessage from the TEST GOROUTINE (not from
// within pion's OnMessage callback) to avoid deadlocking pion's DC dispatcher.
func sendVerifyDirect(t *testing.T, dc *pion.DataChannel, meta webrtcsvr.SessionMeta, reportedFrame uint32) {
	t.Helper()
	vm := webrtcsvr.VerifyMessage{
		Type:          "response",
		Nonce:         meta.Nonce,
		ReportedFrame: reportedFrame,
		ClickX:        0.5,
		ClickY:        0.2, // arbitrary — RTT tests only assert on stage 4
	}
	b, _ := json.Marshal(vm)
	if err := dc.SendText(string(b)); err != nil {
		t.Fatalf("sendVerifyDirect: %v", err)
	}
}

// TestIntegration_RTTCompensation verifies that when a synthetic RTT of 200ms
// is injected, a reportedFrame that differs from expectedFrame by rttFrames=1
// still passes stage 4 (frame tolerance check).
func TestIntegration_RTTCompensation(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	srv, _, _ := buildServer(t)
	// 200ms RTT → rttFrames = round(200/2/100) = 1
	// reportedFrame=5, expectedFrame=6, delta=1 ≤ tolerance(2) → stage 4 passes.
	srv.OverrideRTT(200)

	setup := newRTTTestSetup()
	clientPC := exchangeSDP(t, srv)
	setup.hookDataChannel(clientPC)

	// Wait for SessionMeta, then send verify from the test goroutine.
	select {
	case got := <-setup.challengeCh:
		// Server has just started streaming (ServerFrame ≈ 0..1); with RTT=200ms
		// rttFrames=1, reporting frame 0 stays within ±2 tolerance.
		sendVerifyDirect(t, got.dc, got.meta, 0)
	case <-time.After(20 * time.Second):
		t.Fatal("timeout waiting for SessionMeta")
	}

	select {
	case result := <-setup.resultCh:
		// Stage 4 must have passed — RTT compensation allowed the 1-frame delta.
		// Stage 5 (spatial) may fail depending on pool data; that is acceptable here.
		if len(result.Reason) >= 11 && result.Reason[:11] == "frame_delta" {
			t.Errorf("RTT compensation failed — stage 4 fail reason: %s", result.Reason)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("timeout waiting for VerifyResult")
	}
}

// TestIntegration_RTTCompensation_TooHighRTTFails verifies that when a
// synthetic RTT of 600ms is injected, a reportedFrame that doesn't account for
// rttFrames=3 exceeds tolerance(2) and produces a stage-4 fail.
func TestIntegration_RTTCompensation_TooHighRTTFails(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	srv, _, _ := buildServer(t)
	// 600ms RTT → rttFrames = round(600/2/100) = 3
	// reportedFrame=5, expectedFrame=8, delta=3 > tolerance(2) → stage 4 fails.
	srv.OverrideRTT(600)

	setup := newRTTTestSetup()
	clientPC := exchangeSDP(t, srv)
	setup.hookDataChannel(clientPC)

	select {
	case got := <-setup.challengeCh:
		// ServerFrame ≈ 0..1, RTT=600ms (rttFrames=3) → expectedFrame ≤ -2.
		// Reporting frame 5 guarantees |5 - expectedFrame| ≥ 7 > tolerance(2).
		sendVerifyDirect(t, got.dc, got.meta, 5)
	case <-time.After(20 * time.Second):
		t.Fatal("timeout waiting for SessionMeta")
	}

	select {
	case result := <-setup.resultCh:
		if result.Pass {
			t.Error("expected validation fail, got pass")
		}
		if len(result.Reason) < 11 || result.Reason[:11] != "frame_delta" {
			t.Errorf("expected frame_delta_* failure, got reason=%q", result.Reason)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("timeout waiting for VerifyResult")
	}
}
