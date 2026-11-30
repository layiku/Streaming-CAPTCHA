package webrtc

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/pion/rtcp"
	pion "github.com/pion/webrtc/v3"
	"github.com/pion/webrtc/v3/pkg/media"

	"github.com/lsdc/lsdc/internal/config"
	"github.com/lsdc/lsdc/internal/metrics"
	"github.com/lsdc/lsdc/internal/pool"
	"github.com/lsdc/lsdc/internal/session"
	"github.com/lsdc/lsdc/internal/validator"
)

const (
	frameDuration     = 100 * time.Millisecond // 10 FPS
	dcName            = "captcha"
	maxPlausibleRTTMs = 10_000 // reject wrapped/corrupt NTP RTT values > 10s
)

// poolReaderAdapter adapts *pool.HotColdPool to validator.PoolReader.
type poolReaderAdapter struct{ hc *pool.HotColdPool }

func (a *poolReaderAdapter) Epoch() uint64 { return a.hc.CurrentEpoch() }
func (a *poolReaderAdapter) FrameCount() uint32 {
	p, release := a.hc.Acquire()
	defer release()
	return p.FrameCount()
}
func (a *poolReaderAdapter) FrameInfo(idx uint32) (float32, uint32, error) {
	p, release := a.hc.Acquire()
	defer release()
	return p.FrameInfo(idx)
}

// NewPoolReaderAdapter returns a validator.PoolReader backed by the HotColdPool.
func NewPoolReaderAdapter(hc *pool.HotColdPool) validator.PoolReader {
	return &poolReaderAdapter{hc: hc}
}

// Server is the LSDC WebRTC CAPTCHA server.
type Server struct {
	cfg         *config.Config
	hotcold     *pool.HotColdPool
	sessions    *session.Store
	nonces      *session.Nonces
	validator   validator.Validator
	metrics     *metrics.MetricsCollector
	rateLimiter *RateLimiter
	api         *pion.API
	webrtcConf  pion.Configuration

	// testRTT overrides the RTCP-measured RTT when non-zero.
	// Set via OverrideRTT; intended for integration tests only.
	testRTT atomic.Int64
}

// OverrideRTT pins the RTT used by handleVerify to ms milliseconds.
// A value of 0 restores normal RTCP-measured behaviour.
// Intended for integration tests where loopback RTCP RTT is always ~0.
func (s *Server) OverrideRTT(ms int64) { s.testRTT.Store(ms) }

// New creates a Server.  Use the returned *Server.OfferHandler for POST /offer.
func New(
	cfg *config.Config,
	hotcold *pool.HotColdPool,
	sessions *session.Store,
	nonces *session.Nonces,
	v validator.Validator,
	m *metrics.MetricsCollector,
) *Server {
	// Build WebRTC configuration.
	rtcConf := pion.Configuration{}
	if !cfg.Dev {
		rtcConf.ICEServers = []pion.ICEServer{{URLs: []string{"stun:stun.l.google.com:19302"}}}
	}

	// Build pion API with H.264 codec registered.
	me := &pion.MediaEngine{}
	if err := me.RegisterCodec(pion.RTPCodecParameters{
		RTPCodecCapability: pion.RTPCodecCapability{
			MimeType:    pion.MimeTypeH264,
			ClockRate:   90000,
			SDPFmtpLine: "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f",
		},
		PayloadType: 96,
	}, pion.RTPCodecTypeVideo); err != nil {
		panic(fmt.Sprintf("webrtc: register H264 codec: %v", err))
	}
	api := pion.NewAPI(pion.WithMediaEngine(me))

	return &Server{
		cfg:         cfg,
		hotcold:     hotcold,
		sessions:    sessions,
		nonces:      nonces,
		validator:   v,
		metrics:     m,
		rateLimiter: NewRateLimiter(cfg.RateLimitPerMin, time.Minute),
		api:         api,
		webrtcConf:  rtcConf,
	}
}

// OfferHandler handles POST /offer.
// Request body: JSON-encoded webrtc.SessionDescription (type=offer).
// Response body: JSON-encoded webrtc.SessionDescription (type=answer).
func (s *Server) OfferHandler(w http.ResponseWriter, r *http.Request) {
	// Rate limit by client IP.
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	if !s.rateLimiter.Allow(ip) {
		http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
		return
	}

	// Decode SDP offer.
	var offer pion.SessionDescription
	if err := json.NewDecoder(r.Body).Decode(&offer); err != nil {
		http.Error(w, "bad request: "+err.Error(), http.StatusBadRequest)
		return
	}

	// Create session.
	sess, sessCtx, err := s.sessions.Create(ip, r.UserAgent(), s.hotcold.CurrentEpoch())
	if err != nil {
		http.Error(w, "session: "+err.Error(), http.StatusServiceUnavailable)
		return
	}
	s.metrics.RecordSession(metrics.SessionCreated)

	// Reserve a nonce and attach to session.
	nonce, err := s.nonces.Reserve(sess.ID)
	if err != nil {
		http.Error(w, "nonce: "+err.Error(), http.StatusInternalServerError)
		return
	}
	sess.Nonce = nonce

	// Create peer connection.
	pc, err := s.api.NewPeerConnection(s.webrtcConf)
	if err != nil {
		http.Error(w, "peer connection: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Add H.264 video track.
	videoTrack, err := pion.NewTrackLocalStaticSample(
		pion.RTPCodecCapability{
			MimeType:    pion.MimeTypeH264,
			ClockRate:   90000,
			SDPFmtpLine: "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f",
		},
		"video", "captcha-stream",
	)
	if err != nil {
		pc.Close()
		http.Error(w, "video track: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if _, err := pc.AddTrack(videoTrack); err != nil {
		pc.Close()
		http.Error(w, "add track: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Per-connection RTT (updated by RTCP goroutine, read by validator).
	var rttMs atomic.Int64

	// Create data channel (server-side).
	dc, err := pc.CreateDataChannel(dcName, nil)
	if err != nil {
		pc.Close()
		http.Error(w, "data channel: "+err.Error(), http.StatusInternalServerError)
		return
	}

	dc.OnOpen(func() {
		// Send SessionMeta on channel open.
		meta := SessionMeta{
			Type:      "challenge",
			SessionID: sess.ID,
			Nonce:     nonce,
			PoolEpoch: sess.PoolEpoch,
		}
		b, _ := json.Marshal(meta)
		if err := dc.SendText(string(b)); err != nil {
			log.Printf("webrtc: sendmeta %s: %v", sess.ID, err)
		}
	})

	// Per-session DataChannel message rate limit.
	// State is local to this closure; pion calls OnMessage serially so no lock needed.
	var (
		dcMsgCount    int
		dcWindowEnd   = time.Now().Add(time.Minute)
		dcMsgLimit    = s.cfg.DCMsgRateLimit
	)
	dc.OnMessage(func(msg pion.DataChannelMessage) {
		now := time.Now()
		if now.After(dcWindowEnd) {
			dcMsgCount = 0
			dcWindowEnd = now.Add(time.Minute)
		}
		dcMsgCount++
		if dcMsgCount > dcMsgLimit {
			log.Printf("webrtc: session %s DC rate limit exceeded — closing", sess.ID)
			s.metrics.RecordValidation(metrics.ValidationFail, 1.0)
			dc.Close() //nolint:errcheck
			return
		}
		// Use testRTT override when set (integration tests); otherwise use RTCP value.
		rtt := rttMs.Load()
		if override := s.testRTT.Load(); override != 0 {
			rtt = override
		}
		s.handleVerify(sessCtx, sess, dc, rtt, msg.Data)
	})

	// Tear down PC when session context expires.
	go func() {
		<-sessCtx.Done()
		pc.Close()
		s.metrics.RecordSession(metrics.SessionExpired)
	}()

	// Set remote description (the client's offer).
	if err := pc.SetRemoteDescription(offer); err != nil {
		pc.Close()
		http.Error(w, "set remote desc: "+err.Error(), http.StatusBadRequest)
		return
	}

	// Create answer.
	answer, err := pc.CreateAnswer(nil)
	if err != nil {
		pc.Close()
		http.Error(w, "create answer: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Gather ICE candidates before replying (suitable for test/dev environments).
	gatherDone := pion.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(answer); err != nil {
		pc.Close()
		http.Error(w, "set local desc: "+err.Error(), http.StatusInternalServerError)
		return
	}

	select {
	case <-gatherDone:
	case <-time.After(10 * time.Second):
		pc.Close()
		http.Error(w, "ICE gathering timeout", http.StatusGatewayTimeout)
		return
	}

	// Start frame-push and RTCP goroutines.
	go s.pushFrames(sessCtx, sess, videoTrack)
	go s.readRTCP(pc, &rttMs)

	// Return complete SDP answer.
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(pc.LocalDescription())
}

// handleVerify processes a VerifyMessage from the DataChannel.
// rttMs is the already-resolved RTT in milliseconds (caller selects RTCP value
// or test override before calling).
func (s *Server) handleVerify(
	ctx context.Context,
	sess *session.Session,
	dc *pion.DataChannel,
	rttMs int64,
	data []byte,
) {
	var vm VerifyMessage
	if err := json.Unmarshal(data, &vm); err != nil || vm.Type != "response" {
		return
	}

	// Build ValidateRequest — no session import needed in validator.
	samples := make([]validator.BehavioralSample, len(vm.Behavioral))
	for i, b := range vm.Behavioral {
		samples[i] = validator.BehavioralSample{T: b.T, X: b.X, Y: b.Y, EventType: b.EventType}
	}

	req := validator.ValidateRequest{
		SessionID:         sess.ID,
		PoolEpoch:         sess.PoolEpoch,
		Nonce:             vm.Nonce,
		ReportedFrame:     vm.ReportedFrame,
		ServerFrame:       sess.CurrentFrame.Load(),
		ClickX:            vm.ClickX,
		ClickY:            vm.ClickY,
		TimingSamples:     vm.TimingSamples,
		RTT:               rttMs,
		BehavioralSamples: samples,
	}

	result := s.validator.Validate(ctx, req)

	vr := VerifyResult{
		Type:     "result",
		Pass:     result.Pass,
		Token:    result.SignedToken,
		Reason:   result.FailReason,
		Escalate: result.Escalate,
	}
	b, _ := json.Marshal(vr)
	dc.SendText(string(b)) //nolint:errcheck
}

// pushFrames sends H.264 NALUs from the pool over the video track at 10 FPS.
// CRC is verified by pool.Read before each send.
// The pool RLock is acquired per frame (released immediately after WriteSample)
// so a hot/cold pool swap never blocks new sessions behind 30-second streams.
func (s *Server) pushFrames(ctx context.Context, sess *session.Session, track *pion.TrackLocalStaticSample) {
	ticker := time.NewTicker(frameDuration)
	defer ticker.Stop()

	var frameIdx uint32
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			p, release := s.hotcold.Acquire()
			frameCount := p.FrameCount()
			if frameCount == 0 {
				release()
				return
			}
			nalu, err := p.Read(frameIdx % frameCount)
			if err != nil {
				release()
				log.Printf("webrtc: pool read frame %d: %v", frameIdx, err)
				frameIdx++
				continue
			}
			writeErr := track.WriteSample(media.Sample{
				Data:     nalu,
				Duration: frameDuration,
			})
			release()
			if writeErr != nil {
				log.Printf("webrtc: write sample %d: %v", frameIdx, writeErr)
			} else {
				sess.CurrentFrame.Store(frameIdx)
			}
			frameIdx++
		}
	}
}

// readRTCP reads RTCP packets from all senders and updates rttMs from
// ReceiverReport DLSR/LSR fields.  RTT is measured from real RTCP data —
// no fixed constant is used.
func (s *Server) readRTCP(pc *pion.PeerConnection, rttMs *atomic.Int64) {
	for _, sender := range pc.GetSenders() {
		go func(sender *pion.RTPSender) {
			for {
				pkts, _, err := sender.ReadRTCP()
				if err != nil {
					return // PC closed
				}
				for _, pkt := range pkts {
					rr, ok := pkt.(*rtcp.ReceiverReport)
					if !ok {
						continue
					}
					for _, report := range rr.Reports {
						if report.LastSenderReport == 0 {
							continue
						}
						// RTT = now_ntp32 − LSR − DLSR  (units: 1/65536 s)
						now32 := NtpNow32()
						rtt32 := now32 - report.LastSenderReport - report.Delay
						ms := int64(rtt32) * 1000 / 65536
						if ms > 0 && ms <= maxPlausibleRTTMs {
							rttMs.Store(ms)
						}
					}
				}
			}
		}(sender)
	}
}

// NtpNow32 returns the low 32 bits of the current NTP timestamp.
// NTP epoch = 1 Jan 1900; unit = 1/65536 second (same as RTCP DLSR/LSR).
func NtpNow32() uint32 {
	const ntpEpoch uint64 = 2208988800
	t := time.Now()
	secs := uint64(t.Unix()) + ntpEpoch
	frac := uint64(t.Nanosecond()) * 65536 / 1_000_000_000
	return uint32(secs<<16) | uint32(frac)
}
