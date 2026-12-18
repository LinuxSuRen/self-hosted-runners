package handler

import (
	"errors"
	"io"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/apperr"
)

// pagination defaults and hard limits of the API contract.
const (
	defaultPage     = 1
	defaultPageSize = 20
	maxPageSize     = 200
)

// parsePagination reads page/page_size with contract defaults and limits.
func parsePagination(c *gin.Context) (int, int, error) {
	page := defaultPage
	if raw := strings.TrimSpace(c.Query("page")); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 {
			return 0, 0, apperr.InvalidArgument("页码需为正整数")
		}
		page = value
	}
	pageSize := defaultPageSize
	if raw := strings.TrimSpace(c.Query("page_size")); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 {
			return 0, 0, apperr.InvalidArgument("每页数量需为正整数")
		}
		pageSize = value
	}
	if pageSize > maxPageSize {
		pageSize = maxPageSize
	}
	return page, pageSize, nil
}

// parseNodeID parses the :id path parameter.
func parseNodeID(c *gin.Context) (uint, error) {
	value, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || value == 0 {
		return 0, apperr.InvalidArgument("节点编号不合法")
	}
	return uint(value), nil
}

// bindJSON binds the request body or returns a user-facing parameter error.
func bindJSON(c *gin.Context, target any) error {
	if err := c.ShouldBindJSON(target); err != nil {
		return apperr.InvalidArgument("请求内容格式不正确，请检查后重试")
	}
	return nil
}

// bindJSONAllowEmpty binds the JSON body and tolerates a completely empty one,
// which makes "node_ids omitted" behave as documented.
func bindJSONAllowEmpty(c *gin.Context, target any) error {
	if err := c.ShouldBindJSON(target); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil
		}
		return apperr.InvalidArgument("请求内容格式不正确，请检查后重试")
	}
	return nil
}
