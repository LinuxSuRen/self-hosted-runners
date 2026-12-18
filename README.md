# Runner Deck

<img src="web/public/favicon.svg" width="64" height="64" alt="Runner Deck logo" align="right" />

自托管 GitHub Actions Runner 的控制台：一个 Go 服务 + 一个 Vue 管理界面，
用来查看一组 Runner 虚拟机的状态、批量重启/启停、注入环境变量、查看运行日志，并留下操作审计。

项目主页：<https://github.com/LinuxSuRen/self-hosted-runners>

> 目标场景：一台 KVM 宿主机（例如 Cockpit 的 `https://192.168.110.11:9090/machines`）
> 上跑着多台 `gh-runner-*` 虚拟机，每台机器里用 systemd 服务运行 GitHub Actions Runner。

## 功能

- **状态总览**：服务运行中 / 在线 / 忙碌 / 离线 / 异常计数；每个 Runner 的服务状态、
  Runner 版本、最近检查时间与错误原因。SSH 模式下在线/忙碌由 Runner 进程自动推导，
  配置 GitHub 令牌后改用 GitHub 的 runner 状态。
- **实时推送**：状态通过 SSE 推送，前端不做定时轮询；有页面在线时后端按间隔后台探测。
- **项目链接**：顶栏提供 GitHub 项目主页入口。
- **批量操作**：勾选多台 Runner，一键刷新、启动、停止、重启；单点失败不影响其他节点。
- **环境变量注入**：向选中 Runner 的 `<runner_dir>/.env` 批量写入/删除变量，值明文展示与注入；
  应用后可选重启，默认**等 Runner 空闲后再重启**；强制立即重启需二次确认。
- **Docker 配置**：批量注入 Docker daemon 代理、Docker CLI 代理、Runner 任务环境代理，
  以及通用 `/etc/docker/daemon.json`（如镜像加速）；文件先备份、daemon.json 先校验，
  Docker 重启后健康检查失败自动回滚；默认等 Runner 空闲后重启，强制重启需二次确认。
- **日志排障**：查看 Runner 服务的 journal 尾部日志。
- **虚拟机发现**：通过 KVM 宿主机 `virsh` 列出 `gh-runner-*` 虚拟机与 IP，勾选一键纳管。
- **操作审计**：记录每次启停、重启、环境变量操作的目标与结果。
- **Mock 模式**：默认用内存模拟集群，无需任何机器即可启动、演示与验收；也可一键切换为 SSH 直连。

## 界面

| Runner 列表 | 环境变量注入 |
|---|---|
| ![Runner 列表](docs/screenshot-runners.png) | ![环境变量注入](docs/screenshot-env.png) |

| 运行日志 | 窄屏（390px） |
|---|---|
| ![运行日志](docs/screenshot-logs.png) | ![窄屏](docs/screenshot-mobile.png) |

| Docker 配置 | Docker 配置结果 |
|---|---|
| ![Docker 配置](docs/screenshot-docker.png) | ![Docker 配置结果](docs/screenshot-docker-result.png) |

## 快速开始

```bash
make install   # 安装前后端依赖
make dev       # 同时启动后端 :8090 与前端 :5190
```

打开终端里输出的前端地址（默认 <http://127.0.0.1:5190>）。默认读取 `config.example.yaml` 的 **mock 模式**，
预置 5 台示例 Runner，可以完整走一遍刷新、批量重启、环境变量注入、日志查看、审计。

后端接口在 <http://127.0.0.1:8090/api/v1/summary>，健康检查 `/healthz`。

> 默认端口被占用时会自动向后漂移，并在终端打印实际地址；`PORT_DRIFT=false make dev` 可关闭漂移，
> 或用 `BACKEND_PORT=18090 FRONTEND_PORT=15190 make dev` 指定端口。

## 接入真实的 `gh-runner-*` 虚拟机

### 1. 准备 SSH 访问

管理台通过 SSH 管理 Runner 虚拟机、通过 SSH 到宿主机执行 `virsh` 发现虚拟机：

```bash
# 在运行 Runner Deck 的机器上准备密钥（已有可跳过）
ssh-keygen -t ed25519 -f ~/.ssh/id_ed25519

# Runner 虚拟机（guest 用户，如 ubuntu）
ssh-copy-id -i ~/.ssh/id_ed25519.pub ubuntu@192.168.110.21

# KVM 宿主机（Cockpit 所在机器）
ssh-copy-id -i ~/.ssh/id_ed25519.pub rick@192.168.110.11
```

确认宿主机上的 `virsh` 可用：

```bash
ssh rick@192.168.110.11 "virsh -c qemu:///system list --all"
```

如果当前用户不在 `libvirt` 组，可在配置里把 `hypervisor.use_sudo` 设为 `true`，
并确保该用户有免密 sudo。首次 SSH 时请接受主机指纹（写入 `~/.ssh/known_hosts`）。

### 2. 写配置

```bash
cp config.example.yaml config.yaml
```

最小改动：

```yaml
transport: "ssh"

ssh_defaults:
  user: "ubuntu"
  key_path: "~/.ssh/id_ed25519"

hypervisor:
  address: "192.168.110.11"
  user: "rick"
  key_path: "~/.ssh/id_ed25519"
  vm_name_prefix: "gh-runner"

github:
  scope: "repo"          # 或 org（需要 admin:org 权限）
  owner: "LinuxSuRen"
  repo: "self-hosted-runners"
  token_env: "GITHUB_TOKEN"
```

```bash
export GITHUB_TOKEN=ghp_xxx   # 可选：拉取 Runner 的 online / busy 状态
make dev
```

在页面点 **发现虚拟机**：管理台会在宿主机执行 `virsh`，列出 `gh-runner-*` 虚拟机及 IP，
勾选后导入为节点。也可以手动 **添加节点**。

> 首次导入后点 **刷新**，管理台会通过 SSH 探测每台机器的 `actions.runner.*` systemd 服务、
> Runner 版本与名称，并缓存状态。
>
> 如果 SSH 用户不能直接操作 systemd 服务，编辑节点并勾选 `use_sudo`（需要免密 sudo）；
> 首次连接前请先手动 `ssh` 一次目标机，把主机指纹写入 `~/.ssh/known_hosts`。

### Runner 在 NAT 后：经 KVM 宿主机跳板

如果 Runner 虚拟机在 libvirt NAT（如 `192.168.122.0/24`）、本机不能直达，可以在配置里加
`ssh_defaults.jump`：管理台先 SSH 到宿主机，再经 `direct-tcpip` 连到各节点。
以本文目标环境（宿主机 `deploy`、guest 用户 `jushen`、密码认证）为例：

```yaml
transport: "ssh"

ssh_defaults:
  user: "jushen"
  key_path: "~/.ssh/id_ed25519"
  password_env: "RUNNER_SSH_PASSWORD"   # guest 密码从环境变量读取
  use_sudo: true                        # jushen 有免密 sudo
  runner_dir: "/home/jushen/actions-runner"
  jump:
    address: "192.168.110.11"
    user: "deploy"                      # 本机公钥已授权给 deploy
    key_path: "~/.ssh/id_ed25519"

hypervisor:
  address: "192.168.110.11"
  user: "deploy"
  key_path: "~/.ssh/id_ed25519"
  vm_name_prefix: "gh-runner"
  guest_user: "jushen"
  guest_runner_dir: "/home/jushen/actions-runner"
```

```bash
# guest 密码只放在环境变量里，不写进配置文件
export RUNNER_SSH_PASSWORD='...'
make dev
```

首次连接前把 guest 主机指纹写入本机 known_hosts（通过宿主机扫描）：

```bash
ssh deploy@192.168.110.11 'ssh-keyscan 192.168.122.77 192.168.122.122 192.168.122.151 192.168.122.73 192.168.122.228' \
  >> ~/.ssh/known_hosts
```

### 3. 常用批量操作

- 勾选多台 → **重启** / **启动** / **停止**（二次确认），结果按节点展示。
- 勾选多台 → **注入环境变量**：填写键值（可删除已有键），勾选“应用后重启 Runner”，
  写入 `<runner_dir>/.env` 并重启服务。
- 单行 **日志** 查看 journal 尾部；
- **操作审计** 标签页查看历史操作。

## 配置说明

完整样例见 [`config.example.yaml`](config.example.yaml)。

| 配置 | 说明 |
|---|---|
| `listen` | 管理台监听地址，默认 `127.0.0.1:8090` |
| `transport` | `mock`（默认，内存模拟）或 `ssh`（真实管理） |
| `status_refresh_interval` | SSE 在线时的后台状态探测间隔，默认 `30s`，`0s` 关闭 |
| `ssh_defaults` | 默认 SSH 用户/端口/私钥/known_hosts；`password_env` 可引用环境变量密码 |
| `hypervisor` | KVM 宿主机 SSH 与 `virsh` 发现配置；不配置则“发现虚拟机”返回提示 |
| `github` | 可选，仓库或组织级 Runner 状态来源；令牌从环境变量读取 |
| `seed_nodes` | 可选，仅当数据库为空时导入的固定节点清单 |

环境变量覆盖：`RUNNERDECK_CONFIG`、`RUNNERDECK_LISTEN`、`RUNNERDECK_DB`、
`RUNNERDECK_TRANSPORT`、`RUNNERDECK_STATUS_INTERVAL`。

**不会持久化任何密码或环境变量明文**：SSH 密码通过 `password_env` 指向环境变量；
环境变量值明文展示与写入；服务端日志与审计只记录键名，不记录变量值。

## 安全默认值

- 默认只监听 `127.0.0.1`，远程访问建议 `ssh -L 8090:127.0.0.1:8090 user@host` 隧道。
- 默认 `transport: mock`，不会误操作真实机器；接入真实环境需显式改为 `ssh`。
- `ssh_defaults.insecure_ignore_host_key` 默认 `false`；只有局域网自签场景才建议开启。
- 宿主机发现只读取 `virsh` 信息，不会直接操作 Runner 服务。

## 架构

```
浏览器 (Vue 3 + Element Plus, :5190)
   │ /api/v1
   ▼
Runner Deck (Go + Gin, :8090)
   ├── SQLite：节点清单、缓存状态、操作审计
   ├── transport=mock ── 内存模拟集群
   ├── transport=ssh  ── systemctl / SFTP .env / journalctl
   └── hypervisor（可选）── SSH + virsh 发现 gh-runner-* 虚拟机
```

设计细节见 [`docs/design.md`](docs/design.md)，接口契约见 [`docs/api.md`](docs/api.md)。

## 开发与构建

```bash
make dev      # 前后端一起启动，Ctrl-C 一起退出
make test     # Go 单测 + 前端 Vitest
make lint     # gofmt + go vet
make check    # lint + test + build（CI 同一入口）
make build    # 构建内嵌前端的单二进制 bin/runnerdeck
```

- Go 1.26+；Node 20+；pnpm 12+。
- 生产运行：

```bash
./bin/runnerdeck -config ./config.yaml
# 或指定监听：./bin/runnerdeck -config ./config.yaml -listen 0.0.0.0:8090
```

`bin/runnerdeck version` 查看版本信息。

## 测试与验证

- **Go**：`go test ./...` 覆盖配置、HTTP 契约、Mock 传输、`.env` 行级合并、Docker 配置
  （代理三层、CLI 保留 auths、daemon.json 校验、重启/回滚）；
  `internal/transport` 内置一个**进程内 SSH 服务器**集成测试，在真实 SSH 协议下验证
  认证（agent → 私钥 → 密码）、服务探测、启停、SFTP 读写 `.env`/Docker 配置与 journalctl 解析，
  不依赖外部机器。
- **前端**：Vitest 31 个纯函数用例（状态/错误码中文映射、时间格式化、Docker 请求组装与校验）。
- **真实集群（只读 + 单台空闲重启）**：经 KVM 宿主机跳板对 5 台 NAT 内 `gh-runner-*` 完成发现、纳管、
  状态刷新、journalctl 日志、`.env` 变量写入/回滚与审计；空闲的 `gh-runner-2` 重启后 3.3s 重新
  `Listening for Jobs`；在忙碌节点上以 `wait_timeout_seconds=2` 验证了等待空闲超时返回 `still_busy`
  且不重启、环境变量已写入（随后回滚）；在线/忙碌由 `Runner.Worker` 进程推导。
  另对真实 Runner 只读验证了 Docker 配置读取（daemon/CLI/Runner 三层代理、Docker 29.1.3、
  daemon.json 状态），确认响应不含 `.docker/config.json` 的 auths。
- **端到端**：Playwright 驱动真实前后端链路，覆盖 SSE 实时推送（首屏之后无 /nodes、/summary 轮询）、
  GitHub 项目链接、批量重启、环境变量注入、等待空闲重启与强制重启确认、
  日志抽屉、虚拟机发现、操作审计、窄屏无整页横向滚动、浏览器控制台无错误。
- `make check` 是本地与 CI 的统一入口（gofmt / vet / 单测 / 前端测试 / 构建）。

## 目录结构

```
.
├── Makefile                  # make dev / install / check
├── config.example.yaml       # 配置样例（默认 mock）
├── docs/{design.md,api.md}   # 设计与接口契约
├── scripts/dev.sh            # 一条命令启动前后端
├── server/                   # Go + Gin + SQLite 后端
└── web/                      # Vue 3 + Vite + Element Plus 前端
```

## 设计取舍

- **SSH 而非在每台 Runner 装机 Agent**：Runner 虚拟机通常已开 SSH，零装机成本。
- **状态缓存 + 手动/定时刷新**：页面打开即快，避免列表请求扇出 N 条 SSH。
- **环境变量走 `.env`**：GitHub Runner 原生支持启动时读取 `<runner_dir>/.env`，不改 systemd unit。
- **变量值明文但不落日志**：接口按明文返回值，服务端日志与审计不含变量值；SSH 密码只通过环境变量引用。
- **重启不打断 CI**：默认等 Runner 空闲后重启；强制重启需要二次确认。
- **Mock 默认**：开箱验收、可演示，且不会误操作真实机器。

## License

[Apache-2.0](LICENSE)
