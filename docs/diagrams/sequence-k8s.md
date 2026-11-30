> **Language:** **English** | [简体中文](../zh-CN/diagrams/sequence-k8s.md)

# LSDC Sequence Diagrams: Kubernetes Deployment

---

## SEQ-K8S-1: Full First-Time Deployment

```mermaid
sequenceDiagram
    participant OPS as Operator
    participant K8S as k8s API Server
    participant SCHED as Scheduler
    participant PVC as PersistentVolumeClaim
    participant JOB as producer Job Pod
    participant DEP as Deployment Controller
    participant IC as Init Container<br/>(pool-copy)
    participant SV as lsdc-server Container
    participant HH as HealthHandler
    participant SVC as Service / Endpoints
    participant HPA as HPA Controller

    OPS->>K8S: kubectl apply -f manifests/

    Note over K8S: Namespace and resource creation
    
    K8S->>K8S: create Namespace: lsdc
    K8S->>K8S: create ConfigMap: lsdc-config
    K8S->>K8S: create Secret: lsdc-secrets
    K8S->>PVC: create PVC: lsdc-pool (ReadWriteMany)
    PVC-->>K8S: bound to PV

    Note over JOB,PVC: Producer job runs once to populate pool
    
    K8S->>JOB: create Job: lsdc-producer
    SCHED->>JOB: schedule pod on node
    activate JOB
    JOB->>JOB: producer binary runs<br/>render + encode frames
    JOB->>PVC: write .h264 + .idx files<br/>to LSDC_POOL_PATH
    JOB-->>K8S: Job completed (exit 0)
    deactivate JOB
    

    K8S->>DEP: create Deployment: lsdc (2 replicas)
    SCHED->>DEP: schedule pods on nodes

    loop for each replica pod
        DEP->>IC: init container starts<br/>mounts PVC
        IC->>PVC: copy pool files to local emptyDir
        IC-->>DEP: init container exits 0

        DEP->>SV: lsdc-server container starts
        activate SV
        SV->>SV: config.Load() — env vars validated<br/>LSDC_CONSOLE_SECRET >= 32 bytes ✓
        SV->>PVC: pool.Load(LSDC_POOL_PATH)<br/>mmap .h264/.idx files + CRC32 validate
        PVC-->>SV: NaluPool ready
        SV->>SV: HotColdPool.Initialize(pool, epoch=0)
        SV->>SV: AdminStore seed (first-run only)
        SV->>HH: setReady(true)
        deactivate SV

        K8S->>HH: GET /readyz
        HH-->>K8S: 200 OK
        Note over K8S: pod marked Ready
    end

    K8S->>SVC: add pod IPs to Endpoints
    Note over SVC: Ingress routes traffic to Service

    K8S->>HPA: HPA begins CPU metrics collection
    Note over HPA: scale between 2–10 replicas<br/>based on CPU target 70%
```

---

## SEQ-K8S-2: Rolling Update (New Server Image)

```mermaid
sequenceDiagram
    participant OPS as Operator
    participant K8S as k8s API Server
    participant DEP as Deployment Controller
    participant NEW as New Pod
    participant IC as Init Container (new)
    participant NSV as New lsdc-server
    participant HH as HealthHandler (new)
    participant SVC as Service / Endpoints
    participant OLD as Old Pod
    participant OSV as Old lsdc-server

    OPS->>K8S: kubectl set image deployment/lsdc<br/>lsdc-server=lsdc-server:v2

    Note over NEW,HH: New pod comes up
    DEP->>NEW: create new pod (rolling strategy<br/>maxUnavailable:0, maxSurge:1)
    NEW->>IC: init container starts
    IC->>IC: copy pool files from PVC
    IC-->>NEW: init container exits 0

    NEW->>NSV: new lsdc-server container starts
    activate NSV
    NSV->>NSV: pool.Load() + HotColdPool.Initialize()
    NSV->>HH: setReady(true)
    deactivate NSV
    K8S->>HH: GET /readyz
    HH-->>K8S: 200 OK
    
    Note over K8S: new pod marked Ready

    K8S->>SVC: add new pod IP to Endpoints
    Note over SVC: traffic now flows to both old and new pods

    Note over OLD,OSV: Old pod graceful drain
    DEP->>OLD: send SIGTERM to old pod

    Note over OLD: graceful drain (35s termination grace period)
    OLD->>OSV: SIGTERM received<br/>server.Shutdown(ctx, 35s)
    activate OSV
    OSV->>OSV: stop accepting new WebRTC offers
    OSV->>OSV: wait for active sessions to complete<br/>or force-close at 35s
    deactivate OSV

    K8S->>SVC: remove old pod IP from Endpoints
    Note over SVC: no new traffic to old pod

    OLD-->>K8S: container exits 0 (or SIGKILL at 35s)

    DEP->>DEP: rollout step complete
    Note over DEP: repeat for each old replica<br/>until all replaced (rolling)

    Note over DEP: rollout complete — all replicas on new image
```

---

## SEQ-K8S-3: Pool Regeneration (Producer Re-Run)

```mermaid
sequenceDiagram
    participant OPS as Operator
    participant K8S as k8s API Server
    participant JOB as New producer Job Pod
    participant PVC as PersistentVolumeClaim
    participant AB as Admin Browser
    participant CA as ConsoleAPIHandler
    participant SW as swapper goroutine<br/>(each server pod)
    participant HC as HotColdPool<br/>(each server pod)
    participant WS as WSBroadcaster<br/>(each server pod)

    OPS->>K8S: kubectl apply -f producer-job-v2.yaml<br/>(new seed set or noise params)

    K8S->>JOB: create + schedule Job pod
    activate JOB
    JOB->>JOB: producer runs with new parameters
    JOB->>PVC: write new .h264 + .idx files<br/>to LSDC_POOL_PATH/v2/
    JOB-->>K8S: Job completed (exit 0)
    deactivate JOB

    Note over OPS,AB: Operator triggers manual swap via admin console
    OPS->>AB: open console → Pool page
    AB->>CA: POST /console/api/pool/swap<br/>{newPoolPath: "/data/pool/v2"}<br/>+ cookie + CSRF

    Note over CA,SW: SEQ-POOL-3 executes on each server pod
    CA->>SW: HotColdPool.RequestSwap(newPoolPath)
    activate SW
    SW->>SW: load new NaluPool from PVC/v2
    SW->>HC: atomic pointer swap + epoch++
    deactivate SW

    HC->>WS: MetricsSnapshot (new poolEpoch)
    WS->>AB: WebSocket frame<br/>{type:"pool_swapped", newEpoch: N}
    AB->>AB: Pool page shows new epoch

    Note over HC: old mmap released after drain<br/>(SEQ-POOL-1 / SEQ-POOL-2)
    Note over K8S: producer Job can be deleted<br/>or retained for audit
```
