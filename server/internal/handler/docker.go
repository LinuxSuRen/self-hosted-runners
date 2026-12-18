package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/model"
)

// getDockerConfig implements GET /nodes/:id/docker.
func (h *Handler) getDockerConfig(c *gin.Context) {
	id, err := parseNodeID(c)
	if err != nil {
		h.writeError(c, err)
		return
	}
	response, err := h.service.GetDockerConfig(c.Request.Context(), id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, response)
}

// applyDockerConfig implements POST /nodes/docker.
func (h *Handler) applyDockerConfig(c *gin.Context) {
	var request model.DockerApplyRequest
	if err := bindJSON(c, &request); err != nil {
		h.writeError(c, err)
		return
	}
	response, err := h.service.ApplyDockerConfig(c.Request.Context(), request)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, response)
}
