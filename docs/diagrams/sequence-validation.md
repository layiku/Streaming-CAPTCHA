> **Language:** **English** | [简体中文](../zh-CN/diagrams/sequence-validation.md)

# LSDC Sequence Diagrams: Validation Pipeline

The validation pipeline runs 7 sequential stages inside the `Validator`
component. Stages are numbered 1–7; the first failing stage short-circuits the
pipeline and returns a `ValidationResult` with `Pass: false` and `FailStage: N`.

Stage keywords: nonce, epoch, frame mapping, tolerance, spatial, behavioral, decision.

Stage summary:
| Stage | Name | Description |
|---|---|---|
| 1 | Nonce check | `NonceStore.Consume` — replay prevention |
| 2 | Epoch check | Session `PoolEpoch` matches current hot pool epoch |
| 3 | Frame mapping | Map client-reported frame index to server clock using RTCP RTT |
| 4 | Tolerance window | Reported frame within ±2 frames of server-expected frame |
| 5 | Spatial check | Click coordinates within the target region for that frame |
| 6 | Behavioral scoring | `BehavioralScorer.Score` — human-likelihood above threshold |
| 7 | Decision | All stages passed → issue signed token |

---

## SEQ-VAL-1: Happy Path

```mermaid
sequenceDiagram
    participant B as Browser
    participant DC as DataChannelHandler
    participant V as Validator
    participant NS as NonceStore
    participant HC as HotColdPool
    participant BS as BehavioralScorer
    participant MC as MetricsCollector

    B->>DC: DataChannel msg<br/>{type:"response", nonce, reportedFrame,<br/> clickX, clickY, timingSamples[]}

    DC->>V: Validate(ValidationRequest)
    activate V

    Note over V,NS: Stage 1 — Nonce check
    V->>NS: Consume(nonce)
    NS-->>V: ok (nonce marked consumed)

    Note over V,HC: Stage 2 — Epoch check
    V->>HC: CurrentEpoch()
    HC-->>V: epoch
    V->>V: session.PoolEpoch == epoch ✓

    Note over V: Stage 3 — Frame mapping (RTT from RTCP reader)
    Note over V: Stage 4 — Tolerance window |reportedFrame - expectedFrame| <= 2
    V->>V: expectedFrame = serverClock - RTT/2
    V->>V: |reportedFrame - expectedFrame| <= 2 ✓

    Note over V: Stage 5 — Spatial check
    V->>V: targetRegion = frameRegion(expectedFrame)
    V->>V: (clickX, clickY) ∈ targetRegion ✓
    

    Note over V,BS: Stage 6 — Behavioral scoring
    V->>BS: Score(behavioralSamples[])
    BS-->>V: score=0.91 (threshold 0.70) ✓
    

    Note over V: Stage 7 — Decision
    V->>V: sign token (HMAC-SHA256)
    V-->>DC: ValidationResult{Pass:true, SignedToken, FailStage:0}

    deactivate V

    DC->>MC: Increment("validations.pass")<br/>Record(fraud_score=0.09)
    DC->>B: DataChannel msg<br/>{type:"result", pass:true, token}
```

---

## SEQ-VAL-2: Nonce Replay

```mermaid
sequenceDiagram
    participant B as Browser
    participant DC as DataChannelHandler
    participant V as Validator
    participant NS as NonceStore
    participant MC as MetricsCollector

    B->>DC: DataChannel msg<br/>{type:"response", nonce:"<reused>", ...}
    DC->>V: Validate(ValidationRequest)
    activate V

    Note over V,NS: Stage 1 — Nonce check
    V->>NS: Consume(nonce)
    NS-->>V: ErrNonceReplayed

    V-->>DC: ValidationResult{Pass:false, FailStage:1,<br/> FailReason:"nonce_replay"}
    deactivate V
    DC->>MC: Increment("validations.fail")<br/>Record(stage=1, reason="nonce_replay")
    DC->>B: DataChannel msg<br/>{type:"result", pass:false, reason:"nonce_replay"}
```

---

## SEQ-VAL-3: Stale Epoch

```mermaid
sequenceDiagram
    participant B as Browser
    participant DC as DataChannelHandler
    participant V as Validator
    participant NS as NonceStore
    participant HC as HotColdPool
    participant MC as MetricsCollector

    Note over HC: Pool swap occurred after session was created<br/>epoch incremented from E to E+1

    B->>DC: DataChannel msg<br/>{type:"response", nonce, reportedFrame, ...}
    DC->>V: Validate(ValidationRequest)<br/>  session.PoolEpoch = E
    activate V

    Note over V,NS: Stage 1 — Nonce check
    V->>NS: Consume(nonce)
    NS-->>V: ok

    Note over V,HC: Stage 2 — Epoch check
    V->>HC: CurrentEpoch()
    HC-->>V: epoch = E+1
    V->>V: session.PoolEpoch (E) != currentEpoch (E+1) ✗

    V-->>DC: ValidationResult{Pass:false, FailStage:2,<br/> FailReason:"stale_epoch"}
    deactivate V
    DC->>MC: Increment("validations.fail")<br/>Record(stage=2, reason="stale_epoch")
    DC->>B: DataChannel msg<br/>{type:"result", pass:false, reason:"stale_epoch"}
```

---

## SEQ-VAL-4: Frame Outside Tolerance

```mermaid
sequenceDiagram
    participant B as Browser
    participant DC as DataChannelHandler
    participant V as Validator
    participant NS as NonceStore
    participant HC as HotColdPool
    participant MC as MetricsCollector

    B->>DC: DataChannel msg<br/>{type:"response", reportedFrame=42, ...}
    DC->>V: Validate(ValidationRequest)
    activate V

    V->>NS: Consume(nonce)
    NS-->>V: ok

    V->>HC: CurrentEpoch()
    HC-->>V: epoch (matches) ✓

    Note over V: Stage 3 — Frame mapping — expectedFrame = 55 (via RTCP RTT)
    Note over V: Stage 4 — Tolerance window — |42 - 55| = 13 > 2 ✗

    V-->>DC: ValidationResult{Pass:false, FailStage:4,<br/> FailReason:"frame_out_of_tolerance"}
    deactivate V
    DC->>MC: Increment("validations.fail")<br/>Record(stage=4, reason="frame_out_of_tolerance")
    DC->>B: DataChannel msg<br/>{type:"result", pass:false, reason:"frame_out_of_tolerance"}
```

---

## SEQ-VAL-5: Wrong Click Position

```mermaid
sequenceDiagram
    participant B as Browser
    participant DC as DataChannelHandler
    participant V as Validator
    participant NS as NonceStore
    participant HC as HotColdPool
    participant MC as MetricsCollector

    B->>DC: DataChannel msg<br/>{type:"response", clickX=10, clickY=10, ...}
    DC->>V: Validate(ValidationRequest)
    activate V

    V->>NS: Consume(nonce)
    NS-->>V: ok

    V->>HC: CurrentEpoch()
    HC-->>V: epoch (matches) ✓

    Note over V: Stage 3 — Frame mapping ✓
    Note over V: Stage 4 — Tolerance window ✓

    Note over V: Stage 5 — Spatial check targetRegion = {x:150-200, y:100-140} (10,10) ∉ targetRegion ✗

    V-->>DC: ValidationResult{Pass:false, FailStage:5,<br/> FailReason:"wrong_position"}
    deactivate V
    DC->>MC: Increment("validations.fail")<br/>Record(stage=5, reason="wrong_position")
    DC->>B: DataChannel msg<br/>{type:"result", pass:false, reason:"wrong_position"}
```

---

## SEQ-VAL-6: High Fraud Score — Escalate to Secondary Challenge

```mermaid
sequenceDiagram
    participant B as Browser
    participant DC as DataChannelHandler
    participant V as Validator
    participant NS as NonceStore
    participant HC as HotColdPool
    participant BS as BehavioralScorer
    participant MC as MetricsCollector

    B->>DC: DataChannel msg<br/>{type:"response", behavioralSamples:[...bot-like...]}
    DC->>V: Validate(ValidationRequest)
    activate V

    V->>NS: Consume(nonce)
    NS-->>V: ok

    V->>HC: CurrentEpoch()
    HC-->>V: epoch (matches) ✓

    Note over V: Stages 3–5 pass ✓

    Note over V,BS: Stage 6 — Behavioral scoring
    V->>BS: Score(behavioralSamples[])
    BS-->>V: score=0.35 (threshold 0.70) ✗<br/>fraud_score=0.65

    V-->>DC: ValidationResult{Pass:false, FailStage:6,<br/> FailReason:"high_fraud_score",<br/> Escalate:true, FraudScore:0.65}
    deactivate V
    DC->>MC: Increment("validations.escalate")<br/>Record(stage=6, fraud_score=0.65)
    DC->>B: DataChannel msg<br/>{type:"result", pass:false,<br/> reason:"high_fraud_score", escalate:true}

    Note over B,DC: Browser triggers secondary challenge flow<br/>(new session, harder parameters)
```

---

## SEQ-VAL-7: MetricsCollector Observation

```mermaid
sequenceDiagram
    participant V as Validator
    participant BS as BehavioralScorer
    participant DC as DataChannelHandler
    participant MC as MetricsCollector
    participant WS as WSBroadcaster
    participant AB as Admin Browser

    Note over V,DC: After every pipeline run (pass / fail / escalate)

    alt Pass (stage 7 reached)
        DC->>MC: Increment("validations.pass")
        DC->>MC: RecordGauge("fraud_score", score)
    else Fail at stage N
        DC->>MC: Increment("validations.fail")
        DC->>MC: RecordGauge("fail_stage", N)
        DC->>MC: RecordLabel("fail_reason", reason)
    else Escalate (stage 6 fraud)
        DC->>MC: Increment("validations.escalate")
        DC->>MC: RecordGauge("fraud_score", fraudScore)
    end

    Note over MC: 1-second ticker fires
    activate MC
    MC->>MC: Snapshot{activeSessions, validationsPerSec,<br/> passRate, poolEpoch, timestamp}
    MC->>WS: channel send MetricsSnapshot
    deactivate MC

    WS->>AB: WebSocket JSON frame<br/>{type:"metrics", data:{...snapshot...}}
    Note over AB: Dashboard updates pass rate,<br/> fraud score histogram, fail-stage breakdown
```
