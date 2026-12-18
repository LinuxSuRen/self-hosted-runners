package service

import (
	"context"
	"fmt"
	"time"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/apperr"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/model"
)

// envActionTimeout bounds one environment write (SFTP merge + verify).
const envActionTimeout = 120 * time.Second

// Idle-wait policy of POST /nodes/env.
const (
	defaultWaitTimeoutSeconds = 1800
	maxWaitTimeoutSeconds     = 7200
	// waitIdleExtraMargin covers the final health probe after the idle wait.
	waitIdleExtraMargin = 30 * time.Second

	restartPolicyNone  = "未重启"
	restartPolicyWait  = "等待空闲后重启"
	restartPolicyForce = "强制重启"
)

// Actions implements POST /nodes/actions.
func (s *Service) Actions(ctx context.Context, req model.ActionsRequest) (model.ActionsResponse, error) {
	if len(req.NodeIDs) == 0 {
		return model.ActionsResponse{}, apperr.InvalidArgument("请先选择节点")
	}
	if err := validateAction(req.Action); err != nil {
		return model.ActionsResponse{}, err
	}
	nodes, err := s.resolveTargets(req.NodeIDs, false)
	if err != nil {
		return model.ActionsResponse{}, err
	}

	results := make([]model.NodeActionResult, len(nodes))
	s.runBatch(ctx, len(nodes), func(index int) {
		node := nodes[index]
		if !node.Enabled {
			results[index] = model.NodeActionResult{
				NodeID:    node.ID,
				Name:      node.Name,
				OK:        false,
				ErrorCode: apperr.CodeNodeDisabled,
				Status:    node.View().Status,
			}
			return
		}
		actionCtx, cancel := context.WithTimeout(ctx, actionTimeout)
		defer cancel()
		if actionErr := s.transport.ServiceAction(actionCtx, node, req.Action); actionErr != nil {
			code := apperr.CodeOf(actionErr)
			s.logger.Warn("node action failed",
				"node", node.Name, "action", req.Action, "code", code, "error", actionErr)
			results[index] = model.NodeActionResult{
				NodeID:    node.ID,
				Name:      node.Name,
				OK:        false,
				ErrorCode: code,
				Status:    node.View().Status,
			}
			return
		}
		// A successful action is re-probed so the caller gets the latest status.
		s.probeAndCache(ctx, node)
		results[index] = model.NodeActionResult{
			NodeID: node.ID,
			Name:   node.Name,
			OK:     true,
			Status: node.View().Status,
		}
	})

	targets := nodeNames(nodes)
	s.logAudit(req.Action, targets, auditStatus(results), actionDetail(results))
	s.publishNodes(nodes)
	s.publishSummary()
	return model.ActionsResponse{Results: results}, nil
}

// ApplyEnv implements POST /nodes/env: merge .env, optionally restart and
// re-probe, per node independently.
func (s *Service) ApplyEnv(ctx context.Context, req model.ApplyEnvRequest) (model.ActionsResponse, error) {
	if err := validateEnvRequest(req); err != nil {
		return model.ActionsResponse{}, err
	}
	nodes, err := s.resolveTargets(req.NodeIDs, false)
	if err != nil {
		return model.ActionsResponse{}, err
	}

	results := make([]model.NodeActionResult, len(nodes))
	s.runBatch(ctx, len(nodes), func(index int) {
		node := nodes[index]
		if !node.Enabled {
			results[index] = model.NodeActionResult{
				NodeID:    node.ID,
				Name:      node.Name,
				OK:        false,
				ErrorCode: apperr.CodeNodeDisabled,
				Status:    node.View().Status,
			}
			return
		}
		applyCtx, cancelApply := context.WithTimeout(ctx, envActionTimeout)
		applyErr := s.transport.ApplyEnv(applyCtx, node, req.Set, req.Unset)
		cancelApply()
		if applyErr != nil {
			code := apperr.CodeOf(applyErr)
			s.logger.Warn("apply env failed", "node", node.Name, "code", code, "error", applyErr)
			results[index] = model.NodeActionResult{
				NodeID: node.ID, Name: node.Name, OK: false,
				ErrorCode: code, Status: node.View().Status,
			}
			return
		}

		if !req.Restart {
			s.probeAndCache(ctx, node)
			results[index] = model.NodeActionResult{
				NodeID: node.ID, Name: node.Name, OK: true, Status: node.View().Status,
			}
			return
		}

		// Wait for an idle runner unless the operator explicitly forces a
		// restart. On timeout the env file stays written and the restart is
		// skipped; the node reports still_busy.
		if !req.Force {
			waitTimeout := waitTimeoutDuration(req.WaitTimeoutSeconds)
			waitCtx, cancelWait := context.WithTimeout(ctx, waitTimeout+waitIdleExtraMargin)
			waitErr := s.transport.WaitIdle(waitCtx, node, waitTimeout)
			cancelWait()
			if waitErr != nil {
				code := apperr.CodeOf(waitErr)
				s.logger.Warn("wait idle before restart failed",
					"node", node.Name, "code", code, "error", waitErr)
				s.probeAndCache(ctx, node)
				results[index] = model.NodeActionResult{
					NodeID: node.ID, Name: node.Name, OK: false,
					ErrorCode: code, Status: node.View().Status,
				}
				return
			}
		}

		restartCtx, cancelRestart := context.WithTimeout(ctx, actionTimeout)
		restartErr := s.transport.ServiceAction(restartCtx, node, model.ActionRestart)
		cancelRestart()
		if restartErr != nil {
			code := apperr.CodeOf(restartErr)
			s.logger.Warn("restart after env apply failed",
				"node", node.Name, "code", code, "error", restartErr)
			results[index] = model.NodeActionResult{
				NodeID: node.ID, Name: node.Name, OK: false,
				ErrorCode: code, Status: node.View().Status,
			}
			return
		}
		s.probeAndCache(ctx, node)
		results[index] = model.NodeActionResult{
			NodeID: node.ID, Name: node.Name, OK: true, Status: node.View().Status,
		}
	})

	detail := fmt.Sprintf("设置 %d 个键，删除 %d 个键；%s；%s",
		len(req.Set), len(req.Unset), envRestartPolicy(req), actionDetail(results))
	s.logAudit(model.ActionEnvApply, nodeNames(nodes), auditStatus(results), detail)
	s.publishNodes(nodes)
	s.publishSummary()
	return model.ActionsResponse{Results: results}, nil
}

// envRestartPolicy names the restart strategy written to the audit detail.
func envRestartPolicy(req model.ApplyEnvRequest) string {
	switch {
	case !req.Restart:
		return restartPolicyNone
	case req.Force:
		return restartPolicyForce
	default:
		return restartPolicyWait
	}
}

// waitTimeoutDuration resolves the idle-wait timeout of the request.
func waitTimeoutDuration(seconds int) time.Duration {
	if seconds <= 0 {
		seconds = defaultWaitTimeoutSeconds
	}
	if seconds > maxWaitTimeoutSeconds {
		seconds = maxWaitTimeoutSeconds
	}
	return time.Duration(seconds) * time.Second
}

// nodeNames extracts the node names for audit targets.
func nodeNames(nodes []*model.Node) []string {
	names := make([]string, 0, len(nodes))
	for _, node := range nodes {
		names = append(names, node.Name)
	}
	return names
}

// auditStatus maps per-node results to success/partial/failed.
func auditStatus(results []model.NodeActionResult) string {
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

// actionDetail renders the human readable audit detail without any secret.
func actionDetail(results []model.NodeActionResult) string {
	success := 0
	for _, result := range results {
		if result.OK {
			success++
		}
	}
	return fmt.Sprintf("%d 个成功，%d 个失败", success, len(results)-success)
}
