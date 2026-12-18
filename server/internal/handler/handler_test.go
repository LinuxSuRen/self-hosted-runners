package handler_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/apperr"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/config"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/github"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/handler"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/model"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/realtime"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/service"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/store"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/transport"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/version"
)

// discardLogger silences server logs during tests.
func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// newTestService builds the service on a private in-memory SQLite database.
func newTestService(t *testing.T, remote transport.Transport, discovery transport.Discovery, mutate ...func(*config.Config)) (*service.Service, *store.Store) {
	t.Helper()
	return newTestServiceWith(t, remote, discovery, nil, mutate...)
}

// newTestServiceWith builds a service with an optional realtime hub.
func newTestServiceWith(t *testing.T, remote transport.Transport, discovery transport.Discovery, hub *realtime.Hub, mutate ...func(*config.Config)) (*service.Service, *store.Store) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	cfg := config.Default()
	cfg.Transport = config.TransportMock
	cfg.SSHDefaults = config.SSHDefaults{User: "ubuntu", Port: 22, KeyPath: "/nonexistent-key"}
	if len(mutate) > 0 && mutate[0] != nil {
		mutate[0](cfg)
	}
	if remote == nil {
		remote = transport.NewMock()
	}
	logger := discardLogger()
	svc := service.New(service.Deps{
		Store:     db,
		Transport: remote,
		GitHub:    github.New(nil, logger),
		Discovery: discovery,
		Config:    cfg,
		Logger:    logger,
		Hub:       hub,
	})
	return svc, db
}

// newTestRouter builds the full API router with the mock transport.
func newTestRouter(t *testing.T, remote transport.Transport, discovery transport.Discovery) (*gin.Engine, *store.Store) {
	t.Helper()
	svc, db := newTestService(t, remote, discovery)
	return handler.NewRouter(handler.Deps{Service: svc, Logger: discardLogger()}), db
}

// newDefaultRouter is the common mock-mode router (mock discovery included).
func newDefaultRouter(t *testing.T) (*gin.Engine, *store.Store) {
	t.Helper()
	return newTestRouter(t, nil, transport.NewMockDiscovery())
}

// doRequest performs a JSON request against the router.
func doRequest(t *testing.T, router *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal request body: %v", err)
		}
		reader = bytes.NewReader(data)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

// doRawRequest performs a request with a raw string body.
func doRawRequest(t *testing.T, router *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

// decodeJSON decodes a response body into T.
func decodeJSON[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(rec.Body.Bytes(), &value); err != nil {
		t.Fatalf("decode response %q: %v", rec.Body.String(), err)
	}
	return value
}

// requireStatus asserts the HTTP status.
func requireStatus(t *testing.T, rec *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, want, rec.Body.String())
	}
}

// errorEnvelope is the standard error payload.
type errorEnvelope struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

// requireError asserts status, code and a non-empty user facing message.
func requireError(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantCode string) {
	t.Helper()
	requireStatus(t, rec, wantStatus)
	payload := decodeJSON[errorEnvelope](t, rec)
	if payload.Code != wantCode {
		t.Fatalf("error code = %q, want %q, body = %s", payload.Code, wantCode, rec.Body.String())
	}
	if strings.TrimSpace(payload.Error) == "" {
		t.Fatal("error message must not be empty")
	}
}

// createNode creates a node through the API.
func createNode(t *testing.T, router *gin.Engine, payload map[string]any) model.NodeView {
	t.Helper()
	rec := doRequest(t, router, http.MethodPost, "/api/v1/nodes", payload)
	requireStatus(t, rec, http.StatusCreated)
	return decodeJSON[model.NodeView](t, rec)
}

// simpleNode returns the minimal create payload.
func simpleNode(name string) map[string]any {
	return map[string]any{"name": name, "address": "192.168.110.99"}
}

func TestHealthAndMeta(t *testing.T) {
	router, _ := newDefaultRouter(t)

	rec := doRequest(t, router, http.MethodGet, "/healthz", nil)
	requireStatus(t, rec, http.StatusOK)
	health := decodeJSON[map[string]string](t, rec)
	if health["status"] != "ok" {
		t.Fatalf("health = %+v", health)
	}

	rec = doRequest(t, router, http.MethodGet, "/api/v1/version", nil)
	requireStatus(t, rec, http.StatusOK)
	versionView := decodeJSON[model.VersionResponse](t, rec)
	if versionView.Version != version.Version || versionView.Commit == "" || versionView.Date == "" {
		t.Fatalf("version = %+v", versionView)
	}

	rec = doRequest(t, router, http.MethodGet, "/api/v1/config", nil)
	requireStatus(t, rec, http.StatusOK)
	configView := decodeJSON[model.ConfigResponse](t, rec)
	if configView.Transport != "mock" || !configView.HypervisorConfigured ||
		configView.GitHubConfigured || configView.VMNamePrefix != "gh-runner" || configView.APIVersion != "v1" {
		t.Fatalf("config = %+v", configView)
	}
	if configView.StatusRefreshInterval != "30s" {
		t.Fatalf("status_refresh_interval = %q", configView.StatusRefreshInterval)
	}

	rec = doRequest(t, router, http.MethodGet, "/api/v1/summary", nil)
	requireStatus(t, rec, http.StatusOK)
	summary := decodeJSON[model.Summary](t, rec)
	if summary.Total != 0 || summary.Enabled != 0 {
		t.Fatalf("summary = %+v", summary)
	}

	requireError(t, doRequest(t, router, http.MethodGet, "/api/v1/does-not-exist", nil), http.StatusNotFound, apperr.CodeNotFound)
}

func TestNodeCRUD(t *testing.T) {
	router, _ := newDefaultRouter(t)

	node := createNode(t, router, simpleNode("gh-runner-01"))
	if node.Name != "gh-runner-01" || node.Address != "192.168.110.99" {
		t.Fatalf("node = %+v", node)
	}
	if node.SSHPort != 22 || node.SSHUser != "ubuntu" || node.RunnerDir != "/opt/actions-runner" || !node.Enabled {
		t.Fatalf("defaults not applied: %+v", node)
	}
	if node.Status.ServiceState != "unknown" || node.Status.RunnerStatus != "unknown" ||
		node.Status.CheckedAt != nil || node.Status.ErrorCode != "" {
		t.Fatalf("unexpected initial status: %+v", node.Status)
	}
	if node.Labels == nil {
		t.Fatal("labels must be an empty array, not null")
	}

	requireError(t, doRequest(t, router, http.MethodPost, "/api/v1/nodes", simpleNode("gh-runner-01")),
		http.StatusConflict, apperr.CodeConflict)
	requireError(t, doRequest(t, router, http.MethodPost, "/api/v1/nodes", simpleNode("-bad-name")),
		http.StatusBadRequest, apperr.CodeInvalidArgument)
	requireError(t, doRequest(t, router, http.MethodPost, "/api/v1/nodes", map[string]any{"name": "no-address"}),
		http.StatusBadRequest, apperr.CodeInvalidArgument)
	requireError(t, doRawRequest(t, router, http.MethodPost, "/api/v1/nodes", "{not-json"),
		http.StatusBadRequest, apperr.CodeInvalidArgument)

	rec := doRequest(t, router, http.MethodGet, "/api/v1/nodes", nil)
	requireStatus(t, rec, http.StatusOK)
	page := decodeJSON[model.PageResponse[model.NodeView]](t, rec)
	if page.Total != 1 || page.Page != 1 || page.PageSize != 20 || len(page.Data) != 1 {
		t.Fatalf("page = %+v", page)
	}

	rec = doRequest(t, router, http.MethodGet, fmt.Sprintf("/api/v1/nodes/%d", node.ID), nil)
	requireStatus(t, rec, http.StatusOK)
	requireError(t, doRequest(t, router, http.MethodGet, "/api/v1/nodes/99999", nil),
		http.StatusNotFound, apperr.CodeNotFound)
	requireError(t, doRequest(t, router, http.MethodGet, "/api/v1/nodes/abc", nil),
		http.StatusBadRequest, apperr.CodeInvalidArgument)

	rec = doRequest(t, router, http.MethodPut, fmt.Sprintf("/api/v1/nodes/%d", node.ID),
		map[string]any{"note": "hello", "labels": []string{"self-hosted"}})
	requireStatus(t, rec, http.StatusOK)
	updated := decodeJSON[model.NodeView](t, rec)
	if updated.Note != "hello" || len(updated.Labels) != 1 || updated.Status.ServiceState != "unknown" {
		t.Fatalf("update result = %+v", updated)
	}

	second := createNode(t, router, simpleNode("gh-runner-02"))
	requireError(t, doRequest(t, router, http.MethodPut, fmt.Sprintf("/api/v1/nodes/%d", second.ID),
		map[string]any{"name": "gh-runner-01"}), http.StatusConflict, apperr.CodeConflict)

	rec = doRequest(t, router, http.MethodPut, fmt.Sprintf("/api/v1/nodes/%d", second.ID),
		map[string]any{"name": "gh-runner-renamed"})
	requireStatus(t, rec, http.StatusOK)
	if renamed := decodeJSON[model.NodeView](t, rec); renamed.Name != "gh-runner-renamed" {
		t.Fatalf("rename failed: %+v", renamed)
	}

	rec = doRequest(t, router, http.MethodDelete, fmt.Sprintf("/api/v1/nodes/%d", node.ID), nil)
	requireStatus(t, rec, http.StatusNoContent)
	requireError(t, doRequest(t, router, http.MethodGet, fmt.Sprintf("/api/v1/nodes/%d", node.ID), nil),
		http.StatusNotFound, apperr.CodeNotFound)
	requireError(t, doRequest(t, router, http.MethodDelete, fmt.Sprintf("/api/v1/nodes/%d", node.ID), nil),
		http.StatusNotFound, apperr.CodeNotFound)
}

func TestNodePagination(t *testing.T) {
	router, _ := newDefaultRouter(t)
	for i := 1; i <= 25; i++ {
		createNode(t, router, simpleNode(fmt.Sprintf("gh-runner-%02d", i)))
	}

	rec := doRequest(t, router, http.MethodGet, "/api/v1/nodes", nil)
	requireStatus(t, rec, http.StatusOK)
	first := decodeJSON[model.PageResponse[model.NodeView]](t, rec)
	if first.Total != 25 || first.Page != 1 || first.PageSize != 20 || len(first.Data) != 20 {
		t.Fatalf("first page = total %d page %d size %d len %d", first.Total, first.Page, first.PageSize, len(first.Data))
	}
	if first.Data[0].ID >= first.Data[19].ID {
		t.Fatalf("nodes are not ordered by id ascending: %d then %d", first.Data[0].ID, first.Data[19].ID)
	}

	rec = doRequest(t, router, http.MethodGet, "/api/v1/nodes?page=2", nil)
	requireStatus(t, rec, http.StatusOK)
	second := decodeJSON[model.PageResponse[model.NodeView]](t, rec)
	if second.Page != 2 || len(second.Data) != 5 {
		t.Fatalf("second page = %+v", second)
	}

	rec = doRequest(t, router, http.MethodGet, "/api/v1/nodes?page_size=500", nil)
	requireStatus(t, rec, http.StatusOK)
	clamped := decodeJSON[model.PageResponse[model.NodeView]](t, rec)
	if clamped.PageSize != 200 || len(clamped.Data) != 25 {
		t.Fatalf("page_size should be clamped to 200: %+v", clamped)
	}

	requireError(t, doRequest(t, router, http.MethodGet, "/api/v1/nodes?page=0", nil),
		http.StatusBadRequest, apperr.CodeInvalidArgument)
	requireError(t, doRequest(t, router, http.MethodGet, "/api/v1/nodes?page_size=0", nil),
		http.StatusBadRequest, apperr.CodeInvalidArgument)
	requireError(t, doRequest(t, router, http.MethodGet, "/api/v1/nodes?page=abc", nil),
		http.StatusBadRequest, apperr.CodeInvalidArgument)
}

func TestRefreshAndActions(t *testing.T) {
	router, _ := newDefaultRouter(t)
	node := createNode(t, router, simpleNode("gh-runner-01"))

	rec := doRequest(t, router, http.MethodPost, fmt.Sprintf("/api/v1/nodes/%d/refresh", node.ID), nil)
	requireStatus(t, rec, http.StatusOK)
	refreshed := decodeJSON[model.NodeView](t, rec)
	if refreshed.Status.ServiceState != "active" || refreshed.Status.RunnerStatus != "online" {
		t.Fatalf("refresh status = %+v", refreshed.Status)
	}
	if refreshed.Status.CheckedAt == nil || refreshed.Status.RunnerVersion != "2.319.1" || refreshed.Status.ErrorCode != "" {
		t.Fatalf("refresh metadata = %+v", refreshed.Status)
	}
	if refreshed.ServiceName == "" {
		t.Fatal("expected the mock service name to be backfilled")
	}

	rec = doRequest(t, router, http.MethodPost, "/api/v1/nodes/actions",
		map[string]any{"node_ids": []uint{node.ID}, "action": "stop"})
	requireStatus(t, rec, http.StatusOK)
	stopResult := decodeJSON[model.ActionsResponse](t, rec)
	if len(stopResult.Results) != 1 || !stopResult.Results[0].OK || stopResult.Results[0].ErrorCode != "" {
		t.Fatalf("stop result = %+v", stopResult.Results)
	}
	if stopResult.Results[0].Status.ServiceState != "inactive" || stopResult.Results[0].Status.RunnerStatus != "offline" {
		t.Fatalf("stop status = %+v", stopResult.Results[0].Status)
	}

	rec = doRequest(t, router, http.MethodPost, "/api/v1/nodes/actions",
		map[string]any{"node_ids": []uint{node.ID}, "action": "restart"})
	requireStatus(t, rec, http.StatusOK)
	restartResult := decodeJSON[model.ActionsResponse](t, rec)
	if restartResult.Results[0].Status.ServiceState != "active" || restartResult.Results[0].Status.RunnerStatus != "online" {
		t.Fatalf("restart status = %+v", restartResult.Results[0].Status)
	}

	requireError(t, doRequest(t, router, http.MethodPost, "/api/v1/nodes/actions",
		map[string]any{"node_ids": []uint{node.ID}, "action": "reboot"}),
		http.StatusBadRequest, apperr.CodeInvalidArgument)
	requireError(t, doRequest(t, router, http.MethodPost, "/api/v1/nodes/actions",
		map[string]any{"node_ids": []uint{}, "action": "start"}),
		http.StatusBadRequest, apperr.CodeInvalidArgument)
	requireError(t, doRequest(t, router, http.MethodPost, "/api/v1/nodes/actions",
		map[string]any{"node_ids": []uint{99999}, "action": "start"}),
		http.StatusNotFound, apperr.CodeNotFound)

	rec = doRequest(t, router, http.MethodPost, "/api/v1/nodes/refresh",
		map[string]any{"node_ids": []uint{node.ID}})
	requireStatus(t, rec, http.StatusOK)
	batch := decodeJSON[model.RefreshNodesResponse](t, rec)
	if batch.GitHubErrorCode != "" || len(batch.Results) != 1 || !batch.Results[0].OK {
		t.Fatalf("batch refresh = %+v", batch)
	}

	rec = doRequest(t, router, http.MethodGet, "/api/v1/operations", nil)
	requireStatus(t, rec, http.StatusOK)
	operations := decodeJSON[model.PageResponse[model.OperationView]](t, rec)
	if operations.Total < 2 {
		t.Fatalf("expected at least 2 audit records, got %d", operations.Total)
	}
	if operations.Data[0].Action != "restart" {
		t.Fatalf("operations must be newest first, first action = %q", operations.Data[0].Action)
	}
	if len(operations.Data[0].Targets) != 1 || operations.Data[0].Targets[0] != "gh-runner-01" {
		t.Fatalf("audit targets = %+v", operations.Data[0].Targets)
	}
	if operations.Data[0].Status != "success" || !strings.Contains(operations.Data[0].Detail, "成功") {
		t.Fatalf("audit record = %+v", operations.Data[0])
	}

	// Refreshes must not create audit records.
	before := operations.Total
	doRequest(t, router, http.MethodPost, "/api/v1/nodes/refresh", nil)
	rec = doRequest(t, router, http.MethodGet, "/api/v1/operations", nil)
	after := decodeJSON[model.PageResponse[model.OperationView]](t, rec).Total
	if after != before {
		t.Fatalf("refresh created audit records: before %d after %d", before, after)
	}

	disabled := createNode(t, router, map[string]any{
		"name": "gh-runner-disabled", "address": "192.168.110.98", "enabled": false,
	})
	rec = doRequest(t, router, http.MethodPost, "/api/v1/nodes/actions",
		map[string]any{"node_ids": []uint{disabled.ID}, "action": "start"})
	requireStatus(t, rec, http.StatusOK)
	disabledResult := decodeJSON[model.ActionsResponse](t, rec)
	if disabledResult.Results[0].OK || disabledResult.Results[0].ErrorCode != apperr.CodeNodeDisabled {
		t.Fatalf("disabled action result = %+v", disabledResult.Results[0])
	}

	rec = doRequest(t, router, http.MethodPost, "/api/v1/nodes/refresh",
		map[string]any{"node_ids": []uint{disabled.ID}})
	requireStatus(t, rec, http.StatusOK)
	disabledRefresh := decodeJSON[model.RefreshNodesResponse](t, rec)
	if disabledRefresh.Results[0].ErrorCode != apperr.CodeNodeDisabled {
		t.Fatalf("disabled refresh result = %+v", disabledRefresh.Results[0])
	}
}

func TestEnvFlow(t *testing.T) {
	router, _ := newDefaultRouter(t)
	node := createNode(t, router, simpleNode("gh-runner-01"))

	rec := doRequest(t, router, http.MethodGet, fmt.Sprintf("/api/v1/nodes/%d/env", node.ID), nil)
	requireStatus(t, rec, http.StatusOK)
	envView := decodeJSON[model.NodeEnvResponse](t, rec)
	if envView.Path != "/opt/actions-runner/.env" || len(envView.Keys) == 0 {
		t.Fatalf("env view = %+v", envView)
	}
	if envView.Keys[0].Key == "" {
		t.Fatal("env keys must include the key name")
	}
	initialValues := make(map[string]string, len(envView.Keys))
	for _, key := range envView.Keys {
		initialValues[key.Key] = key.Value
	}
	if initialValues["HTTP_PROXY"] != "http://192.168.110.1:7890" {
		t.Fatalf("env value must be returned in plain text: %+v", envView.Keys)
	}
	if value, ok := initialValues["EMPTY_ONE"]; !ok || value != "" {
		t.Fatalf("expected EMPTY_ONE with an empty value: %+v", envView.Keys)
	}

	const secret = "s3cr3t-value"
	rec = doRequest(t, router, http.MethodPost, "/api/v1/nodes/env", map[string]any{
		"node_ids": []uint{node.ID},
		"set":      map[string]string{"MY_SECRET": secret},
		"unset":    []string{"EMPTY_ONE"},
	})
	requireStatus(t, rec, http.StatusOK)
	applyResult := decodeJSON[model.ActionsResponse](t, rec)
	if len(applyResult.Results) != 1 || !applyResult.Results[0].OK {
		t.Fatalf("apply env result = %+v", applyResult.Results)
	}

	rec = doRequest(t, router, http.MethodGet, fmt.Sprintf("/api/v1/nodes/%d/env", node.ID), nil)
	requireStatus(t, rec, http.StatusOK)
	envView = decodeJSON[model.NodeEnvResponse](t, rec)
	got := make(map[string]string, len(envView.Keys))
	for _, key := range envView.Keys {
		got[key.Key] = key.Value
	}
	if value, ok := got["MY_SECRET"]; !ok || value != secret {
		t.Fatalf("MY_SECRET missing or value not in plain text: %+v", envView.Keys)
	}
	if _, ok := got["EMPTY_ONE"]; ok {
		t.Fatalf("EMPTY_ONE should be removed: %+v", envView.Keys)
	}

	rec = doRequest(t, router, http.MethodGet, "/api/v1/operations", nil)
	requireStatus(t, rec, http.StatusOK)
	if strings.Contains(rec.Body.String(), secret) {
		t.Fatal("audit records must never contain env values")
	}
	operations := decodeJSON[model.PageResponse[model.OperationView]](t, rec)
	if operations.Data[0].Action != "env_apply" || !strings.Contains(operations.Data[0].Detail, "设置 1 个键") {
		t.Fatalf("env audit record = %+v", operations.Data[0])
	}
	if !strings.Contains(operations.Data[0].Detail, "未重启") {
		t.Fatalf("env audit detail must name the restart policy: %+v", operations.Data[0])
	}

	// Restart after applying env must leave the node active.
	rec = doRequest(t, router, http.MethodPost, "/api/v1/nodes/env", map[string]any{
		"node_ids": []uint{node.ID},
		"set":      map[string]string{"MY_SECRET": "second"},
		"restart":  true,
	})
	requireStatus(t, rec, http.StatusOK)
	restartResult := decodeJSON[model.ActionsResponse](t, rec)
	if !restartResult.Results[0].OK || restartResult.Results[0].Status.ServiceState != "active" {
		t.Fatalf("env restart result = %+v", restartResult.Results[0])
	}

	requireError(t, doRequest(t, router, http.MethodPost, "/api/v1/nodes/env", map[string]any{
		"node_ids": []uint{}, "set": map[string]string{"A": "1"},
	}), http.StatusBadRequest, apperr.CodeInvalidArgument)
	requireError(t, doRequest(t, router, http.MethodPost, "/api/v1/nodes/env", map[string]any{
		"node_ids": []uint{node.ID},
	}), http.StatusBadRequest, apperr.CodeInvalidArgument)
	requireError(t, doRequest(t, router, http.MethodPost, "/api/v1/nodes/env", map[string]any{
		"node_ids": []uint{node.ID}, "set": map[string]string{"A": "1"}, "unset": []string{"A"},
	}), http.StatusBadRequest, apperr.CodeInvalidArgument)
	requireError(t, doRequest(t, router, http.MethodPost, "/api/v1/nodes/env", map[string]any{
		"node_ids": []uint{node.ID}, "set": map[string]string{"1BAD": "x"},
	}), http.StatusBadRequest, apperr.CodeInvalidArgument)
	requireError(t, doRequest(t, router, http.MethodPost, "/api/v1/nodes/env", map[string]any{
		"node_ids": []uint{node.ID}, "set": map[string]string{"LONG": strings.Repeat("x", 4097)},
	}), http.StatusBadRequest, apperr.CodeInvalidArgument)
	requireError(t, doRequest(t, router, http.MethodPost, "/api/v1/nodes/env", map[string]any{
		"node_ids": []uint{node.ID}, "set": map[string]string{"NEWLINE": "a\nb"},
	}), http.StatusBadRequest, apperr.CodeInvalidArgument)
	manyKeys := make(map[string]string, 65)
	for i := 0; i < 65; i++ {
		manyKeys[fmt.Sprintf("KEY_%02d", i)] = "v"
	}
	requireError(t, doRequest(t, router, http.MethodPost, "/api/v1/nodes/env", map[string]any{
		"node_ids": []uint{node.ID}, "set": manyKeys,
	}), http.StatusBadRequest, apperr.CodeInvalidArgument)
	requireError(t, doRequest(t, router, http.MethodGet, "/api/v1/nodes/99999/env", nil),
		http.StatusNotFound, apperr.CodeNotFound)
}

// newSeededRouter builds a router whose database already contains the five
// documented mock seed nodes (gh-runner-02 is busy).
func newSeededRouter(t *testing.T) (*gin.Engine, *store.Store) {
	t.Helper()
	svc, db := newTestService(t, nil, transport.NewMockDiscovery())
	if _, err := svc.Bootstrap(context.Background()); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	return handler.NewRouter(handler.Deps{Service: svc, Logger: discardLogger()}), db
}

// newTestRouterWithHub builds the API router with a realtime hub.
func newTestRouterWithHub(t *testing.T) (*gin.Engine, *realtime.Hub) {
	t.Helper()
	hub := realtime.NewHub()
	svc, _ := newTestServiceWith(t, nil, transport.NewMockDiscovery(), hub)
	return handler.NewRouter(handler.Deps{Service: svc, Logger: discardLogger(), Hub: hub}), hub
}

// newSeededRouterWithHub is newSeededRouter plus a realtime hub.
func newSeededRouterWithHub(t *testing.T) (*gin.Engine, *realtime.Hub) {
	t.Helper()
	hub := realtime.NewHub()
	svc, _ := newTestServiceWith(t, nil, transport.NewMockDiscovery(), hub)
	if _, err := svc.Bootstrap(context.Background()); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	return handler.NewRouter(handler.Deps{Service: svc, Logger: discardLogger(), Hub: hub}), hub
}

// waitFor polls condition until it holds or the timeout expires.
func waitFor(t *testing.T, timeout time.Duration, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}

// readSSEEvent reads one event from an SSE stream, skipping retry hints,
// comments and blank separator lines.
func readSSEEvent(t *testing.T, reader *bufio.Reader) (string, string) {
	t.Helper()
	var name string
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read sse stream: %v", err)
		}
		line = strings.TrimRight(line, "\r\n")
		switch {
		case strings.HasPrefix(line, "event: "):
			name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: ") && name != "":
			return name, strings.TrimPrefix(line, "data: ")
		}
	}
}

// failingTransport always fails with a fixed stable code.
type failingTransport struct {
	code string
}

func (f failingTransport) Probe(context.Context, *model.Node) (transport.Status, error) {
	return transport.Status{}, apperr.New(f.code)
}

func (f failingTransport) ServiceAction(context.Context, *model.Node, string) error {
	return apperr.New(f.code)
}

func (f failingTransport) ListEnv(context.Context, *model.Node) ([]model.EnvVar, error) {
	return nil, apperr.New(f.code)
}

func (f failingTransport) ApplyEnv(context.Context, *model.Node, map[string]string, []string) error {
	return apperr.New(f.code)
}

func (f failingTransport) Logs(context.Context, *model.Node, int) ([]string, error) {
	return nil, apperr.New(f.code)
}

func (f failingTransport) WaitIdle(context.Context, *model.Node, time.Duration) error {
	return apperr.New(f.code)
}

func (f failingTransport) ReadDockerConfig(context.Context, *model.Node) (model.DockerConfig, error) {
	return model.DockerConfig{}, apperr.New(f.code)
}

func (f failingTransport) ApplyDockerConfig(context.Context, *model.Node, model.DockerChange) (model.DockerApplyResult, error) {
	return model.DockerApplyResult{}, apperr.New(f.code)
}

func TestTransportErrorCodes(t *testing.T) {
	router, _ := newTestRouter(t, failingTransport{code: apperr.CodeSSHUnreachable}, nil)
	node := createNode(t, router, simpleNode("gh-runner-01"))

	rec := doRequest(t, router, http.MethodPost, fmt.Sprintf("/api/v1/nodes/%d/refresh", node.ID), nil)
	requireStatus(t, rec, http.StatusOK)
	refreshed := decodeJSON[model.NodeView](t, rec)
	if refreshed.Status.ErrorCode != apperr.CodeSSHUnreachable || refreshed.Status.ServiceState != "unknown" {
		t.Fatalf("refresh error status = %+v", refreshed.Status)
	}
	if refreshed.Status.CheckedAt == nil {
		t.Fatal("failed refresh should still update checked_at")
	}

	requireError(t, doRequest(t, router, http.MethodGet, fmt.Sprintf("/api/v1/nodes/%d/env", node.ID), nil),
		http.StatusBadGateway, apperr.CodeSSHUnreachable)
	requireError(t, doRequest(t, router, http.MethodGet, fmt.Sprintf("/api/v1/nodes/%d/logs", node.ID), nil),
		http.StatusBadGateway, apperr.CodeSSHUnreachable)

	rec = doRequest(t, router, http.MethodPost, "/api/v1/nodes/actions",
		map[string]any{"node_ids": []uint{node.ID}, "action": "start"})
	requireStatus(t, rec, http.StatusOK)
	actionResult := decodeJSON[model.ActionsResponse](t, rec)
	if actionResult.Results[0].OK || actionResult.Results[0].ErrorCode != apperr.CodeSSHUnreachable {
		t.Fatalf("action result = %+v", actionResult.Results[0])
	}

	// No discovery source configured in ssh mode.
	requireError(t, doRequest(t, router, http.MethodPost, "/api/v1/discover", nil),
		http.StatusBadRequest, apperr.CodeHypervisorNotConfigured)

	// Docker reads fail with the upstream code; Docker applies are reported per
	// node instead of failing the whole batch.
	requireError(t, doRequest(t, router, http.MethodGet, fmt.Sprintf("/api/v1/nodes/%d/docker", node.ID), nil),
		http.StatusBadGateway, apperr.CodeSSHUnreachable)
	rec = doRequest(t, router, http.MethodPost, "/api/v1/nodes/docker", map[string]any{
		"node_ids":     []uint{node.ID},
		"daemon_proxy": map[string]string{"http_proxy": "http://192.168.110.40:7890"},
		"restart_mode": "none",
	})
	requireStatus(t, rec, http.StatusOK)
	dockerResult := decodeJSON[model.DockerApplyResponse](t, rec)
	if dockerResult.Results[0].OK || dockerResult.Results[0].ErrorCode != apperr.CodeSSHUnreachable {
		t.Fatalf("docker apply result = %+v", dockerResult.Results[0])
	}
}

func TestLogsValidation(t *testing.T) {
	router, _ := newDefaultRouter(t)
	node := createNode(t, router, simpleNode("gh-runner-01"))
	path := fmt.Sprintf("/api/v1/nodes/%d/logs", node.ID)

	requireError(t, doRequest(t, router, http.MethodGet, path+"?lines=0", nil),
		http.StatusBadRequest, apperr.CodeInvalidArgument)
	requireError(t, doRequest(t, router, http.MethodGet, path+"?lines=2001", nil),
		http.StatusBadRequest, apperr.CodeInvalidArgument)
	requireError(t, doRequest(t, router, http.MethodGet, path+"?lines=abc", nil),
		http.StatusBadRequest, apperr.CodeInvalidArgument)

	rec := doRequest(t, router, http.MethodGet, path+"?lines=1", nil)
	requireStatus(t, rec, http.StatusOK)
	oneLine := decodeJSON[model.LogsResponse](t, rec)
	if len(oneLine.Lines) != 1 {
		t.Fatalf("expected 1 log line, got %d", len(oneLine.Lines))
	}

	rec = doRequest(t, router, http.MethodGet, path, nil)
	requireStatus(t, rec, http.StatusOK)
	logs := decodeJSON[model.LogsResponse](t, rec)
	if len(logs.Lines) < 30 {
		t.Fatalf("expected about 40 default log lines, got %d", len(logs.Lines))
	}
	if !strings.Contains(strings.Join(logs.Lines, "\n"), "Listening for Jobs") {
		t.Fatal("mock logs should mention Listening for Jobs")
	}
}

func TestDiscover(t *testing.T) {
	router, _ := newDefaultRouter(t)

	rec := doRequest(t, router, http.MethodPost, "/api/v1/discover", nil)
	requireStatus(t, rec, http.StatusOK)
	discovered := decodeJSON[model.DiscoverResponse](t, rec)
	if discovered.ErrorCode != "" || len(discovered.Candidates) != 2 {
		t.Fatalf("discover = %+v", discovered)
	}
	if discovered.Candidates[0].Name != "gh-runner-06" || discovered.Candidates[0].AlreadyManaged {
		t.Fatalf("candidate 0 = %+v", discovered.Candidates[0])
	}
	if discovered.Candidates[1].Name != "gh-runner-04" || discovered.Candidates[1].AlreadyManaged {
		t.Fatalf("candidate 1 = %+v", discovered.Candidates[1])
	}

	// Once both VMs are in the inventory, both candidates must be marked as
	// already managed (name and address both match).
	createNode(t, router, map[string]any{"name": "gh-runner-06", "address": "192.168.110.26"})
	createNode(t, router, map[string]any{"name": "gh-runner-04", "address": "192.168.110.24"})
	rec = doRequest(t, router, http.MethodPost, "/api/v1/discover", nil)
	requireStatus(t, rec, http.StatusOK)
	discovered = decodeJSON[model.DiscoverResponse](t, rec)
	if !discovered.Candidates[0].AlreadyManaged || !discovered.Candidates[1].AlreadyManaged {
		t.Fatalf("both candidates should now be already managed: %+v", discovered.Candidates)
	}

	// A different node name that uses the same address also counts as managed.
	otherRouter, _ := newDefaultRouter(t)
	createNode(t, otherRouter, map[string]any{"name": "custom-node", "address": "192.168.110.24"})
	rec = doRequest(t, otherRouter, http.MethodPost, "/api/v1/discover", nil)
	requireStatus(t, rec, http.StatusOK)
	addressMatched := decodeJSON[model.DiscoverResponse](t, rec)
	if !addressMatched.Candidates[1].AlreadyManaged {
		t.Fatalf("address match should mark candidate 1 as managed: %+v", addressMatched.Candidates[1])
	}
}

func TestSPAFallback(t *testing.T) {
	svc, _ := newTestService(t, nil, transport.NewMockDiscovery())
	webFS := fstest.MapFS{
		"index.html":    &fstest.MapFile{Data: []byte("<html>spa-shell</html>")},
		"assets/app.js": &fstest.MapFile{Data: []byte("console.log('app')")},
	}
	router := handler.NewRouter(handler.Deps{Service: svc, Logger: discardLogger(), WebFS: webFS})

	rec := doRequest(t, router, http.MethodGet, "/", nil)
	requireStatus(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), "spa-shell") {
		t.Fatalf("root did not serve index.html: %s", rec.Body.String())
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "text/html") {
		t.Fatalf("content type = %q", contentType)
	}

	rec = doRequest(t, router, http.MethodGet, "/nodes/42", nil)
	requireStatus(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), "spa-shell") {
		t.Fatalf("SPA fallback failed: %s", rec.Body.String())
	}

	rec = doRequest(t, router, http.MethodGet, "/assets/app.js", nil)
	requireStatus(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), "console.log") {
		t.Fatalf("static asset not served: %s", rec.Body.String())
	}

	rec = doRequest(t, router, http.MethodGet, "/api/v1/unknown", nil)
	requireStatus(t, rec, http.StatusNotFound)
	if strings.Contains(rec.Body.String(), "spa-shell") {
		t.Fatal("API 404 must not be rewritten to index.html")
	}
}

// TestNodeDefaultsFromSSHDefaults checks that ssh_defaults.runner_dir,
// use_sudo and password_env are applied to new nodes when omitted.
func TestNodeDefaultsFromSSHDefaults(t *testing.T) {
	useSudo := true
	svc, db := newTestService(t, nil, transport.NewMockDiscovery(), func(cfg *config.Config) {
		cfg.SSHDefaults = config.SSHDefaults{
			User:        "jushen",
			Port:        2222,
			KeyPath:     "/nonexistent-key",
			RunnerDir:   "/home/jushen/actions-runner",
			UseSudo:     &useSudo,
			PasswordEnv: "RUNNER_SSH_PASSWORD",
		}
	})
	router := handler.NewRouter(handler.Deps{Service: svc, Logger: discardLogger()})

	node := createNode(t, router, simpleNode("gh-runner-01"))
	if node.SSHUser != "jushen" || node.SSHPort != 2222 {
		t.Fatalf("ssh defaults not applied: %+v", node)
	}
	if node.RunnerDir != "/home/jushen/actions-runner" || !node.UseSudo {
		t.Fatalf("runner_dir/use_sudo defaults not applied: %+v", node)
	}
	stored, err := db.GetNode(node.ID)
	if err != nil {
		t.Fatalf("load stored node: %v", err)
	}
	if stored.PasswordEnv != "RUNNER_SSH_PASSWORD" {
		t.Fatalf("password_env default not applied: %q", stored.PasswordEnv)
	}

	useSudoFalse := false
	explicit := createNode(t, router, map[string]any{
		"name":         "gh-runner-02",
		"address":      "192.168.110.22",
		"ssh_user":     "ubuntu",
		"ssh_port":     22,
		"runner_dir":   "/opt/actions-runner",
		"use_sudo":     useSudoFalse,
		"password_env": "OTHER_PASSWORD",
	})
	if explicit.SSHUser != "ubuntu" || explicit.SSHPort != 22 || explicit.RunnerDir != "/opt/actions-runner" || explicit.UseSudo {
		t.Fatalf("explicit values must win over ssh_defaults: %+v", explicit)
	}
	stored, err = db.GetNode(explicit.ID)
	if err != nil {
		t.Fatalf("load stored node: %v", err)
	}
	if stored.PasswordEnv != "OTHER_PASSWORD" {
		t.Fatalf("explicit password_env must win: %q", stored.PasswordEnv)
	}
}

// TestSeedDefaultsFromSSHDefaults checks the same defaults for seed nodes.
func TestSeedDefaultsFromSSHDefaults(t *testing.T) {
	useSudo := true
	svc, db := newTestService(t, nil, transport.NewMockDiscovery(), func(cfg *config.Config) {
		cfg.Transport = config.TransportSSH
		cfg.SSHDefaults = config.SSHDefaults{
			User:        "jushen",
			Port:        2222,
			KeyPath:     "/nonexistent-key",
			RunnerDir:   "/home/jushen/actions-runner",
			UseSudo:     &useSudo,
			PasswordEnv: "RUNNER_SSH_PASSWORD",
		}
		cfg.SeedNodes = []config.SeedNode{
			{Name: "gh-runner-01", Address: "192.168.122.77"},
		}
	})
	seeded, err := svc.Bootstrap(context.Background())
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	if seeded != 1 {
		t.Fatalf("expected 1 seeded node, got %d", seeded)
	}
	nodes, err := db.ListAllNodes()
	if err != nil {
		t.Fatalf("list nodes: %v", err)
	}
	if len(nodes) != 1 {
		t.Fatalf("expected 1 node, got %d", len(nodes))
	}
	node := nodes[0]
	if node.SSHUser != "jushen" || node.SSHPort != 2222 || node.RunnerDir != "/home/jushen/actions-runner" {
		t.Fatalf("seed ssh defaults not applied: %+v", node)
	}
	if !node.UseSudo || node.PasswordEnv != "RUNNER_SSH_PASSWORD" {
		t.Fatalf("seed use_sudo/password_env defaults not applied: %+v", node)
	}
}

// TestEnvRestartPolicy covers the wait-for-idle / force restart strategies.
func TestEnvRestartPolicy(t *testing.T) {
	const secret = "restart-secret-value"

	t.Run("WaitTimeoutReturnsStillBusy", func(t *testing.T) {
		router, _ := newSeededRouter(t)
		// Node 2 is seeded as busy.
		rec := doRequest(t, router, http.MethodPost, "/api/v1/nodes/env", map[string]any{
			"node_ids":             []uint{2},
			"set":                  map[string]string{"WAIT_KEY": secret},
			"restart":              true,
			"wait_timeout_seconds": 1,
		})
		requireStatus(t, rec, http.StatusOK)
		result := decodeJSON[model.ActionsResponse](t, rec)
		if len(result.Results) != 1 || result.Results[0].OK {
			t.Fatalf("expected a failed result: %+v", result.Results)
		}
		if result.Results[0].ErrorCode != apperr.CodeStillBusy {
			t.Fatalf("error code = %q, want %q", result.Results[0].ErrorCode, apperr.CodeStillBusy)
		}

		// The env file was already written even though the restart was skipped.
		rec = doRequest(t, router, http.MethodGet, "/api/v1/nodes/2/env", nil)
		requireStatus(t, rec, http.StatusOK)
		envView := decodeJSON[model.NodeEnvResponse](t, rec)
		values := make(map[string]string, len(envView.Keys))
		for _, key := range envView.Keys {
			values[key.Key] = key.Value
		}
		if values["WAIT_KEY"] != secret {
			t.Fatalf("env value must be written before the idle wait: %+v", envView.Keys)
		}

		rec = doRequest(t, router, http.MethodGet, "/api/v1/operations", nil)
		requireStatus(t, rec, http.StatusOK)
		if strings.Contains(rec.Body.String(), secret) {
			t.Fatal("audit records must never contain env values")
		}
		operations := decodeJSON[model.PageResponse[model.OperationView]](t, rec)
		detail := operations.Data[0].Detail
		if !strings.Contains(detail, "等待空闲后重启") || !strings.Contains(detail, "1 个失败") {
			t.Fatalf("audit detail = %q", detail)
		}
		if operations.Data[0].Status != "failed" {
			t.Fatalf("audit status = %q, want failed", operations.Data[0].Status)
		}
	})

	t.Run("ForceRestartsBusyRunner", func(t *testing.T) {
		router, _ := newSeededRouter(t)
		rec := doRequest(t, router, http.MethodPost, "/api/v1/nodes/env", map[string]any{
			"node_ids": []uint{2},
			"set":      map[string]string{"FORCE_KEY": secret},
			"restart":  true,
			"force":    true,
		})
		requireStatus(t, rec, http.StatusOK)
		result := decodeJSON[model.ActionsResponse](t, rec)
		if len(result.Results) != 1 || !result.Results[0].OK {
			t.Fatalf("force restart result = %+v", result.Results)
		}
		if result.Results[0].Status.ServiceState != "active" || result.Results[0].Status.RunnerStatus != "online" {
			t.Fatalf("force restart status = %+v", result.Results[0].Status)
		}

		rec = doRequest(t, router, http.MethodGet, "/api/v1/operations", nil)
		requireStatus(t, rec, http.StatusOK)
		if strings.Contains(rec.Body.String(), secret) {
			t.Fatal("audit records must never contain env values")
		}
		operations := decodeJSON[model.PageResponse[model.OperationView]](t, rec)
		if !strings.Contains(operations.Data[0].Detail, "强制重启") {
			t.Fatalf("audit detail = %q", operations.Data[0].Detail)
		}
	})

	t.Run("WaitsThenRestarts", func(t *testing.T) {
		router, _ := newSeededRouter(t)
		rec := doRequest(t, router, http.MethodPost, "/api/v1/nodes/env", map[string]any{
			"node_ids": []uint{2},
			"set":      map[string]string{"WAIT_OK_KEY": secret},
			"restart":  true,
		})
		requireStatus(t, rec, http.StatusOK)
		result := decodeJSON[model.ActionsResponse](t, rec)
		if len(result.Results) != 1 || !result.Results[0].OK {
			t.Fatalf("wait-then-restart result = %+v", result.Results)
		}
		if result.Results[0].Status.ServiceState != "active" || result.Results[0].Status.RunnerStatus != "online" {
			t.Fatalf("wait-then-restart status = %+v", result.Results[0].Status)
		}
		rec = doRequest(t, router, http.MethodGet, "/api/v1/operations", nil)
		requireStatus(t, rec, http.StatusOK)
		operations := decodeJSON[model.PageResponse[model.OperationView]](t, rec)
		if !strings.Contains(operations.Data[0].Detail, "等待空闲后重启") {
			t.Fatalf("audit detail = %q", operations.Data[0].Detail)
		}
	})

	t.Run("WaitTimeoutValidation", func(t *testing.T) {
		router, _ := newSeededRouter(t)
		base := func(timeout int) map[string]any {
			return map[string]any{
				"node_ids":             []uint{1},
				"set":                  map[string]string{"VALIDATION_KEY": "v"},
				"restart":              false,
				"wait_timeout_seconds": timeout,
			}
		}
		requireError(t, doRequest(t, router, http.MethodPost, "/api/v1/nodes/env", base(-1)),
			http.StatusBadRequest, apperr.CodeInvalidArgument)
		requireError(t, doRequest(t, router, http.MethodPost, "/api/v1/nodes/env", base(7201)),
			http.StatusBadRequest, apperr.CodeInvalidArgument)
		requireStatus(t, doRequest(t, router, http.MethodPost, "/api/v1/nodes/env", base(0)), http.StatusOK)
		requireStatus(t, doRequest(t, router, http.MethodPost, "/api/v1/nodes/env", base(7200)), http.StatusOK)
	})
}

// TestEventsSSE exercises the real SSE stream over httptest: retry hint,
// snapshot, a published node event, and subscriber cleanup on disconnect.
func TestEventsSSE(t *testing.T) {
	router, hub := newTestRouterWithHub(t)
	node := createNode(t, router, simpleNode("gh-runner-sse"))

	srv := httptest.NewServer(router)
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/v1/events", nil)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("connect events: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if contentType := resp.Header.Get("Content-Type"); !strings.HasPrefix(contentType, "text/event-stream") {
		t.Fatalf("content type = %q", contentType)
	}
	if cacheControl := resp.Header.Get("Cache-Control"); cacheControl != "no-cache" {
		t.Fatalf("cache control = %q", cacheControl)
	}
	if buffering := resp.Header.Get("X-Accel-Buffering"); buffering != "no" {
		t.Fatalf("x-accel-buffering = %q", buffering)
	}

	reader := bufio.NewReader(resp.Body)
	retryLine, err := reader.ReadString('\n')
	if err != nil {
		t.Fatalf("read retry line: %v", err)
	}
	if strings.TrimSpace(retryLine) != "retry: 3000" {
		t.Fatalf("retry line = %q", retryLine)
	}

	name, data := readSSEEvent(t, reader)
	if name != "snapshot" {
		t.Fatalf("first event = %q, want snapshot", name)
	}
	var snapshot model.Snapshot
	if err := json.Unmarshal([]byte(data), &snapshot); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	if len(snapshot.Nodes) != 1 || snapshot.Nodes[0].Name != "gh-runner-sse" {
		t.Fatalf("snapshot nodes = %+v", snapshot.Nodes)
	}

	hub.Publish("node", map[string]any{"node": node})
	name, data = readSSEEvent(t, reader)
	if name != "node" || !strings.Contains(data, "gh-runner-sse") {
		t.Fatalf("published event = %q %s", name, data)
	}
	if hub.SubscriberCount() != 1 {
		t.Fatalf("subscriber count = %d, want 1", hub.SubscriberCount())
	}

	// Disconnect: the handler must unsubscribe.
	cancel()
	_ = resp.Body.Close()
	waitFor(t, 2*time.Second, func() bool { return hub.SubscriberCount() == 0 })
}

// TestServicePublishesRealtimeEvents checks that service mutations emit node
// and summary events, and that deletion emits a snapshot.
func TestServicePublishesRealtimeEvents(t *testing.T) {
	hub := realtime.NewHub()
	svc, _ := newTestServiceWith(t, nil, transport.NewMockDiscovery(), hub)
	events, unsubscribe := hub.Subscribe()
	defer unsubscribe()

	next := func() realtime.Event {
		t.Helper()
		select {
		case event := <-events:
			return event
		case <-time.After(3 * time.Second):
			t.Fatal("timeout waiting for realtime event")
			return realtime.Event{}
		}
	}
	expectPair := func(context string) {
		t.Helper()
		first, second := next(), next()
		names := []string{first.Name, second.Name}
		if !(names[0] == "node" && names[1] == "summary") {
			t.Fatalf("%s events = %v, want [node summary]", context, names)
		}
	}

	node, err := svc.CreateNode(model.CreateNodeRequest{Name: "sse-node", Address: "192.168.110.80"})
	if err != nil {
		t.Fatalf("create node: %v", err)
	}
	expectPair("create")

	if _, err := svc.RefreshNode(context.Background(), node.ID); err != nil {
		t.Fatalf("refresh node: %v", err)
	}
	expectPair("refresh")

	if _, err := svc.Actions(context.Background(), model.ActionsRequest{
		NodeIDs: []uint{node.ID}, Action: model.ActionStop,
	}); err != nil {
		t.Fatalf("actions: %v", err)
	}
	expectPair("actions")

	if _, err := svc.ApplyEnv(context.Background(), model.ApplyEnvRequest{
		NodeIDs: []uint{node.ID}, Set: map[string]string{"SSE_KEY": "v"}, Restart: false,
	}); err != nil {
		t.Fatalf("apply env: %v", err)
	}
	expectPair("apply env")

	note := "updated"
	if _, err := svc.UpdateNode(node.ID, model.UpdateNodeRequest{Note: &note}); err != nil {
		t.Fatalf("update node: %v", err)
	}
	expectPair("update")

	if err := svc.DeleteNode(node.ID); err != nil {
		t.Fatalf("delete node: %v", err)
	}
	snapshotEvent := next()
	if snapshotEvent.Name != "snapshot" {
		t.Fatalf("delete event = %q, want snapshot", snapshotEvent.Name)
	}
	var snapshot model.Snapshot
	if err := json.Unmarshal(snapshotEvent.Data, &snapshot); err != nil {
		t.Fatalf("decode snapshot event: %v", err)
	}
	if len(snapshot.Nodes) != 0 {
		t.Fatalf("snapshot after delete = %+v", snapshot.Nodes)
	}
}

// dockerPartialTransport delegates to the mock transport but fails Docker
// applies for one specific node name, to exercise partial batch failures.
type dockerPartialTransport struct {
	transport.Transport
	failNodeName string
}

func (d dockerPartialTransport) ApplyDockerConfig(ctx context.Context, n *model.Node, change model.DockerChange) (model.DockerApplyResult, error) {
	if n.Name == d.failNodeName {
		return model.DockerApplyResult{}, apperr.New(apperr.CodeSSHUnreachable)
	}
	return d.Transport.ApplyDockerConfig(ctx, n, change)
}

// TestDockerConfigContract covers GET /nodes/:id/docker and POST /nodes/docker.
func TestDockerConfigContract(t *testing.T) {
	router, _ := newDefaultRouter(t)
	node := createNode(t, router, simpleNode("gh-runner-docker"))
	dockerPath := fmt.Sprintf("/api/v1/nodes/%d/docker", node.ID)

	rec := doRequest(t, router, http.MethodGet, dockerPath, nil)
	requireStatus(t, rec, http.StatusOK)
	initial := decodeJSON[model.DockerConfigResponse](t, rec)
	if !initial.Docker.Active || initial.Docker.Version != "29.1.3" || initial.Docker.RunningContainers != 0 {
		t.Fatalf("docker info = %+v", initial.Docker)
	}
	if initial.DaemonProxy.Path != "/etc/systemd/system/docker.service.d/http-proxy.conf" {
		t.Fatalf("daemon proxy path = %q", initial.DaemonProxy.Path)
	}
	if !strings.HasSuffix(initial.CLIProxy.Path, "/.docker/config.json") {
		t.Fatalf("cli proxy path = %q", initial.CLIProxy.Path)
	}
	if !strings.Contains(initial.RunnerProxy.Path, "actions.runner.") {
		t.Fatalf("runner proxy path = %q", initial.RunnerProxy.Path)
	}
	if initial.HasDaemonJSON || initial.DaemonJSON != "" {
		t.Fatalf("unexpected daemon json: %+v", initial)
	}

	const proxyURL = "http://192.168.110.40:7890"
	daemonJSON := `{"registry-mirrors":["https://mirror.example.com"]}`
	rec = doRequest(t, router, http.MethodPost, "/api/v1/nodes/docker", map[string]any{
		"node_ids": []uint{node.ID},
		"daemon_proxy": map[string]string{
			"http_proxy": proxyURL, "https_proxy": proxyURL, "no_proxy": "localhost,127.0.0.1",
		},
		"cli_proxy":    map[string]string{"http_proxy": proxyURL},
		"runner_proxy": map[string]string{"no_proxy": "localhost"},
		"daemon_json":  daemonJSON,
		"restart_mode": "none",
	})
	requireStatus(t, rec, http.StatusOK)
	applied := decodeJSON[model.DockerApplyResponse](t, rec)
	if len(applied.Results) != 1 {
		t.Fatalf("results = %+v", applied.Results)
	}
	item := applied.Results[0]
	if !item.OK || item.ErrorCode != "" {
		t.Fatalf("apply result = %+v", item)
	}
	if !item.Applied.DaemonProxy || !item.Applied.CLIProxy || !item.Applied.RunnerProxy || !item.Applied.DaemonJSON {
		t.Fatalf("applied flags = %+v", item.Applied)
	}
	if item.Restarted.Docker || item.Restarted.Runner || !item.RestartRequired || item.RolledBack {
		t.Fatalf("restart flags = %+v", item.DockerApplyResult)
	}
	if item.Status.CheckedAt == nil {
		t.Fatal("node status should be refreshed after a docker apply")
	}

	rec = doRequest(t, router, http.MethodGet, dockerPath, nil)
	requireStatus(t, rec, http.StatusOK)
	updated := decodeJSON[model.DockerConfigResponse](t, rec)
	if updated.DaemonProxy.HTTPProxy != proxyURL || updated.CLIProxy.HTTPProxy != proxyURL {
		t.Fatalf("proxies not read back: %+v", updated)
	}
	if updated.RunnerProxy.NoProxy != "localhost" {
		t.Fatalf("runner proxy not read back: %+v", updated.RunnerProxy)
	}
	if !updated.HasDaemonJSON || updated.DaemonJSON != daemonJSON {
		t.Fatalf("daemon json not read back: %+v", updated)
	}

	// Audit detail must describe layers and restart mode without values.
	rec = doRequest(t, router, http.MethodGet, "/api/v1/operations", nil)
	requireStatus(t, rec, http.StatusOK)
	auditBody := rec.Body.String()
	if strings.Contains(auditBody, proxyURL) || strings.Contains(auditBody, "mirror.example.com") {
		t.Fatalf("audit records leaked docker configuration values: %s", auditBody)
	}
	operations := decodeJSON[model.PageResponse[model.OperationView]](t, rec)
	if operations.Data[0].Action != "docker_apply" {
		t.Fatalf("audit action = %q", operations.Data[0].Action)
	}
	detail := operations.Data[0].Detail
	for _, want := range []string{"daemon_proxy", "cli_proxy", "runner_proxy", "daemon_json", "只写入不重启", "1 个成功"} {
		if !strings.Contains(detail, want) {
			t.Fatalf("audit detail %q missing %q", detail, want)
		}
	}

	// Clearing one layer removes its values.
	rec = doRequest(t, router, http.MethodPost, "/api/v1/nodes/docker", map[string]any{
		"node_ids":     []uint{node.ID},
		"daemon_proxy": map[string]string{},
		"restart_mode": "none",
	})
	requireStatus(t, rec, http.StatusOK)
	cleared := decodeJSON[model.DockerApplyResponse](t, rec)
	if !cleared.Results[0].Applied.DaemonProxy {
		t.Fatalf("clearing should be reported as applied: %+v", cleared.Results[0])
	}
	rec = doRequest(t, router, http.MethodGet, dockerPath, nil)
	requireStatus(t, rec, http.StatusOK)
	if after := decodeJSON[model.DockerConfigResponse](t, rec); !after.DaemonProxy.Empty() {
		t.Fatalf("daemon layer not cleared: %+v", after.DaemonProxy)
	}

	requireError(t, doRequest(t, router, http.MethodGet, "/api/v1/nodes/99999/docker", nil),
		http.StatusNotFound, apperr.CodeNotFound)
}

// TestDockerApplyValidation covers POST /nodes/docker request validation.
func TestDockerApplyValidation(t *testing.T) {
	router, _ := newDefaultRouter(t)
	node := createNode(t, router, simpleNode("gh-runner-docker"))
	base := func() map[string]any {
		return map[string]any{
			"node_ids": []uint{node.ID},
			"daemon_proxy": map[string]string{
				"http_proxy": "http://192.168.110.40:7890",
			},
		}
	}

	noLayers := map[string]any{"node_ids": []uint{node.ID}}
	requireError(t, doRequest(t, router, http.MethodPost, "/api/v1/nodes/docker", noLayers),
		http.StatusBadRequest, apperr.CodeInvalidArgument)

	noNodes := base()
	noNodes["node_ids"] = []uint{}
	requireError(t, doRequest(t, router, http.MethodPost, "/api/v1/nodes/docker", noNodes),
		http.StatusBadRequest, apperr.CodeInvalidArgument)

	badProxy := base()
	badProxy["daemon_proxy"] = map[string]string{"http_proxy": "ftp://proxy:7890"}
	requireError(t, doRequest(t, router, http.MethodPost, "/api/v1/nodes/docker", badProxy),
		http.StatusBadRequest, apperr.CodeInvalidArgument)

	badNoProxy := base()
	badNoProxy["cli_proxy"] = map[string]string{"no_proxy": strings.Repeat("a", 2049)}
	requireError(t, doRequest(t, router, http.MethodPost, "/api/v1/nodes/docker", badNoProxy),
		http.StatusBadRequest, apperr.CodeInvalidArgument)

	badJSONShape := base()
	badJSONShape["daemon_json"] = "[]"
	requireError(t, doRequest(t, router, http.MethodPost, "/api/v1/nodes/docker", badJSONShape),
		http.StatusBadRequest, apperr.CodeInvalidArgument)

	tooLargeJSON := base()
	tooLargeJSON["daemon_json"] = `{"blob":"` + strings.Repeat("x", 65536) + `"}`
	requireError(t, doRequest(t, router, http.MethodPost, "/api/v1/nodes/docker", tooLargeJSON),
		http.StatusBadRequest, apperr.CodeInvalidArgument)

	badMode := base()
	badMode["restart_mode"] = "later"
	requireError(t, doRequest(t, router, http.MethodPost, "/api/v1/nodes/docker", badMode),
		http.StatusBadRequest, apperr.CodeInvalidArgument)

	badTimeout := base()
	badTimeout["wait_timeout_seconds"] = 7201
	requireError(t, doRequest(t, router, http.MethodPost, "/api/v1/nodes/docker", badTimeout),
		http.StatusBadRequest, apperr.CodeInvalidArgument)
	badTimeout["wait_timeout_seconds"] = -1
	requireError(t, doRequest(t, router, http.MethodPost, "/api/v1/nodes/docker", badTimeout),
		http.StatusBadRequest, apperr.CodeInvalidArgument)

	// An empty proxy layer is a valid "clear" request.
	rec := doRequest(t, router, http.MethodPost, "/api/v1/nodes/docker", map[string]any{
		"node_ids":     []uint{node.ID},
		"daemon_proxy": map[string]string{},
		"restart_mode": "none",
	})
	requireStatus(t, rec, http.StatusOK)
}

// TestDockerApplyPartialFailure checks that one failing node does not fail the
// whole batch and that the audit/result report the partial state.
func TestDockerApplyPartialFailure(t *testing.T) {
	remote := dockerPartialTransport{
		Transport:    transport.NewMock(),
		failNodeName: "gh-runner-docker-fail",
	}
	svc, _ := newTestService(t, remote, transport.NewMockDiscovery())
	router := handler.NewRouter(handler.Deps{Service: svc, Logger: discardLogger()})

	good := createNode(t, router, simpleNode("gh-runner-docker-good"))
	bad := createNode(t, router, simpleNode("gh-runner-docker-fail"))
	rec := doRequest(t, router, http.MethodPost, "/api/v1/nodes/docker", map[string]any{
		"node_ids":     []uint{good.ID, bad.ID},
		"daemon_proxy": map[string]string{"http_proxy": "http://192.168.110.40:7890"},
		"restart_mode": "none",
	})
	requireStatus(t, rec, http.StatusOK)
	response := decodeJSON[model.DockerApplyResponse](t, rec)
	if len(response.Results) != 2 {
		t.Fatalf("results = %+v", response.Results)
	}
	byName := map[string]model.DockerApplyResultItem{}
	for _, item := range response.Results {
		byName[item.Name] = item
	}
	if !byName["gh-runner-docker-good"].OK {
		t.Fatalf("good node result = %+v", byName["gh-runner-docker-good"])
	}
	failed := byName["gh-runner-docker-fail"]
	if failed.OK || failed.ErrorCode != apperr.CodeSSHUnreachable {
		t.Fatalf("failed node result = %+v", failed)
	}

	rec = doRequest(t, router, http.MethodGet, "/api/v1/operations", nil)
	requireStatus(t, rec, http.StatusOK)
	operations := decodeJSON[model.PageResponse[model.OperationView]](t, rec)
	if operations.Data[0].Status != "partial" {
		t.Fatalf("audit status = %q, want partial", operations.Data[0].Status)
	}
	if !strings.Contains(operations.Data[0].Detail, "1 个成功，1 个失败") {
		t.Fatalf("audit detail = %q", operations.Data[0].Detail)
	}
}

// dockerUnhealthyTransport returns a rolled-back unhealthy result, exercising
// the API contract of the rollback fields.
type dockerUnhealthyTransport struct {
	transport.Transport
}

func (d dockerUnhealthyTransport) ApplyDockerConfig(context.Context, *model.Node, model.DockerChange) (model.DockerApplyResult, error) {
	return model.DockerApplyResult{
		Applied:         model.DockerApplied{DaemonProxy: true},
		Restarted:       model.DockerRestarted{},
		RestartRequired: false,
		RolledBack:      true,
	}, apperr.DockerUnhealthy(fmt.Errorf("docker did not become healthy"))
}

// TestDockerRollbackResponse checks rolled_back/error_code in the API response.
func TestDockerRollbackResponse(t *testing.T) {
	remote := dockerUnhealthyTransport{Transport: transport.NewMock()}
	svc, _ := newTestService(t, remote, transport.NewMockDiscovery())
	router := handler.NewRouter(handler.Deps{Service: svc, Logger: discardLogger()})
	node := createNode(t, router, simpleNode("gh-runner-docker"))

	rec := doRequest(t, router, http.MethodPost, "/api/v1/nodes/docker", map[string]any{
		"node_ids":     []uint{node.ID},
		"daemon_proxy": map[string]string{"http_proxy": "http://192.168.110.40:7890"},
		"restart_mode": "force",
	})
	requireStatus(t, rec, http.StatusOK)
	response := decodeJSON[model.DockerApplyResponse](t, rec)
	item := response.Results[0]
	if item.OK || item.ErrorCode != apperr.CodeDockerUnhealthy {
		t.Fatalf("rollback result = %+v", item)
	}
	if !item.RolledBack || !item.Applied.DaemonProxy || item.Restarted.Docker {
		t.Fatalf("rollback fields = %+v", item.DockerApplyResult)
	}
}

// TestDockerPublishesRealtimeEvents checks that a docker apply publishes node
// and summary events for the live view.
func TestDockerPublishesRealtimeEvents(t *testing.T) {
	router, hub := newTestRouterWithHub(t)
	node := createNode(t, router, simpleNode("gh-runner-docker"))
	events, unsubscribe := hub.Subscribe()
	defer unsubscribe()

	rec := doRequest(t, router, http.MethodPost, "/api/v1/nodes/docker", map[string]any{
		"node_ids":     []uint{node.ID},
		"daemon_proxy": map[string]string{"http_proxy": "http://192.168.110.40:7890"},
		"restart_mode": "none",
	})
	requireStatus(t, rec, http.StatusOK)

	next := func() realtime.Event {
		t.Helper()
		select {
		case event := <-events:
			return event
		case <-time.After(3 * time.Second):
			t.Fatal("timeout waiting for realtime event")
			return realtime.Event{}
		}
	}
	first, second := next(), next()
	if first.Name != "node" || second.Name != "summary" {
		t.Fatalf("events = %q, %q", first.Name, second.Name)
	}
	if !strings.Contains(string(first.Data), "gh-runner-docker") {
		t.Fatalf("node event payload = %s", first.Data)
	}
}
