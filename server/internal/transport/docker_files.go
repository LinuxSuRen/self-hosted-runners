package transport

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/model"
)

// Default remote locations of the Docker configuration layers. They are
// overridable on SSH for tests (see SSH.SetDockerPaths).
const (
	defaultDockerSystemdDir  = "/etc/systemd/system"
	defaultDockerDaemonJSON  = "/etc/docker/daemon.json"
	dockerProxyDropInRelPath = "docker.service.d/http-proxy.conf"
)

// systemdProxyEnvPattern matches Environment="KEY=value" lines.
var systemdProxyEnvPattern = regexp.MustCompile(`Environment\s*=\s*"?([A-Za-z_][A-Za-z0-9_]*)=([^"\n]*)"?`)

// daemonProxyFilePath returns the docker daemon proxy drop-in path.
func daemonProxyFilePath(systemdDir string) string {
	return path.Join(systemdDir, dockerProxyDropInRelPath)
}

// runnerProxyFilePath returns the runner service proxy drop-in path.
func runnerProxyFilePath(systemdDir, service string) string {
	unit := normalizeServiceUnit(service)
	if unit == "" {
		return ""
	}
	return path.Join(systemdDir, unit+".service.d", "proxy.conf")
}

// dockerCLIConfigPath returns the Docker CLI config path for a home directory.
func dockerCLIConfigPath(home string) string {
	return path.Join(home, ".docker", "config.json")
}

// normalizeServiceUnit strips an optional ".service" suffix.
func normalizeServiceUnit(service string) string {
	return strings.TrimSuffix(strings.TrimSpace(service), ".service")
}

// withDockerProxyPath attaches a path to a proxy layer for API responses.
func withDockerProxyPath(proxy model.DockerProxy, filePath string) model.DockerProxy {
	proxy.Path = filePath
	return proxy
}

// dockerProxyEqual compares proxy values, ignoring the display path.
func dockerProxyEqual(a, b model.DockerProxy) bool {
	return a.HTTPProxy == b.HTTPProxy && a.HTTPSProxy == b.HTTPSProxy && a.NoProxy == b.NoProxy
}

// renderSystemdProxy renders a systemd drop-in with the non-empty proxy
// variables. Values never pass through a shell.
func renderSystemdProxy(proxy model.DockerProxy) string {
	var builder strings.Builder
	builder.WriteString("[Service]\n")
	for _, entry := range [][2]string{
		{"HTTP_PROXY", proxy.HTTPProxy},
		{"HTTPS_PROXY", proxy.HTTPSProxy},
		{"NO_PROXY", proxy.NoProxy},
	} {
		if entry[1] == "" {
			continue
		}
		builder.WriteString(fmt.Sprintf("Environment=\"%s=%s\"\n", entry[0], entry[1]))
	}
	return builder.String()
}

// parseSystemdProxy extracts proxy variables from a systemd drop-in.
func parseSystemdProxy(content string) model.DockerProxy {
	proxy := model.DockerProxy{}
	for _, match := range systemdProxyEnvPattern.FindAllStringSubmatch(content, -1) {
		value := strings.TrimSpace(match[2])
		switch match[1] {
		case "HTTP_PROXY":
			proxy.HTTPProxy = value
		case "HTTPS_PROXY":
			proxy.HTTPSProxy = value
		case "NO_PROXY":
			proxy.NoProxy = value
		}
	}
	return proxy
}

// parseDockerCLIProxies reads only proxies.default from ~/.docker/config.json.
// auths and any other field are intentionally not modeled, so they can never
// leak into an API response or log line.
func parseDockerCLIProxies(content []byte) model.DockerProxy {
	if len(bytes.TrimSpace(content)) == 0 {
		return model.DockerProxy{}
	}
	var config struct {
		Proxies struct {
			Default struct {
				HTTPProxy  string `json:"httpProxy"`
				HTTPSProxy string `json:"httpsProxy"`
				NoProxy    string `json:"noProxy"`
			} `json:"default"`
		} `json:"proxies"`
	}
	if err := json.Unmarshal(content, &config); err != nil {
		return model.DockerProxy{}
	}
	return model.DockerProxy{
		HTTPProxy:  config.Proxies.Default.HTTPProxy,
		HTTPSProxy: config.Proxies.Default.HTTPSProxy,
		NoProxy:    config.Proxies.Default.NoProxy,
	}
}

// mergeDockerCLIConfig merges proxies.default into the existing Docker CLI
// config, preserving every other key (notably auths). A nil proxy leaves the
// content untouched; an empty proxy removes the whole proxies key.
func mergeDockerCLIConfig(existing []byte, proxy *model.DockerProxy) ([]byte, error) {
	if proxy == nil {
		return existing, nil
	}
	config := make(map[string]any)
	if len(bytes.TrimSpace(existing)) > 0 {
		if err := json.Unmarshal(existing, &config); err != nil {
			return nil, fmt.Errorf("parse docker config.json: %w", err)
		}
		if config == nil {
			config = make(map[string]any)
		}
	}

	if proxy.Empty() {
		delete(config, "proxies")
	} else {
		proxies, ok := config["proxies"].(map[string]any)
		if !ok {
			proxies = make(map[string]any)
		}
		defaultProxy, ok := proxies["default"].(map[string]any)
		if !ok {
			defaultProxy = make(map[string]any)
		}
		setDockerCLIProxyField(defaultProxy, "httpProxy", proxy.HTTPProxy)
		setDockerCLIProxyField(defaultProxy, "httpsProxy", proxy.HTTPSProxy)
		setDockerCLIProxyField(defaultProxy, "noProxy", proxy.NoProxy)
		if len(defaultProxy) == 0 {
			delete(proxies, "default")
		} else {
			proxies["default"] = defaultProxy
		}
		if len(proxies) == 0 {
			delete(config, "proxies")
		} else {
			config["proxies"] = proxies
		}
	}

	encoded, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode docker config.json: %w", err)
	}
	return append(encoded, '\n'), nil
}

// setDockerCLIProxyField writes or removes one camelCase proxy field.
func setDockerCLIProxyField(target map[string]any, key, value string) {
	if value == "" {
		delete(target, key)
		return
	}
	target[key] = value
}

// validateDaemonJSONObject validates that content is a JSON object.
func validateDaemonJSONObject(content string) error {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return fmt.Errorf("daemon.json 不能为空")
	}
	if !strings.HasPrefix(trimmed, "{") {
		return fmt.Errorf("daemon.json 必须是 JSON 对象")
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &object); err != nil {
		return fmt.Errorf("daemon.json 不是合法 JSON：%w", err)
	}
	if object == nil {
		return fmt.Errorf("daemon.json 必须是 JSON 对象")
	}
	return nil
}
