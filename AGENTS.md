# AGENTS.md

Runner Deck 的协作与实现准则。改动前先读 `docs/design.md` 与 `docs/api.md`，接口以契约为准。

## 目录边界

- `server/`：Go 后端（Gin + GORM/SQLite + SSH）。
- `web/`：Vue 3 + Vite + Element Plus 前端。
- 根目录：Makefile、配置样例、README、CI、脚本；业务代码不放根目录。
- 前后端零源码共享，契约只走 HTTP；字段一律 `snake_case`。

## 正确性

- 用户可见文案由前端定义；后端只返回稳定 `code` 与可读中文错误，技术根因只进日志。
- 环境变量值可明文返回；但审计与日志不得出现变量值与 SSH 密码。
- 批量操作单点失败不影响其他节点，结果逐节点返回。
- 新增/修改接口必须同步更新 `docs/api.md`；新增配置同步 `config.example.yaml` 与 README。
- 不扩大需求范围，不做未要求的抽象或扩展点。

## 验证

提交前必须跑：

```bash
make lint    # gofmt + go vet
make test    # go test + vitest
make check   # 以上 + 构建
```

禁止把“编译通过”当作功能验证；涉及接口改动时用 `curl` 或页面走通真实链路。

## Git

- 使用 Rick 的 Git 身份：`user.name=Rick`，`user.email=linuxsuren@users.noreply.github.com`。
- 不直接推主干；功能分支 + PR（`pr-only-workflow`）。
- 不自动提交，收到明确的提交/推送指令后再执行。
