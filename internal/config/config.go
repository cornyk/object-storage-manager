// Package config locates, loads and validates the local connection config file.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/cornyk/object-storage-manager/internal/i18n"
)

// Supported storage types. All of them are accessed through the S3 API.
const (
	TypeS3    = "s3"
	TypeR2    = "r2"
	TypeOSS   = "oss"
	TypeCOS   = "cos"
	TypeMinIO = "minio"
	TypeOther = "other"
)

// EnvConfigPath overrides the config file location.
const EnvConfigPath = "OSM_CONFIG"

// Config is the top-level structure of the config file.
type Config struct {
	Connections []Connection `yaml:"connections"`
}

// Connection describes one bucket: where it is, how to sign in, and optionally
// the folder to start in. There is deliberately no bucket listing: access keys
// are usually scoped to a single bucket (or a folder in it), so the bucket is
// part of the connection.
type Connection struct {
	Name            string `yaml:"name"`
	Type            string `yaml:"type"`
	Endpoint        string `yaml:"endpoint,omitempty"`
	Region          string `yaml:"region,omitempty"`
	Bucket          string `yaml:"bucket"`
	Prefix          string `yaml:"prefix,omitempty"` // start folder; the app does not navigate above it
	AccessKeyID     string `yaml:"access_key_id"`
	SecretAccessKey string `yaml:"secret_access_key"`
	SessionToken    string `yaml:"session_token,omitempty"`
	PathStyle       *bool  `yaml:"path_style,omitempty"`
}

// Parse decodes and validates config data and fills in per-type defaults.
// Unknown keys are rejected so that typos (e.g. "acess_key_id") are reported
// instead of silently ignored.
func Parse(data []byte) (*Config, error) {
	var cfg Config
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil && !errors.Is(err, io.EOF) {
		return nil, i18n.Errorf("cfg.parse", friendlyYAMLError(err))
	}
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// validate normalizes every connection and checks that names are unique.
func (cfg *Config) validate() error {
	seen := map[string]bool{}
	for i := range cfg.Connections {
		c := &cfg.Connections[i]
		if err := c.Normalize(); err != nil {
			label := c.Name
			if label == "" {
				label = i18n.T("cfg.nth", i+1)
			}
			return fmt.Errorf("%s: %w", label, err)
		}
		if seen[c.Name] {
			return i18n.Errorf("cfg.dup", c.Name)
		}
		seen[c.Name] = true
	}
	return nil
}

// Load reads and parses the config file at path.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(data)
}

// Find returns the connection with the given name.
func (c *Config) Find(name string) (*Connection, error) {
	for i := range c.Connections {
		if c.Connections[i].Name == name {
			return &c.Connections[i], nil
		}
	}
	return nil, i18n.Errorf("cfg.notfound", name)
}

// UsePathStyle reports whether path-style addressing is used.
func (c *Connection) UsePathStyle() bool {
	return c.PathStyle != nil && *c.PathStyle
}

// Normalize trims fields, validates them and applies the defaults of c.Type.
func (c *Connection) Normalize() error {
	c.Name = strings.TrimSpace(c.Name)
	c.Type = strings.ToLower(strings.TrimSpace(c.Type))
	c.Endpoint = strings.TrimRight(strings.TrimSpace(c.Endpoint), "/")
	c.Region = strings.TrimSpace(c.Region)
	c.Bucket = strings.TrimSpace(c.Bucket)
	c.AccessKeyID = strings.TrimSpace(c.AccessKeyID)

	if c.Name == "" {
		return i18n.Errorf("cfg.noname")
	}
	if c.Bucket == "" {
		return i18n.Errorf("cfg.nobucket")
	}
	if strings.ContainsAny(c.Bucket, "/ ") {
		return i18n.Errorf("cfg.badbucket", c.Bucket)
	}
	prefix, err := normalizePrefix(c.Prefix)
	if err != nil {
		return err
	}
	c.Prefix = prefix
	if c.Type == "" {
		c.Type = TypeOther
	}
	if c.AccessKeyID == "" || c.SecretAccessKey == "" {
		return i18n.Errorf("cfg.nokey")
	}
	if c.Endpoint != "" {
		u, err := url.Parse(c.Endpoint)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return i18n.Errorf("cfg.badendpoint", c.Endpoint)
		}
	}

	var defPathStyle bool
	switch c.Type {
	case TypeS3:
		if c.Region == "" {
			c.Region = "us-east-1"
		}
	case TypeR2:
		if c.Endpoint == "" {
			return i18n.Errorf("cfg.needendpoint", "r2", "https://<account_id>.r2.cloudflarestorage.com")
		}
		if c.Region == "" {
			c.Region = "auto"
		}
		defPathStyle = true
	case TypeOSS:
		if c.Endpoint == "" {
			return i18n.Errorf("cfg.needendpoint", "oss", "https://oss-cn-hangzhou.aliyuncs.com")
		}
		if c.Region == "" {
			c.Region = regionFromHost(c.Endpoint, "oss-", ".aliyuncs.com")
		}
		if c.UsePathStyle() {
			return i18n.Errorf("cfg.osspath")
		}
	case TypeCOS:
		if c.Endpoint == "" {
			return i18n.Errorf("cfg.needendpoint", "cos", "https://cos.ap-guangzhou.myqcloud.com")
		}
		if c.Region == "" {
			c.Region = regionFromHost(c.Endpoint, "cos.", ".myqcloud.com")
		}
	case TypeMinIO:
		if c.Endpoint == "" {
			return i18n.Errorf("cfg.needendpoint", "minio", "http://127.0.0.1:9000")
		}
		if c.Region == "" {
			c.Region = "us-east-1"
		}
		defPathStyle = true
	case TypeOther:
		if c.Endpoint == "" {
			return i18n.Errorf("cfg.needendpoint", "other", "https://s3.example.com")
		}
		if c.Region == "" {
			c.Region = "us-east-1"
		}
	default:
		return i18n.Errorf("cfg.badtype", c.Type)
	}
	if c.Region == "" {
		return i18n.Errorf("cfg.noregion")
	}
	if c.PathStyle == nil {
		c.PathStyle = &defPathStyle
	}
	return nil
}

// normalizePrefix turns a start folder such as "/team-a/logs" into the object
// key prefix "team-a/logs/". Empty means the bucket root.
func normalizePrefix(p string) (string, error) {
	p = strings.Trim(strings.TrimSpace(p), "/")
	if p == "" {
		return "", nil
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", i18n.Errorf("cfg.badprefix", p)
		}
	}
	return p + "/", nil
}

var unknownField = regexp.MustCompile(`^line (\d+): field (\S+) not found in type \S+$`)

// friendlyYAMLError rewrites decoder errors that mention Go types, such as
// "line 5: field acess_key_id not found in type config.Connection", into
// "line 5: unknown field acess_key_id".
func friendlyYAMLError(err error) error {
	var te *yaml.TypeError
	if !errors.As(err, &te) {
		return err
	}
	msgs := make([]string, 0, len(te.Errors))
	for _, e := range te.Errors {
		if m := unknownField.FindStringSubmatch(e); m != nil {
			e = i18n.T("cfg.unknownfield", m[1], m[2])
			if m[2] == "buckets" { // the field of versions before 0.1.0
				e += i18n.T("cfg.bucketsrenamed")
			}
		}
		msgs = append(msgs, e)
	}
	return errors.New(strings.Join(msgs, "; "))
}

// regionFromHost extracts "cn-hangzhou" from hosts like oss-cn-hangzhou.aliyuncs.com.
func regionFromHost(endpoint, prefix, suffix string) string {
	u, err := url.Parse(endpoint)
	if err != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if !strings.HasSuffix(host, suffix) {
		return ""
	}
	mid := strings.TrimSuffix(strings.TrimSuffix(host, suffix), "-internal") // intranet endpoints
	if !strings.HasPrefix(mid, prefix) || len(mid) == len(prefix) {
		return ""
	}
	return strings.TrimPrefix(mid, prefix)
}

// DefaultPath returns $OSM_CONFIG, or <user config dir>/osm/config.yaml.
func DefaultPath() (string, error) {
	if p := os.Getenv(EnvConfigPath); p != "" {
		return p, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "osm", "config.yaml"), nil
}

// EnsureTemplate writes a commented template (in the current UI language) when
// path does not exist yet, and reports whether it did so.
func EnsureTemplate(path string) (bool, error) {
	if _, err := os.Stat(path); err == nil {
		return false, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return false, err
	}
	if err := os.WriteFile(path, []byte(TemplateFor(i18n.Current())), 0o600); err != nil {
		return false, err
	}
	return true, nil
}
