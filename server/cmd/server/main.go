// Command server is the Runner Deck control plane: it loads the configuration,
// opens the SQLite store, wires transports and serves the HTTP API together
// with the built front-end.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/config"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/github"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/handler"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/logger"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/realtime"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/service"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/store"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/transport"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/version"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/webdist"
)

// shutdownTimeout bounds the graceful HTTP shutdown.
const shutdownTimeout = 10 * time.Second

func main() {
	// "runnerdeck version" prints build metadata and exits.
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println(version.String())
		return
	}

	configFlag := flag.String("config", "", "配置文件路径（默认自动查找 config.yaml）")
	listenFlag := flag.String("listen", "", "监听地址，例如 127.0.0.1:8090")
	dbFlag := flag.String("db", "", "SQLite 数据库文件路径")
	transportFlag := flag.String("transport", "", "传输模式：mock 或 ssh")
	flag.Parse()

	log := logger.New(os.Stdout)
	cfg, err := loadConfig(*configFlag, *listenFlag, *dbFlag, *transportFlag)
	if err != nil {
		log.Error("加载配置失败", "error", err)
		os.Exit(1)
	}
	gin.SetMode(gin.ReleaseMode)
	logStartup(log, cfg)

	database, err := store.Open(cfg.DBPath)
	if err != nil {
		log.Error("打开数据库失败", "error", err)
		os.Exit(1)
	}
	defer func() {
		if closeErr := database.Close(); closeErr != nil {
			log.Warn("关闭数据库失败", "error", closeErr)
		}
	}()
	if err := database.Migrate(); err != nil {
		log.Error("数据库迁移失败", "error", err)
		os.Exit(1)
	}

	remoteTransport := buildTransport(cfg, log)
	githubClient := github.New(cfg.GitHub, log)
	discovery := buildDiscovery(cfg, log)
	hub := realtime.NewHub()

	svc := service.New(service.Deps{
		Store:     database,
		Transport: remoteTransport,
		GitHub:    githubClient,
		Discovery: discovery,
		Config:    cfg,
		Logger:    log,
		Hub:       hub,
	})
	bootstrapCtx, cancelBootstrap := context.WithTimeout(context.Background(), 30*time.Second)
	seeded, err := svc.Bootstrap(bootstrapCtx)
	cancelBootstrap()
	if err != nil {
		log.Error("初始化节点失败", "error", err)
		os.Exit(1)
	}
	if seeded > 0 {
		log.Info("已导入初始节点", "count", seeded)
	}

	webFS, webLabel := resolveWebFS(log)
	router := handler.NewRouter(handler.Deps{
		Service: svc,
		Logger:  log,
		WebFS:   webFS,
		Hub:     hub,
	})

	server := &http.Server{
		Addr:              cfg.Listen,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Info("Runner Deck 已启动",
		"listen", "http://"+cfg.Listen,
		"static", webLabel,
		"status_refresh_interval", cfg.StatusRefreshInterval)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Background status probes only run while an SSE client is connected.
	statusInterval := cfg.StatusInterval()
	if statusInterval > 0 {
		go realtime.RunStatusMonitor(ctx, hub, statusInterval, func(monitorCtx context.Context) error {
			_, refreshErr := svc.RefreshNodes(monitorCtx, nil)
			return refreshErr
		}, log)
		log.Info("SSE 后台状态探测已启用", "interval", cfg.StatusRefreshInterval)
	} else {
		log.Info("SSE 后台状态探测已关闭", "status_refresh_interval", cfg.StatusRefreshInterval)
	}

	serverErr := make(chan error, 1)
	go func() {
		if listenErr := server.ListenAndServe(); listenErr != nil && !errors.Is(listenErr, http.ErrServerClosed) {
			serverErr <- listenErr
		}
	}()

	select {
	case err := <-serverErr:
		log.Error("HTTP 服务异常退出", "error", err)
		os.Exit(1)
	case <-ctx.Done():
		log.Info("收到退出信号，正在优雅关闭")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if shutdownErr := server.Shutdown(shutdownCtx); shutdownErr != nil {
			log.Warn("HTTP 优雅关闭未完成", "error", shutdownErr)
		}
		log.Info("已退出")
	}
}

// loadConfig reads the configuration and applies the command line overrides,
// which take precedence over environment variables and the config file.
func loadConfig(configPath, listen, database, transportName string) (*config.Config, error) {
	cfg, err := config.Load(configPath)
	if err != nil {
		return nil, err
	}
	if value := strings.TrimSpace(listen); value != "" {
		cfg.Listen = value
	}
	if value := strings.TrimSpace(database); value != "" {
		cfg.DBPath = config.ExpandPath(value)
	}
	if value := strings.TrimSpace(transportName); value != "" {
		cfg.Transport = strings.ToLower(value)
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// buildTransport selects the mock or SSH transport.
func buildTransport(cfg *config.Config, log *slog.Logger) transport.Transport {
	if cfg.IsMock() {
		return transport.NewMock()
	}
	return transport.NewSSH(cfg.SSHDefaults, log)
}

// buildDiscovery returns the VM discovery source, if any.
func buildDiscovery(cfg *config.Config, log *slog.Logger) transport.Discovery {
	if cfg.IsMock() {
		return transport.NewMockDiscovery()
	}
	if cfg.Hypervisor == nil {
		return nil
	}
	return transport.NewHypervisor(*cfg.Hypervisor, cfg.SSHDefaults, log)
}

// logStartup prints the effective configuration without any secret.
func logStartup(log *slog.Logger, cfg *config.Config) {
	source := cfg.SourcePath
	if source == "" {
		source = "内置默认值"
	}
	log.Info("配置已加载",
		"source", source,
		"listen", cfg.Listen,
		"db", cfg.DBPath,
		"transport", cfg.Transport,
	)
	if cfg.GitHub != nil && strings.TrimSpace(cfg.GitHub.Owner) != "" {
		tokenEnv := strings.TrimSpace(cfg.GitHub.TokenEnv)
		if tokenEnv == "" {
			tokenEnv = "GITHUB_TOKEN"
		}
		if strings.TrimSpace(os.Getenv(tokenEnv)) == "" {
			log.Info("GitHub 状态增强未启用：未找到令牌环境变量", "token_env", tokenEnv)
		} else if cfg.GitHub.Scope == "org" {
			log.Info("GitHub 状态增强已配置", "scope", cfg.GitHub.Scope, "owner", cfg.GitHub.Owner)
		} else {
			log.Info("GitHub 状态增强已配置",
				"scope", cfg.GitHub.Scope, "owner", cfg.GitHub.Owner, "repo", cfg.GitHub.Repo)
		}
	} else {
		log.Info("GitHub 状态增强未配置")
	}
	switch {
	case cfg.IsMock():
		log.Info("虚拟机发现：mock 模拟")
		if cfg.Hypervisor != nil {
			log.Info("mock 模式不会连接已配置的宿主机", "address", cfg.Hypervisor.Address)
		}
	case cfg.Hypervisor != nil:
		log.Info("虚拟机发现已配置", "address", cfg.Hypervisor.Address, "prefix", cfg.Hypervisor.VMNamePrefix)
	default:
		log.Info("虚拟机发现未配置")
	}
	if jump := cfg.SSHDefaults.Jump; jump != nil {
		log.Info("SSH 跳板机已配置", "address", jump.Address, "port", jump.Port, "user", jump.User)
	}
}

// resolveWebFS picks the front-end assets in the documented priority order:
// WEB_DIST -> embedded build -> ./web/dist -> ../web/dist.
func resolveWebFS(log *slog.Logger) (fs.FS, string) {
	if dir := strings.TrimSpace(os.Getenv(config.EnvWebDist)); dir != "" {
		expanded := config.ExpandPath(dir)
		if hasIndexFile(expanded) {
			return os.DirFS(expanded), expanded
		}
		log.Warn("WEB_DIST 未找到 index.html，继续尝试其它来源", "path", expanded)
	}
	if webdist.HasIndex() {
		if assets, err := webdist.Assets(); err == nil {
			return assets, "内嵌前端"
		}
	}
	for _, dir := range []string{"./web/dist", "../web/dist"} {
		if hasIndexFile(dir) {
			return os.DirFS(dir), dir
		}
	}
	log.Info("未找到前端构建产物，仅提供 API；构建前端后可设置 WEB_DIST")
	return nil, "未构建（仅 API）"
}

// hasIndexFile reports whether dir contains an index.html.
func hasIndexFile(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(dir, "index.html"))
	return err == nil && !info.IsDir()
}
