> **语言：** [English](../../diagrams/sequence-k8s.md) | **简体中文**

# LSDC 时序图：Kubernetes 部署

---

## SEQ-K8S-1：首次完整部署

```mermaid
sequenceDiagram
    participant OPS as 运维人员
    participant K8S as k8s API Server
    participant SCHED as Scheduler
    participant PVC as PersistentVolumeClaim
    participant JOB as producer Job Pod
    participant DEP as Deployment Controller
    participant IC as Init Container<br/>pool-copy
    participant SV as lsdc-server 容器
    participant HH as HealthHandler
    participant SVC as Service / Endpoints
    participant HPA as HPA Controller

    OPS->>K8S: kubectl apply -f manifests/

    Note over K8S: 创建命名空间与基础资源
    
    K8S->>K8S: 创建 Namespace: lsdc
    K8S->>K8S: 创建 ConfigMap: lsdc-config
    K8S->>K8S: 创建 Secret: lsdc-secrets
    K8S->>PVC: 创建 PVC: lsdc-pool（ReadWriteMany）
    PVC-->>K8S: 绑定至 PV

    Note over JOB,PVC: Producer 任务单次运行以填充帧池
    
    K8S->>JOB: 创建 Job: lsdc-producer
    SCHED->>JOB: 将 Pod 调度至节点
    activate JOB
    JOB->>JOB: 运行 producer 二进制程序<br/>渲染并编码帧数据
    JOB->>PVC: 将 .h264 + .idx 文件写入<br/>LSDC_POOL_PATH
    JOB-->>K8S: Job 完成（退出码 0）
    deactivate JOB
    

    K8S->>DEP: 创建 Deployment: lsdc（2 副本）
    SCHED->>DEP: 将各 Pod 调度至节点

    loop 针对每个副本 Pod
        DEP->>IC: 启动 Init Container<br/>挂载 PVC
        IC->>PVC: 复制帧池文件至本地 emptyDir
        IC-->>DEP: Init Container 退出（退出码 0）

        DEP->>SV: 启动 lsdc-server 容器
        activate SV
        SV->>SV: config.Load() — 校验环境变量<br/>LSDC_CONSOLE_SECRET >= 32 字节 ✓
        SV->>PVC: pool.Load(LSDC_POOL_PATH)<br/>mmap 映射 .h264/.idx 文件并校验 CRC32
        PVC-->>SV: NaluPool 就绪
        SV->>SV: HotColdPool.Initialize(pool, epoch=0)
        SV->>SV: AdminStore 初始化种子账号（仅首次运行）
        SV->>HH: setReady(true)
        deactivate SV

        K8S->>HH: GET /readyz
        HH-->>K8S: 200 OK
        Note over K8S: Pod 标记为 Ready
    end

    K8S->>SVC: 将 Pod IP 加入 Endpoints
    Note over SVC: Ingress 将流量路由至 Service

    K8S->>HPA: HPA 开始采集 CPU 指标
    Note over HPA: 基于 70% 目标 CPU 使用率<br/>在 2–10 副本间自动扩缩容
```

---

## SEQ-K8S-2：滚动更新（新服务端镜像）

```mermaid
sequenceDiagram
    participant OPS as 运维人员
    participant K8S as k8s API Server
    participant DEP as Deployment Controller
    participant NEW as 新 Pod
    participant IC as 新 Init Container
    participant NSV as 新 lsdc-server
    participant HH as 新 HealthHandler
    participant SVC as Service / Endpoints
    participant OLD as 旧 Pod
    participant OSV as 旧 lsdc-server

    OPS->>K8S: kubectl set image deployment/lsdc<br/>lsdc-server=lsdc-server:v2

    Note over NEW,HH: 新 Pod 启动就绪
    DEP->>NEW: 创建新 Pod（滚动策略<br/>maxUnavailable:0, maxSurge:1）
    NEW->>IC: 启动 Init Container
    IC->>IC: 从 PVC 复制帧池文件
    IC-->>NEW: Init Container 退出（退出码 0）

    NEW->>NSV: 启动新 lsdc-server 容器
    activate NSV
    NSV->>NSV: pool.Load() + HotColdPool.Initialize()
    NSV->>HH: setReady(true)
    deactivate NSV
    K8S->>HH: GET /readyz
    HH-->>K8S: 200 OK
    
    Note over K8S: 新 Pod 标记为 Ready

    K8S->>SVC: 将新 Pod IP 加入 Endpoints
    Note over SVC: 流量同时路由至新旧 Pod

    Note over OLD,OSV: 旧 Pod 优雅排空
    DEP->>OLD: 向旧 Pod 发送 SIGTERM

    Note over OLD: 优雅排空（35s 终止宽限期）
    OLD->>OSV: 收到 SIGTERM<br/>server.Shutdown(ctx, 35s)
    activate OSV
    OSV->>OSV: 停止接收新的 WebRTC offer
    OSV->>OSV: 等待活跃会话结束<br/>或在 35s 时强制关闭
    deactivate OSV

    K8S->>SVC: 从 Endpoints 移除旧 Pod IP
    Note over SVC: 不再向旧 Pod 路由新流量

    OLD-->>K8S: 容器退出（退出码 0，或 35s 时 SIGKILL）

    DEP->>DEP: 单步滚动更新完成
    Note over DEP: 对每个旧副本重复上述步骤<br/>直至全部替换完成

    Note over DEP: 滚动更新完成 — 所有副本均运行新镜像
```

---

## SEQ-K8S-3：帧池重新生成（重新运行 Producer）

```mermaid
sequenceDiagram
    participant OPS as 运维人员
    participant K8S as k8s API Server
    participant JOB as 新 producer Job Pod
    participant PVC as PersistentVolumeClaim
    participant AB as 管理员浏览器
    participant CA as ConsoleAPIHandler
    participant SW as swapper goroutine<br/>各服务端 Pod
    participant HC as HotColdPool<br/>各服务端 Pod
    participant WS as WSBroadcaster<br/>各服务端 Pod

    OPS->>K8S: kubectl apply -f producer-job-v2.yaml<br/>（新种子集或噪声参数）

    K8S->>JOB: 创建并调度 Job Pod
    activate JOB
    JOB->>JOB: 使用新参数运行 producer
    JOB->>PVC: 将新 .h264 + .idx 文件写入<br/>LSDC_POOL_PATH/v2/
    JOB-->>K8S: Job 完成（退出码 0）
    deactivate JOB

    Note over OPS,AB: 运维人员通过管理控制台触发手动切换
    OPS->>AB: 打开控制台 → Pool 页面
    AB->>CA: POST /console/api/pool/swap<br/>{newPoolPath: "/data/pool/v2"}<br/>+ Cookie + CSRF

    Note over CA,SW: 各服务端 Pod 上执行 SEQ-POOL-3
    CA->>SW: HotColdPool.RequestSwap(newPoolPath)
    activate SW
    SW->>SW: 从 PVC/v2 加载新 NaluPool
    SW->>HC: 原子指针交换 + epoch++
    deactivate SW

    HC->>WS: MetricsSnapshot（新 poolEpoch）
    WS->>AB: WebSocket 帧<br/>{type:"pool_swapped", newEpoch: N}
    AB->>AB: Pool 页面显示新 epoch

    Note over HC: 排空后释放旧 mmap<br/>（见 SEQ-POOL-1 / SEQ-POOL-2）
    Note over K8S: producer Job 可删除<br/>或保留以供审计
```
