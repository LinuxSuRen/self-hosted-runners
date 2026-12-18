package service

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/apperr"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/model"
)

var (
	// nodeNamePattern is the node name contract.
	nodeNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)
	// serviceNamePattern is the systemd unit name contract.
	serviceNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.@-]+$`)
	// envKeyPattern is the environment variable name contract.
	envKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// validateNodeName checks the name rules of the API contract.
func validateNodeName(name string) error {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || len(trimmed) > 64 || !nodeNamePattern.MatchString(trimmed) {
		return apperr.InvalidArgument("节点名称需为 1-64 个字符，且以字母或数字开头，只能包含字母、数字、点、下划线和短横线")
	}
	return nil
}

// validateAddress checks the address rules of the API contract.
func validateAddress(address string) error {
	trimmed := strings.TrimSpace(address)
	if trimmed == "" {
		return apperr.InvalidArgument("节点地址不能为空")
	}
	if len(trimmed) > 255 {
		return apperr.InvalidArgument("节点地址不能超过 255 个字符")
	}
	if strings.ContainsAny(trimmed, " \t\r\n") {
		return apperr.InvalidArgument("节点地址不能包含空白字符")
	}
	return nil
}

// validateSSHPort checks the SSH port range.
func validateSSHPort(port int) error {
	if port < 1 || port > 65535 {
		return apperr.InvalidArgument("SSH 端口需在 1-65535 之间")
	}
	return nil
}

// validateSSHUser checks the SSH user field.
func validateSSHUser(user string) error {
	trimmed := strings.TrimSpace(user)
	if trimmed == "" {
		return apperr.InvalidArgument("SSH 用户不能为空")
	}
	if len(trimmed) > 64 {
		return apperr.InvalidArgument("SSH 用户不能超过 64 个字符")
	}
	if strings.ContainsAny(trimmed, " \t\r\n") {
		return apperr.InvalidArgument("SSH 用户不能包含空白字符")
	}
	return nil
}

// validateRunnerDir requires an absolute path on the remote machine.
func validateRunnerDir(dir string) error {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return apperr.InvalidArgument("Runner 安装目录不能为空")
	}
	if len(trimmed) > 255 {
		return apperr.InvalidArgument("Runner 安装目录不能超过 255 个字符")
	}
	if !strings.HasPrefix(trimmed, "/") || !filepath.IsAbs(trimmed) {
		return apperr.InvalidArgument("Runner 安装目录需为绝对路径，例如 /opt/actions-runner")
	}
	if strings.ContainsAny(trimmed, "\r\n\x00") {
		return apperr.InvalidArgument("Runner 安装目录包含非法字符")
	}
	return nil
}

// validateServiceName checks the optional systemd unit name.
func validateServiceName(name string) error {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return nil
	}
	if !serviceNamePattern.MatchString(trimmed) || len(trimmed) > 255 {
		return apperr.InvalidArgument("服务名只能包含字母、数字、下划线、点、@ 和短横线")
	}
	return nil
}

// validateLabels checks the display label list.
func validateLabels(labels []string) error {
	if len(labels) > 20 {
		return apperr.InvalidArgument("标签最多 20 个")
	}
	for _, label := range labels {
		if len(label) == 0 || len(label) > 64 {
			return apperr.InvalidArgument("每个标签需为 1-64 个字符")
		}
	}
	return nil
}

// validatePasswordEnv checks the SSH password environment variable name.
func validatePasswordEnv(name string) error {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return nil
	}
	if !envKeyPattern.MatchString(trimmed) || len(trimmed) > 128 {
		return apperr.InvalidArgument("密码环境变量名格式不正确，需以字母或下划线开头，只能包含字母、数字和下划线")
	}
	return nil
}

// validateAction checks the batch action enum.
func validateAction(action string) error {
	switch action {
	case model.ActionStart, model.ActionStop, model.ActionRestart:
		return nil
	default:
		return apperr.InvalidArgument("操作类型只能是 start、stop 或 restart")
	}
}

// validateEnvRequest validates the environment injection payload.
func validateEnvRequest(req model.ApplyEnvRequest) error {
	if len(req.NodeIDs) == 0 {
		return apperr.InvalidArgument("请先选择节点")
	}
	if len(req.Set) == 0 && len(req.Unset) == 0 {
		return apperr.InvalidArgument("请至少设置或删除一个环境变量")
	}
	if req.WaitTimeoutSeconds < 0 || req.WaitTimeoutSeconds > maxWaitTimeoutSeconds {
		return apperr.InvalidArgument("等待空闲超时需在 1-7200 秒之间（0 表示默认 30 分钟）")
	}
	total := len(req.Set) + len(req.Unset)
	if total > 64 {
		return apperr.InvalidArgument("一次最多操作 64 个环境变量")
	}
	for key, value := range req.Set {
		if !envKeyPattern.MatchString(key) {
			return apperr.InvalidArgument(fmt.Sprintf("环境变量名 %q 不合法，需以字母或下划线开头，只能包含字母、数字和下划线", key))
		}
		if len(value) > 4096 {
			return apperr.InvalidArgument(fmt.Sprintf("环境变量 %s 的值不能超过 4096 个字符", key))
		}
		if strings.ContainsAny(value, "\r\n") {
			return apperr.InvalidArgument(fmt.Sprintf("环境变量 %s 的值不能包含换行符", key))
		}
	}
	unsetSet := make(map[string]struct{}, len(req.Unset))
	for _, key := range req.Unset {
		if !envKeyPattern.MatchString(key) {
			return apperr.InvalidArgument(fmt.Sprintf("环境变量名 %q 不合法，需以字母或下划线开头，只能包含字母、数字和下划线", key))
		}
		unsetSet[key] = struct{}{}
	}
	for key := range req.Set {
		if _, overlap := unsetSet[key]; overlap {
			return apperr.InvalidArgument(fmt.Sprintf("环境变量 %s 不能同时设置和删除", key))
		}
	}
	return nil
}

// validateLogLines checks the journal tail line count.
func validateLogLines(lines int) error {
	if lines < 1 || lines > 2000 {
		return apperr.InvalidArgument("日志行数需在 1-2000 之间")
	}
	return nil
}
