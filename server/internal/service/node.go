package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/apperr"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/config"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/model"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/transport"
)

// ListNode implements GET /nodes.
func (s *Service) ListNode(page, pageSize int) (model.PageResponse[model.NodeView], error) {
	nodes, total, err := s.store.ListNode(page, pageSize)
	if err != nil {
		return model.PageResponse[model.NodeView]{}, err
	}
	views := make([]model.NodeView, 0, len(nodes))
	for i := range nodes {
		views = append(views, nodes[i].View())
	}
	return model.PageResponse[model.NodeView]{Data: views, Total: total, Page: page, PageSize: pageSize}, nil
}

// GetNode implements GET /nodes/:id.
func (s *Service) GetNode(id uint) (model.NodeView, error) {
	n, err := s.store.GetNode(id)
	if err != nil {
		return model.NodeView{}, err
	}
	return n.View(), nil
}

// nodeDefaults are the ssh_defaults values applied to nodes that do not
// specify their own.
type nodeDefaults struct {
	user        string
	port        int
	runnerDir   string
	useSudo     bool
	passwordEnv string
}

// nodeDefaults returns the effective defaults for a new node.
func (s *Service) nodeDefaults() nodeDefaults {
	defaults := nodeDefaults{
		user:        strings.TrimSpace(s.cfg.SSHDefaults.User),
		port:        s.cfg.SSHDefaults.Port,
		runnerDir:   strings.TrimSpace(s.cfg.SSHDefaults.RunnerDir),
		passwordEnv: strings.TrimSpace(s.cfg.SSHDefaults.PasswordEnv),
	}
	if defaults.user == "" {
		defaults.user = config.DefaultSSHUser
	}
	if defaults.port <= 0 {
		defaults.port = config.DefaultSSHPort
	}
	if defaults.runnerDir == "" {
		defaults.runnerDir = model.DefaultRunnerDir
	}
	if s.cfg.SSHDefaults.UseSudo != nil {
		defaults.useSudo = *s.cfg.SSHDefaults.UseSudo
	}
	return defaults
}

// CreateNode implements POST /nodes.
func (s *Service) CreateNode(req model.CreateNodeRequest) (model.NodeView, error) {
	defaults := s.nodeDefaults()
	name := strings.TrimSpace(req.Name)
	if err := validateNodeName(name); err != nil {
		return model.NodeView{}, err
	}
	address := strings.TrimSpace(req.Address)
	if err := validateAddress(address); err != nil {
		return model.NodeView{}, err
	}
	port := defaults.port
	if req.SSHPort != nil {
		port = *req.SSHPort
	}
	if err := validateSSHPort(port); err != nil {
		return model.NodeView{}, err
	}
	user := strings.TrimSpace(req.SSHUser)
	if user == "" {
		user = defaults.user
	}
	if err := validateSSHUser(user); err != nil {
		return model.NodeView{}, err
	}
	runnerDir := strings.TrimSpace(req.RunnerDir)
	if runnerDir == "" {
		runnerDir = defaults.runnerDir
	}
	if err := validateRunnerDir(runnerDir); err != nil {
		return model.NodeView{}, err
	}
	serviceName := strings.TrimSpace(req.ServiceName)
	if err := validateServiceName(serviceName); err != nil {
		return model.NodeView{}, err
	}
	if err := validateLabels(req.Labels); err != nil {
		return model.NodeView{}, err
	}
	if err := validatePasswordEnv(req.PasswordEnv); err != nil {
		return model.NodeView{}, err
	}

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	useSudo := defaults.useSudo
	if req.UseSudo != nil {
		useSudo = *req.UseSudo
	}
	passwordEnv := strings.TrimSpace(req.PasswordEnv)
	if passwordEnv == "" {
		passwordEnv = defaults.passwordEnv
	}
	node := &model.Node{
		Name:               name,
		Address:            address,
		SSHPort:            port,
		SSHUser:            user,
		UseSudo:            useSudo,
		RunnerDir:          runnerDir,
		ServiceName:        serviceName,
		Labels:             normalizeLabels(req.Labels),
		Note:               req.Note,
		Enabled:            enabled,
		PasswordEnv:        passwordEnv,
		StatusServiceState: model.ServiceStateUnknown,
		StatusRunnerStatus: model.RunnerStatusUnknown,
	}
	// Friendly duplicate detection; the unique index remains the authority.
	if _, err := s.store.GetNodeByName(name); err == nil {
		return model.NodeView{}, apperr.Conflict()
	} else if !apperr.Is(err, apperr.CodeNotFound) {
		return model.NodeView{}, err
	}
	if err := s.store.CreateNode(node); err != nil {
		return model.NodeView{}, err
	}
	s.publishNode(node)
	s.publishSummary()
	return node.View(), nil
}

// normalizeLabels always returns a non-nil slice.
func normalizeLabels(labels []string) []string {
	if labels == nil {
		return []string{}
	}
	return labels
}

// UpdateNode implements PUT /nodes/:id, applying only fields present in the
// request body.
func (s *Service) UpdateNode(id uint, req model.UpdateNodeRequest) (model.NodeView, error) {
	existing, err := s.store.GetNode(id)
	if err != nil {
		return model.NodeView{}, err
	}
	fields := make(map[string]any)
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if err := validateNodeName(name); err != nil {
			return model.NodeView{}, err
		}
		if name != existing.Name {
			if _, err := s.store.GetNodeByName(name); err == nil {
				return model.NodeView{}, apperr.Conflict()
			} else if !apperr.Is(err, apperr.CodeNotFound) {
				return model.NodeView{}, err
			}
		}
		fields["name"] = name
	}
	if req.Address != nil {
		address := strings.TrimSpace(*req.Address)
		if err := validateAddress(address); err != nil {
			return model.NodeView{}, err
		}
		fields["address"] = address
	}
	if req.SSHPort != nil {
		if err := validateSSHPort(*req.SSHPort); err != nil {
			return model.NodeView{}, err
		}
		fields["ssh_port"] = *req.SSHPort
	}
	if req.SSHUser != nil {
		user := strings.TrimSpace(*req.SSHUser)
		if err := validateSSHUser(user); err != nil {
			return model.NodeView{}, err
		}
		fields["ssh_user"] = user
	}
	if req.UseSudo != nil {
		fields["use_sudo"] = *req.UseSudo
	}
	if req.RunnerDir != nil {
		runnerDir := strings.TrimSpace(*req.RunnerDir)
		if err := validateRunnerDir(runnerDir); err != nil {
			return model.NodeView{}, err
		}
		fields["runner_dir"] = runnerDir
	}
	if req.ServiceName != nil {
		serviceName := strings.TrimSpace(*req.ServiceName)
		if err := validateServiceName(serviceName); err != nil {
			return model.NodeView{}, err
		}
		fields["service_name"] = serviceName
	}
	if req.Labels != nil {
		if err := validateLabels(*req.Labels); err != nil {
			return model.NodeView{}, err
		}
		// Map based updates bypass the GORM JSON serializer, so encode the
		// labels column explicitly to stay compatible with model.Node.
		encoded, err := json.Marshal(normalizeLabels(*req.Labels))
		if err != nil {
			return model.NodeView{}, apperr.Internal(fmt.Errorf("encode labels: %w", err))
		}
		fields["labels"] = string(encoded)
	}
	if req.Note != nil {
		fields["note"] = *req.Note
	}
	if req.Enabled != nil {
		fields["enabled"] = *req.Enabled
	}
	if req.PasswordEnv != nil {
		if err := validatePasswordEnv(*req.PasswordEnv); err != nil {
			return model.NodeView{}, err
		}
		fields["password_env"] = strings.TrimSpace(*req.PasswordEnv)
	}
	if len(fields) > 0 {
		if err := s.store.UpdateNodeFields(id, fields); err != nil {
			return model.NodeView{}, err
		}
	}
	updated, err := s.store.GetNode(id)
	if err != nil {
		return model.NodeView{}, err
	}
	s.publishNode(updated)
	s.publishSummary()
	return updated.View(), nil
}

// DeleteNode implements DELETE /nodes/:id.
func (s *Service) DeleteNode(id uint) error {
	if err := s.store.DeleteNode(id); err != nil {
		return err
	}
	// A removed node cannot be represented by a node event.
	s.publishSnapshot()
	return nil
}

// RefreshNode probes one node, caches the result and returns the fresh view.
// Remote failures are reported inside status.error_code instead of an HTTP
// error, as required by the contract.
func (s *Service) RefreshNode(ctx context.Context, id uint) (model.NodeView, error) {
	node, err := s.store.GetNode(id)
	if err != nil {
		return model.NodeView{}, err
	}
	if node.Enabled {
		s.probeAndCache(ctx, node)
	}
	reloaded, err := s.store.GetNode(id)
	if err != nil {
		return model.NodeView{}, err
	}
	s.publishNode(reloaded)
	s.publishSummary()
	return reloaded.View(), nil
}

// probeOutcome is the cached result of one probe.
type probeOutcome struct {
	status    model.Status
	errorCode string
}

// probeAndCache runs a probe with a deadline, persists the result and backfills
// an auto-discovered service name. Errors are recorded on the node.
func (s *Service) probeAndCache(ctx context.Context, node *model.Node) probeOutcome {
	probeCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	status, err := s.transport.Probe(probeCtx, node)
	if err != nil {
		code := apperr.CodeOf(err)
		s.logger.Warn("probe node failed", "node", node.Name, "code", code, "error", err)
		nowTime := now()
		cached := model.Status{
			ServiceState:  model.ServiceStateUnknown,
			RunnerStatus:  model.RunnerStatusUnknown,
			RunnerName:    node.StatusRunnerName,
			RunnerVersion: node.StatusRunnerVersion,
			CheckedAt:     &nowTime,
			ErrorCode:     code,
		}
		if updateErr := s.store.UpdateNodeStatus(node.ID, cached); updateErr != nil {
			s.logger.Error("persist probe failure status", "node", node.Name, "error", updateErr)
		}
		node.ApplyStatus(cached)
		return probeOutcome{status: cached, errorCode: code}
	}
	cached := status.ModelStatus()
	if err := s.store.UpdateNodeStatus(node.ID, cached); err != nil {
		s.logger.Error("persist probe status", "node", node.Name, "error", err)
	}
	node.ApplyStatus(cached)
	if strings.TrimSpace(node.ServiceName) == "" && strings.TrimSpace(status.ServiceName) != "" {
		if err := s.store.UpdateNodeServiceName(node.ID, status.ServiceName); err != nil {
			s.logger.Warn("persist discovered service name", "node", node.Name, "error", err)
		} else {
			node.ServiceName = status.ServiceName
		}
	}
	return probeOutcome{status: cached}
}

// RefreshNodes implements POST /nodes/refresh. An empty node_ids refreshes all
// enabled nodes. Explicitly requested disabled nodes are reported with
// node_disabled. GitHub enrichment is best effort.
func (s *Service) RefreshNodes(ctx context.Context, ids []uint) (model.RefreshNodesResponse, error) {
	nodes, err := s.resolveTargets(ids, true)
	if err != nil {
		return model.RefreshNodesResponse{}, err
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
		outcome := s.probeAndCache(ctx, node)
		results[index] = model.NodeActionResult{
			NodeID:    node.ID,
			Name:      node.Name,
			OK:        outcome.errorCode == "",
			ErrorCode: outcome.errorCode,
			Status:    node.View().Status,
		}
	})

	githubErrorCode := s.enrichWithGitHub(ctx, nodes, results)
	s.publishNodes(nodes)
	s.publishSummary()
	return model.RefreshNodesResponse{Results: results, GitHubErrorCode: githubErrorCode}, nil
}

// resolveTargets loads nodes in the requested order. When ids is empty and
// enabledOnly is true, all enabled nodes are returned.
func (s *Service) resolveTargets(ids []uint, enabledOnly bool) ([]*model.Node, error) {
	if len(ids) == 0 {
		if !enabledOnly {
			return nil, apperr.InvalidArgument("请先选择节点")
		}
		nodes, err := s.store.ListEnabledNodes()
		if err != nil {
			return nil, err
		}
		out := make([]*model.Node, 0, len(nodes))
		for i := range nodes {
			out = append(out, &nodes[i])
		}
		return out, nil
	}
	loaded, err := s.store.GetNodesByIDs(ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[uint]*model.Node, len(loaded))
	for i := range loaded {
		byID[loaded[i].ID] = &loaded[i]
	}
	out := make([]*model.Node, 0, len(ids))
	for _, id := range ids {
		node, ok := byID[id]
		if !ok {
			return nil, apperr.Wrapf(apperr.CodeNotFound, fmt.Errorf("node %d not found", id), "节点不存在或已被删除")
		}
		out = append(out, node)
	}
	return out, nil
}

// runBatch runs fn for count items with the global concurrency limit.
func (s *Service) runBatch(ctx context.Context, count int, fn func(index int)) {
	semaphore := make(chan struct{}, BatchConcurrency)
	var wg sync.WaitGroup
	for i := 0; i < count; i++ {
		wg.Add(1)
		semaphore <- struct{}{}
		go func(index int) {
			defer wg.Done()
			defer func() { <-semaphore }()
			fn(index)
		}(i)
	}
	wg.Wait()
}

// enrichWithGitHub applies the optional runner status mapping and returns the
// github_error_code for the response.
func (s *Service) enrichWithGitHub(ctx context.Context, nodes []*model.Node, results []model.NodeActionResult) string {
	if s.github == nil || !s.github.Configured() {
		return ""
	}
	statuses, err := s.github.RunnerStatuses(ctx)
	if err != nil {
		s.logger.Warn("fetch github runner statuses failed", "error", err)
		return apperr.CodeGitHubAPIFailed
	}
	for i, node := range nodes {
		mapped, ok := statuses[node.Name]
		if !ok {
			continue
		}
		if !node.Enabled || results[i].ErrorCode != "" {
			// Only enrich nodes that were probed successfully.
			continue
		}
		node.StatusRunnerStatus = mapped
		results[i].Status.RunnerStatus = mapped
		if updateErr := s.store.UpdateNodeStatus(node.ID, node.View().Status); updateErr != nil {
			s.logger.Warn("persist github runner status", "node", node.Name, "error", updateErr)
		}
	}
	return ""
}

// GetEnv implements GET /nodes/:id/env. Keys and plaintext values are
// returned by the local management API; audit records stay value-free.
func (s *Service) GetEnv(ctx context.Context, id uint) (model.NodeEnvResponse, error) {
	node, err := s.store.GetNode(id)
	if err != nil {
		return model.NodeEnvResponse{}, err
	}
	keys, err := s.transport.ListEnv(ctx, node)
	if err != nil {
		return model.NodeEnvResponse{}, err
	}
	if keys == nil {
		keys = []model.EnvVar{}
	}
	return model.NodeEnvResponse{Path: transport.EnvPath(node.RunnerDir), Keys: keys}, nil
}

// GetLogs implements GET /nodes/:id/logs.
func (s *Service) GetLogs(ctx context.Context, id uint, lines int) (model.LogsResponse, error) {
	if err := validateLogLines(lines); err != nil {
		return model.LogsResponse{}, err
	}
	node, err := s.store.GetNode(id)
	if err != nil {
		return model.LogsResponse{}, err
	}
	logs, err := s.transport.Logs(ctx, node, lines)
	if err != nil {
		return model.LogsResponse{}, err
	}
	if logs == nil {
		logs = []string{}
	}
	return model.LogsResponse{Lines: logs}, nil
}

// ListOperations implements GET /operations.
func (s *Service) ListOperations(page, pageSize int) (model.PageResponse[model.OperationView], error) {
	operations, total, err := s.store.ListOperations(page, pageSize)
	if err != nil {
		return model.PageResponse[model.OperationView]{}, err
	}
	views := make([]model.OperationView, 0, len(operations))
	for i := range operations {
		views = append(views, operations[i].View())
	}
	return model.PageResponse[model.OperationView]{Data: views, Total: total, Page: page, PageSize: pageSize}, nil
}
