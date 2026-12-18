package transport

import (
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/model"
)

// envKeyPattern is the only accepted environment variable name shape.
var envKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// envLinePattern matches KEY=value lines, tolerating leading whitespace and an
// optional "export " prefix. Comments and unknown lines never match.
var envLinePattern = regexp.MustCompile(`^\s*(?:export\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*=(.*)$`)

// ValidEnvKey reports whether key is an acceptable environment variable name.
func ValidEnvKey(key string) bool { return envKeyPattern.MatchString(key) }

// EnvPath returns the .env path inside a runner installation directory.
func EnvPath(runnerDir string) string {
	dir := strings.TrimSpace(runnerDir)
	if dir == "" {
		dir = model.DefaultRunnerDir
	}
	return path.Join(dir, ".env")
}

// splitLines splits file content into lines and drops the trailing empty line
// produced by a final newline so merges are deterministic.
func splitLines(content string) []string {
	if content == "" {
		return nil
	}
	lines := strings.Split(content, "\n")
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// ParseEnvKeys returns ordered key metadata without ever exposing values.
func ParseEnvKeys(content string) []model.EnvVar {
	seen := make(map[string]struct{})
	keys := make([]model.EnvVar, 0)
	for _, line := range splitLines(content) {
		m := envLinePattern.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		key := m[1]
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		value := strings.TrimSpace(m[2])
		keys = append(keys, model.EnvVar{Key: key, Value: value, HasValue: value != ""})
	}
	return keys
}

// ParseEnvValues parses key/value pairs. It is used for verification only and
// its result must never be returned by an API response.
func ParseEnvValues(content string) map[string]string {
	values := make(map[string]string)
	for _, line := range splitLines(content) {
		m := envLinePattern.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		values[m[1]] = strings.TrimSpace(m[2])
	}
	return values
}

// MergeEnv merges set/unset operations into existing .env content:
//   - comments, blank lines and unrelated keys are preserved verbatim;
//   - existing keys are replaced in place;
//   - keys in unset are removed;
//   - new keys are appended in deterministic (sorted) order;
//   - the result always ends with exactly one trailing newline when non-empty.
func MergeEnv(content string, set map[string]string, unset []string) string {
	unsetSet := make(map[string]struct{}, len(unset))
	for _, key := range unset {
		unsetSet[key] = struct{}{}
	}

	lines := splitLines(content)
	out := make([]string, 0, len(lines)+len(set))
	written := make(map[string]struct{}, len(set))
	for _, line := range lines {
		m := envLinePattern.FindStringSubmatch(line)
		if m == nil {
			out = append(out, line)
			continue
		}
		key := m[1]
		if _, remove := unsetSet[key]; remove {
			continue
		}
		if value, replace := set[key]; replace {
			out = append(out, key+"="+value)
			written[key] = struct{}{}
			continue
		}
		out = append(out, line)
	}

	pending := make([]string, 0, len(set))
	for key := range set {
		if _, ok := written[key]; ok {
			continue
		}
		if _, ok := unsetSet[key]; ok {
			continue
		}
		pending = append(pending, key)
	}
	sort.Strings(pending)
	for _, key := range pending {
		out = append(out, key+"="+set[key])
	}

	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, "\n") + "\n"
}

// MergeEnvVerified reports whether content reflects the requested set/unset
// operations. Values are compared locally and never logged or returned.
func MergeEnvVerified(content string, set map[string]string, unset []string) bool {
	values := ParseEnvValues(content)
	for key, want := range set {
		got, ok := values[key]
		if !ok || got != want {
			return false
		}
	}
	for _, key := range unset {
		if _, ok := values[key]; ok {
			return false
		}
	}
	return true
}
