package storage

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cornyk/object-storage-manager/internal/config"
)

// fakeS3 answers with handle; nothing is retried for long.
func fakeS3(t *testing.T, handle http.HandlerFunc) *Client {
	t.Helper()
	s := httptest.NewServer(handle)
	t.Cleanup(s.Close)
	cfg, err := config.Parse([]byte(fmt.Sprintf(
		"connections: [{name: t, type: minio, endpoint: %q, bucket: b, access_key_id: a, secret_access_key: s}]", s.URL)))
	if err != nil {
		t.Fatal(err)
	}
	return New(&cfg.Connections[0])
}

func denied(w http.ResponseWriter) {
	w.WriteHeader(http.StatusForbidden)
	fmt.Fprint(w, "<Error><Code>AccessDenied</Code><Message>no</Message></Error>")
}

// A failed download leaves neither a partial file nor a damaged old one.
func TestDownloadFailures(t *testing.T) {
	ctx := context.Background()
	c := fakeS3(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/ok") {
			w.Header().Set("Content-Range", "bytes 0-3/4")
			w.WriteHeader(http.StatusPartialContent)
			fmt.Fprint(w, "data")
			return
		}
		denied(w)
	})
	dir := t.TempDir()
	dest := filepath.Join(dir, "sub", "f")
	if err := c.DownloadFile(ctx, "b", "ok", dest, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.DownloadFile(ctx, "b", "secret", dest, nil); err == nil || !strings.Contains(err.Error(), "secret") {
		t.Errorf("the error must name the object: %v", err)
	}
	if b, _ := os.ReadFile(dest); string(b) != "data" {
		t.Errorf("the old file is now %q", b)
	}
	folder := filepath.Join(dir, "folder")
	if err := os.MkdirAll(filepath.Join(folder, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string]string{
		"below a file":     filepath.Join(dest, "x"),
		"a folder already": folder,
	} {
		if err := c.DownloadFile(ctx, "b", "ok", bad, nil); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "g"+partSuffix), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := c.DownloadFile(ctx, "b", "ok", filepath.Join(dir, "g"), nil); err == nil {
		t.Error("the temporary file cannot be created: want an error")
	}
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, partSuffix) {
			t.Errorf("partial file left: %s", p)
		}
		return nil
	})
}

// Delete stops at the first failure and says which object it was.
func TestDeleteFailure(t *testing.T) {
	c := fakeS3(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete && !strings.HasSuffix(r.URL.Path, "/locked") {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		denied(w)
	})
	n, err := c.Delete(context.Background(), "b", []string{"locked"}, nil)
	if err == nil || n != 0 || !strings.Contains(err.Error(), "locked") {
		t.Fatalf("Delete = %d, %v", n, err)
	}
	calls := 0
	if n, err = c.Delete(context.Background(), "b", []string{"a", "c"}, func(done, total int) {
		calls++
		if done != calls || total != 2 {
			t.Errorf("progress %d/%d", done, total)
		}
	}); err != nil || n != 2 || calls != 2 {
		t.Fatalf("Delete = %d, %v, %d calls", n, err, calls)
	}
	if _, err = c.Delete(context.Background(), "b", []string{"folder/"}, nil); err == nil {
		t.Fatal("a folder that cannot be listed must not count as deleted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if n, err := c.Delete(ctx, "b", []string{"a"}, nil); n != 0 {
		t.Fatalf("cancelled: %d, %v", n, err)
	}
}

func TestUploadMissingFile(t *testing.T) {
	c := fakeS3(t, func(w http.ResponseWriter, r *http.Request) { t.Errorf("unexpected %s", r.Method) })
	if err := c.UploadFile(context.Background(), "b", LocalFile{Path: filepath.Join(t.TempDir(), "gone"), Key: "k"}, nil); err == nil {
		t.Fatal("want an error")
	}
}
