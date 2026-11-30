# Mermaid Compatibility Rules

> **Language:** **English** | [简体中文](zh-CN/mermaid-style.md)

All Mermaid diagrams in this project MUST follow these rules for maximum
compatibility with older renderers (older GitHub Enterprise, Confluence,
IDE plugins, offline tools, etc.).

---

## Mandatory rules

### 1 — Use `graph`, never `flowchart`

`flowchart` was introduced in Mermaid v8 and is not recognised by older tools.
Use `graph TD` or `graph LR` instead. They render identically.

```
# WRONG
flowchart TD
    A --> B

# CORRECT
graph TD
    A --> B
```

### 2 — Subgraph titles: use `"Title"` form; use `id["Title"]` only when styling

The `subgraph id["Display Title"]` syntax requires Mermaid v8.14+.
Default to the quoted-string form when no background styling is needed:

```
# PREFERRED (no styling needed)
subgraph "My Group Title"
    A --> B
end
```

When a subgraph needs a background `style` directive, use `id["Title"]` and
add a version comment at the top of the diagram:

```
# ACCEPTABLE (with style directive — requires v8.14+)
%% subgraph id["Title"] requires Mermaid v8.14+ for style directives
graph TD
    subgraph myGroup["My Group Title"]
        A --> B
    end
    style myGroup fill:#E0F7FA,stroke:#00838F,stroke-width:2px
```

### 3 — Apply `classDef` with `class` statement, not `:::` inline

The `node:::className` inline syntax requires Mermaid v8.13+.
Use the `class` statement instead (compatible from v7):

```
# WRONG
A(Handler):::handler

# CORRECT — define classDef, then assign with class statement
classDef handler fill:#E3F2FD,stroke:#1565C0,color:#000
A(Handler)
class A handler
```

### 4 — Do NOT add an `%%{init}%%` theme directive to sequence diagrams

Forcing `theme: 'default'` (or any other theme) locks the diagram into a single
color scheme regardless of the viewer's display mode. Without an init directive
the renderer applies its own dark/light theme automatically — arrow lines are
**black in light mode and white in dark mode**.

```
# WRONG — locks diagram to light mode regardless of viewer preference
%%{init: {'theme': 'default', 'themeVariables': {'signalColor': '#555555'}}}%%
sequenceDiagram
    A->>B: message

# CORRECT — no init directive; renderer decides
sequenceDiagram
    A->>B: message
```

### 5 — Never use semicolons inside message labels

Mermaid v11 treats `;` as a statement terminator even inside message label text.
A semicolon splits the label at that point and the remainder is parsed as a new
(invalid) statement, causing "Syntax error in text".

```
# WRONG — semicolons terminate the label early
AH-->>AB: Set-Cookie: session=[signed]; HttpOnly; Secure

# CORRECT — use interpunct · as separator
AH-->>AB: Set-Cookie: session=[signed] · HttpOnly · Secure
```

### 6 — Never use angle brackets `<…>` as placeholder notation in labels

Mermaid renders sequence message labels as HTML. Bare angle brackets such as
`<value>` are parsed as HTML tags — the tag is consumed and the text disappears
silently.

```
# WRONG — <signed> is eaten as an HTML tag
AB->>CA: Cookie: session=<signed>

# CORRECT — use square brackets for placeholders
AB->>CA: Cookie: session=[signed]
```

### 7 — Never use parentheses inside participant aliases

Parentheses inside a participant alias (the text after `as`) can break the Mermaid
parser in older renderers, which may interpret `(...)` as a node-shape modifier.

```
# WRONG
participant SS as SessionStore (console)

# CORRECT — merge into a single CamelCase or hyphenated name
participant SS as ConsoleSessionStore
```

---

## Standard color palette (`classDef`)

Use these 8 semantic classes consistently across all graph diagrams.
Colors follow Material Design tonal values: warm = user-facing, cool = backend,
neutral = infrastructure, dark = entry-point binaries.

| Class | Fill | Stroke | Text | Use |
|-------|------|--------|------|-----|
| `client` | `#FFF8E1` | `#F9A825` | `#000` | Browser, Admin Browser, external actors |
| `handler` | `#E3F2FD` | `#1565C0` | `#000` | HTTP handlers, APIs, auth |
| `storage` | `#E8F5E9` | `#2E7D32` | `#000` | Stores, session state, files, PVC |
| `stream` | `#E0F7FA` | `#00838F` | `#000` | WebRTC, media pipeline, pools |
| `security` | `#F3E5F5` | `#6A1B9A` | `#000` | Validator, scorer, rate limiter |
| `infra` | `#ECEFF1` | `#546E7A` | `#000` | Config, k8s resources |
| `monitor` | `#FBE9E7` | `#BF360C` | `#000` | Metrics, WebSocket broadcaster, audit log |
| `binary` | `#2C3E50` | `#1A252F` | `#fff` | Entry-point binaries (cmd/*) |

### Subgraph background colors

**Never use the same hex as a `classDef` fill for a subgraph background** — the
node will be invisible (node fill blends into container). Use the Material Design
"100" tonal variant for the subgraph background; nodes inside use the "50" variant
(lighter) and stay visually distinct.

| Class | Node fill ("50") | Subgraph background ("100") |
|-------|-----------------|----------------------------|
| `client` | `#FFF8E1` | `#FFECB3` |
| `handler` | `#E3F2FD` | `#BBDEFB` |
| `storage` | `#E8F5E9` | `#C8E6C9` |
| `stream` | `#E0F7FA` | `#B2EBF2` |
| `security` | `#F3E5F5` | `#E1BEE7` |
| `infra` | `#ECEFF1` | `#CFD8DC` |
| `monitor` | `#FBE9E7` | `#FFCCBC` |

Subgraph backgrounds also accept neutral colors (`#F5F5F5`, `#FFF3E0`, `#E8EAF6`)
when the subgraph groups binaries or cross-class components — provided no single
node fill matches the background.

### Copy-paste `classDef` boilerplate

Include **only the classes actually used** in each diagram. Full set for reference:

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

## Standard node shapes

| Shape | Syntax | Use |
|-------|--------|-----|
| Rectangle | `A[label]` | Library packages, config/data k8s resources |
| Rounded | `A(label)` | Handlers, services, APIs |
| Cylinder | `A[(label)]` | Persistent stores, pools, PVC |
| Subroutine | `A[[label]]` | Goroutines, background processes |
| Stadium | `A([label])` | k8s runtime resources (Service, Ingress, HPA) |
| Asymmetric | `A>label]` | External actors (Browser, Admin, Operator) |

---

## Standard edge styles

| Style | Syntax | Use |
|-------|--------|-----|
| Sync call | `A --> B` | Normal function call |
| Critical path | `A ==> B` | Video/RTP stream, pass token, traffic flow, write operations |
| Async / channel | `A -.-> B` | Goroutine spawn, channel send, async notification |

---

## Sequence diagram phase annotation

Sequence diagrams do **not** use `rect rgb()` colored background blocks.
`rect` blocks are not adaptive to dark/light mode and have known compatibility
issues with structural nesting (`loop`, `alt`) in older renderers.

Use `Note over` to label distinct phases instead. Notes render on the diagram
background and are fully mode-adaptive.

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

## What is safe to use (v6+)

| Construct | Example |
|-----------|---------|
| `graph TD` / `graph LR` | `graph TD` |
| Node shapes (all above) | `A[(Store)]` |
| `classDef` + `class` | `classDef x fill:#fff` / `class A x` |
| Edge with label | `A -->|label| B` |
| Dashed edge | `A -.-> B` |
| Thick edge | `A ==> B` |
| `subgraph "Title"` | see rule 2 above |
| `sequenceDiagram` | standard participant/arrow syntax |
| `participant A as B` | alias in sequence diagrams |
| `activate` / `deactivate` | lifebar in sequence diagrams |
| `loop ... end` | loop block in sequence diagrams |
| `alt / else / end` | conditional block in sequence diagrams |
| `Note over A,B:` | note spanning participants |
| `A -->> B` / `A ->> B` | response / request arrows |
| `A --x B` | async arrow with cross |
| `\n` in node labels | multiline label text |
