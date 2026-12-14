package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseDefaultsByType(t *testing.T) {
	cfg, err := Parse([]byte(`
connections:
  - {name: a, type: s3, bucket: bk, access_key_id: k, secret_access_key: s}
  - {name: b, type: R2, endpoint: "https://acc.r2.cloudflarestorage.com/", bucket: bk, access_key_id: k, secret_access_key: s}
  - {name: c, type: oss, endpoint: "https://oss-cn-hangzhou.aliyuncs.com", bucket: bk, access_key_id: k, secret_access_key: s}
  - {name: d, type: oss, endpoint: "https://oss-cn-beijing-internal.aliyuncs.com", bucket: bk, access_key_id: k, secret_access_key: s}
  - {name: e, type: cos, endpoint: "https://cos.ap-guangzhou.myqcloud.com", bucket: " x-125 ", prefix: "/team/a/", access_key_id: k, secret_access_key: s}
  - {name: f, type: minio, endpoint: "http://127.0.0.1:9000", bucket: bk, access_key_id: k, secret_access_key: s}
  - {name: g, type: minio, endpoint: "http://127.0.0.1:9000", path_style: false, region: eu, bucket: bk, access_key_id: k, secret_access_key: s}
`))
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		region    string
		pathStyle bool
		endpoint  string
	}{
		{"us-east-1", false, ""},
		{"auto", true, "https://acc.r2.cloudflarestorage.com"},
		{"cn-hangzhou", false, "https://oss-cn-hangzhou.aliyuncs.com"},
		{"cn-beijing", false, "https://oss-cn-beijing-internal.aliyuncs.com"},
		{"ap-guangzhou", false, "https://cos.ap-guangzhou.myqcloud.com"},
		{"us-east-1", true, "http://127.0.0.1:9000"},
		{"eu", false, "http://127.0.0.1:9000"},
	}
	for i, w := range want {
		c := cfg.Connections[i]
		if c.Region != w.region || c.UsePathStyle() != w.pathStyle || c.Endpoint != w.endpoint {
			t.Errorf("%s: got region=%q pathStyle=%v endpoint=%q, want %+v", c.Name, c.Region, c.UsePathStyle(), c.Endpoint, w)
		}
	}
	if got := cfg.Connections[1].Type; got != TypeR2 {
		t.Errorf("type should be lower-cased, got %q", got)
	}
	if c := cfg.Connections[4]; c.Bucket != "x-125" || c.Prefix != "team/a/" {
		t.Errorf("bucket should be trimmed and prefix normalized, got %q %q", c.Bucket, c.Prefix)
	}
	if c := cfg.Connections[0]; c.Prefix != "" {
		t.Errorf("no prefix means the bucket root, got %q", c.Prefix)
	}
	if _, err := cfg.Find("c"); err != nil {
		t.Error(err)
	}
	if _, err := cfg.Find("zz"); err == nil {
		t.Error("Find should fail for an unknown connection")
	}
}

func TestParseErrors(t *testing.T) {
	cases := map[string]string{
		"缺少 name":                 `connections: [{type: s3, bucket: bk, access_key_id: k, secret_access_key: s}]`,
		"缺少 access_key":           `connections: [{name: a, type: s3, bucket: b}]`,
		"不支持的 type":               `connections: [{name: a, type: gcs, bucket: bk, access_key_id: k, secret_access_key: s}]`,
		"需要 endpoint":             `connections: [{name: a, type: minio, bucket: bk, access_key_id: k, secret_access_key: s}]`,
		"不支持 path-style":          `connections: [{name: a, type: oss, endpoint: "https://oss-cn-hangzhou.aliyuncs.com", path_style: true, bucket: bk, access_key_id: k, secret_access_key: s}]`,
		"无法从 endpoint":            `connections: [{name: a, type: cos, endpoint: "https://example.com", bucket: bk, access_key_id: k, secret_access_key: s}]`,
		"http(s)://":              `connections: [{name: a, type: minio, endpoint: "127.0.0.1:9000", bucket: bk, access_key_id: k, secret_access_key: s}]`,
		"名称重复":                    "connections:\n  - {name: a, type: s3, bucket: bk, access_key_id: k, secret_access_key: s}\n  - {name: a, type: s3, bucket: bk, access_key_id: k, secret_access_key: s}",
		"格式错误":                    "connections: [",
		"第 1 行：未知字段 acess_key_id": `connections: [{name: a, type: s3, acess_key_id: k, secret_access_key: s}]`,
		"缺少 bucket":               `connections: [{name: a, type: s3, access_key_id: k, secret_access_key: s}]`,
		"不能包含 /":                  `connections: [{name: a, type: s3, bucket: a/b, access_key_id: k, secret_access_key: s}]`,
		"起始目录不合法":                 `connections: [{name: a, type: s3, bucket: b, prefix: "a/../b", access_key_id: k, secret_access_key: s}]`,
		"已改为 bucket":              `connections: [{name: a, type: s3, buckets: [b], access_key_id: k, secret_access_key: s}]`,
	}
	for want, input := range cases {
		_, err := Parse([]byte(input))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want error containing %q, got %v", want, err)
		}
	}
}

func TestTemplateParsesEmpty(t *testing.T) {
	cfg, err := Parse([]byte(Template))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Connections) != 0 {
		t.Fatalf("the template must not define connections, got %d", len(cfg.Connections))
	}
}

func TestTemplateExamplesAreValid(t *testing.T) {
	// Uncommenting every example in the template must yield a valid config.
	var b strings.Builder
	for _, line := range strings.Split(Template, "\n") {
		if strings.HasPrefix(line, "  # ") {
			line = "  " + strings.TrimPrefix(line, "  # ")
		}
		b.WriteString(line + "\n")
	}
	cfg, err := Parse([]byte(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Connections) != 5 {
		t.Fatalf("want 5 examples, got %d", len(cfg.Connections))
	}
}

func TestEnsureTemplateAndPath(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "sub", "config.yaml")
	t.Setenv(EnvConfigPath, p)
	got, err := DefaultPath()
	if err != nil || got != p {
		t.Fatalf("DefaultPath = %q, %v", got, err)
	}
	created, err := EnsureTemplate(p)
	if err != nil || !created {
		t.Fatalf("first EnsureTemplate = %v, %v", created, err)
	}
	if err := os.WriteFile(p, []byte("connections: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	created, err = EnsureTemplate(p)
	if err != nil || created {
		t.Fatalf("second EnsureTemplate = %v, %v", created, err)
	}
	data, _ := os.ReadFile(p)
	if string(data) != "connections: []\n" {
		t.Fatal("an existing config must not be overwritten")
	}
	if _, err := Load(p); err != nil {
		t.Fatal(err)
	}
}

func TestTemplatesAllLanguages(t *testing.T) {
	for _, lang := range []string{"zh-CN", "zh-TW", "en", "fr"} {
		if _, err := Parse([]byte(TemplateFor(lang))); err != nil {
			t.Errorf("%s: %v", lang, err)
		}
	}
	if !strings.Contains(TemplateFor("en"), "Object Storage Manager") || !strings.Contains(TemplateFor("zh-TW"), "物件儲存") {
		t.Error("template language mismatch")
	}
}
