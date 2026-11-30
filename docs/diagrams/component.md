> **Language:** **English** | [简体中文](../zh-CN/diagrams/component.md)

# LSDC Component Diagrams

---

## CD-1: Package Import Graph

All `internal/` packages and their import relationships. Arrows point from
importer to importee (A --> B means A imports B).

```mermaid
graph LR
    classDef handler  fill:#E3F2FD,stroke:#1565C0,color:#000
    classDef storage  fill:#E8F5E9,stroke:#2E7D32,color:#000
    classDef stream   fill:#E0F7FA,stroke:#00838F,color:#000
    classDef security fill:#F3E5F5,stroke:#6A1B9A,color:#000
    classDef infra    fill:#ECEFF1,stroke:#546E7A,color:#000
    classDef monitor  fill:#FBE9E7,stroke:#BF360C,color:#000

    config["internal/config"]
    color["internal/color"]
    pool["internal/pool"]
    renderer["internal/renderer"]
    encoder["internal/encoder"]
    session["internal/session"]
    validator["internal/validate"]
    webrtc["internal/webrtc"]
    health["internal/health"]
    metrics["internal/metrics"]
    auth["internal/console/auth"]
    api["internal/console/api"]
    ws["internal/console/ws"]
    store["internal/console/store"]
    audit["internal/console/audit"]

    renderer --> config
    renderer --> color
    encoder --> config
    pool --> config
    session --> config
    session --> metrics
    validator --> config
    validator --> metrics
    webrtc --> config
    webrtc --> pool
    webrtc --> session
    webrtc --> validator
    webrtc --> metrics
    health --> config
    auth --> config
    auth --> store
    auth --> metrics
    api --> config
    api --> session
    api --> pool
    api --> store
    api --> audit
    api --> metrics
    ws --> metrics
    store --> config
    audit --> config

    class config infra
    class color,renderer,encoder,webrtc stream
    class pool,session,store storage
    class validator,auth security
    class health,api handler
    class metrics,ws,audit monitor
```

---

## CD-2: Deployment Component Map

Shows which components belong to the `producer` binary, the `lsdc` server
binary, and which packages are shared libraries used by both. Docker image
boundaries are shown as subgraphs.

```mermaid
%% subgraph id["Title"] requires Mermaid v8.14+ for style directives
graph TD
    classDef handler  fill:#E3F2FD,stroke:#1565C0,color:#000
    classDef storage  fill:#E8F5E9,stroke:#2E7D32,color:#000
    classDef stream   fill:#E0F7FA,stroke:#00838F,color:#000
    classDef security fill:#F3E5F5,stroke:#6A1B9A,color:#000
    classDef infra    fill:#ECEFF1,stroke:#546E7A,color:#000
    classDef monitor  fill:#FBE9E7,stroke:#BF360C,color:#000
    classDef binary   fill:#2C3E50,stroke:#1A252F,color:#fff

    subgraph imgProducer["Docker image: lsdc-producer"]
        cmd_producer["cmd/producer\n(main)"]
        cmd_producer --> lib_renderer
        cmd_producer --> lib_encoder
        cmd_producer --> lib_color
        cmd_producer --> lib_config
    end

    subgraph imgServer["Docker image: lsdc-server"]
        cmd_server["cmd/server\n(main)"]
        cmd_server --> lib_config
        cmd_server --> lib_pool
        cmd_server --> lib_session
        cmd_server --> lib_validator
        cmd_server --> lib_webrtc
        cmd_server --> lib_health
        cmd_server --> lib_metrics
        cmd_server --> lib_auth
        cmd_server --> lib_api
        cmd_server --> lib_ws
        cmd_server --> lib_store
        cmd_server --> lib_audit
    end

    subgraph sharedLibs["Shared libraries (compiled into each binary as needed)"]
        lib_config["internal/config"]
        lib_color["internal/color"]
        lib_pool["internal/pool"]
        lib_renderer["internal/renderer"]
        lib_encoder["internal/encoder"]
        lib_session["internal/session"]
        lib_validator["internal/validate"]
        lib_webrtc["internal/webrtc"]
        lib_health["internal/health"]
        lib_metrics["internal/metrics"]
        lib_auth["internal/console/auth"]
        lib_api["internal/console/api"]
        lib_ws["internal/console/ws"]
        lib_store["internal/console/store"]
        lib_audit["internal/console/audit"]
    end

    style imgProducer fill:#FFF3E0,stroke:#E65100,stroke-width:2px
    style imgServer   fill:#E8EAF6,stroke:#283593,stroke-width:2px
    style sharedLibs  fill:#F5F5F5,stroke:#9E9E9E,stroke-width:1px

    class cmd_producer,cmd_server binary
    class lib_config infra
    class lib_color,lib_renderer,lib_encoder,lib_webrtc stream
    class lib_pool,lib_session,lib_store storage
    class lib_validator,lib_auth security
    class lib_health,lib_api handler
    class lib_metrics,lib_ws,lib_audit monitor
```

---

## CD-3: k8s Resource Topology

All Kubernetes resources, their kinds, and relationships within the `lsdc`
namespace.

```mermaid
graph TD
    classDef infra   fill:#ECEFF1,stroke:#546E7A,color:#000
    classDef storage fill:#E8F5E9,stroke:#2E7D32,color:#000

    ns["Namespace: lsdc"]

    ns --> cm["ConfigMap: lsdc-config\nLSDC_ADDR · LSDC_CONFIG · LSDC_POOL_PATH"]
    ns --> sec["Secret: lsdc-secrets\nLSDC_CONSOLE_SECRET\nLSDC_ADMIN_SEED_USER\nLSDC_ADMIN_SEED_PASS"]
    ns --> pvc[("PersistentVolumeClaim: lsdc-pool\nReadWriteMany · pool .h264/.idx files")]

    ns --> job("Job: lsdc-producer\n(run once to populate PVC)")
    job --> pvc
    job --> cm

    ns --> dep("Deployment: lsdc\n2+ replicas")
    dep --> cm
    dep --> sec
    dep --> pvc

    dep --> rs("ReplicaSet\n(managed by Deployment)")
    rs --> pod[["Pod: lsdc-server\ncontainer: lsdc-server\nport 8099"]]

    ns --> svc(["Service: lsdc\nClusterIP · port 8099"])
    svc ==> pod

    ns --> ing(["Ingress: lsdc\nTLS termination\n/ → lsdc:8099"])
    ing ==> svc

    ns --> hpa(["HPA: lsdc\nmin 2 · max 10\ntarget CPU 70%"])
    hpa --> dep

    class ns,cm,sec,job,dep,rs,hpa,svc,ing,pod infra
    class pvc storage
```

---

## Dependency rules

The following import constraints are architectural invariants enforced by code
review and, eventually, `go build` tag guards or a linting rule.

### Rule 1 — Console packages must not import `renderer` or `encoder`

`internal/console/*` packages are part of the admin control plane and have no
business generating or encoding video frames. Importing `renderer` or `encoder`
would pull in heavy CGo-free but large native dependencies into the console
path and create an inappropriate coupling.

Forbidden imports:
- `internal/console/auth` → `internal/renderer`
- `internal/console/auth` → `internal/encoder`
- `internal/console/api` → `internal/renderer`
- `internal/console/api` → `internal/encoder`
- `internal/console/ws` → `internal/renderer`
- `internal/console/ws` → `internal/encoder`
- `internal/console/store` → `internal/renderer`
- `internal/console/store` → `internal/encoder`
- `internal/console/audit` → `internal/renderer`
- `internal/console/audit` → `internal/encoder`

### Rule 2 — `validator` must not import `session`

`internal/validate` receives a `ValidationRequest` value (a plain struct) and
must not reach back into `internal/session` to perform lookups. Session
resolution happens in `internal/webrtc` before calling the validator. This
prevents a circular dependency (`session` → `metrics` ← `validate` is fine;
`validate` → `session` → `validate` would be circular if session ever needed
to call validate).

Forbidden import:
- `internal/validate` → `internal/session`

### Rule 3 — `metrics` is a leaf node

`internal/metrics` is a pure dependency sink. It may be imported by any other
package but must not import any other `internal/` package. This prevents
cycles and keeps the metrics package trivially testable in isolation.

Forbidden imports (any):
- `internal/metrics` → `internal/*`
