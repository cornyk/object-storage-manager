package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/cornyk/object-storage-manager/internal/config"
)

// s3App is the app with one connection ("t") to a new bucket of the test
// server that scripts/test.sh starts.
type s3App struct {
	*App
	d      *desktop
	bucket string
	s3     *s3.Client
}

func newS3App(t *testing.T) *s3App {
	t.Helper()
	ep := os.Getenv("OSM_TEST_ENDPOINT")
	if ep == "" {
		t.Skip("OSM_TEST_ENDPOINT not set; skipping integration test")
	}
	ak, sk := os.Getenv("OSM_TEST_AK"), os.Getenv("OSM_TEST_SK")
	e := &s3App{App: NewApp(), d: fakeDesktop(t), bucket: fmt.Sprintf("osm-app-%d", time.Now().UnixNano())}
	inEnglish(t)
	e.s3 = s3.New(s3.Options{Region: "us-east-1", BaseEndpoint: aws.String(ep), UsePathStyle: true,
		Credentials: credentials.NewStaticCredentialsProvider(ak, sk, "")})
	if _, err := e.s3.CreateBucket(context.Background(), &s3.CreateBucketInput{Bucket: &e.bucket}); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, fmt.Sprintf("connections:\n  - {name: t, type: minio, endpoint: %q, bucket: %s, access_key_id: %s, secret_access_key: %s}\n", ep, e.bucket, ak, sk))
	e.startup(context.Background())
	if st := e.LoadConfig(); st.Error != "" || len(st.Connections) != 1 || st.Connections[0].Bucket != e.bucket {
		t.Fatalf("config: %+v", st)
	}
	return e
}

func writeConfig(t *testing.T, yaml string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.EnvConfigPath, p)
	return p
}

func (e *s3App) put(t *testing.T, key, contentType, body string) {
	t.Helper()
	_, err := e.s3.PutObject(context.Background(), &s3.PutObjectInput{Bucket: &e.bucket, Key: &key,
		ContentType: &contentType, Body: strings.NewReader(body)})
	if err != nil {
		t.Fatal(err)
	}
}

func (e *s3App) names(t *testing.T, prefix string) []string {
	t.Helper()
	p, err := e.List("t", e.bucket, prefix, "")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, x := range p.Entries {
		out = append(out, x.Name)
	}
	slices.Sort(out)
	return out
}

// end waits for task id and returns its last event.
func (d *desktop) end(t *testing.T, id string) TaskInfo {
	t.Helper()
	if id == "" {
		t.Fatal("no task was started")
	}
	for range 600 {
		d.mu.Lock()
		for _, ev := range d.events {
			if tk, ok := ev.data.(TaskInfo); ok && ev.name == "task" && tk.ID == id && tk.Status != "running" {
				d.mu.Unlock()
				return tk
			}
		}
		d.mu.Unlock()
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("task %s did not end", id)
	return TaskInfo{}
}

func files(t *testing.T, content map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range content {
		p := filepath.Join(dir, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// Upload (with conflicts), browse, download, link and delete, as the UI does.
func TestIntegrationTransfers(t *testing.T) {
	e := newS3App(t)
	dir := files(t, map[string]string{"up/a.txt": "new a", "up/b.txt": "new b!", "one.txt": "1"})
	up, one := filepath.Join(dir, "up"), filepath.Join(dir, "one.txt")
	e.put(t, "dst/up/a.txt", "text/plain", "old a")

	// Dialogs: one folder, several files, cancelled.
	e.d.path = up
	if ps, err := e.PickPaths(true); err != nil || !slices.Equal(ps, []string{up}) {
		t.Fatalf("folder: %v, %v", ps, err)
	}
	e.d.path = up + "|" + one
	if ps, err := e.PickPaths(false); err != nil || len(ps) != 2 {
		t.Fatalf("files: %v, %v", ps, err)
	}
	e.d.path = ""
	for _, folder := range []bool{true, false} {
		if ps, err := e.PickPaths(folder); err != nil || ps == nil || len(ps) != 0 {
			t.Fatalf("cancelled dialog (folder %v): %v, %v", folder, ps, err)
		}
	}

	paths := []string{up, one}
	check, err := e.CheckUpload("t", e.bucket, "dst/", paths)
	if err != nil || check.Files != 3 || check.Bytes != 12 || check.Incomplete || !slices.Equal(check.Conflicts, []string{"dst/up/a.txt"}) {
		t.Fatalf("CheckUpload = %+v, %v", check, err)
	}
	id, err := e.UploadPaths("t", e.bucket, "dst/", paths, UploadSkip)
	if err != nil {
		t.Fatal(err)
	}
	tk := e.d.end(t, id)
	if tk.Status != "done" || tk.Skipped != 1 || tk.Files != 2 || tk.Total != 7 || tk.Done != 7 || tk.Title != "up and 1 more" {
		t.Fatalf("skip: %+v", tk)
	}
	if r, _ := e.Preview("t", e.bucket, "dst/up/a.txt"); r == nil || r.Text != "old a" {
		t.Fatalf("skipping replaced the object: %+v", r)
	}
	if id, err = e.UploadPaths("t", e.bucket, "dst/", []string{up}, UploadOverwrite); err != nil {
		t.Fatal(err)
	}
	if tk = e.d.end(t, id); tk.Status != "done" || tk.Title != "up" {
		t.Fatalf("overwrite: %+v", tk)
	}
	if r, _ := e.Preview("t", e.bucket, "dst/up/a.txt"); r == nil || r.Text != "new a" {
		t.Fatalf("overwriting did not replace the object: %+v", r)
	}
	if n := e.names(t, "dst/"); !slices.Equal(n, []string{"one.txt", "up"}) {
		t.Fatalf("listing: %v", n)
	}

	for name, bad := range map[string][]string{"nothing": nil, "missing": {filepath.Join(dir, "missing")}, "empty folder": {t.TempDir()}} {
		if _, err := e.CheckUpload("t", e.bucket, "", bad); err == nil {
			t.Errorf("CheckUpload(%s) must fail", name)
		}
		if _, err := e.UploadPaths("t", e.bucket, "", bad, UploadOverwrite); err == nil {
			t.Errorf("UploadPaths(%s) must fail", name)
		}
	}
	if _, err := e.UploadPaths("t", e.bucket, "", paths, "replace"); err == nil {
		t.Error("an unknown mode must be refused")
	}

	// Download: one file, a folder, cancelled, nothing.
	out := t.TempDir()
	e.d.path = filepath.Join(out, "saved.txt")
	if id, err = e.Download("t", e.bucket, []string{"dst/one.txt"}); err != nil {
		t.Fatal(err)
	}
	if tk = e.d.end(t, id); tk.Status != "done" || e.d.offered != "one.txt" {
		t.Fatalf("download: %+v, offered %q", tk, e.d.offered)
	}
	if b, _ := os.ReadFile(e.d.path); string(b) != "1" {
		t.Fatalf("downloaded %q", b)
	}
	e.d.path = out
	if id, err = e.Download("t", e.bucket, []string{"dst/up/", "dst/one.txt"}); err != nil {
		t.Fatal(err)
	}
	if tk = e.d.end(t, id); tk.Status != "done" || tk.Files != 3 || tk.Title != "up and 1 more" {
		t.Fatalf("download folder: %+v", tk)
	}
	if b, _ := os.ReadFile(filepath.Join(out, "up", "b.txt")); string(b) != "new b!" {
		t.Fatalf("downloaded %q", b)
	}
	if _, err = e.Download("t", e.bucket, []string{"none/"}); err == nil {
		t.Error("an empty folder must be reported")
	}
	e.d.path = filepath.Join(out, "x")
	if _, err = e.Download("t", e.bucket, []string{"missing.txt"}); err == nil {
		t.Error("a missing object must be reported")
	}
	e.d.path = ""
	if id, err = e.Download("t", e.bucket, []string{"dst/one.txt"}); id != "" || err != nil {
		t.Errorf("cancelled: %q, %v", id, err)
	}
	if _, err = e.Download("t", e.bucket, nil); err == nil {
		t.Error("nothing selected must be reported")
	}

	// A link, with and without a working clipboard.
	l, err := e.CopyLink("t", e.bucket, "dst/one.txt", 900)
	if err != nil || !l.Copied || e.d.clipboard != l.URL {
		t.Fatalf("CopyLink = %+v, %v", l, err)
	}
	resp, err := http.Get(l.URL)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("the link does not work: %v, %v", resp, err)
	}
	resp.Body.Close()
	e.d.err = errors.New("no clipboard")
	if l, err = e.CopyLink("t", e.bucket, "dst/one.txt", 900); err != nil || l.Copied || l.URL == "" {
		t.Fatalf("without a clipboard: %+v, %v", l, err)
	}
	e.d.err = nil
	if _, err = e.CopyLink("t", e.bucket, "dst/one.txt", 0); err == nil {
		t.Error("an expiry of 0 must be refused")
	}

	if _, err = e.CreateFolder("t", e.bucket, "dst/", "fresh"); err != nil || !slices.Contains(e.names(t, "dst/"), "fresh") {
		t.Fatalf("CreateFolder: %v", err)
	}
	if id, err = e.Delete("t", e.bucket, "", []string{"dst/"}); err != nil {
		t.Fatal(err)
	}
	if tk = e.d.end(t, id); tk.Status != "done" || tk.Done != 4 || tk.Total != 4 {
		t.Fatalf("delete: %+v", tk)
	}
	if left, err := e.s3.ListObjectsV2(context.Background(), &s3.ListObjectsV2Input{Bucket: &e.bucket}); err != nil || len(left.Contents) != 0 {
		t.Fatalf("objects left after the delete: %+v, %v", left, err)
	}
	if _, err = e.Delete("t", e.bucket, "", nil); err == nil {
		t.Error("nothing selected must be reported")
	}
}

func TestIntegrationPreview(t *testing.T) {
	e := newS3App(t)
	e.put(t, "pic.PNG", "", "png-bytes")
	e.put(t, "noext", "image/webp", "webp-bytes")
	e.put(t, "bin.dat", "", "a\x00b")
	e.put(t, "long.log", "", strings.Repeat("x", maxTextPreview+10))
	e.put(t, "huge.jpg", "", strings.Repeat("x", maxImagePreview+1))
	show := func(key string) *PreviewResult {
		t.Helper()
		r, err := e.Preview("t", e.bucket, key)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := show("pic.PNG"); r.Kind != "image" || r.DataURL != "data:image/png;base64,"+base64.StdEncoding.EncodeToString([]byte("png-bytes")) {
		t.Errorf("png: %+v", r)
	}
	if r := show("noext"); r.Kind != "image" || !strings.HasPrefix(r.DataURL, "data:image/webp;") {
		t.Errorf("image by content type: %+v", r)
	}
	if r := show("bin.dat"); r.Kind != "none" || r.Reason == "" || r.Size != 3 {
		t.Errorf("binary: %+v", r)
	}
	if r := show("long.log"); r.Kind != "text" || !r.Truncated || len(r.Text) != maxTextPreview {
		t.Errorf("long text: %s, %v, %d bytes", r.Kind, r.Truncated, len(r.Text))
	}
	if r := show("huge.jpg"); r.Kind != "none" || r.Reason == "" || r.DataURL != "" {
		t.Errorf("huge image: %s, %q", r.Kind, r.Reason)
	}
	if _, err := e.Preview("t", e.bucket, "missing"); err == nil {
		t.Error("a missing object must be reported")
	}
}

// Every call reports an unknown connection instead of failing in some other way.
func TestUnknownConnection(t *testing.T) {
	fakeDesktop(t)
	a := NewApp()
	a.startup(context.Background())
	calls := map[string]func() error{
		"List":         func() error { _, err := a.List("x", "b", "", ""); return err },
		"CreateFolder": func() error { _, err := a.CreateFolder("x", "b", "", "f"); return err },
		"CopyLink":     func() error { _, err := a.CopyLink("x", "b", "k", 900); return err },
		"Preview":      func() error { _, err := a.Preview("x", "b", "k"); return err },
		"CheckUpload":  func() error { _, err := a.CheckUpload("x", "b", "", nil); return err },
		"UploadPaths":  func() error { _, err := a.UploadPaths("x", "b", "", nil, UploadSkip); return err },
		"Download":     func() error { _, err := a.Download("x", "b", []string{"k"}); return err },
		"Delete":       func() error { _, err := a.Delete("x", "b", "", []string{"k"}); return err },
	}
	for _, loaded := range []bool{false, true} {
		if loaded {
			writeConfig(t, "connections: []\n")
			a.LoadConfig()
		}
		for name, call := range calls {
			if call() == nil {
				t.Errorf("%s (config loaded: %v) must fail", name, loaded)
			}
		}
	}
}

// Edit, test and delete connections through the app.
func TestIntegrationConnections(t *testing.T) {
	e := newS3App(t)
	f, err := e.GetConnection("t")
	if err != nil || f.SecretAccessKey != "" || !f.HasSecret {
		t.Fatalf("GetConnection = %+v, %v", f, err)
	}
	f.SecretsFrom = "t"
	if err := e.TestConnection(*f); err != nil {
		t.Fatal(err)
	}
	bad := *f
	bad.Bucket = "no-such-bucket"
	if err := e.TestConnection(bad); err == nil {
		t.Fatal("a missing bucket passed the test")
	}
	f.Name = "renamed"
	st, err := e.SaveConnection("t", *f)
	if err != nil || len(st.Connections) != 1 || st.Connections[0].Name != "renamed" {
		t.Fatalf("rename: %+v, %v", st, err)
	}
	// The stored secret was kept, and the old name is gone.
	if _, err := e.List("renamed", e.bucket, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.List("t", e.bucket, "", ""); err == nil {
		t.Fatal("the old name still works")
	}
	if st, err = e.DeleteConnection("renamed"); err != nil || len(st.Connections) != 0 {
		t.Fatalf("delete: %+v, %v", st, err)
	}
}

// A server that hangs: the task can be cancelled, also while it looks for
// existing objects. A failing one ends the task with an error.
func TestTaskCancelAndError(t *testing.T) {
	d := fakeDesktop(t)
	inEnglish(t)
	var status atomic.Int32 // 0: hang
	stop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s := int(status.Load()); s != 0 {
			w.WriteHeader(s)
			return
		}
		select {
		case <-stop:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(stop)
	writeConfig(t, fmt.Sprintf("connections:\n  - {name: t, type: minio, endpoint: %q, bucket: b, access_key_id: a, secret_access_key: s}\n", srv.URL))
	a := NewApp()
	a.startup(context.Background())
	a.LoadConfig()
	path := filepath.Join(files(t, map[string]string{"a.txt": "a"}), "a.txt")
	for _, mode := range []string{UploadSkip, UploadOverwrite} {
		id, err := a.UploadPaths("t", "b", "", []string{path}, mode)
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
		a.CancelTask(id)
		if tk := d.end(t, id); tk.Status != "cancelled" || tk.Error != "" {
			t.Errorf("%s: %+v", mode, tk)
		}
		a.CancelTask(id) // finished: ignored
	}
	status.Store(http.StatusForbidden)
	for _, mode := range []string{UploadSkip, UploadOverwrite} {
		id, err := a.UploadPaths("t", "b", "", []string{path}, mode)
		if err != nil {
			t.Fatal(err)
		}
		if tk := d.end(t, id); tk.Status != "error" || tk.Error == "" {
			t.Errorf("%s: %+v", mode, tk)
		}
	}
	// Not allowed to look: existing files may be overwritten, and the user is told so.
	if c, err := a.CheckUpload("t", "b", "", []string{path}); err != nil || !c.Incomplete {
		t.Errorf("CheckUpload without permission: %+v, %v", c, err)
	}
	status.Store(http.StatusBadRequest)
	if _, err := a.CheckUpload("t", "b", "", []string{path}); err == nil {
		t.Error("CheckUpload must report the error")
	}
	left := func() int { a.tasksMu.Lock(); defer a.tasksMu.Unlock(); return len(a.tasks) }
	for i := 0; left() > 0; i++ { // removed right after the last event
		if i == 100 {
			t.Fatalf("%d tasks left", left())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Progress events are throttled, the first and the last one are always sent.
func TestProgressThrottled(t *testing.T) {
	d := fakeDesktop(t)
	a := NewApp()
	a.startup(context.Background())
	tk, _ := a.newTask(TaskInfo{Unit: "bytes", Total: 1000})
	for range 1000 {
		a.progress(tk, 1)
	}
	a.finish(tk, nil)
	if n := len(d.events); n < 2 || n > 20 {
		t.Fatalf("%d events", n)
	}
	first, last := d.events[0].data.(TaskInfo), d.events[len(d.events)-1].data.(TaskInfo)
	if first.Status != "running" || last.Status != "done" || last.Done != 1000 {
		t.Fatalf("first %+v, last %+v", first, last)
	}
}
