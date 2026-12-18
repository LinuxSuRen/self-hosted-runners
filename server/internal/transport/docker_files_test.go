package transport

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/model"
)

func TestRenderAndParseSystemdProxy(t *testing.T) {
	proxy := model.DockerProxy{
		HTTPProxy:  "http://192.168.110.40:7890",
		HTTPSProxy: "http://192.168.110.40:7890",
		NoProxy:    "localhost,127.0.0.1,::1,192.168.0.0/16",
	}
	content := renderSystemdProxy(proxy)
	if !strings.Contains(content, `Environment="HTTP_PROXY=http://192.168.110.40:7890"`) {
		t.Fatalf("rendered drop-in missing HTTP_PROXY: %s", content)
	}
	if !strings.HasPrefix(content, "[Service]\n") {
		t.Fatalf("rendered drop-in missing [Service]: %s", content)
	}
	parsed := parseSystemdProxy(content)
	if !dockerProxyEqual(parsed, proxy) {
		t.Fatalf("round trip mismatch: %+v vs %+v", parsed, proxy)
	}

	empty := renderSystemdProxy(model.DockerProxy{})
	if strings.Contains(empty, "Environment=") {
		t.Fatalf("empty layer should render no Environment lines: %s", empty)
	}

	mixed := parseSystemdProxy("# comment\nEnvironment=\"HTTP_PROXY=http://p:1\"\nEnvironment=NO_PROXY=localhost\n")
	if mixed.HTTPProxy != "http://p:1" || mixed.NoProxy != "localhost" || mixed.HTTPSProxy != "" {
		t.Fatalf("unexpected parse result: %+v", mixed)
	}
}

func TestMergeDockerCLIConfigPreservesAuths(t *testing.T) {
	existing := []byte(`{"auths":{"registry.example.com":{"auth":"c2VjcmV0"}},"credsStore":"desktop"}`)
	proxy := &model.DockerProxy{
		HTTPProxy:  "http://192.168.110.40:7890",
		HTTPSProxy: "http://192.168.110.40:7890",
		NoProxy:    "localhost,127.0.0.1",
	}
	merged, err := mergeDockerCLIConfig(existing, proxy)
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	if !strings.Contains(string(merged), "c2VjcmV0") || !strings.Contains(string(merged), "auths") {
		t.Fatalf("auths were lost: %s", merged)
	}
	if !strings.Contains(string(merged), `"credsStore": "desktop"`) {
		t.Fatalf("unknown fields were lost: %s", merged)
	}
	parsed := parseDockerCLIProxies(merged)
	if !dockerProxyEqual(parsed, *proxy) {
		t.Fatalf("parsed proxies = %+v", parsed)
	}

	cleared, err := mergeDockerCLIConfig(merged, &model.DockerProxy{})
	if err != nil {
		t.Fatalf("clear: %v", err)
	}
	if strings.Contains(string(cleared), "proxies") {
		t.Fatalf("proxies key should be removed: %s", cleared)
	}
	if !strings.Contains(string(cleared), "c2VjcmV0") {
		t.Fatalf("auths were lost while clearing proxies: %s", cleared)
	}

	var generic map[string]any
	if err := json.Unmarshal(cleared, &generic); err != nil {
		t.Fatalf("cleared config is not valid JSON: %v", err)
	}
	if _, ok := generic["auths"]; !ok {
		t.Fatal("auths field missing after merge")
	}
}

func TestParseDockerCLIProxiesIgnoresAuths(t *testing.T) {
	content := []byte(`{"auths":{"r":{"auth":"top-secret"}},"proxies":{"default":{"httpProxy":"http://p:1","httpsProxy":"http://p:1","noProxy":"localhost"}}}`)
	parsed := parseDockerCLIProxies(content)
	if parsed.HTTPProxy != "http://p:1" || parsed.NoProxy != "localhost" {
		t.Fatalf("parsed = %+v", parsed)
	}
	encoded, _ := json.Marshal(parsed)
	if strings.Contains(string(encoded), "top-secret") {
		t.Fatalf("auths leaked into parsed proxy: %s", encoded)
	}

	authOnly := parseDockerCLIProxies([]byte(`{"auths":{"r":{"auth":"top-secret"}}}`))
	if !authOnly.Empty() {
		t.Fatalf("auth-only config should have no proxies: %+v", authOnly)
	}
}

func TestValidateDaemonJSONObject(t *testing.T) {
	valid := []string{`{}`, `{"registry-mirrors":["https://mirror.example.com"]}`, `{"log-opts":{"max-size":"10m"}}`}
	for _, content := range valid {
		if err := validateDaemonJSONObject(content); err != nil {
			t.Fatalf("expected %q to be valid: %v", content, err)
		}
	}
	invalid := []string{"", "   ", "[]", `"text"`, "null", "{not-json}", `{"a":}`}
	for _, content := range invalid {
		if err := validateDaemonJSONObject(content); err == nil {
			t.Fatalf("expected %q to be rejected", content)
		}
	}
}

func TestDockerPathHelpers(t *testing.T) {
	if got := daemonProxyFilePath("/etc/systemd/system"); got != "/etc/systemd/system/docker.service.d/http-proxy.conf" {
		t.Fatalf("daemon path = %q", got)
	}
	if got := runnerProxyFilePath("/etc/systemd/system", "actions.runner.foo.bar.service"); got != "/etc/systemd/system/actions.runner.foo.bar.service.d/proxy.conf" {
		t.Fatalf("runner path = %q", got)
	}
	if got := runnerProxyFilePath("/etc/systemd/system", "actions.runner.foo.bar"); got != "/etc/systemd/system/actions.runner.foo.bar.service.d/proxy.conf" {
		t.Fatalf("runner path without suffix = %q", got)
	}
	if got := runnerProxyFilePath("/etc/systemd/system", ""); got != "" {
		t.Fatalf("runner path for empty service = %q", got)
	}
	if got := dockerCLIConfigPath("/home/jushen"); got != "/home/jushen/.docker/config.json" {
		t.Fatalf("cli path = %q", got)
	}
}
