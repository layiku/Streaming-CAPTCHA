# Mermaid 兼容性规范

> **语言：** [English](../mermaid-style.md) | **简体中文**

本项目中的所有 Mermaid 图表**必须**遵循以下规则，以确保对旧版渲染器（旧版 GitHub Enterprise、Confluence、IDE 插件、离线工具等）的最大兼容性。

---

## 强制规则

### 1 — 使用 `graph`，禁止使用 `flowchart`

`flowchart` 是在 Mermaid v8 中引入的，旧版工具无法识别。请改用 `graph TD` 或 `graph LR`，二者渲染效果完全一致。

```
# 错误
flowchart TD
    A --> B

# 正确
graph TD
    A --> B
```

### 2 — 子图标题：默认使用 `"Title"` 形式；仅在需要样式时使用 `id["Title"]`

`subgraph id["Display Title"]` 语法需要 Mermaid v8.14+。当不需要背景样式时，默认使用带引号字符串的形式：

```
# 推荐（无需样式）
subgraph "My Group Title"
    A --> B
end
```

当子图需要背景 `style` 指令时，使用 `id["Title"]` 并在图表顶部添加版本注释：

```
# 可接受（带 style 指令 — 需要 v8.14+）
%% subgraph id["Title"] requires Mermaid v8.14+ for style directives
graph TD
    subgraph myGroup["My Group Title"]
        A --> B
    end
    style myGroup fill:#E0F7FA,stroke:#00838F,stroke-width:2px
```

### 3 — 使用 `class` 语句应用 `classDef`，不要使用内联 `:::`

`node:::className` 内联语法需要 Mermaid v8.13+。请改用 `class` 语句（从 v7 起即兼容）：

```
# 错误
A(Handler):::handler

# 正确 — 先定义 classDef，再通过 class 语句分配
classDef handler fill:#E3F2FD,stroke:#1565C0,color:#000
A(Handler)
class A handler
```

### 4 — 不要在时序图中添加 `%%{init}%%` 主题指令

强制指定 `theme: 'default'`（或任何其他主题）会将图表锁定为单一配色方案，无视查看器的显示模式。省略 init 指令时，渲染器会自动适配深色/浅色主题——箭头线条在**浅色模式下为黑色，在深色模式下为白色**。

```
# 错误 — 无论查看器偏好如何都将图表锁定为浅色模式
%%{init: {'theme': 'default', 'themeVariables': {'signalColor': '#555555'}}}%%
sequenceDiagram
    A->>B: message

# 正确 — 不使用 init 指令，交由渲染器决定
sequenceDiagram
    A->>B: message
```

### 5 — 禁止在消息标签内使用分号

Mermaid v11 即使在消息标签文本内也会将 `;` 视为语句终止符。分号会在此处截断标签，并将其后内容解析为新的（无效）语句，导致报错 `"Syntax error in text"`。

```
# 错误 — 分号会提前终止标签
AH-->>AB: Set-Cookie: session=[signed]; HttpOnly; Secure

# 正确 — 使用间隔号 · 作为分隔符
AH-->>AB: Set-Cookie: session=[signed] · HttpOnly · Secure
```

### 6 — 禁止在标签中使用尖括号 `<…>` 作为占位符

Mermaid 会将时序图消息标签按 HTML 渲染。裸露的尖括号（如 `<value>`）会被解析为 HTML 标签——标签被吞掉，文本静默消失。

```
# 错误 — <signed> 会被当作 HTML 标签吞掉
AB->>CA: Cookie: session=<signed>

# 正确 — 使用方括号表示占位符
AB->>CA: Cookie: session=[signed]
```

### 7 — 禁止在参与者别名中使用圆括号

参与者别名（`as` 之后的文本）中的圆括号会破坏旧版渲染器的 Mermaid 解析器，使其将 `(...)` 误判为节点形状修饰符。

```
# 错误
participant SS as SessionStore (console)

# 正确 — 合并为单个驼峰或连字符名称
participant SS as ConsoleSessionStore
```

---

## 标准调色板（`classDef`）

在所有图（graph）中统一使用以下 8 个语义类。色彩遵循 Material Design 色阶：暖色 = 面向用户，冷色 = 后端服务，中性色 = 基础设施，深色 = 入口二进制文件。

| 类名 | 填充色 | 描边色 | 文字色 | 用途 |
|-------|------|--------|------|-----|
| `client` | `#FFF8E1` | `#F9A825` | `#000` | 浏览器、管理员浏览器、外部参与者 |
| `handler` | `#E3F2FD` | `#1565C0` | `#000` | HTTP 处理器、API、认证组件 |
| `storage` | `#E8F5E9` | `#2E7D32` | `#000` | 存储、会话状态、文件、PVC |
| `stream` | `#E0F7FA` | `#00838F` | `#000` | WebRTC、媒体流水线、池 |
| `security` | `#F3E5F5` | `#6A1B9A` | `#000` | 验证器、评分器、限流器 |
| `infra` | `#ECEFF1` | `#546E7A` | `#000` | 配置、k8s 资源 |
| `monitor` | `#FBE9E7` | `#BF360C` | `#000` | 指标、WebSocket 广播器、审计日志 |
| `binary` | `#2C3E50` | `#1A252F` | `#fff` | 入口二进制文件（`cmd/*`） |

### 子图背景色

**严禁将与 `classDef` 填充色相同的十六进制色值用作子图背景**——这会导致节点不可见（节点填充与容器融为一体）。子图背景请使用 Material Design 的 "100" 色阶，内部节点使用 "50" 色阶（更浅），以保持清晰的视觉层次。

| 类名 | 节点填充（"50"） | 子图背景（"100"） |
|-------|-----------------|----------------------------|
| `client` | `#FFF8E1` | `#FFECB3` |
| `handler` | `#E3F2FD` | `#BBDEFB` |
| `storage` | `#E8F5E9` | `#C8E6C9` |
| `stream` | `#E0F7FA` | `#B2EBF2` |
| `security` | `#F3E5F5` | `#E1BEE7` |
| `infra` | `#ECEFF1` | `#CFD8DC` |
| `monitor` | `#FBE9E7` | `#FFCCBC` |

当子图对二进制文件或跨类别组件分组时，也可使用中性背景色（`#F5F5F5`、`#FFF3E0`、`#E8EAF6`）——前提是没有任何单个节点的填充色与背景色相同。

### 可直接复制的 `classDef` 模板

每张图中**仅包含实际用到的类**。完整列表供参考：

```
classDef client   fill:#FFF8E1,stroke:#F9A825,color:#000
classDef handler  fill:#E3F2FD,stroke:#1565C0,color:#000
classDef storage  fill:#E8F5E9,stroke:#2E7D32,color:#000
classDef stream   fill:#E0F7FA,stroke:#00838F,color:#000
classDef security fill:#F3E5F5,stroke:#6A1B9A,color:#000
classDef infra    fill:#ECEFF1,stroke:#546E7A,color:#000
classDef monitor  fill:#FBE9E7,stroke:#BF360C,color:#000
classDef binary   fill:#2C3E50,stroke:#1A252F,color:#fff
```

---

## 标准节点形状

| 形状 | 语法 | 用途 |
|-------|--------|-----|
| 矩形 | `A[label]` | 库包、配置/数据类 k8s 资源 |
| 圆角矩形 | `A(label)` | 处理器、服务、API |
| 圆柱体 | `A[(label)]` | 持久化存储、池、PVC |
| 子程序框 | `A[[label]]` | Goroutine、后台进程 |
| 跑道形 | `A([label])` | k8s 运行时资源（Service、Ingress、HPA） |
| 非对称形 | `A>label]` | 外部参与者（Browser、Admin、Operator） |

---

## 标准连线样式

| 样式 | 语法 | 用途 |
|-------|--------|-----|
| 同步调用 | `A --> B` | 普通函数调用 |
| 关键路径 | `A ==> B` | 视频/RTP 流、通行令牌、流量路径、写操作 |
| 异步 / 通道 | `A -.-> B` | Goroutine 启动、通道发送、异步通知 |

---

## 时序图阶段标注

时序图**不得**使用 `rect rgb()` 彩色背景块。`rect` 块无法自适应深色/浅色模式，且在旧版渲染器中与结构嵌套（`loop`、`alt`）存在已知兼容性问题。

请改用 `Note over` 标注不同阶段。Note 会渲染在图表背景之上，完全支持深浅色模式自适应。

```
sequenceDiagram
    Note over V,NS: Stage 1 — Nonce check
    V->>NS: Consume(nonce)
    NS-->>V: ok

    Note over V,HC: Stage 2 — Epoch check
    V->>HC: CurrentEpoch()
    HC-->>V: epoch
```

---

## 可安全使用的语法（v6+）

| 语法结构 | 示例 |
|-----------|---------|
| `graph TD` / `graph LR` | `graph TD` |
| 节点形状（上述全部） | `A[(Store)]` |
| `classDef` + `class` | `classDef x fill:#fff` / `class A x` |
| 带标签连线 | `A -->|label| B` |
| 虚线连线 | `A -.-> B` |
| 粗实线连线 | `A ==> B` |
| `subgraph "Title"` | 参见上述规则 2 |
| `sequenceDiagram` | 标准参与者/箭头语法 |
| `participant A as B` | 时序图中的别名 |
| `activate` / `deactivate` | 时序图中的生命线激活条 |
| `loop ... end` | 时序图中的循环块 |
| `alt / else / end` | 时序图中的条件分支块 |
| `Note over A,B:` | 跨越多个参与者的注释 |
| `A -->> B` / `A ->> B` | 响应 / 请求箭头 |
| `A --x B` | 带叉号的异步箭头 |
| 节点标签中的 `\n` | 多行标签文本 |
