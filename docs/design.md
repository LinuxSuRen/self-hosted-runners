# Runner Deck 设计说明

Runner Deck 是一个自托管的 GitHub Actions Runner 管理台：一个 Go 服务 + 一个 Vue 管理界面，
用来看清一组 Runner 虚拟机的状态、批量重启/启停、注入环境变量、查看运行日志，并留下操作审计。

## 1. 目标与边界

### 做什么

- **状态查看**：Runner 虚拟机上的 `actions.runner.*` systemd 服务状态、Runner 版本、
  GitHub 侧在线/忙碌状态（可选）、最近检查时间、错误原因。
- **批量操作**：对选中的多台 Runner 执行启动、停止、重启。
- **环境变量注入**：向选中 Runner 的 `<runner_dir>/.env` 批量写入/删除变量，
  可选写入后重启让变量生效；值明文返回与注入（本地管理台，不做加密），
  但不会写入服务端日志或审计。
- **安全重启**：写入并重启时默认等 Runner 空闲后再重启；强制立即重启需要管理台二次确认。
- **排障辅助**：查看 Runner 服务的 journal 日志尾部。
- **虚拟机发现**：通过 KVM 宿主机（Cockpit 所在机器，`192.168.110.11:9090` 那台）
  的 `virsh` 列出 `gh-runner-*` 虚拟机及其 IP，一键纳管。
- **审计**：记录每次启停/重启/环境变量操作的目标与结果，不含敏感值。

### 不做什么（本期）

- 不做 Runner 的安装、注册、注销（`config.sh` / `svc.sh`）。
- 不做多用户、RBAC、登录体系；服务默认只监听 `127.0.0.1`。
- 不做大规模调度/标签分配；不做任务队列。
- 不持久化任何环境变量明文，不持久化 SSH 密码。

## 2. 总体拓扑

```
浏览器 (Vue 3 + Element Plus)
   │  /api/v1  (Vite dev 代理 / 生产同源)
   ▼
Runner Deck 后端 (Go + Gin, :8090)
   ├── SQLite (节点清单、缓存状态、操作审计)
   ├── transport=mock  ── 内存模拟的 Runner 集群（开发/演示默认）
   ├── transport=ssh   ── 每台 Runner 虚拟机一条 SSH 连接
   │       └── systemctl status/start/stop/restart、SFTP 读写 .env、journalctl
   ├── hypervisor (可选) ── SSH 到 KVM 宿主执行 virsh，发现 gh-runner-* 虚拟机与 IP
   └── GitHub API (可选) ── 拉取 self-hosted runner 列表，得到 online/busy
```

- **控制面**：Runner Deck 后端，单二进制，内嵌前端构建产物（生产）。
- **数据面**：对每台 Runner 虚拟机的 SSH 操作，是唯一会改变被管机器的通道。
- **宿主机**：只用于发现虚拟机，不直接管理 Runner 服务。
- **实时状态**：前端通过 SSE（`GET /api/v1/events`）接收节点与概览更新；
  有客户端在线时后端按 `status_refresh_interval`（默认 30s）后台探测并推送，
  前端不再定时轮询接口。

Runner 虚拟机的寻址与凭据来自节点记录 / SSH 默认配置；宿主机与 GitHub 是可选的增强能力，
未配置时对应功能返回明确的错误码，前端给出可读提示。

## 3. 传输层（Transport）

后端通过 `Transport` 接口与被管 Runner 交互，实现三件事：探测状态、服务动作、环境变量读写。

```go
type Transport interface {
    Probe(ctx context.Context, n *model.Node) (Status, error)
    ServiceAction(ctx context.Context, n *model.Node, action string) error // start|stop|restart
    ListEnv(ctx context.Context, n *model.Node) ([]EnvVar, error) // 键名、明文值与 has_value
    ApplyEnv(ctx context.Context, n *model.Node, set map[string]string, unset []string) error
    Logs(ctx context.Context, n *model.Node, lines int) ([]string, error)
}
```

### 3.1 SSH 实现（真实环境）

- 依赖 `golang.org/x/crypto/ssh` + `github.com/pkg/sftp`。
- 认证优先级：SSH Agent（`SSH_AUTH_SOCK`）→ 私钥文件（`key_path`，不支持带密码的私钥）→
  环境变量中的密码（节点字段 `password_env` 指向变量名）。
- **跳板机**：`ssh_defaults.jump` 可选。配置后先按同样的认证链连接跳板机，
  再通过 `direct-tcpip` 通道连接节点，最后在通道上完成节点 SSH 握手；
  适用于 Runner 位于 libvirt NAT（`192.168.122.0/24`）而控制端不可直达的情况。
  节点主机指纹仍按 `known_hosts` / `insecure_ignore_host_key` 校验。
- 主机指纹：默认读取 `known_hosts`；只有显式配置 `insecure_ignore_host_key: true`
  才跳过校验（局域网自签场景，文档需提示风险）。
- 连接/命令超时：连接 10s、单命令 20s；批量并发上限 8。
- 服务名解析：
  - 节点配置了 `service_name` 则直接用；
  - 否则执行
    `systemctl list-units --type=service --all --no-legend --no-pager 'actions.runner.*'`
    取第一个（并回写到节点记录，避免每次重复探测）。
- 状态探测命令：
  - `systemctl show -p ActiveState,SubState --value <svc>`；
  - Runner 在线/忙碌：服务 `active` 时执行 `pgrep -x Runner.Worker`，
    有 worker 进程为 `busy`，否则为 `online`；服务停止/失败为 `offline`；
  - Runner 版本：`<runner_dir>/bin/Runner.Listener --version`（失败不致命）；
  - Runner 名称：SFTP 读 `<runner_dir>/.runner`（JSON 的 `agentName`）；
  - 只读操作尽量不加 `sudo`；`use_sudo` 时服务动作与写文件使用 `sudo -n`（无免密 sudo 立即失败）。
- 环境变量注入：
  1. SFTP 读 `<runner_dir>/.env`（不存在视为空）；
  2. 按行合并：保留注释与未知键，替换同键，追加新键，删除 unset 键；
  3. 写入临时文件 `<runner_dir>/.env.tmp-<随机>`（0600），备份旧文件为
     `.env.bak.<UTC时间戳>`，再 `mv` 覆盖（必要时 `sudo -n mv`）；
  4. 回读校验；
  5. 重启策略：
     - `restart=false` 不重启；
     - `restart=true && force=false` 先等待 Runner 空闲（`Runner.Worker` 进程不存在或服务未运行），
       超过等待上限则返回 `still_busy` 且不重启；
     - `restart=true && force=true` 立即重启（管理台二次确认后才会发送）。
  - 值不经过 shell，避免转义与注入问题。
- 日志：`journalctl -u <svc> -n <lines> --no-pager -o short-iso`（`use_sudo` 时用 `sudo -n`）。

### 3.2 Mock 实现（开发/演示默认）

- 纯内存状态，预置 5 台示例节点 `gh-runner-01..05`，覆盖 active/online、active/busy、
  active/online、failed/offline、inactive/offline 五种情况。
- 模拟 100–500ms 的探测延迟；启动/停止/重启会真实改变内存状态；环境变量写入后
  `GET /nodes/:id/env` 能读到新增键；日志返回 ~40 行有代表性的 Runner 日志。
- 目的：`make dev` 开箱可用、可截图验收，且**不会误操作系统外的真实机器**。

### 3.3 宿主机发现（可选）

- 配置 `hypervisor` 后，`POST /api/v1/discover` 通过 SSH 在 KVM 宿主机执行：
  - `virsh -c qemu:///system list --all --name` 过滤 `vm_name_prefix`（默认 `gh-runner`）；
  - `virsh -c qemu:///system domstate <vm>` 取运行状态；
  - `virsh -c qemu:///system domifaddr <vm> --source lease`（失败再试 `arp`）解析 IPv4。
- 返回候选列表（含是否已纳管），由前端选择导入为节点；宿主机不直接操作 Runner。
- 地址解析不到（无 DHCP lease / 无 guest agent）时 address 为空，前端提示手工填写。

### 3.4 Docker 配置（可选能力）

- 管理 Docker daemon 代理：写 `/etc/systemd/system/docker.service.d/http-proxy.conf`
  （`HTTP_PROXY` / `HTTPS_PROXY` / `NO_PROXY`），`daemon-reload` + 重启 Docker 生效。
- 管理 Docker CLI 代理：只合并 `~/.docker/config.json` 的 `proxies.default`，
  保留 `auths` 等字段，写后无需重启；**接口与日志都不得返回/记录 `auths`**。
- 管理 Runner 任务环境代理：写 `actions.runner.*.service.d/proxy.conf`，重启 Runner 服务生效。
- 通用 `/etc/docker/daemon.json`：支持 `registry-mirrors`、`insecure-registries`、`log-opts` 等；
  替换前用 `dockerd --validate --config-file` 校验，失败不做任何修改。
- 安全：所有文件先备份；Docker 重启后做健康检查，失败自动恢复备份并回滚；
  重启默认等待 Runner 空闲，强制重启需管理台二次确认；审计不含代理凭据与配置内容。

## 4. GitHub 状态增强（可选）

- 配置 `github.scope=repo|org`、`owner`、`repo` 与 `token_env`（环境变量名，默认
  `GITHUB_TOKEN`）后，每次批量刷新会拉一次 runner 列表
  （`GET /repos/{owner}/{repo}/actions/runners` 或 `GET /orgs/{org}/actions/runners`，
  `per_page=100` 翻页），按 Runner 名称映射：
  - `status=online && busy=false` → `online`
  - `status=online && busy=true` → `busy`
  - `status=offline` → `offline`
  - 找不到 / 未配置 → `unknown`
- 未配置 GitHub 时，SSH 传输仍通过本机 `Runner.Worker` 进程推导 `online / busy`；
  配置 GitHub 后以 GitHub 返回为准（覆盖本地推导）。
- org 级接口需要 `admin:org` 权限；失败时刷新结果仍成功，但节点 runner_status 保持 `unknown`，
  批次结果带 `error_code=github_api_failed`（前端提示可读文案）。

## 5. 数据模型

### nodes

| 字段 | 类型 | 说明 |
|---|---|---|
| id | uint PK | 内部主键 |
| name | string unique | 节点名，如 `gh-runner-01` |
| address | string | 虚拟机地址 |
| ssh_port | int | 默认 22 |
| ssh_user | string | SSH 用户 |
| use_sudo | bool | 是否 `sudo -n` |
| runner_dir | string | 默认 `/opt/actions-runner` |
| service_name | string | 可空，空则自动探测并回写 |
| labels | JSON array | 展示用标签 |
| note | string | 备注 |
| enabled | bool | 停用后不参与批量操作 |
| password_env | string | 可选，SSH 密码所在环境变量名（不存密码） |
| status_* | 多列 | 缓存的最近探测结果 |
| created_at / updated_at | time | |

### operations

| 字段 | 类型 | 说明 |
|---|---|---|
| id | uint PK | |
| action | string | `start` / `stop` / `restart` / `env_apply` |
| targets | JSON array | 节点名列表 |
| status | string | `success` / `partial` / `failed` |
| detail | string | 如 “3 个成功，1 个失败”，不含敏感值 |
| created_at | time | |

## 6. 配置

见根目录 `config.example.yaml`。要点：

- `transport: mock`（默认示例）| `ssh`。
- `ssh_defaults`：用户、端口、私钥、known_hosts、是否忽略指纹。
- `hypervisor`（可选）：宿主机地址、SSH 凭据、VM 前缀、guest 用户与 Runner 目录。
- `github`（可选）：仓库/组织级 Runner 状态来源。
- `seed_nodes`：仅在数据库为空时导入，适合用配置文件描述固定集群。
- `status_refresh_interval`：SSE 在线时的后台状态探测间隔，默认 `30s`；`0s` 关闭后台探测。
- 环境变量覆盖：`RUNNERDECK_CONFIG`、`RUNNERDECK_LISTEN`、`RUNNERDECK_DB`、
  `RUNNERDECK_TRANSPORT`、`RUNNERDECK_STATUS_INTERVAL`。

配置文件中不写明文密码；密码通过环境变量引用。

## 7. 安全与默认值

- 默认监听 `127.0.0.1:8090`，不默认暴露到局域网；远程访问建议 SSH 隧道。
- 默认 `transport: mock`，避免首次启动误操作系统外机器。
- 环境变量值按明文返回（`GET /nodes/:id/env` 返回 `value`），不做加密；服务仅监听本机。
- 审计日志只记录键名，不记录值；服务日志不打印变量值与 SSH 密码。
- `insecure_ignore_host_key` 默认 false；开启会在 README 中提示风险。
- 节点删除只删管理记录，不触碰虚拟机。

## 8. 仓库结构

```
.
├── Makefile                  # make dev / install / check 统一入口
├── config.example.yaml
├── docs/{design.md,api.md}
├── scripts/dev.sh
├── server/                   # Go + Gin + SQLite
└── web/                      # Vue 3 + Vite + Element Plus
```

## 9. 关键取舍

- **SSH 而非 Agent**：Runner 虚拟机通常已开 SSH，零装机成本；不要求在每台机器上部署常驻服务。
- **缓存状态 + 手动/定时刷新**：页面打开即快，避免每次列表请求扇出 N 条 SSH。
- **环境变量走 `.env` 文件**：GitHub Runner 原生支持启动时读取 `<runner_dir>/.env`，
  不改 systemd unit，升级/重装不易丢失。
- **不存明文值**：管理台只承担“写”，值由操作者当场输入；审计与日志脱敏。
- **Mock 默认**：可验收、可演示、不会误伤。
