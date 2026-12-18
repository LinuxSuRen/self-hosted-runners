// Package handler binds HTTP requests, validates them, delegates to the
// service layer and writes the API contract responses.
package handler

import (
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/apperr"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/middleware"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/realtime"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/service"
)

// Deps wires the router with its collaborators.
type Deps struct {
	Service *service.Service
	Logger  *slog.Logger
	// WebFS is the built front-end filesystem; nil disables static hosting.
	WebFS fs.FS
	// Hub is the SSE fan-out hub; nil disables GET /events.
	Hub *realtime.Hub
}

// Handler serves the API and, when available, the embedded SPA.
type Handler struct {
	service    *service.Service
	logger     *slog.Logger
	webFS      fs.FS
	fileServer http.Handler
	hub        *realtime.Hub
}

// NewRouter builds the complete Gin engine (API + static hosting).
func NewRouter(deps Deps) *gin.Engine {
	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}
	h := &Handler{service: deps.Service, logger: logger, hub: deps.Hub}
	if deps.WebFS != nil {
		if _, err := fs.Stat(deps.WebFS, "index.html"); err == nil {
			h.webFS = deps.WebFS
			h.fileServer = http.FileServer(http.FS(deps.WebFS))
		}
	}

	router := gin.New()
	router.Use(middleware.Recovery(logger), middleware.AccessLog(logger))
	router.GET("/healthz", h.health)

	v1 := router.Group("/api/v1")
	{
		v1.GET("/version", h.version)
		v1.GET("/config", h.config)
		v1.GET("/summary", h.summary)

		v1.GET("/nodes", h.listNodes)
		v1.POST("/nodes", h.createNode)
		v1.POST("/nodes/refresh", h.refreshNodes)
		v1.POST("/nodes/actions", h.actions)
		v1.POST("/nodes/env", h.applyEnv)
		v1.GET("/nodes/:id", h.getNode)
		v1.PUT("/nodes/:id", h.updateNode)
		v1.DELETE("/nodes/:id", h.deleteNode)
		v1.POST("/nodes/:id/refresh", h.refreshNode)
		v1.GET("/nodes/:id/env", h.getEnv)
		v1.GET("/nodes/:id/logs", h.logs)
		v1.GET("/nodes/:id/docker", h.getDockerConfig)
		v1.POST("/nodes/docker", h.applyDockerConfig)

		v1.GET("/operations", h.listOperations)
		v1.POST("/discover", h.discover)
		v1.GET("/events", h.events)
	}

	router.NoRoute(h.notFoundOrSPA)
	return router
}

// health implements GET /healthz.
func (h *Handler) health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// writeError writes the standard error envelope. Technical causes are logged
// only and never serialized.
func (h *Handler) writeError(c *gin.Context, err error) {
	apiErr := apperr.From(err)
	if apiErr.Cause != nil {
		h.logger.Error("request failed",
			"method", c.Request.Method,
			"path", c.Request.URL.Path,
			"code", apiErr.Code,
			"cause", apiErr.Cause,
		)
	}
	c.AbortWithStatusJSON(apiErr.Status, gin.H{
		"error": apiErr.Message,
		"code":  apiErr.Code,
	})
}

// notFoundOrSPA serves API 404s and the SPA fallback for unknown front-end
// routes. /api and /healthz are never rewritten to index.html.
func (h *Handler) notFoundOrSPA(c *gin.Context) {
	requestPath := c.Request.URL.Path
	isAPIPath := requestPath == "/api" || strings.HasPrefix(requestPath, "/api/") || requestPath == "/healthz"
	isRead := c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead
	if isAPIPath || !isRead {
		h.writeError(c, apperr.Newf(apperr.CodeNotFound, "接口或资源不存在"))
		return
	}
	if h.webFS == nil {
		h.writeError(c, apperr.Newf(apperr.CodeNotFound, "前端资源未构建，当前仅提供 API"))
		return
	}
	cleaned := path.Clean(requestPath)
	relative := strings.TrimPrefix(cleaned, "/")
	if relative != "" && relative != "." && !strings.HasPrefix(relative, "..") {
		if info, err := fs.Stat(h.webFS, relative); err == nil && !info.IsDir() {
			h.fileServer.ServeHTTP(c.Writer, c.Request)
			return
		}
	}
	h.serveIndex(c)
}

// serveIndex writes the SPA entry document.
func (h *Handler) serveIndex(c *gin.Context) {
	data, err := fs.ReadFile(h.webFS, "index.html")
	if err != nil {
		h.writeError(c, apperr.Internal(err))
		return
	}
	c.Header("Cache-Control", "no-cache")
	c.Data(http.StatusOK, "text/html; charset=utf-8", data)
}
