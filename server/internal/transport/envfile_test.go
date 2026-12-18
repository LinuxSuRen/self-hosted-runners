package transport

import (
	"testing"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/model"
)

func TestMergeEnv(t *testing.T) {
	cases := []struct {
		name    string
		content string
		set     map[string]string
		unset   []string
		want    string
	}{
		{
			name:    "preserves comments and unrelated keys",
			content: "# runner env\nFOO=old\nBAR=keep\n",
			set:     map[string]string{"FOO": "new"},
			want:    "# runner env\nFOO=new\nBAR=keep\n",
		},
		{
			name:    "appends new keys in sorted order",
			content: "FOO=1\n",
			set:     map[string]string{"ZED": "z", "ALPHA": "a"},
			want:    "FOO=1\nALPHA=a\nZED=z\n",
		},
		{
			name:    "removes unset keys",
			content: "KEEP=1\nDROP=2\n",
			unset:   []string{"DROP"},
			want:    "KEEP=1\n",
		},
		{
			name: "writes empty values",
			set:  map[string]string{"EMPTY": ""},
			want: "EMPTY=\n",
		},
		{
			name:    "normalizes missing trailing newline",
			content: "FOO=1",
			want:    "FOO=1\n",
		},
		{
			name:    "replaces duplicated keys",
			content: "FOO=1\nFOO=2\n",
			set:     map[string]string{"FOO": "3"},
			want:    "FOO=3\nFOO=3\n",
		},
		{
			name:    "keeps interior blank lines",
			content: "A=1\n\nB=2\n",
			want:    "A=1\n\nB=2\n",
		},
		{
			name:    "replaces export lines",
			content: "export FOO=old\n",
			set:     map[string]string{"FOO": "new"},
			want:    "FOO=new\n",
		},
		{
			name:    "removes export lines",
			content: "export DROP=1\nKEEP=2\n",
			unset:   []string{"DROP"},
			want:    "KEEP=2\n",
		},
		{
			name:    "no operations keeps content",
			content: "A=1\n",
			want:    "A=1\n",
		},
		{
			name: "empty content with empty operations",
			want: "",
		},
		{
			name:    "set and unset together",
			content: "KEEP=1\nDROP=2\nSET=old\n",
			set:     map[string]string{"SET": "new", "NEW": "n"},
			unset:   []string{"DROP"},
			want:    "KEEP=1\nSET=new\nNEW=n\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := MergeEnv(tc.content, tc.set, tc.unset)
			if got != tc.want {
				t.Fatalf("MergeEnv() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestParseEnvKeys(t *testing.T) {
	content := "# comment\nHTTP_PROXY=http://proxy:7890\nEMPTY_ONE=\nexport EXPORTED=yes\nNOT_A_KEY\nSPACED=   \n"
	keys := ParseEnvKeys(content)
	want := []model.EnvVar{
		{Key: "HTTP_PROXY", Value: "http://proxy:7890", HasValue: true},
		{Key: "EMPTY_ONE", Value: "", HasValue: false},
		{Key: "EXPORTED", Value: "yes", HasValue: true},
		{Key: "SPACED", Value: "", HasValue: false},
	}
	if len(keys) != len(want) {
		t.Fatalf("got %d keys, want %d: %+v", len(keys), len(want), keys)
	}
	for i := range want {
		if keys[i] != want[i] {
			t.Fatalf("key[%d] = %+v, want %+v", i, keys[i], want[i])
		}
	}
}

func TestMergeEnvVerified(t *testing.T) {
	content := "A=1\nB=two words\n"
	if !MergeEnvVerified(content, map[string]string{"B": "two words"}, []string{"C"}) {
		t.Fatal("expected verification to pass")
	}
	if MergeEnvVerified(content, map[string]string{"A": "2"}, nil) {
		t.Fatal("expected value mismatch to fail verification")
	}
	if MergeEnvVerified(content, nil, []string{"A"}) {
		t.Fatal("expected present unset key to fail verification")
	}
}

func TestEnvPath(t *testing.T) {
	if got := EnvPath(""); got != "/opt/actions-runner/.env" {
		t.Fatalf("EnvPath(\"\") = %q", got)
	}
	if got := EnvPath("/srv/runner/"); got != "/srv/runner/.env" {
		t.Fatalf("EnvPath() = %q", got)
	}
}

func TestValidEnvKey(t *testing.T) {
	valid := []string{"A", "_A", "A1", "HTTP_PROXY"}
	for _, key := range valid {
		if !ValidEnvKey(key) {
			t.Fatalf("expected %q to be valid", key)
		}
	}
	invalid := []string{"", "1A", "A-B", "A B", "A=B"}
	for _, key := range invalid {
		if ValidEnvKey(key) {
			t.Fatalf("expected %q to be invalid", key)
		}
	}
}
