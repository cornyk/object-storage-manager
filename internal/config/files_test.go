package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func validForm() Form {
	return Form{Name: "n", Type: "minio", Endpoint: "http://127.0.0.1:9000", Bucket: "b", AccessKeyID: "k", SecretAccessKey: "s"}
}

func TestDefaultPath(t *testing.T) {
	t.Setenv(EnvConfigPath, "/some/where.yaml")
	if p, err := DefaultPath(); err != nil || p != "/some/where.yaml" {
		t.Fatalf("$%s: %q, %v", EnvConfigPath, p, err)
	}
	t.Setenv(EnvConfigPath, "")
	if runtime.GOOS != "linux" {
		return // other systems have other variables
	}
	t.Setenv("XDG_CONFIG_HOME", "/cfg")
	if p, err := DefaultPath(); err != nil || p != filepath.Join("/cfg", "osm", "config.yaml") {
		t.Fatalf("default: %q, %v", p, err)
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	if _, err := DefaultPath(); err == nil {
		t.Fatal("no home folder: want an error")
	}
}

// Files that cannot be read or written are reported, nothing is lost.
func TestUnusableFiles(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	below := filepath.Join(file, "config.yaml") // a file where a folder should be
	if _, err := EnsureTemplate(below); err == nil {
		t.Error("EnsureTemplate below a file")
	}
	for _, p := range []string{dir, below} { // a folder is no config file either
		if _, err := Load(p); err == nil {
			t.Errorf("Load(%s) must fail", p)
		}
		if _, err := ReadForm(p, "n"); err == nil {
			t.Errorf("ReadForm(%s) must fail", p)
		}
		if err := SaveConnection(p, "", validForm()); err == nil {
			t.Errorf("SaveConnection(%s) must fail", p)
		}
		if err := DeleteConnection(p, "n"); err == nil {
			t.Errorf("DeleteConnection(%s) must fail", p)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".config-*")); len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}
}

// EnsureTemplate writes the file once and only for its user.
func TestEnsureTemplate(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a", "b", "config.yaml")
	if created, err := EnsureTemplate(p); err != nil || !created {
		t.Fatalf("first start: %v, %v", created, err)
	}
	if fi, err := os.Stat(p); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Fatalf("mode: %v, %v", fi, err)
	}
	if err := os.WriteFile(p, []byte("connections: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if created, err := EnsureTemplate(p); err != nil || created || read(t, p) != "connections: []\n" {
		t.Fatalf("second start: %v, %v", created, err)
	}
}

// Valid but unusual files can be edited: empty ones, files with only comments,
// and files without a list of connections.
func TestEditEmptyFiles(t *testing.T) {
	for _, content := range []string{"", "# my notes\n", "connections:\n", "connections: null # none yet\n", "connections: # none yet\n", "connections: [] # none left\n", "connections: [  ] # x\n# end\n", "# a\n\n# b\nconnections: # c\n", "{}\n# end\n", "{}\n", "---\n"} {
		p := writeFile(t, content)
		if _, err := ReadForm(p, "n"); err == nil {
			t.Errorf("%q: ReadForm found a connection", content)
		}
		if err := SaveConnection(p, "", validForm()); err != nil {
			t.Errorf("%q: %v", content, err)
			continue
		}
		cfg, err := Load(p)
		if err != nil || len(cfg.Connections) != 1 || cfg.Connections[0].Name != "n" {
			t.Errorf("%q: saved as %q, %v", content, read(t, p), err)
		}
		for _, l := range strings.Split(content, "\n") {
			if i := strings.Index(l, "#"); i >= 0 && !strings.Contains(read(t, p), l[i:]) {
				t.Errorf("%q: a comment was lost: %q", content, read(t, p))
			}
		}
	}
}
