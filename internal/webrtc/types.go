// Package webrtc implements the LSDC WebRTC CAPTCHA server.
// It uses pion/webrtc v3 for WebRTC and serves POST /offer.
package webrtc

// SessionMeta is sent by the server on DataChannel open (server → browser).
type SessionMeta struct {
	Type        string `json:"type"`        // always "challenge"
	SessionID   string `json:"sessionID"`
	Nonce       string `json:"nonce"`       // 64-char hex, single-use
	TargetFrame int    `json:"targetFrame"` // informational; client uses current frame
	PoolEpoch   uint64 `json:"poolEpoch"`
}

// VerifyMessage is sent by the browser after the user clicks (browser → server).
type VerifyMessage struct {
	Type          string             `json:"type"`          // always "response"
	Nonce         string             `json:"nonce"`
	ReportedFrame uint32             `json:"reportedFrame"`
	ClickX        float32            `json:"clickX"`
	ClickY        float32            `json:"clickY"`
	TimingSamples []int64            `json:"timingSamples"`
	Behavioral    []BehavioralSample `json:"behavioral"`
}

// BehavioralSample mirrors validator.BehavioralSample for JSON (de)serialisation.
type BehavioralSample struct {
	T         int64   `json:"t"`
	X         float32 `json:"x"`
	Y         float32 `json:"y"`
	EventType string  `json:"eventType"`
}

// VerifyResult is sent by the server after validation (server → browser).
type VerifyResult struct {
	Type     string `json:"type"`     // always "result"
	Pass     bool   `json:"pass"`
	Token    string `json:"token"`    // non-empty only on pass
	Reason   string `json:"reason"`
	Escalate bool   `json:"escalate"`
}
