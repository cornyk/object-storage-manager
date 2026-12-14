package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/aws/smithy-go"

	"github.com/cornyk/object-storage-manager/internal/config"
)

func TestPartSizeFor(t *testing.T) {
	cases := []struct {
		size int64
		want int64
	}{
		{0, 8 << 20},
		{100 << 20, 8 << 20},
		{100 << 30, 12 << 20}, // 100 GiB / 9000 ≈ 11.4 MiB → 12 MiB
	}
	for _, c := range cases {
		got := partSizeFor(c.size)
		if got != c.want {
			t.Errorf("partSizeFor(%d) = %d, want %d", c.size, got, c.want)
		}
		if c.size > 0 && (c.size+got-1)/got > 10000 {
			t.Errorf("partSizeFor(%d) needs more than 10000 parts", c.size)
		}
	}
}

func TestSafeJoin(t *testing.T) {
	base := t.TempDir()
	ok := map[string]string{
		"a.txt":       filepath.Join(base, "a.txt"),
		"dir/b.txt":   filepath.Join(base, "dir", "b.txt"),
		"dir//c.txt":  filepath.Join(base, "dir", "c.txt"),
		"dir\\d.txt":  filepath.Join(base, "dir", "d.txt"),
		"x/./y/z.txt": filepath.Join(base, "x", "y", "z.txt"),
		"..hidden":    filepath.Join(base, "..hidden"), // only ".." itself escapes
	}
	for rel, want := range ok {
		got, err := SafeJoin(base, rel)
		if err != nil || got != want {
			t.Errorf("SafeJoin(%q) = %q, %v; want %q", rel, got, err, want)
		}
	}
	bad := []string{"", "/etc/passwd", "../x", "a/../../x", "a/..", "..\\x", "."}
	if runtime.GOOS == "windows" {
		bad = append(bad, `C:\x`, "C:x")
	}
	for _, rel := range bad {
		if got, err := SafeJoin(base, rel); err == nil {
			t.Errorf("SafeJoin(%q) should be rejected, got %q", rel, got)
		}
	}
}

func TestPlanUpload(t *testing.T) {
	dir := t.TempDir()
	mk := func(rel, content string) string {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	single := mk("one.txt", "1")
	mk("photos/a.jpg", "aa")
	mk("photos/sub/b.png", "bbb")
	mk("photos/.DS_Store", "x")

	plan, err := PlanUpload("base/", []string{single, filepath.Join(dir, "photos")})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for _, f := range plan {
		got[f.Key] = f.Size
	}
	want := map[string]int64{"base/one.txt": 1, "base/photos/a.jpg": 2, "base/photos/sub/b.png": 3}
	if len(got) != len(want) {
		t.Fatalf("plan = %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: size %d, want %d (plan %v)", k, got[k], v, got)
		}
	}
}

func TestUniquePath(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	if got := uniquePath(p, map[string]bool{}); got != p {
		t.Fatalf("got %q", got)
	}
	os.WriteFile(p, nil, 0o644)
	used := map[string]bool{filepath.Join(dir, "a (1).txt"): true}
	if got := uniquePath(p, used); got != filepath.Join(dir, "a (2).txt") {
		t.Fatalf("got %q", got)
	}
}

// On case-insensitive file systems, objects whose names differ only in case
// must not be planned into the same local file.
func TestUniquePathCaseInsensitive(t *testing.T) {
	old := caseInsensitiveFS
	t.Cleanup(func() { caseInsensitiveFS = old })
	dir := t.TempDir()
	used := map[string]bool{}
	for _, insensitive := range []bool{true, false} {
		caseInsensitiveFS = insensitive
		clear(used)
		a := uniquePath(filepath.Join(dir, "A.txt"), used)
		used[planKey(a)] = true
		b := uniquePath(filepath.Join(dir, "a.txt"), used)
		want := filepath.Join(dir, "a.txt")
		if insensitive {
			want = filepath.Join(dir, "a (1).txt")
		}
		if b != want {
			t.Errorf("caseInsensitive=%v: got %q, want %q", insensitive, b, want)
		}
	}
}

// A folder given as a symlink is uploaded through its target under its own name.
func TestPlanUploadSymlinkedFolder(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "real", "sub"), 0o755)
	os.WriteFile(filepath.Join(dir, "real", "sub", "f.txt"), []byte("x"), 0o644)
	link := filepath.Join(dir, "linked")
	if err := os.Symlink(filepath.Join(dir, "real"), link); err != nil {
		t.Skip("symlinks not available:", err)
	}
	plan, err := PlanUpload("p/", []string{link})
	if err != nil || len(plan) != 1 || plan[0].Key != "p/linked/sub/f.txt" {
		t.Fatalf("plan = %+v, %v", plan, err)
	}
}

func TestBaseName(t *testing.T) {
	cases := map[string]string{"a/b/c.txt": "c.txt", "a/b/": "b", "x": "x", "dir/": "dir"}
	keys := make([]string, 0, len(cases))
	for k := range cases {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if got := baseName(k); got != cases[k] {
			t.Errorf("baseName(%q) = %q, want %q", k, got, cases[k])
		}
	}
}

func TestSanitizeWindowsAndRelName(t *testing.T) {
	cases := map[string]string{"a:b/c?.txt": "a_b/c_.txt", "dir./x ": "dir/x", "ok/name.txt": "ok/name.txt", "...": "_", `q"<>|*`: "q_____",
		"NUL": "_NUL", "logs/con.txt": "logs/_con.txt", "Com1.log": "_Com1.log", "LPT²": "_LPT²", "aux .txt": "_aux .txt",
		"console.txt": "console.txt", "com10.txt": "com10.txt", "nul/x": "_nul/x"}
	for in, want := range cases {
		if got := sanitizeWindows(in); got != want {
			t.Errorf("sanitizeWindows(%q) = %q, want %q", in, got, want)
		}
	}
	if got := relName("a/", "a//"); got != "(empty)" {
		t.Errorf("relName = %q", got)
	}
	if got := relName("a//", "a//b"); got != "b" {
		t.Errorf("relName = %q", got)
	}
	if got := relName("", "dir/"); got != "dir" {
		t.Errorf("relName = %q", got)
	}
}

func TestWrapErrors(t *testing.T) {
	if err := wrap("x", context.Canceled); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: %v", err)
	}
	denied := &smithy.GenericAPIError{Code: "AccessDenied", Message: "no"}
	err := wrap("list", denied)
	var ae smithy.APIError
	if !errors.As(err, &ae) || ae.ErrorCode() != "AccessDenied" || !strings.Contains(err.Error(), "AccessDenied") {
		t.Errorf("denied: the API error must stay in the chain and the message: %v", err)
	}
	netErr := &net.OpError{Op: "dial", Err: errors.New("connection refused")}
	if err := wrap("list", netErr); !errors.As(err, new(net.Error)) {
		t.Errorf("network error should stay in the chain: %v", err)
	}
}

func TestParentPrefix(t *testing.T) {
	cases := map[string]string{"a/b/c.txt": "a/b/", "a/b/": "a/", "x": "", "dir/": "", "a//": "a/", "a//b": "a//"}
	for in, want := range cases {
		if got := parentPrefix(in); got != want {
			t.Errorf("parentPrefix(%q) = %q, want %q", in, got, want)
		}
	}
}

// awsLikeNoList serves a bucket the way AWS treats a key without s3:ListBucket:
// listing is denied and HEAD on a missing object answers 403, not 404.
func awsLikeNoList(t *testing.T, existing map[string]string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Query().Get("list-type") == "2" {
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, `<?xml version="1.0"?><Error><Code>AccessDenied</Code><Message>Access Denied</Message></Error>`)
			return
		}
		key := strings.TrimPrefix(r.URL.Path, "/b/")
		body, ok := existing[key]
		if r.Method == http.MethodHead && ok {
			w.Header().Set("Content-Length", strconv.Itoa(len(body)))
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(srv.Close)
	cfg, err := config.Parse([]byte(fmt.Sprintf(
		"connections: [{name: t, type: minio, endpoint: %q, bucket: b, access_key_id: k, secret_access_key: s}]", srv.URL)))
	if err != nil {
		t.Fatal(err)
	}
	return New(&cfg.Connections[0])
}

func TestExistingKeysWithoutListPermission(t *testing.T) {
	c := awsLikeNoList(t, map[string]string{"up/a.txt": "aaa"})
	plan := []LocalFile{{Key: "up/a.txt"}, {Key: "up/new.txt"}, {Key: "up/sub/x.txt"}}
	keys, complete, err := c.ExistingKeys(context.Background(), "b", plan, 0, 0)
	if err != nil {
		t.Fatalf("a denied listing must fall back to HEAD: %v", err)
	}
	if strings.Join(keys, ",") != "up/a.txt" {
		t.Errorf("existing = %v", keys)
	}
	if complete {
		t.Error("403 on HEAD cannot be told from a missing object; the check must report itself incomplete")
	}
	sizes, err := c.objectSizes(context.Background(), "b", []string{"up/a.txt"})
	if err != nil || sizes["up/a.txt"] != 3 {
		t.Errorf("objectSizes without list permission = %v, %v", sizes, err)
	}
	if _, err := c.List(context.Background(), "b", "", ""); err == nil || !strings.Contains(err.Error(), "s3:ListBucket") {
		t.Errorf("a denied listing must name the missing permission: %v", err)
	}
}
