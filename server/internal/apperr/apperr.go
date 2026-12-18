// Package apperr defines the stable, user-facing error type shared by the
// service, transport and HTTP layers. Technical root causes stay in Cause and
// are only written to the server log, never serialized into an API response.
package apperr

import (
	"errors"
	"fmt"
	"net/http"
)

// Stable error codes exposed by the HTTP API. The set is fixed by the API
// contract in docs/api.md; do not rename existing values.
const (
	CodeInvalidArgument         = "invalid_argument"
	CodeNotFound                = "not_found"
	CodeConflict                = "conflict"
	CodeInternal                = "internal"
	CodeSSHUnreachable          = "ssh_unreachable"
	CodeSSHAuthFailed           = "ssh_auth_failed"
	CodeTimeout                 = "timeout"
	CodeServiceNotFound         = "service_not_found"
	CodeCommandFailed           = "command_failed"
	CodeNodeDisabled            = "node_disabled"
	CodeHypervisorNotConfigured = "hypervisor_not_configured"
	CodeGitHubNotConfigured     = "github_not_configured"
	CodeGitHubAPIFailed         = "github_api_failed"
	CodeNoTargets               = "no_targets"
	CodeStillBusy               = "still_busy"
	CodeDockerValidateFailed    = "docker_validate_failed"
	CodeDockerUnhealthy         = "docker_unhealthy"
)

// messages maps every stable code to its default user-facing Chinese text.
var messages = map[string]string{
	CodeInvalidArgument:         "提交的内容有误，请检查后重试",
	CodeNotFound:                "节点不存在或已被删除",
	CodeConflict:                "同名节点已存在",
	CodeInternal:                "服务内部错误，请查看服务日志",
	CodeSSHUnreachable:          "无法连接目标主机，请检查地址与网络",
	CodeSSHAuthFailed:           "SSH 认证失败，请检查用户与密钥",
	CodeTimeout:                 "操作超时，请稍后重试",
	CodeServiceNotFound:         "未找到 Runner 服务，请确认服务名或安装目录",
	CodeCommandFailed:           "目标机命令执行失败，请查看运行日志",
	CodeNodeDisabled:            "节点已停用，未执行操作",
	CodeHypervisorNotConfigured: "未配置 KVM 宿主机，无法发现虚拟机",
	CodeGitHubNotConfigured:     "未配置 GitHub 令牌，无法获取在线状态",
	CodeGitHubAPIFailed:         "获取 GitHub Runner 状态失败，请检查令牌权限",
	CodeNoTargets:               "请先选择节点",
	CodeStillBusy:               "Runner 仍在执行任务，环境变量已写入，将在下次重启后生效",
	CodeDockerValidateFailed:    "Docker 配置校验失败，未做任何修改",
	CodeDockerUnhealthy:         "Docker 重启失败，已恢复原配置",
}

// httpStatus maps a stable code to the HTTP status mandated by the contract.
var httpStatus = map[string]int{
	CodeInvalidArgument:         http.StatusBadRequest,
	CodeNotFound:                http.StatusNotFound,
	CodeConflict:                http.StatusConflict,
	CodeInternal:                http.StatusInternalServerError,
	CodeSSHUnreachable:          http.StatusBadGateway,
	CodeSSHAuthFailed:           http.StatusBadGateway,
	CodeTimeout:                 http.StatusBadGateway,
	CodeServiceNotFound:         http.StatusBadGateway,
	CodeCommandFailed:           http.StatusBadGateway,
	CodeNodeDisabled:            http.StatusBadRequest,
	CodeHypervisorNotConfigured: http.StatusBadRequest,
	CodeGitHubNotConfigured:     http.StatusBadRequest,
	CodeGitHubAPIFailed:         http.StatusBadGateway,
	CodeNoTargets:               http.StatusBadRequest,
	CodeStillBusy:               http.StatusConflict,
	CodeDockerValidateFailed:    http.StatusBadRequest,
	CodeDockerUnhealthy:         http.StatusBadGateway,
}

// Error is a user-facing error with a stable code. Cause is logged only.
type Error struct {
	Code    string
	Message string
	Status  int
	Cause   error
}

// Error implements the error interface.
func (e *Error) Error() string {
	return fmt.Sprintf("[%s] %s", e.Code, e.Message)
}

// Unwrap exposes the technical cause through the standard error chain.
func (e *Error) Unwrap() error { return e.Cause }

// MessageOf returns the default user-facing message for a code.
func MessageOf(code string) string {
	if msg, ok := messages[code]; ok {
		return msg
	}
	return messages[CodeInternal]
}

// StatusOf returns the HTTP status for a code.
func StatusOf(code string) int {
	if status, ok := httpStatus[code]; ok {
		return status
	}
	return http.StatusInternalServerError
}

// New builds an error using the default message of the code.
func New(code string) *Error {
	return &Error{Code: code, Message: MessageOf(code), Status: StatusOf(code)}
}

// Newf builds an error with a custom user-facing message.
func Newf(code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...), Status: StatusOf(code)}
}

// Wrap builds an error with the default message and a technical cause.
func Wrap(code string, cause error) *Error {
	return &Error{Code: code, Message: MessageOf(code), Status: StatusOf(code), Cause: cause}
}

// Wrapf builds an error with a custom message and a technical cause.
func Wrapf(code string, cause error, format string, args ...any) *Error {
	return &Error{
		Code:    code,
		Message: fmt.Sprintf(format, args...),
		Status:  StatusOf(code),
		Cause:   cause,
	}
}

// InvalidArgument builds a parameter error with a specific readable message.
func InvalidArgument(message string) *Error {
	return &Error{Code: CodeInvalidArgument, Message: message, Status: http.StatusBadRequest}
}

// NotFound builds the canonical missing-resource error.
func NotFound() *Error { return New(CodeNotFound) }

// Conflict builds the canonical duplicate-name error.
func Conflict() *Error { return New(CodeConflict) }

// Internal builds an internal error that only reveals a friendly message.
func Internal(cause error) *Error { return Wrap(CodeInternal, cause) }

// SSHUnreachable builds an upstream connection error.
func SSHUnreachable(cause error) *Error { return Wrap(CodeSSHUnreachable, cause) }

// SSHAuthFailed builds an authentication error.
func SSHAuthFailed(cause error) *Error { return Wrap(CodeSSHAuthFailed, cause) }

// Timeout builds an upstream timeout error.
func Timeout(cause error) *Error { return Wrap(CodeTimeout, cause) }

// ServiceNotFound builds a missing-systemd-unit error.
func ServiceNotFound(cause error) *Error { return Wrap(CodeServiceNotFound, cause) }

// CommandFailed builds a remote command failure.
func CommandFailed(cause error) *Error { return Wrap(CodeCommandFailed, cause) }

// NodeDisabled builds the disabled-node result error.
func NodeDisabled() *Error { return New(CodeNodeDisabled) }

// HypervisorNotConfigured builds the missing-hypervisor error.
func HypervisorNotConfigured() *Error { return New(CodeHypervisorNotConfigured) }

// GitHubNotConfigured builds the missing-GitHub-token error.
func GitHubNotConfigured() *Error { return New(CodeGitHubNotConfigured) }

// GitHubAPIFailed builds an upstream GitHub API error.
func GitHubAPIFailed(cause error) *Error { return Wrap(CodeGitHubAPIFailed, cause) }

// NoTargets builds the empty-selection error.
func NoTargets() *Error { return New(CodeNoTargets) }

// StillBusy builds the "waited too long for an idle runner" error. The env
// file has already been written, only the restart was skipped.
func StillBusy() *Error { return New(CodeStillBusy) }

// DockerValidateFailed builds a daemon.json validation error. Nothing was
// modified on the node.
func DockerValidateFailed(cause error) *Error { return Wrap(CodeDockerValidateFailed, cause) }

// DockerUnhealthy builds a "docker restart failed and was rolled back" error.
func DockerUnhealthy(cause error) *Error { return Wrap(CodeDockerUnhealthy, cause) }

// From converts any error to an *Error. Foreign errors become internal errors
// so that raw technical details never reach the API response.
func From(err error) *Error {
	if err == nil {
		return nil
	}
	var ae *Error
	if errors.As(err, &ae) {
		return ae
	}
	return Internal(err)
}

// CodeOf returns the stable code of any error, internal for foreign errors.
func CodeOf(err error) string {
	if err == nil {
		return ""
	}
	return From(err).Code
}

// Is reports whether err carries the stable code.
func Is(err error, code string) bool {
	ae := From(err)
	return ae != nil && ae.Code == code
}
