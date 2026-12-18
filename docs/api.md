# Runner Deck API 契约（v1）

- Base URL：`/api/v1`；生产环境与前端同源，开发环境由 Vite 代理 `/api` 到后端。
- 认证：无（服务默认只监听 `127.0.0.1`）。
- 编码：JSON，字段一律 `snake_case`。
- 时间：RFC3339 UTC 字符串，如 `2026-12-18T09:05:00Z`。

## 0. 通用约定

### 成功响应

- 资源直接返回对象/数组；列表统一分页：

```json
{"data": [], "total": 0, "page": 1, "page_size": 20}
```

- 请求分页参数：`page`（从 1 开始，默认 1）、`page_size`（默认 20，超过 200 按 200 处理）。
- 创建成功 `201` + 资源；更新成功 `200` + 资源；删除成功 `204` 无响应体。

### 错误响应

```json
{"error": "中文可读信息", "code": "stable_code"}
```

状态码：`400` 参数错误、`404` 不存在、`409` 冲突、`500` 内部错误、
`502` 上游（SSH / GitHub / 宿主机）不可用。

`code` 取值：

| code | 含义 | 前端兜底文案 |
|---|---|---|
| `invalid_argument` | 请求参数不合法 | 提交的内容有误，请检查后重试 |
| `not_found` | 节点不存在 | 节点不存在或已被删除 |
| `conflict` | 名称重复 | 同名节点已存在 |
| `internal` | 内部错误 | 服务内部错误，请查看服务日志 |
| `ssh_unreachable` | SSH 无法连接 | 无法连接目标主机，请检查地址与网络 |
| `ssh_auth_failed` | SSH 认证失败 | SSH 认证失败，请检查用户与密钥 |
| `timeout` | 操作超时 | 操作超时，请稍后重试 |
| `service_not_found` | 未找到 Runner 服务 | 未找到 Runner 服务，请确认服务名或安装目录 |
| `command_failed` | 远端命令失败 | 目标机命令执行失败，请查看运行日志 |
| `node_disabled` | 节点已停用 | 节点已停用，未执行操作 |
| `hypervisor_not_configured` | 未配置宿主机 | 未配置 KVM 宿主机，无法发现虚拟机 |
| `github_not_configured` | 未配置 GitHub | 未配置 GitHub 令牌，无法获取在线状态 |
| `github_api_failed` | GitHub 接口失败 | 获取 GitHub Runner 状态失败，请检查令牌权限 |
| `no_targets` | 未选择节点 | 请先选择节点 |
| `still_busy` | 等待空闲超时，未重启 | Runner 仍在执行任务，环境变量已写入，将在下次重启后生效 |

> 约定：后端的 `error` 是给终端用户看的中文短句；技术根因只进服务端日志。
> 批次结果里的 `error_code` 由前端映射为可读文案。

### 枚举

- `service_state`：`active` | `inactive` | `failed` | `activating` | `unknown`
- `runner_status`：`online` | `busy` | `offline` | `unknown`
  （SSH 模式由服务状态与 `Runner.Worker` 进程推导；配置 GitHub 后以 GitHub 为准；mock 模式模拟）
- `action`（批量）：`start` | `stop` | `restart`
- 审计 `operation.action`：`start` | `stop` | `restart` | `env_apply`
- 审计 `operation.status`：`success` | `partial` | `failed`

### Node 对象

```json
{
  "id": 1,
  "name": "gh-runner-01",
  "address": "192.168.110.21",
  "ssh_port": 22,
  "ssh_user": "ubuntu",
  "use_sudo": true,
  "runner_dir": "/opt/actions-runner",
  "service_name": "actions.runner.LinuxSuRen-self-hosted-runners.gh-runner-01",
  "labels": ["self-hosted", "linux", "x64"],
  "note": "Azp 池 1",
  "enabled": true,
  "created_at": "2026-12-18T09:00:00Z",
  "updated_at": "2026-12-18T09:00:00Z",
  "status": {
    "service_state": "active",
    "runner_status": "online",
    "runner_name": "gh-runner-01",
    "runner_version": "2.319.1",
    "checked_at": "2026-12-18T09:05:00Z",
    "error_code": ""
  }
}
```

`status` 永远存在；从未探测过时为 `service_state=unknown`、`runner_status=unknown`、
`checked_at=null`、`error_code=""`。

## 1. 健康与版本

### `GET /healthz`（无 `/api` 前缀）

`200` `{"status": "ok"}`

### `GET /api/v1/version`

```json
{"version": "v0.1.0", "commit": "abc1234", "date": "2026-12-18T09:00:00Z"}
```

### `GET /api/v1/config`

```json
{
  "transport": "mock",
  "github_configured": false,
  "hypervisor_configured": true,
  "vm_name_prefix": "gh-runner",
  "api_version": "v1"
}
```

## 2. 概览

### `GET /api/v1/summary`

```json
{
  "total": 5,
  "enabled": 5,
  "service_active": 4,
  "service_inactive": 1,
  "service_failed": 0,
  "service_unknown": 0,
  "runner_online": 2,
  "runner_busy": 1,
  "runner_offline": 2,
  "runner_unknown": 0
}
```

计数来自节点缓存状态；`transport` 等运行信息走 `/config`。

## 3. 节点

### `GET /api/v1/nodes?page=1&page_size=20`

```json
{"data": [Node, ...], "total": 5, "page": 1, "page_size": 20}
```

默认按 `id` 升序。

### `POST /api/v1/nodes`

请求（`name`、`address` 必填）：

```json
{
  "name": "gh-runner-06",
  "address": "192.168.110.26",
  "ssh_port": 22,
  "ssh_user": "ubuntu",
  "use_sudo": true,
  "runner_dir": "/opt/actions-runner",
  "service_name": "",
  "labels": ["self-hosted", "linux", "x64"],
  "note": "",
  "enabled": true,
  "password_env": ""
}
```

校验：

- `name`：1–64 字符，`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`，全表唯一，重复返回 `409 conflict`。
- `address`：非空，≤255 字符。
- `ssh_port`：1–65535，缺省 22。
- `ssh_user`：非空，缺省取 `ssh_defaults.user`。
- `runner_dir`：绝对路径，缺省 `/opt/actions-runner`。
- `service_name`：可空；非空需匹配 `^[A-Za-z0-9_.@-]+$`。
- `labels`：≤20 个，每个 1–64 字符。
- `password_env`：可空；非空需匹配 `^[A-Za-z_][A-Za-z0-9_]*$`。

成功：`201` + Node。

### `GET /api/v1/nodes/:id`

`200` + Node；不存在 `404 not_found`。

### `PUT /api/v1/nodes/:id`

请求字段同创建，全部可选；仅更新出现的字段。`name` 冲突 `409`。

成功：`200` + Node（保留最近一次 status）。

### `DELETE /api/v1/nodes/:id`

`204`；不存在 `404`。仅删除管理记录。

### `POST /api/v1/nodes/:id/refresh`

探测单节点并更新缓存状态；成功 `200` + Node。

- SSH/命令失败不返回 5xx，而是 `200` + Node，`status.error_code` 带原因
  （例如 `ssh_unreachable`），`status.service_state=unknown`（未变的部分保持原值或 unknown）。

### `POST /api/v1/nodes/refresh`

请求：

```json
{"node_ids": [1, 2, 3]}
```

- `node_ids` 为空或省略：刷新全部启用节点；显式传入停用节点则结果 `error_code=node_disabled`。
- 结果按请求顺序返回：

```json
{
  "results": [
    {"node_id": 1, "name": "gh-runner-01", "ok": true, "error_code": "", "status": { ... }},
    {"node_id": 2, "name": "gh-runner-02", "ok": false, "error_code": "ssh_unreachable", "status": { ... }}
  ],
  "github_error_code": ""
}
```

- `github_error_code`：配置了 GitHub 但拉取状态失败时给出 `github_api_failed`，否则空串。
- 刷新不会创建审计记录。

### `POST /api/v1/nodes/actions`

请求：

```json
{"node_ids": [1, 2, 3], "action": "restart"}
```

- `action` ∈ `start|stop|restart`；`node_ids` 不能为空（`400 invalid_argument`）。
- 并发执行（上限 8），单个节点失败不影响其他节点。
- 成功后自动重新探测该节点并返回最新 `status`。
- 写一条审计：`action` 同请求，`targets` 为节点名，`status` 按成功/部分/全部失败计算。
- 停用节点不执行，结果 `error_code=node_disabled`。

响应：

```json
{
  "results": [
    {"node_id": 1, "name": "gh-runner-01", "ok": true, "error_code": "", "status": { ... }},
    {"node_id": 2, "name": "gh-runner-02", "ok": false, "error_code": "timeout", "status": { ... }}
  ]
}
```

## 4. 环境变量

### `GET /api/v1/nodes/:id/env`

```json
{
  "path": "/opt/actions-runner/.env",
  "keys": [
    {"key": "HTTP_PROXY", "value": "http://192.168.110.1:7890", "has_value": true},
    {"key": "EMPTY_ONE", "value": "", "has_value": false}
  ]
}
```

- **值按明文返回**（本地管理台，不做加密/脱敏）；`has_value` 表示值是否为空。
- 值不会写入服务端日志或审计记录。
- 文件不存在时返回空 `keys` 数组（`200`）。
- 读取失败（SSH 等）返回 `502` + 对应 code。

### `POST /api/v1/nodes/env`

请求：

```json
{
  "node_ids": [1, 2],
  "set": {"HTTP_PROXY": "http://192.168.110.1:7890"},
  "unset": ["OLD_KEY"],
  "restart": true,
  "force": false,
  "wait_timeout_seconds": 1800
}
```

校验：

- `node_ids` 非空；`set` 与 `unset` 不能同时为空。
- key 匹配 `^[A-Za-z_][A-Za-z0-9_]*$`；单个 value ≤ 4096 字符且不得包含 CR/LF（防止破坏 `.env` 行结构）；
  `set` 与 `unset` 不得有交集。
- 最多 64 个 key。
- `force` 默认 `false`；`wait_timeout_seconds` 默认 1800，范围 1–7200（仅在 `restart=true && force=false` 时有意义）。

行为：按节点并发执行“合并写入 `.env` → 按重启策略处理 → 重新探测”，单节点失败不影响其他。

重启策略：

1. `restart=false`：只写 `.env`，不重启。
2. `restart=true && force=false`（默认）：**等待 Runner 空闲后再重启**。
   每 5 秒探测一次 Runner 状态，`busy` 时继续等待；服务已停止/失败或没有 Worker 进程时视为空闲；
   超过 `wait_timeout_seconds` 仍未空闲则**不重启**，该节点返回 `ok=false`、`error_code=still_busy`
   （环境变量已经写入，下次重启后生效）。
3. `restart=true && force=true`：立即重启，可能中断正在运行的 CI 任务；
   管理台会要求操作者二次确认后才发送该请求。

写一条审计 `env_apply`，`detail` 包含键数量、重启策略与成功/失败数量，**不记录变量值**。

响应：

```json
{
  "results": [
    {"node_id": 1, "name": "gh-runner-01", "ok": true, "error_code": "", "status": { ... }}
  ]
}
```

## 5. 日志

### `GET /api/v1/nodes/:id/logs?lines=200`

- `lines` 1–2000，默认 200。
- 成功 `200`：

```json
{"lines": ["2026-12-18T09:05:01+0800 host Runner.Listener[123]: Listening for Jobs"]}
```

- 读取失败：`502` + code。

## 6. 操作审计

### `GET /api/v1/operations?page=1&page_size=20`

```json
{
  "data": [
    {
      "id": 12,
      "action": "restart",
      "targets": ["gh-runner-01", "gh-runner-02"],
      "status": "success",
      "detail": "2 个成功",
      "created_at": "2026-12-18T09:06:00Z"
    }
  ],
  "total": 1,
  "page": 1,
  "page_size": 20
}
```

按 `id` 倒序（最新在前）。

## 7. 虚拟机发现

### `POST /api/v1/discover`

无请求体。配置了 `hypervisor` 时通过 SSH 在宿主机执行 `virsh`：

```json
{
  "candidates": [
    {"name": "gh-runner-01", "address": "192.168.110.21", "vm_state": "running", "already_managed": false},
    {"name": "gh-runner-02", "address": "", "vm_state": "shut off", "already_managed": true}
  ],
  "error_code": ""
}
```

- 未配置宿主机：`400 hypervisor_not_configured`。
- 宿主机 SSH/命令失败：`502 ssh_unreachable` 或 `command_failed`。
- `vm_state` 为 `virsh domstate` 原文（`running` / `shut off` / `paused` 等）。
- 发现结果不自动入库；前端把选中的候选逐一 `POST /nodes` 导入。
- 地址解析不到时 `address` 为空字符串，前端提示手工补全。

## 8. Mock 模式行为

`transport=mock`（默认）时：

- 首次启动且库里无节点：预置 `gh-runner-01..05`，地址 `192.168.110.21..25`，
  Runner 版本 `2.319.1`，状态组合：
  - 01：active / online
  - 02：active / busy
  - 03：active / online
  - 04：failed / offline
  - 05：inactive / offline
- `refresh`：100–500ms 延迟后更新 `checked_at`，状态保持（除非之前被动作改变）。
- `start/stop/restart`：改变 `service_state`（active/inactive/active），`runner_status`
  相应变为 online/offline/online；`restart` 额外模拟 300ms。
- `env`：内存中保存键值，`GET env` 反映新增键；`unset` 删除。
- `logs`：返回约 40 行模拟日志，含 `Listening for Jobs`、`Running job` 等。
- `discover`：返回 2 台模拟候选（一台未纳管、一台已纳管）。

## 9. 实时状态（SSE）

### `GET /api/v1/events`

`Content-Type: text/event-stream; charset=utf-8`，用于替代前端定时轮询。

连接建立后：

1. 先发送 `retry: 3000`（断线 3 秒后重连）；
2. 发送一次 `snapshot` 事件；
3. 之后推送增量事件；
4. 每 20 秒发送一行注释心跳 `: ping`。

事件格式（每行一个 `data:` JSON）：

```text
event: snapshot
data: {"nodes":[Node...],"summary":{...}}

event: node
data: {"node": Node}

event: summary
data: {"summary": {...}}
```

- `snapshot`：连接建立时的全量节点与概览，用于首屏对齐。
- `node`：某台节点状态发生变化（刷新、启停、环境变量应用、后台探测）。
- `summary`：概览计数变化。
- 有至少一个 SSE 客户端连接时，服务端每 `status_refresh_interval`（默认 `30s`）
  自动探测全部启用节点并推送结果；没有客户端时不做后台探测。
- 前端不要再用 `setInterval` 拉取 `/nodes`、`/summary`；保留手动刷新按钮。

## 10. Docker 配置

用于给 Runner 注入 Docker daemon 代理、Docker CLI 代理、Runner 任务环境代理，
以及通用 `/etc/docker/daemon.json`（如 `registry-mirrors`、`insecure-registries`、`log-opts`）。

### `GET /api/v1/nodes/:id/docker`

```json
{
  "docker": {
    "active": true,
    "version": "29.1.3",
    "running_containers": 0
  },
  "daemon_proxy": {
    "http_proxy": "http://192.168.110.40:7890",
    "https_proxy": "http://192.168.110.40:7890",
    "no_proxy": "localhost,127.0.0.1,::1,192.168.0.0/16",
    "path": "/etc/systemd/system/docker.service.d/http-proxy.conf"
  },
  "cli_proxy": {
    "http_proxy": "http://192.168.110.40:7890",
    "https_proxy": "http://192.168.110.40:7890",
    "no_proxy": "localhost,127.0.0.1,::1,192.168.0.0/16",
    "path": "/home/jushen/.docker/config.json"
  },
  "runner_proxy": {
    "http_proxy": "http://192.168.110.40:7890",
    "https_proxy": "http://192.168.110.40:7890",
    "no_proxy": "localhost,127.0.0.1,::1,192.168.0.0/16",
    "path": "/etc/systemd/system/actions.runner.robot-dispatch.gh-runner.service.d/proxy.conf"
  },
  "has_daemon_json": false,
  "daemon_json": ""
}
```

- 代理字段可能为空字符串，表示该层没有配置。
- 只读取 `.docker/config.json` 的 `proxies`，**绝不读取/返回 `auths` 或其它敏感字段**。
- `daemon_json` 为文件原文；不存在时 `has_daemon_json=false`、`daemon_json=""`。
- 读取失败返回 `502` + 对应错误码。

### `POST /api/v1/nodes/docker`

```json
{
  "node_ids": [1, 2],
  "daemon_proxy": {"http_proxy": "http://192.168.110.40:7890", "https_proxy": "http://192.168.110.40:7890", "no_proxy": "localhost,127.0.0.1,::1,192.168.0.0/16"},
  "cli_proxy":    {"http_proxy": "http://192.168.110.40:7890", "https_proxy": "http://192.168.110.40:7890", "no_proxy": "localhost,127.0.0.1,::1,192.168.0.0/16"},
  "runner_proxy": {"http_proxy": "http://192.168.110.40:7890", "https_proxy": "http://192.168.110.40:7890", "no_proxy": "localhost,127.0.0.1,::1,192.168.0.0/16"},
  "daemon_json": "{\"registry-mirrors\":[\"https://mirror.example.com\"]}",
  "restart_mode": "when_idle",
  "wait_timeout_seconds": 1800
}
```

校验：

- `node_ids` 非空；至少提供一层配置（`daemon_proxy` / `cli_proxy` / `runner_proxy` / `daemon_json` 之一）。
- 代理值必须匹配 `^https?://\S+$`，不允许 CR/LF；`no_proxy` 为逗号分隔列表，长度 ≤ 2048。
- 某一层出现但三个代理值都为空：表示**移除该层代理**（daemon/runner 删除对应 drop-in 文件；CLI 删除 `proxies` 键）。
- `daemon_json`：省略 = 不修改；空字符串 = 删除 `/etc/docker/daemon.json`；非空必须是合法 JSON 对象、≤ 64KB。
- `restart_mode`：`none` | `when_idle` | `force`，默认 `when_idle`。
- `wait_timeout_seconds`：默认 1800，范围 1–7200（仅 `when_idle` 使用）。

行为（逐节点并发，单点失败不影响其他）：

1. 读取并备份所有将修改的文件（`.bak.<UTC时间戳>`）。
2. Docker daemon 代理写 `/etc/systemd/system/docker.service.d/http-proxy.conf`；
   Runner 任务环境代理写 `actions.runner.*.service.d/proxy.conf`；
   CLI 代理合并到 `~/.docker/config.json` 的 `proxies.default`（保留 `auths` 与其它字段，权限 0600）。
3. `daemon.json` 非空时先执行 `dockerd --validate --config-file <临时文件>` 校验，失败则**不做任何修改**，
   返回 `docker_validate_failed`。
4. 需要重启时（daemon 或 runner 层有变更）：
   - `none`：只写入，返回 `restart_required=true`；
   - `when_idle`：等待 Runner 空闲后重启；
   - `force`：立即重启（管理台需二次确认）。
   Docker 重启流程：`systemctl daemon-reload` → `systemctl restart docker` → 最多等 30s 做
   `systemctl is-active docker` + `docker info` 健康检查；
   健康检查失败则恢复备份、再次 daemon-reload/重启，返回 `docker_unhealthy` 且 `rolled_back=true`。
   Runner 环境层变更按同样策略重启 Runner 服务。
5. 写一条审计 `docker_apply`，detail 包含修改的层、重启方式与成功/失败数，**不含代理凭据与 daemon.json 内容**。

响应：

```json
{
  "results": [
    {
      "node_id": 1,
      "name": "gh-runner",
      "ok": true,
      "error_code": "",
      "applied": {"daemon_proxy": true, "cli_proxy": true, "runner_proxy": false, "daemon_json": false},
      "restarted": {"docker": true, "runner": false},
      "restart_required": false,
      "rolled_back": false,
      "status": { "...": "最新节点状态" }
    }
  ]
}
```

新增错误码：

| code | 含义 | 前端兜底文案 |
|---|---|---|
| `docker_validate_failed` | daemon.json 校验失败 | Docker 配置校验失败，未做任何修改 |
| `docker_unhealthy` | Docker 重启后不健康且已回滚 | Docker 重启失败，已恢复原配置 |
