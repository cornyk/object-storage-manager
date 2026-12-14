package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writeFile(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var minioForm = Form{
	Name: "Local", Type: "minio", Endpoint: " http://127.0.0.1:9000 ", Bucket: " media ", Prefix: "/team-a/",
	AccessKeyID: "ak", SecretAccessKey: "s3cr:et #1",
}

// Adding a connection to a fresh template keeps the explanatory comments and
// yields a config that loads with the new connection.
func TestSaveConnectionIntoTemplate(t *testing.T) {
	p := writeFile(t, TemplateFor("zh-CN"))
	if err := SaveConnection(p, "", minioForm); err != nil {
		t.Fatal(err)
	}
	out := read(t, p)
	for _, want := range []string{"# 对象存储管理器配置文件", "# 字段说明：", "access_key_id      AccessKey ID"} {
		if !strings.Contains(out, want) {
			t.Errorf("comment %q lost:\n%s", want, out)
		}
	}
	cfg, err := Load(p)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	c := cfg.Connections[0]
	if len(cfg.Connections) != 1 || c.Name != "Local" || c.Bucket != "media" || c.Prefix != "team-a/" ||
		c.Endpoint != "http://127.0.0.1:9000" || c.SecretAccessKey != "s3cr:et #1" {
		t.Fatalf("loaded %+v\n%s", cfg.Connections, out)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
			t.Errorf("mode %v, want 0600", fi.Mode().Perm())
		}
	}
}

// Editing one entry leaves the others (and their comments) alone, keeps the
// stored secret when the form leaves it empty, and supports renaming.
func TestSaveConnectionEditAndRename(t *testing.T) {
	p := writeFile(t, `# my notes
connections:
  # production, do not touch
  - {name: prod, type: s3, bucket: p, access_key_id: k1, secret_access_key: "keep-me"}
  - name: dev   # the dev box
    type: minio
    endpoint: http://dev:9000
    bucket: d
    access_key_id: k2
    secret_access_key: old
    session_token: tok
`)
	f, err := ReadForm(p, "dev")
	if err != nil {
		t.Fatal(err)
	}
	if f.SecretAccessKey != "" || !f.HasSecret || !f.HasToken || f.Endpoint != "http://dev:9000" {
		t.Fatalf("ReadForm must not return secrets: %+v", f)
	}
	f.Name, f.Bucket, f.SecretsFrom = "staging", "s", "dev"
	if err := SaveConnection(p, "dev", *f); err != nil {
		t.Fatal(err)
	}
	out := read(t, p)
	cfg, err := Load(p)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(cfg.Connections) != 2 {
		t.Fatalf("connections: %+v", cfg.Connections)
	}
	prod, stg := cfg.Connections[0], cfg.Connections[1]
	if prod.Name != "prod" || prod.SecretAccessKey != "keep-me" {
		t.Errorf("untouched entry changed: %+v", prod)
	}
	if stg.Name != "staging" || stg.Bucket != "s" || stg.SecretAccessKey != "old" || stg.SessionToken != "tok" {
		t.Errorf("edited entry: %+v", stg)
	}
	for _, want := range []string{"# my notes", "# production, do not touch"} {
		if !strings.Contains(out, want) {
			t.Errorf("comment %q lost:\n%s", want, out)
		}
	}
	if _, err := ReadForm(p, "dev"); err == nil {
		t.Error("the old name must be gone after renaming")
	}
}

func TestSaveConnectionRejects(t *testing.T) {
	base := "connections:\n  - {name: a, type: s3, bucket: b, access_key_id: k, secret_access_key: s}\n"
	cases := map[string]struct {
		file, old string
		form      Form
	}{
		"名称重复":                 {base, "", Form{Name: "a", Type: "s3", Bucket: "x", AccessKeyID: "k", SecretAccessKey: "s"}},
		"缺少 bucket":            {base, "", Form{Name: "n", Type: "s3", AccessKeyID: "k", SecretAccessKey: "s"}},
		"缺少 secret_access_key": {base, "", Form{Name: "n", Type: "s3", Bucket: "x", AccessKeyID: "k"}},
		"需要 endpoint":          {base, "", Form{Name: "n", Type: "minio", Bucket: "x", AccessKeyID: "k", SecretAccessKey: "s"}},
		"连接不存在":                {base, "zz", Form{Name: "n", Type: "s3", Bucket: "x", AccessKeyID: "k", SecretAccessKey: "s"}},
		"请先在文本编辑器中修正":          {"connections: [", "", minioForm},
		"未知字段 acess":           {"connections: [{name: a, acess: 1}]", "", minioForm},
	}
	for want, tc := range cases {
		p := writeFile(t, tc.file)
		err := SaveConnection(p, tc.old, tc.form)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want error containing %q, got %v", want, err)
		}
		if got := read(t, p); got != tc.file {
			t.Errorf("%s: a rejected save must not change the file:\n%s", want, got)
		}
	}
}

func TestDeleteConnectionAndMissingFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "new", "config.yaml") // does not exist yet
	if err := SaveConnection(p, "", minioForm); err != nil {
		t.Fatal(err)
	}
	second := minioForm
	second.Name = "Other"
	if err := SaveConnection(p, "", second); err != nil {
		t.Fatal(err)
	}
	if err := DeleteConnection(p, "Local"); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(p)
	if err != nil || len(cfg.Connections) != 1 || cfg.Connections[0].Name != "Other" {
		t.Fatalf("after delete: %+v, %v", cfg, err)
	}
	if err := DeleteConnection(p, "Local"); err == nil {
		t.Error("deleting a missing connection must fail")
	}
	entries, _ := os.ReadDir(filepath.Dir(p))
	if len(entries) != 1 {
		t.Errorf("temporary files left behind: %v", entries)
	}
}

// Resolve fills in the stored secret, so "Test" works while editing without
// retyping the key, and applies the type defaults.
func TestResolve(t *testing.T) {
	p := writeFile(t, "connections:\n  - {name: a, type: r2, endpoint: \"https://x.r2.cloudflarestorage.com\", bucket: b, access_key_id: k, secret_access_key: stored}\n")
	f, err := ReadForm(p, "a")
	if err != nil {
		t.Fatal(err)
	}
	f.SecretsFrom = "a"
	c, err := Resolve(p, *f)
	if err != nil || c.SecretAccessKey != "stored" || c.Region != "auto" || !c.UsePathStyle() {
		t.Fatalf("Resolve = %+v, %v", c, err)
	}
	f.SecretAccessKey = "typed"
	if c, _ := Resolve(p, *f); c.SecretAccessKey != "typed" {
		t.Fatalf("a typed secret wins, got %q", c.SecretAccessKey)
	}
}

// Duplicating copies the stored secrets of the source without the UI ever
// seeing them; the source stays as it was.
func TestDuplicateConnection(t *testing.T) {
	p := writeFile(t, "connections:\n  - {name: a, type: s3, bucket: b, access_key_id: k, secret_access_key: stored, session_token: tok}\n")
	f, err := ReadForm(p, "a")
	if err != nil {
		t.Fatal(err)
	}
	f.Name, f.Bucket, f.SecretsFrom = "a copy", "other", "a"
	if err := SaveConnection(p, "", *f); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(p)
	if err != nil || len(cfg.Connections) != 2 {
		t.Fatalf("%+v, %v", cfg, err)
	}
	if c := cfg.Connections[1]; c.Name != "a copy" || c.Bucket != "other" || c.SecretAccessKey != "stored" || c.SessionToken != "tok" {
		t.Fatalf("copy = %+v", c)
	}
	f.SecretsFrom = "missing"
	f.Name = "x"
	if err := SaveConnection(p, "", *f); err == nil {
		t.Fatal("secrets from an unknown connection must fail")
	}
}

// A hand-written flow-style list ("connections: [{...}]") stays valid when the
// app appends an entry; the existing entry keeps its values.
func TestSaveConnectionIntoFlowStyleList(t *testing.T) {
	p := writeFile(t, "connections: [{name: a, type: s3, bucket: b, access_key_id: k, secret_access_key: s}]\n")
	if err := SaveConnection(p, "", minioForm); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(p)
	if err != nil {
		t.Fatalf("%v\n%s", err, read(t, p))
	}
	if len(cfg.Connections) != 2 || cfg.Connections[0].SecretAccessKey != "s" || cfg.Connections[1].Name != "Local" {
		t.Fatalf("connections = %+v\n%s", cfg.Connections, read(t, p))
	}
}
