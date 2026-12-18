package service

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/apperr"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/model"
)

const (
	// maxDockerDaemonJSONBytes is the daemon.json size limit of the contract.
	maxDockerDaemonJSONBytes = 64 * 1024
	// maxDockerNoProxyChars bounds the no_proxy value length.
	maxDockerNoProxyChars = 2048
	// dockerApplyTimeoutMargin covers restarts and health checks around an
	// idle wait.
	dockerApplyTimeoutMargin = 5 * time.Minute
)

// dockerProxyURLPattern validates proxy URLs.
var dockerProxyURLPattern = regexp.MustCompile(`^https?://\S+$`)

// GetDockerConfig implements GET /nodes/:id/docker.
func (s *Service) GetDockerConfig(ctx context.Context, id uint) (model.DockerConfigResponse, error) {
	node, err := s.store.GetNode(id)
	if err != nil {
		return model.DockerConfigResponse{}, err
	}
	config, err := s.transport.ReadDockerConfig(ctx, node)
	if err != nil {
		return model.DockerConfigResponse{}, err
	}
	return config.Response(), nil
}

// ApplyDockerConfig implements POST /nodes/docker.
func (s *Service) ApplyDockerConfig(ctx context.Context, req model.DockerApplyRequest) (model.DockerApplyResponse, error) {
	if err := validateDockerRequest(req); err != nil {
		return model.DockerApplyResponse{}, err
	}
	change := model.DockerChange{
		DaemonProxy:        req.DaemonProxy,
		CLIProxy:           req.CLIProxy,
		RunnerProxy:        req.RunnerProxy,
		DaemonJSON:         req.DaemonJSON,
		RestartMode:        dockerRestartMode(req.RestartMode),
		WaitTimeoutSeconds: req.WaitTimeoutSeconds,
	}
	nodes, err := s.resolveTargets(req.NodeIDs, false)
	if err != nil {
		return model.DockerApplyResponse{}, err
	}

	perNodeTimeout := dockerWaitTimeout(req.WaitTimeoutSeconds) + dockerApplyTimeoutMargin
	results := make([]model.DockerApplyResultItem, len(nodes))
	s.runBatch(ctx, len(nodes), func(index int) {
		node := nodes[index]
		if !node.Enabled {
			results[index] = model.DockerApplyResultItem{
				NodeID:    node.ID,
				Name:      node.Name,
				OK:        false,
				ErrorCode: apperr.CodeNodeDisabled,
				Status:    node.View().Status,
			}
			return
		}
		applyCtx, cancel := context.WithTimeout(ctx, perNodeTimeout)
		result, applyErr := s.transport.ApplyDockerConfig(applyCtx, node, change)
		cancel()

		// Refresh the cached node status regardless of the apply result.
		s.probeAndCache(ctx, node)
		item := model.DockerApplyResultItem{
			NodeID:            node.ID,
			Name:              node.Name,
			OK:                applyErr == nil,
			DockerApplyResult: result,
			Status:            node.View().Status,
		}
		if applyErr != nil {
			item.ErrorCode = apperr.CodeOf(applyErr)
			s.logger.Warn("apply docker config failed",
				"node", node.Name, "code", item.ErrorCode, "error", applyErr)
		}
		results[index] = item
	})

	success := 0
	for _, item := range results {
		if item.OK {
			success++
		}
	}
	detail := fmt.Sprintf("层：%s；重启方式：%s；%d 个成功，%d 个失败",
		strings.Join(dockerLayerNames(req), "、"),
		dockerRestartModeLabel(change.RestartMode),
		success, len(results)-success)
	s.logAudit(model.ActionDockerApply, nodeNames(nodes), dockerAuditStatus(results), detail)
	s.publishNodes(nodes)
	s.publishSummary()
	return model.DockerApplyResponse{Results: results}, nil
}

// dockerAuditStatus maps per-node Docker results to the audit status enum.
func dockerAuditStatus(results []model.DockerApplyResultItem) string {
	success := 0
	for _, result := range results {
		if result.OK {
			success++
		}
	}
	switch {
	case success == len(results):
		return model.OperationSuccess
	case success == 0:
		return model.OperationFailed
	default:
		return model.OperationPartial
	}
}

// dockerRestartMode normalizes the restart mode, defaulting to when_idle.
func dockerRestartMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case model.DockerRestartNone:
		return model.DockerRestartNone
	case model.DockerRestartForce:
		return model.DockerRestartForce
	default:
		return model.DockerRestartWhenIdle
	}
}

// dockerRestartModeLabel renders the restart mode for the audit detail.
func dockerRestartModeLabel(mode string) string {
	switch mode {
	case model.DockerRestartNone:
		return "只写入不重启"
	case model.DockerRestartForce:
		return "强制重启"
	default:
		return "等待空闲后重启"
	}
}

// dockerLayerNames lists the changed layers for the audit detail.
func dockerLayerNames(req model.DockerApplyRequest) []string {
	layers := make([]string, 0, 4)
	if req.DaemonProxy != nil {
		layers = append(layers, "daemon_proxy")
	}
	if req.CLIProxy != nil {
		layers = append(layers, "cli_proxy")
	}
	if req.RunnerProxy != nil {
		layers = append(layers, "runner_proxy")
	}
	if req.DaemonJSON != nil {
		layers = append(layers, "daemon_json")
	}
	return layers
}

// dockerWaitTimeout resolves the idle wait used by when_idle.
func dockerWaitTimeout(seconds int) time.Duration {
	if seconds <= 0 {
		seconds = defaultWaitTimeoutSeconds
	}
	return time.Duration(seconds) * time.Second
}

// validateDockerRequest validates POST /nodes/docker.
func validateDockerRequest(req model.DockerApplyRequest) error {
	if len(req.NodeIDs) == 0 {
		return apperr.InvalidArgument("请先选择节点")
	}
	if req.DaemonProxy == nil && req.CLIProxy == nil && req.RunnerProxy == nil && req.DaemonJSON == nil {
		return apperr.InvalidArgument("请至少提供一层 Docker 配置（daemon_proxy / cli_proxy / runner_proxy / daemon_json）")
	}
	for _, layer := range []*model.DockerProxy{req.DaemonProxy, req.CLIProxy, req.RunnerProxy} {
		if layer == nil {
			continue
		}
		if err := validateDockerProxy(layer); err != nil {
			return err
		}
	}
	if req.DaemonJSON != nil && strings.TrimSpace(*req.DaemonJSON) != "" {
		if len(*req.DaemonJSON) > maxDockerDaemonJSONBytes {
			return apperr.InvalidArgument("daemon.json 不能超过 64KB")
		}
		if err := validateDaemonJSONBody(*req.DaemonJSON); err != nil {
			return apperr.InvalidArgument("daemon.json 必须是合法的 JSON 对象")
		}
	}
	switch strings.ToLower(strings.TrimSpace(req.RestartMode)) {
	case "", model.DockerRestartNone, model.DockerRestartWhenIdle, model.DockerRestartForce:
	default:
		return apperr.InvalidArgument("restart_mode 只能是 none、when_idle 或 force")
	}
	if req.WaitTimeoutSeconds < 0 || req.WaitTimeoutSeconds > maxWaitTimeoutSeconds {
		return apperr.InvalidArgument("等待空闲超时需在 1-7200 秒之间（0 表示默认 30 分钟）")
	}
	return nil
}

// validateDockerProxy validates one proxy layer. Empty values are allowed; a
// fully empty layer means "remove this layer".
func validateDockerProxy(proxy *model.DockerProxy) error {
	for _, value := range []string{proxy.HTTPProxy, proxy.HTTPSProxy} {
		if value == "" {
			continue
		}
		if strings.ContainsAny(value, "\r\n") || !dockerProxyURLPattern.MatchString(value) {
			return apperr.InvalidArgument("代理地址需以 http:// 或 https:// 开头，且不能包含空白或换行")
		}
	}
	if strings.ContainsAny(proxy.NoProxy, "\r\n") {
		return apperr.InvalidArgument("no_proxy 不能包含换行")
	}
	if len(proxy.NoProxy) > maxDockerNoProxyChars {
		return apperr.InvalidArgument("no_proxy 不能超过 2048 个字符")
	}
	return nil
}

// validateDaemonJSONBody validates that content is a JSON object.
func validateDaemonJSONBody(content string) error {
	trimmed := strings.TrimSpace(content)
	if !strings.HasPrefix(trimmed, "{") {
		return fmt.Errorf("daemon.json must be a JSON object")
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &object); err != nil {
		return err
	}
	if object == nil {
		return fmt.Errorf("daemon.json must be a JSON object")
	}
	return nil
}
