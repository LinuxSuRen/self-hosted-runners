package handler

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/apperr"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/model"
)

// version implements GET /version.
func (h *Handler) version(c *gin.Context) {
	c.JSON(http.StatusOK, h.service.VersionView())
}

// config implements GET /config.
func (h *Handler) config(c *gin.Context) {
	c.JSON(http.StatusOK, h.service.ConfigView())
}

// summary implements GET /summary.
func (h *Handler) summary(c *gin.Context) {
	summary, err := h.service.Summary()
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, summary)
}

// listNodes implements GET /nodes.
func (h *Handler) listNodes(c *gin.Context) {
	page, pageSize, err := parsePagination(c)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response, err := h.service.ListNode(page, pageSize)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, response)
}

// createNode implements POST /nodes.
func (h *Handler) createNode(c *gin.Context) {
	var request model.CreateNodeRequest
	if err := bindJSON(c, &request); err != nil {
		h.writeError(c, err)
		return
	}
	view, err := h.service.CreateNode(request)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, view)
}

// getNode implements GET /nodes/:id.
func (h *Handler) getNode(c *gin.Context) {
	id, err := parseNodeID(c)
	if err != nil {
		h.writeError(c, err)
		return
	}
	view, err := h.service.GetNode(id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, view)
}

// updateNode implements PUT /nodes/:id.
func (h *Handler) updateNode(c *gin.Context) {
	id, err := parseNodeID(c)
	if err != nil {
		h.writeError(c, err)
		return
	}
	var request model.UpdateNodeRequest
	if err := bindJSON(c, &request); err != nil {
		h.writeError(c, err)
		return
	}
	view, err := h.service.UpdateNode(id, request)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, view)
}

// deleteNode implements DELETE /nodes/:id.
func (h *Handler) deleteNode(c *gin.Context) {
	id, err := parseNodeID(c)
	if err != nil {
		h.writeError(c, err)
		return
	}
	if err := h.service.DeleteNode(id); err != nil {
		h.writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// refreshNode implements POST /nodes/:id/refresh.
func (h *Handler) refreshNode(c *gin.Context) {
	id, err := parseNodeID(c)
	if err != nil {
		h.writeError(c, err)
		return
	}
	view, err := h.service.RefreshNode(c.Request.Context(), id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, view)
}

// refreshNodes implements POST /nodes/refresh.
func (h *Handler) refreshNodes(c *gin.Context) {
	var request model.RefreshNodesRequest
	if err := bindJSONAllowEmpty(c, &request); err != nil {
		h.writeError(c, err)
		return
	}
	response, err := h.service.RefreshNodes(c.Request.Context(), request.NodeIDs)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, response)
}

// actions implements POST /nodes/actions.
func (h *Handler) actions(c *gin.Context) {
	var request model.ActionsRequest
	if err := bindJSON(c, &request); err != nil {
		h.writeError(c, err)
		return
	}
	response, err := h.service.Actions(c.Request.Context(), request)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, response)
}

// getEnv implements GET /nodes/:id/env.
func (h *Handler) getEnv(c *gin.Context) {
	id, err := parseNodeID(c)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response, err := h.service.GetEnv(c.Request.Context(), id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, response)
}

// applyEnv implements POST /nodes/env.
func (h *Handler) applyEnv(c *gin.Context) {
	var request model.ApplyEnvRequest
	if err := bindJSON(c, &request); err != nil {
		h.writeError(c, err)
		return
	}
	response, err := h.service.ApplyEnv(c.Request.Context(), request)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, response)
}

// logs implements GET /nodes/:id/logs?lines=200.
func (h *Handler) logs(c *gin.Context) {
	id, err := parseNodeID(c)
	if err != nil {
		h.writeError(c, err)
		return
	}
	lines := 200
	if raw := strings.TrimSpace(c.Query("lines")); raw != "" {
		value, parseErr := strconv.Atoi(raw)
		if parseErr != nil {
			h.writeError(c, apperr.InvalidArgument("日志行数需在 1-2000 之间"))
			return
		}
		lines = value
	}
	response, err := h.service.GetLogs(c.Request.Context(), id, lines)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, response)
}

// listOperations implements GET /operations.
func (h *Handler) listOperations(c *gin.Context) {
	page, pageSize, err := parsePagination(c)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response, err := h.service.ListOperations(page, pageSize)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, response)
}

// discover implements POST /discover.
func (h *Handler) discover(c *gin.Context) {
	response, err := h.service.Discover(c.Request.Context())
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, response)
}
