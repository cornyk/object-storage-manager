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
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"

	"github.com/cornyk/object-storage-manager/internal/config"
)

// Access keys are usually scoped to a single bucket: object read/write, and
// often (but not always) listing objects, never listing buckets. These tests
// run every operation the app uses with such restricted keys (see
// scripts/lib-s3.sh for the identities).

func permClients(t *testing.T) (admin, rw, noList *Client, bucket string) {
	t.Helper()
	bucket = os.Getenv("OSM_TEST_PERM_BUCKET")
	if os.Getenv("OSM_TEST_ENDPOINT") == "" || bucket == "" {
		t.Skip("restricted test identities not configured; skipping")
	}
	mk := func(ak, sk string) *Client {
		cfg, err := config.Parse([]byte(fmt.Sprintf(
			"connections: [{name: t, type: minio, endpoint: %q, bucket: %q, access_key_id: %q, secret_access_key: %q}]",
			os.Getenv("OSM_TEST_ENDPOINT"), bucket, ak, sk)))
		if err != nil {
			t.Fatal(err)
		}
		return New(&cfg.Connections[0])
	}
	admin = mk(os.Getenv("OSM_TEST_AK"), os.Getenv("OSM_TEST_SK"))
	rw = mk(os.Getenv("OSM_TEST_RW_AK"), os.Getenv("OSM_TEST_RW_SK"))
	noList = mk(os.Getenv("OSM_TEST_NOLIST_AK"), os.Getenv("OSM_TEST_NOLIST_SK"))
	ctx := context.Background()
	if _, err := admin.api.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		var ae smithy.APIError
		if !errors.As(err, &ae) || (ae.ErrorCode() != "BucketAlreadyOwnedByYou" && ae.ErrorCode() != "BucketAlreadyExists") {
			t.Fatal(err)
		}
	}
	clean := func() {
		all, _ := admin.ListAll(ctx, bucket, "")
		for _, e := range all {
			admin.api.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(e.Key)})
		}
	}
	clean()
	t.Cleanup(clean)
	return admin, rw, noList, bucket
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	rand.Read(b)
	return b
}

func httpGet(t *testing.T, url string) (int, []byte) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, body
}

// Read, write and list on one bucket: everything the app does must work, and
// nothing may need bucket-level permissions such as ListBuckets.
func TestIntegrationSingleBucketReadWrite(t *testing.T) {
	admin, rw, _, bucket := permClients(t)
	ctx := context.Background()

	// The key really is limited: it cannot list buckets or touch other buckets.
	if _, err := rw.api.ListBuckets(ctx, &s3.ListBucketsInput{}); err == nil {
		t.Log("note: this S3 server lets the restricted key call ListBuckets; the app does not use it anyway")
	}
	other := bucket + "-other"
	admin.api.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(other)})
	t.Cleanup(func() { admin.api.DeleteBucket(ctx, &s3.DeleteBucketInput{Bucket: aws.String(other)}) })
	if err := rw.Check(ctx, other, ""); err == nil {
		t.Fatal("test setup: the restricted key must not reach other buckets")
	}

	if err := rw.Check(ctx, bucket, ""); err != nil {
		t.Fatalf("Check: %v", err)
	}
	dir := t.TempDir()
	big := randomBytes(20<<20 + 7) // multipart
	os.MkdirAll(filepath.Join(dir, "src", "sub"), 0o755)
	os.WriteFile(filepath.Join(dir, "src", "big.bin"), big, 0o644)
	os.WriteFile(filepath.Join(dir, "src", "sub", "a.txt"), []byte("hello"), 0o644)
	plan, err := PlanUpload("", []string{filepath.Join(dir, "src")})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range plan {
		if err := rw.UploadFile(ctx, bucket, f, nil); err != nil {
			t.Fatalf("upload %s: %v", f.Key, err)
		}
	}
	if _, err := rw.CreateFolder(ctx, bucket, "src/", "empty"); err != nil {
		t.Fatalf("CreateFolder: %v", err)
	}
	page, err := rw.List(ctx, bucket, "src/", "")
	if err != nil || names(page.Entries) != "big.bin,empty/,sub/" {
		t.Fatalf("List = %v, %v", page, err)
	}
	if keys, complete, err := rw.ExistingKeys(ctx, bucket, plan, 0, 0); err != nil || !complete || len(keys) != 2 {
		t.Fatalf("ExistingKeys = %v, %v, %v", keys, complete, err)
	}
	if err := rw.Check(ctx, bucket, "src/sub/"); err != nil {
		t.Fatalf("Check with a start folder: %v", err)
	}

	data, size, _, err := rw.ReadHead(ctx, bucket, "src/sub/a.txt", 1024)
	if err != nil || string(data) != "hello" || size != 5 {
		t.Fatalf("ReadHead = %q, %d, %v", data, size, err)
	}
	out := t.TempDir()
	items, err := rw.PlanDownload(ctx, bucket, []string{"src/"}, out)
	if err != nil || len(items) != 2 {
		t.Fatalf("PlanDownload = %v, %v", items, err)
	}
	for _, it := range items {
		if err := rw.DownloadFile(ctx, bucket, it.Key, it.Dest, nil); err != nil {
			t.Fatalf("download %s: %v", it.Key, err)
		}
	}
	if got, _ := os.ReadFile(filepath.Join(out, "src", "big.bin")); !bytes.Equal(got, big) {
		t.Fatal("downloaded content differs")
	}
	url, err := rw.Presign(ctx, bucket, "src/sub/a.txt", 3600e9)
	if err != nil {
		t.Fatal(err)
	}
	if code, body := httpGet(t, url); code != 200 || string(body) != "hello" {
		t.Fatalf("pre-signed link: %d %q", code, body)
	}
	if n, err := rw.Delete(ctx, bucket, []string{"src/"}, nil); err != nil || n != 3 {
		t.Fatalf("Delete = %d, %v", n, err)
	}
	if left, _ := admin.ListAll(ctx, bucket, ""); len(left) != 0 {
		t.Fatalf("left after delete: %v", left)
	}
}

// Read and write without list: browsing cannot work, and the error must say
// which permission is missing. Working with known objects must still work,
// including uploads (whose overwrite check normally lists folders).
func TestIntegrationSingleBucketWithoutList(t *testing.T) {
	admin, _, noList, bucket := permClients(t)
	ctx := context.Background()

	for name, err := range map[string]error{
		"Check": noList.Check(ctx, bucket, ""),
		"List":  func() error { _, err := noList.List(ctx, bucket, "", ""); return err }(),
	} {
		if err == nil || !strings.Contains(err.Error(), "ListObjects") {
			t.Errorf("%s without list permission: want a hint naming the list permission, got %v", name, err)
		}
	}

	put(t, admin, bucket, "docs/existing.txt", "old")
	plan := []LocalFile{{Key: "docs/existing.txt"}, {Key: "docs/new.txt"}}
	keys, complete, err := noList.ExistingKeys(ctx, bucket, plan, 0, 0)
	if err != nil {
		t.Fatalf("ExistingKeys must fall back to HEAD instead of failing: %v", err)
	}
	// SeaweedFS answers 404 for missing objects, so the answer is exact here.
	if strings.Join(keys, ",") != "docs/existing.txt" || !complete {
		t.Fatalf("ExistingKeys = %v (complete=%v)", keys, complete)
	}

	if err := noList.Upload(ctx, bucket, "docs/new.txt", strings.NewReader("new"), 3, nil); err != nil {
		t.Fatalf("Upload: %v", err)
	}
	big := randomBytes(9 << 20)
	if err := noList.Upload(ctx, bucket, "docs/big.bin", bytes.NewReader(big), int64(len(big)), nil); err != nil {
		t.Fatalf("multipart Upload: %v", err)
	}
	if h, err := noList.Head(ctx, bucket, "docs/new.txt"); err != nil || h.Size != 3 {
		t.Fatalf("Head = %+v, %v", h, err)
	}
	out := t.TempDir()
	items, err := noList.PlanDownload(ctx, bucket, []string{"docs/new.txt", "docs/big.bin"}, out)
	if err != nil || len(items) != 2 {
		t.Fatalf("PlanDownload of files must not need listing: %v, %v", items, err)
	}
	for _, it := range items {
		if err := noList.DownloadFile(ctx, bucket, it.Key, it.Dest, nil); err != nil {
			t.Fatalf("download %s: %v", it.Key, err)
		}
	}
	if got, _ := os.ReadFile(filepath.Join(out, "big.bin")); !bytes.Equal(got, big) {
		t.Fatal("downloaded content differs")
	}
	url, err := noList.Presign(ctx, bucket, "docs/new.txt", 3600e9)
	if err != nil {
		t.Fatal(err)
	}
	if code, body := httpGet(t, url); code != 200 || string(body) != "new" {
		t.Fatalf("pre-signed link: %d %q", code, body)
	}
	if n, err := noList.Delete(ctx, bucket, []string{"docs/new.txt"}, nil); err != nil || n != 1 {
		t.Fatalf("Delete of a file must not need listing: %d, %v", n, err)
	}
}
