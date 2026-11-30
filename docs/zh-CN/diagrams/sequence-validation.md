> **语言：** [English](../../diagrams/sequence-validation.md) | **简体中文**

# LSDC 时序图：校验流水线

校验流水线在 `Validator` 组件内部顺序执行 7 个阶段。阶段编号为 1–7；首个失败的阶段会立即短路整个流水线，并返回 `Pass: false` 及对应 `FailStage: N` 的 `ValidationResult`。

各阶段关键词：nonce、epoch、帧映射、容差窗口、空间校验、行为评分、决策。

阶段汇总：
| 阶段 | 名称 | 说明 |
|---|---|---|
| 1 | Nonce 校验 | `NonceStore.Consume` — 防止重放攻击 |
| 2 | Epoch 校验 | 会话的 `PoolEpoch` 须与当前热池 epoch 一致 |
| 3 | 帧映射 | 借助 RTCP RTT 将客户端上报的帧索引映射至服务端时钟 |
| 4 | 容差窗口 | 上报帧索引须落在服务端预期帧的 ±2 帧范围内 |
| 5 | 空间校验 | 点击坐标须位于该帧对应的目标区域内 |
| 6 | 行为评分 | `BehavioralScorer.Score` — 人类似然分须高于阈值 |
| 7 | 决策 | 全部阶段通过 → 签发带签名的通行令牌 |

---

## SEQ-VAL-1：正常路径

```mermaid
sequenceDiagram
    participant B as 浏览器
    participant DC as DataChannelHandler
    participant V as Validator
    participant NS as NonceStore
    participant HC as HotColdPool
    participant BS as BehavioralScorer
    participant MC as MetricsCollector

    B->>DC: DataChannel 消息<br/>{type:"response", nonce, reportedFrame,<br/> clickX, clickY, timingSamples[]}

    DC->>V: Validate(ValidationRequest)
    activate V

    Note over V,NS: 阶段 1 — Nonce 校验
    V->>NS: Consume(nonce)
    NS-->>V: ok（nonce 已标记为已消费）

    Note over V,HC: 阶段 2 — Epoch 校验
    V->>HC: CurrentEpoch()
    HC-->>V: epoch
    V->>V: session.PoolEpoch == epoch ✓

    Note over V: 阶段 3 — 帧映射（使用 RTCP 读取器测得的 RTT）
    Note over V: 阶段 4 — 容差窗口 |reportedFrame - expectedFrame| <= 2
    V->>V: expectedFrame = serverClock - RTT/2
    V->>V: |reportedFrame - expectedFrame| <= 2 ✓

    Note over V: 阶段 5 — 空间校验
    V->>V: targetRegion = frameRegion(expectedFrame)
    V->>V: (clickX, clickY) ∈ targetRegion ✓
    

    Note over V,BS: 阶段 6 — 行为评分
    V->>BS: Score(behavioralSamples[])
    BS-->>V: score=0.91（阈值 0.70）✓
    

    Note over V: 阶段 7 — 决策
    V->>V: 签发令牌（HMAC-SHA256）
    V-->>DC: ValidationResult{Pass:true, SignedToken, FailStage:0}

    deactivate V

    DC->>MC: Increment("validations.pass")<br/>Record(fraud_score=0.09)
    DC->>B: DataChannel 消息<br/>{type:"result", pass:true, token}
```

---

## SEQ-VAL-2：Nonce 重放

```mermaid
sequenceDiagram
    participant B as 浏览器
    participant DC as DataChannelHandler
    participant V as Validator
    participant NS as NonceStore
    participant MC as MetricsCollector

    B->>DC: DataChannel 消息<br/>{type:"response", nonce:"[已复用]", ...}
    DC->>V: Validate(ValidationRequest)
    activate V

    Note over V,NS: 阶段 1 — Nonce 校验
    V->>NS: Consume(nonce)
    NS-->>V: ErrNonceReplayed

    V-->>DC: ValidationResult{Pass:false, FailStage:1,<br/> FailReason:"nonce_replay"}
    deactivate V
    DC->>MC: Increment("validations.fail")<br/>Record(stage=1, reason="nonce_replay")
    DC->>B: DataChannel 消息<br/>{type:"result", pass:false, reason:"nonce_replay"}
```

---

## SEQ-VAL-3：过期 Epoch

```mermaid
sequenceDiagram
    participant B as 浏览器
    participant DC as DataChannelHandler
    participant V as Validator
    participant NS as NonceStore
    participant HC as HotColdPool
    participant MC as MetricsCollector

    Note over HC: 会话创建后发生了帧池切换<br/>epoch 由 E 递增至 E+1

    B->>DC: DataChannel 消息<br/>{type:"response", nonce, reportedFrame, ...}
    DC->>V: Validate(ValidationRequest)<br/>  session.PoolEpoch = E
    activate V

    Note over V,NS: 阶段 1 — Nonce 校验
    V->>NS: Consume(nonce)
    NS-->>V: ok

    Note over V,HC: 阶段 2 — Epoch 校验
    V->>HC: CurrentEpoch()
    HC-->>V: epoch = E+1
    V->>V: session.PoolEpoch (E) != currentEpoch (E+1) ✗

    V-->>DC: ValidationResult{Pass:false, FailStage:2,<br/> FailReason:"stale_epoch"}
    deactivate V
    DC->>MC: Increment("validations.fail")<br/>Record(stage=2, reason="stale_epoch")
    DC->>B: DataChannel 消息<br/>{type:"result", pass:false, reason:"stale_epoch"}
```

---

## SEQ-VAL-4：帧索引超出容差范围

```mermaid
sequenceDiagram
    participant B as 浏览器
    participant DC as DataChannelHandler
    participant V as Validator
    participant NS as NonceStore
    participant HC as HotColdPool
    participant MC as MetricsCollector

    B->>DC: DataChannel 消息<br/>{type:"response", reportedFrame=42, ...}
    DC->>V: Validate(ValidationRequest)
    activate V

    V->>NS: Consume(nonce)
    NS-->>V: ok

    V->>HC: CurrentEpoch()
    HC-->>V: epoch（匹配）✓

    Note over V: 阶段 3 — 帧映射 — expectedFrame = 55（经 RTCP RTT 计算）
    Note over V: 阶段 4 — 容差窗口 — |42 - 55| = 13 > 2 ✗

    V-->>DC: ValidationResult{Pass:false, FailStage:4,<br/> FailReason:"frame_out_of_tolerance"}
    deactivate V
    DC->>MC: Increment("validations.fail")<br/>Record(stage=4, reason="frame_out_of_tolerance")
    DC->>B: DataChannel 消息<br/>{type:"result", pass:false, reason:"frame_out_of_tolerance"}
```

---

## SEQ-VAL-5：点击位置错误

```mermaid
sequenceDiagram
    participant B as 浏览器
    participant DC as DataChannelHandler
    participant V as Validator
    participant NS as NonceStore
    participant HC as HotColdPool
    participant MC as MetricsCollector

    B->>DC: DataChannel 消息<br/>{type:"response", clickX=10, clickY=10, ...}
    DC->>V: Validate(ValidationRequest)
    activate V

    V->>NS: Consume(nonce)
    NS-->>V: ok

    V->>HC: CurrentEpoch()
    HC-->>V: epoch（匹配）✓

    Note over V: 阶段 3 — 帧映射 ✓
    Note over V: 阶段 4 — 容差窗口 ✓

    Note over V: 阶段 5 — 空间校验 targetRegion = {x:150-200, y:100-140}，(10,10) ∉ targetRegion ✗

    V-->>DC: ValidationResult{Pass:false, FailStage:5,<br/> FailReason:"wrong_position"}
    deactivate V
    DC->>MC: Increment("validations.fail")<br/>Record(stage=5, reason="wrong_position")
    DC->>B: DataChannel 消息<br/>{type:"result", pass:false, reason:"wrong_position"}
```

---

## SEQ-VAL-6：高欺诈分 — 升级至二次挑战

```mermaid
sequenceDiagram
    participant B as 浏览器
    participant DC as DataChannelHandler
    participant V as Validator
    participant NS as NonceStore
    participant HC as HotColdPool
    participant BS as BehavioralScorer
    participant MC as MetricsCollector

    B->>DC: DataChannel 消息<br/>{type:"response", behavioralSamples:[...类机器人特征...]}
    DC->>V: Validate(ValidationRequest)
    activate V

    V->>NS: Consume(nonce)
    NS-->>V: ok

    V->>HC: CurrentEpoch()
    HC-->>V: epoch（匹配）✓

    Note over V: 阶段 3–5 通过 ✓

    Note over V,BS: 阶段 6 — 行为评分
    V->>BS: Score(behavioralSamples[])
    BS-->>V: score=0.35（阈值 0.70）✗<br/>fraud_score=0.65

    V-->>DC: ValidationResult{Pass:false, FailStage:6,<br/> FailReason:"high_fraud_score",<br/> Escalate:true, FraudScore:0.65}
    deactivate V
    DC->>MC: Increment("validations.escalate")<br/>Record(stage=6, fraud_score=0.65)
    DC->>B: DataChannel 消息<br/>{type:"result", pass:false,<br/> reason:"high_fraud_score", escalate:true}

    Note over B,DC: 浏览器触发二次挑战流程<br/>（新建会话，采用更高难度参数）
```

---

## SEQ-VAL-7：MetricsCollector 指标观测

```mermaid
sequenceDiagram
    participant V as Validator
    participant BS as BehavioralScorer
    participant DC as DataChannelHandler
    participant MC as MetricsCollector
    participant WS as WSBroadcaster
    participant AB as 管理员浏览器

    Note over V,DC: 每次流水线执行后（通过 / 失败 / 升级）

    alt 通过（到达阶段 7）
        DC->>MC: Increment("validations.pass")
        DC->>MC: RecordGauge("fraud_score", score)
    else 在阶段 N 失败
        DC->>MC: Increment("validations.fail")
        DC->>MC: RecordGauge("fail_stage", N)
        DC->>MC: RecordLabel("fail_reason", reason)
    else 升级（阶段 6 疑似欺诈）
        DC->>MC: Increment("validations.escalate")
        DC->>MC: RecordGauge("fraud_score", fraudScore)
    end

    Note over MC: 1 秒定时器触发
    activate MC
    MC->>MC: Snapshot{activeSessions, validationsPerSec,<br/> passRate, poolEpoch, timestamp}
    MC->>WS: channel 发送 MetricsSnapshot
    deactivate MC

    WS->>AB: WebSocket JSON 帧<br/>{type:"metrics", data:{...snapshot...}}
    Note over AB: 仪表盘更新通过率、<br/>欺诈分直方图与各阶段失败分布
```
