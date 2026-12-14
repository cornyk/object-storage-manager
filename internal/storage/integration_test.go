package storage

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/cornyk/object-storage-manager/internal/config"
)

// Integration tests need an S3-compatible service, configured through:
//
//	OSM_TEST_ENDPOINT  e.g. http://127.0.0.1:9000
//	OSM_TEST_TYPE      connection type, default minio
//	OSM_TEST_AK / OSM_TEST_SK
//
// They are skipped when OSM_TEST_ENDPOINT is unset. scripts/test.sh starts a
// local SeaweedFS server and sets these variables.
func testClient(t *testing.T) (*Client, string) {
	t.Helper()
	ep := os.Getenv("OSM_TEST_ENDPOINT")
	if ep == "" {
		t.Skip("OSM_TEST_ENDPOINT not set; skipping integration test")
	}
	typ := os.Getenv("OSM_TEST_TYPE")
	if typ == "" {
		typ = config.TypeMinIO
	}
	cfg, err := config.Parse([]byte(fmt.Sprintf(
		"connections: [{name: t, type: %s, endpoint: %q, bucket: unused, access_key_id: %q, secret_access_key: %q}]",
		typ, ep, os.Getenv("OSM_TEST_AK"), os.Getenv("OSM_TEST_SK"))))
	if err != nil {
		t.Fatal(err)
	}
	c := New(&cfg.Connections[0])
	bucket := fmt.Sprintf("osm-test-%d", time.Now().UnixNano())
	ctx := context.Background()
	if _, err := c.api.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		all, _ := c.ListAll(ctx, bucket, "")
		for _, e := range all {
			c.api.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(e.Key)})
		}
		c.api.DeleteBucket(ctx, &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})
	return c, bucket
}

func put(t *testing.T, c *Client, bucket, key, body string) {
	t.Helper()
	if err := c.Upload(context.Background(), bucket, key, strings.NewReader(body), int64(len(body)), nil); err != nil {
		t.Fatal(err)
	}
}

func TestIntegrationBrowseAndManage(t *testing.T) {
	c, bucket := testClient(t)
	ctx := context.Background()

	// Check: the bucket is reachable, a missing bucket is reported clearly.
	if err := c.Check(ctx, bucket, ""); err != nil {
		t.Fatal(err)
	}
	if err := c.Check(ctx, bucket, "no/such/folder/"); err != nil {
		t.Fatalf("an empty folder is still accessible: %v", err)
	}
	if err := c.Check(ctx, bucket+"-missing", ""); err == nil || !strings.Contains(err.Error(), "NoSuchBucket") {
		t.Fatalf("Check on a missing bucket = %v", err)
	}
	wrongKey := c.conn
	wrongKey.SecretAccessKey = "wrong-secret"
	if err := New(&wrongKey).Check(ctx, bucket, ""); err == nil {
		t.Fatal("Check with a wrong secret key must fail")
	}

	put(t, c, bucket, "root.txt", "hello world")
	put(t, c, bucket, "docs/a.md", "# a")
	put(t, c, bucket, "docs/sub/b.md", "# b")
	key, err := c.CreateFolder(ctx, bucket, "", "empty")
	if err != nil || key != "empty/" {
		t.Fatalf("CreateFolder = %q, %v", key, err)
	}
	if _, err := c.CreateFolder(ctx, bucket, "", "a/b"); err == nil {
		t.Fatal("folder names containing / must be rejected")
	}

	page, err := c.List(ctx, bucket, "", "")
	if err != nil {
		t.Fatal(err)
	}
	got := names(page.Entries)
	if want := "docs/,empty/,root.txt"; got != want {
		t.Fatalf("root listing = %s, want %s", got, want)
	}
	page, _ = c.List(ctx, bucket, "empty/", "")
	if len(page.Entries) != 0 {
		t.Fatalf("an empty folder must not list its own marker: %v", page.Entries)
	}
	page, _ = c.List(ctx, bucket, "docs/", "")
	if got := names(page.Entries); got != "a.md,sub/" {
		t.Fatalf("docs/ = %s", got)
	}

	// Preview: read the head and report the full size.
	data, total, _, err := c.ReadHead(ctx, bucket, "root.txt", 5)
	if err != nil || string(data) != "hello" || total != 11 {
		t.Fatalf("ReadHead = %q, %d, %v", data, total, err)
	}
	put(t, c, bucket, "zero.txt", "")
	data, total, _, err = c.ReadHead(ctx, bucket, "zero.txt", 5)
	if err != nil || len(data) != 0 || total != 0 {
		t.Fatalf("ReadHead(empty) = %q, %d, %v", data, total, err)
	}

	// Pre-signed URLs work without credentials.
	u, err := c.Presign(ctx, bucket, "docs/a.md", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(body) != "# a" {
		t.Fatalf("presign GET = %d %q", resp.StatusCode, body)
	}

	// Delete a folder recursively plus a single file.
	var calls int
	n, err := c.Delete(ctx, bucket, []string{"docs/", "root.txt"}, func(done, total int) { calls++ })
	if err != nil || n != 3 || calls != 3 {
		t.Fatalf("Delete = %d, %v, calls=%d", n, err, calls)
	}
	// Only check that the objects are gone: some implementations (e.g. SeaweedFS)
	// keep empty directories around for a while.
	left, err := c.ListAll(ctx, bucket, "")
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, e := range left {
		keys = append(keys, e.Key)
	}
	sort.Strings(keys)
	if got := strings.Join(keys, ","); got != "empty/,zero.txt" {
		t.Fatalf("objects left after delete = %s", got)
	}
}

func TestIntegrationPagination(t *testing.T) {
	c, bucket := testClient(t)
	ctx := context.Background()
	const n = PageSize + 5
	for i := 0; i < n; i++ {
		if _, err := c.api.PutObject(ctx, &s3.PutObjectInput{Bucket: aws.String(bucket), Key: aws.String(fmt.Sprintf("p/%04d", i)), Body: strings.NewReader("")}); err != nil {
			t.Fatal(err)
		}
	}
	first, err := c.List(ctx, bucket, "p/", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Entries) != PageSize || first.NextToken == "" {
		t.Fatalf("first page: %d entries, token=%q", len(first.Entries), first.NextToken)
	}
	second, err := c.List(ctx, bucket, "p/", first.NextToken)
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Entries) != 5 || second.NextToken != "" {
		t.Fatalf("second page: %d entries, token=%q", len(second.Entries), second.NextToken)
	}
}

func TestIntegrationMultipartTransfer(t *testing.T) {
	c, bucket := testClient(t)
	ctx := context.Background()
	dir := t.TempDir()

	// 20 MiB + 123 bytes: uploaded in 8 MiB parts.
	big := make([]byte, 20<<20+123)
	rand.Read(big)
	src := filepath.Join(dir, "src", "big.bin")
	os.MkdirAll(filepath.Dir(src), 0o755)
	os.WriteFile(src, big, 0o644)
	os.WriteFile(filepath.Join(dir, "src", "small.txt"), []byte("s"), 0o644)

	plan, err := PlanUpload("up/", []string{filepath.Join(dir, "src")})
	if err != nil || len(plan) != 2 {
		t.Fatalf("plan = %v, %v", plan, err)
	}
	var uploaded counter
	for _, f := range plan {
		if err := c.UploadFile(ctx, bucket, f, func(d int64) { uploaded.Add(d) }); err != nil {
			t.Fatal(err)
		}
	}
	if uploaded.Load() != int64(len(big)+1) {
		t.Fatalf("upload progress %d, want %d", uploaded.Load(), len(big)+1)
	}
	withNew := append(plan, LocalFile{Key: "up/src/new.txt"}, LocalFile{Key: "up/other/x.txt"})
	conflicts, complete, err := c.ExistingKeys(ctx, bucket, withNew, 10, 0)
	if err != nil || !complete || strings.Join(conflicts, ",") != "up/src/big.bin,up/src/small.txt" {
		t.Fatalf("ExistingKeys = %v, complete=%v, %v", conflicts, complete, err)
	}
	if conflicts, _, _ := c.ExistingKeys(ctx, bucket, withNew, 1, 0); len(conflicts) != 1 {
		t.Fatalf("limit 1: got %v", conflicts)
	}
	// Folders are inspected in order ("up/other/" before "up/src/"); with a
	// cap of one folder the check must say that it is incomplete.
	if conflicts, complete, err := c.ExistingKeys(ctx, bucket, withNew, 0, 1); err != nil || complete || len(conflicts) != 0 {
		t.Fatalf("maxDirs 1: %v, complete=%v, %v", conflicts, complete, err)
	}
	h, err := c.Head(ctx, bucket, "up/src/big.bin")
	if err != nil || h.Size != int64(len(big)) {
		t.Fatalf("Head = %+v, %v", h, err)
	}
	if !strings.Contains(h.ETag, "-") {
		t.Errorf("large file should use multipart upload, ETag=%s", h.ETag)
	}

	out := filepath.Join(dir, "out")
	os.MkdirAll(out, 0o755)
	os.WriteFile(filepath.Join(out, "small.txt"), []byte("existing"), 0o644)
	items, err := c.PlanDownload(ctx, bucket, []string{"up/src/", "up/src/small.txt"}, out)
	if err != nil {
		t.Fatal(err)
	}
	var dests []string
	for _, it := range items {
		rel, _ := filepath.Rel(out, it.Dest)
		dests = append(dests, filepath.ToSlash(rel))
	}
	sort.Strings(dests)
	if want := "small (1).txt,src/big.bin,src/small.txt"; strings.Join(dests, ",") != want {
		t.Fatalf("download plan = %v, want %s", dests, want)
	}
	var downloaded counter
	for _, it := range items {
		if err := c.DownloadFile(ctx, bucket, it.Key, it.Dest, func(d int64) { downloaded.Add(d) }); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := os.ReadFile(filepath.Join(out, "src", "big.bin"))
	if !bytes.Equal(got, big) {
		t.Fatal("downloaded content differs from the original")
	}
	if b, _ := os.ReadFile(filepath.Join(out, "small.txt")); string(b) != "existing" {
		t.Fatal("an existing local file must not be overwritten")
	}
	if downloaded.Load() != int64(len(big)+2) {
		t.Fatalf("download progress %d, want %d", downloaded.Load(), len(big)+2)
	}
	filepath.WalkDir(out, func(p string, d os.DirEntry, err error) error {
		if strings.HasSuffix(p, partSuffix) {
			t.Errorf("leftover temporary file %s", p)
		}
		return nil
	})

	// A cancelled download leaves neither the target nor a temporary file.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	dest := filepath.Join(out, "cancelled.bin")
	if err := c.DownloadFile(cctx, bucket, "up/src/big.bin", dest, nil); err == nil {
		t.Fatal("a cancelled download must return an error")
	}
	for _, p := range []string{dest, dest + ".osm-part"} {
		if _, err := os.Stat(p); err == nil {
			t.Fatalf("%s must not exist after cancelling", p)
		}
	}
}

// counter is a concurrency-safe byte counter for progress callbacks.
type counter struct{ n atomic.Int64 }

func (c *counter) Add(d int64) int64 { return c.n.Add(d) }
func (c *counter) Load() int64       { return c.n.Load() }

func names(es []Entry) string {
	var out []string
	for _, e := range es {
		n := e.Name
		if e.IsDir {
			n += "/"
		}
		out = append(out, n)
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

// Cancelling a multipart upload half way must abort it on the server; otherwise
// the uploaded parts stay in the bucket (and are billed) without being visible.
func TestIntegrationCancelledUploadIsAborted(t *testing.T) {
	c, bucket := testClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	data := make([]byte, 40<<20)
	var read counter
	err := c.Upload(ctx, bucket, "cancel/big.bin", bytes.NewReader(data), int64(len(data)), func(d int64) {
		if read.Add(d) > 20<<20 {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Upload error = %v, want context.Canceled", err)
	}
	resp, err := c.api.ListMultipartUploads(context.Background(), &s3.ListMultipartUploadsInput{Bucket: aws.String(bucket)})
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range resp.Uploads {
		t.Errorf("multipart upload %s for %s was left behind", aws.ToString(u.UploadId), aws.ToString(u.Key))
	}
}
