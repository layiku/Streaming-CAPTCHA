> **语言：** [English](../../diagrams/sequence-pool-swap.md) | **简体中文**

# LSDC 时序图：帧池切换生命周期

核心概念：
- **refcount**：当前在热池上持有 `RLock` 的活跃 `FramePusher` goroutine 数量
- **epoch**：每次成功切换时递增的 `uint64` 计数器；在会话创建时记录到会话上
- **drain timeout（排空超时）**：35 秒窗口，等待进行中的会话自然结束，超时后触发强制排空
- **Munmap**：当所有读取方释放 `RLock` 后，调用 `syscall.Munmap` 释放旧的 mmap 映射区域
- **AuditLog**：每次由管理员发起的切换都会在执行前记入审计日志

---

## SEQ-POOL-1：常规切换周期（定时触发）

```mermaid
sequenceDiagram
    participant T as 10 分钟定时器
    participant SW as swapper goroutine
    participant HC as HotColdPool
    participant CP as ColdPool - NaluPool C
    participant HP as HotPool - NaluPool H
    participant FP as FramePushers x N
    participant MC as MetricsCollector

    T->>SW: tick（10 分钟间隔）
    activate SW
    SW->>CP: pool.Load(newPoolDir)<br/>mmap 映射全部 .h264/.idx 文件
    CP-->>SW: NaluPool C 就绪

    SW->>HC: RLock — 检查 refcount
    HC-->>SW: refcount（N 个活跃读取方）
    SW->>HC: RUnlock

    Note over SW,HC: 排他写锁窗口
        SW->>HC: Lock（排他写锁）
        Note over FP,HC: 既有 RLock 持有方完成当前帧读取后释放读锁
        HC->>HC: atomicSwap: hotPtr = C
        HC->>HC: epoch++ (uint64)
        HC->>HC: Unlock


    HC->>MC: Set("pool.epoch", epoch)

    Note over HP: 旧热池（H）已不可达 — 等待所有切换前的 RLock 排空
    HC->>HC: 等待 refcount == 0<br/>（所有切换前读取方均已释放）
    HC->>HP: syscall.Munmap(mmapRegion)
    HP-->>HC: 旧 mmap 已释放
    Note over HP: NaluPool H 可被 GC 回收

    deactivate SW
    SW->>T: 重置定时器（10 分钟后再次切换）
```

---

## SEQ-POOL-2：存在活跃会话时的切换（排空处理）

```mermaid
sequenceDiagram
    participant SW as swapper goroutine
    participant HC as HotColdPool
    participant FP as 活跃 FramePushers
    participant SS as SessionStore
    participant CTX as 会话上下文
    participant HP as 旧 HotPool

    activate SW

    Note over SW,HC: 排他写锁窗口
    SW->>HC: Lock（排他写锁）
    HC->>HC: atomicSwap: hotPtr = C
    HC->>HC: epoch++
    HC->>HC: Unlock

    Note over HC,FP: 切换前的 FramePushers 仍在旧 mmap 区域<br/>（NaluPool H）上持有 RLock

    SW->>SW: 启动排空超时计时器（35s）

    loop 每 100ms 轮询 refcount
        SW->>HC: 检查 refcount
        HC-->>SW: refcount > 0（仍有活跃会话）
    end

    Note over SW: 排空超时 35s 已到 — refcount 仍大于 0，执行强制排空
    SW->>SS: ListSessionsOlderThan(maxAge=30s)
    SS-->>SW: 过期会话 ID 列表[]

    loop 针对每个过期会话
        SW->>CTX: context.Cancel(sessionID)
        CTX-->>FP: ctx.Done() → FramePusher 退出<br/>释放 RLock
    end

    SW->>HC: 检查 refcount
    HC-->>SW: refcount == 0

    SW->>HP: syscall.Munmap(mmapRegion)
    HP-->>SW: 旧 mmap 已释放
    deactivate SW
```

---

## SEQ-POOL-3：管理控制台触发手动切换

```mermaid
sequenceDiagram
    participant AB as 管理员浏览器
    participant CA as ConsoleAPIHandler
    participant AH as AuthHandler
    participant AL as AuditLog
    participant HC as HotColdPool
    participant SW as swapper goroutine
    participant WS as WSBroadcaster
    participant MC as MetricsCollector

    AB->>CA: POST /console/api/pool/swap<br/>{newPoolPath: "/data/pool-v2"}<br/>+ 会话 Cookie + X-CSRF-Token

    CA->>AH: ValidateCookie(cookie)
    AH-->>CA: 管理员身份验证通过
    CA->>AH: ValidateCSRF(token)
    AH-->>CA: CSRF 校验通过

    CA->>AL: AuditLog.Append({actor, action:"pool.swap",<br/> target:newPoolPath, result:"pending"})

    CA->>HC: RequestSwap(newPoolPath)
    HC->>SW: 通知 swap channel（非阻塞发送）
    HC-->>CA: 切换请求已入队

    CA-->>AB: 202 Accepted {message:"swap enqueued"}

    Note over SW: swapper goroutine 被信号唤醒
    activate SW
    SW->>SW: 执行 SEQ-POOL-1（若存在活跃会话<br/>则执行 SEQ-POOL-2）

    SW->>MC: Set("pool.epoch", newEpoch)
    MC->>WS: MetricsSnapshot（epoch 已更新）
    WS->>AB: WebSocket JSON<br/>{type:"metrics", data:{poolEpoch: newEpoch}}
    deactivate SW

    SW->>AL: AuditLog.Append({actor:"system",<br/> action:"pool.swap", result:"success",<br/> newEpoch: uint64})
```

---

## SEQ-POOL-4：服务端启动加载帧池

```mermaid
sequenceDiagram
    participant IC as Init Container<br/>pool-copy 任务
    participant PVC as PersistentVolumeClaim
    participant SV as lsdc-server 主进程
    participant PL as pool.Load
    participant HC as HotColdPool
    participant HH as HealthHandler
    participant SW as swapper goroutine
    participant K8S as k8s kubelet

    IC->>PVC: 将 .h264 + .idx 文件复制到<br/>LSDC_POOL_PATH
    IC-->>SV: Init Container 退出（退出码 0）<br/>服务端容器启动

    Note over SV,HC: 服务端初始化
    
    SV->>SV: config.Load() — 读取环境变量
    activate SV
    SV->>PL: pool.Load(LSDC_POOL_PATH)
    activate PL
    PL->>PL: 打开并 mmap 映射全部 .h264/.idx 文件
    PL->>PL: 对每条 .idx 记录校验 CRC32
    PL-->>SV: NaluPool（热池）
    deactivate PL

    SV->>HC: HotColdPool.Initialize(hotPool, epoch=0)
    HC-->>SV: 就绪
    

    SV->>HH: setReady(true)
    deactivate SV
    HH-->>K8S: GET /readyz → 200 OK
    Note over K8S: kubelet 将 Pod 标记为 Ready<br/>Service 开始向该 Pod 路由流量

    SV->>SW: 启动 goroutine(swapper, 10 分钟定时器)
    Note over SW: swapper 空闲 — 等待定时器<br/>或管理员切换信号
```
