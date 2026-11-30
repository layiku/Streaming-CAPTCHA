> **语言：** [English](../../diagrams/component.md) | **简体中文**

# LSDC 组件图

---

## CD-1：包导入关系图

展示所有 `internal/` 包及其导入关系。箭头从导入方指向被导入方（`A --> B` 表示 A 导入 B）。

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

## CD-2：部署组件映射图

展示哪些组件属于 `producer` 二进制文件、哪些属于 `lsdc` 服务端二进制文件，以及哪些包是两者共用的共享库。Docker 镜像边界以子图形式标出。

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

    subgraph imgProducer["Docker 镜像：lsdc-producer"]
        cmd_producer["cmd/producer\n(main)"]
        cmd_producer --> lib_renderer
        cmd_producer --> lib_encoder
        cmd_producer --> lib_color
        cmd_producer --> lib_config
    end

    subgraph imgServer["Docker 镜像：lsdc-server"]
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

    subgraph sharedLibs["共享库（按需编译至各二进制文件）"]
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

## CD-3：Kubernetes 资源拓扑图

展示 `lsdc` 命名空间内的所有 Kubernetes 资源、资源类型及其关联关系。

```mermaid
graph TD
    classDef infra   fill:#ECEFF1,stroke:#546E7A,color:#000
    classDef storage fill:#E8F5E9,stroke:#2E7D32,color:#000

    ns["Namespace: lsdc"]

    ns --> cm["ConfigMap: lsdc-config\nLSDC_ADDR · LSDC_CONFIG · LSDC_POOL_PATH"]
    ns --> sec["Secret: lsdc-secrets\nLSDC_CONSOLE_SECRET\nLSDC_ADMIN_SEED_USER\nLSDC_ADMIN_SEED_PASS"]
    ns --> pvc[("PersistentVolumeClaim: lsdc-pool\nReadWriteMany · 帧池 .h264/.idx 文件")]

    ns --> job("Job: lsdc-producer\n单次运行以填充 PVC")
    job --> pvc
    job --> cm

    ns --> dep("Deployment: lsdc\n2+ 副本")
    dep --> cm
    dep --> sec
    dep --> pvc

    dep --> rs("ReplicaSet\n由 Deployment 管理")
    rs --> pod[["Pod: lsdc-server\n容器：lsdc-server\n端口 8099"]]

    ns --> svc(["Service: lsdc\nClusterIP · 端口 8099"])
    svc ==> pod

    ns --> ing(["Ingress: lsdc\nTLS 终结\n/ → lsdc:8099"])
    ing ==> svc

    ns --> hpa(["HPA: lsdc\n最小 2 · 最大 10\n目标 CPU 70%"])
    hpa --> dep

    class ns,cm,sec,job,dep,rs,hpa,svc,ing,pod infra
    class pvc storage
```

---

## 依赖规则

以下导入约束属于架构不变量，目前通过代码审查强制执行，后续将通过 `go build` 构建标签保护或静态检查（lint）规则加以约束。

### 规则 1 — 控制台包不得导入 `renderer` 或 `encoder`

`internal/console/*` 包属于管理控制平面，不应承担视频帧生成或编码职责。导入 `renderer` 或 `encoder` 会将体积庞大的原生依赖（虽不依赖 CGo 但仍较重）引入控制台路径，并造成不恰当的耦合。

禁止的导入：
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

### 规则 2 — `validator` 不得导入 `session`

`internal/validate` 接收值类型的 `ValidationRequest`（纯结构体），不得反向访问 `internal/session` 进行查询。会话解析应在调用校验器之前由 `internal/webrtc` 完成。这可以避免循环依赖（`session` → `metrics` ← `validate` 是允许的；如果将来 `session` 需要调用 `validate`，则 `validate` → `session` → `validate` 会形成循环）。

禁止的导入：
- `internal/validate` → `internal/session`

### 规则 3 — `metrics` 为叶节点

`internal/metrics` 是纯粹的依赖汇聚点。任何其他包均可导入它，但它不得导入任何其他 `internal/` 包。这可防止循环依赖，并使指标包易于独立进行单元测试。

禁止的导入（任意）：
- `internal/metrics` → `internal/*`
