// Package storage implements object storage operations on top of the S3 API.
// It is UI-agnostic; the Wails layer in package main calls into it.
package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"

	"github.com/cornyk/object-storage-manager/internal/config"
	"github.com/cornyk/object-storage-manager/internal/i18n"
)

// Client is a storage client bound to one configured connection.
type Client struct {
	conn    config.Connection
	api     *s3.Client
	presign *s3.PresignClient
}

// New creates a client for conn.
func New(conn *config.Connection) *Client {
	opts := s3.Options{
		Region:       conn.Region,
		Credentials:  credentials.NewStaticCredentialsProvider(conn.AccessKeyID, conn.SecretAccessKey, conn.SessionToken),
		UsePathStyle: conn.UsePathStyle(),
		// Recent SDK versions add CRC checksums to every request by default, which
		// many S3-compatible services reject. Only send them when an API requires it.
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
		RetryMaxAttempts:           3,
	}
	if conn.Endpoint != "" {
		opts.BaseEndpoint = aws.String(conn.Endpoint)
	}
	api := s3.New(opts)
	return &Client{conn: *conn, api: api, presign: s3.NewPresignClient(api)}
}

// Entry is one row of a directory listing: a folder (common prefix) or an object.
type Entry struct {
	Key          string `json:"key"`
	Name         string `json:"name"`
	IsDir        bool   `json:"isDir"`
	Size         int64  `json:"size"`
	LastModified string `json:"lastModified"`
}

// Page is one page of a directory listing.
type Page struct {
	Prefix    string  `json:"prefix"`
	Entries   []Entry `json:"entries"`
	NextToken string  `json:"nextToken"`
}

// Check verifies that the connection can list objects under prefix in bucket,
// which is what browsing needs. It deliberately does not call ListBuckets:
// keys are often limited to one bucket or one folder.
func (c *Client) Check(ctx context.Context, bucket, prefix string) error {
	_, err := c.api.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
		Bucket: aws.String(bucket), Prefix: aws.String(prefix), Delimiter: aws.String("/"), MaxKeys: aws.Int32(1),
	})
	if err != nil {
		return wrapList(i18n.T("st.check", bucket+"/"+prefix), err)
	}
	return nil
}

// PageSize is the maximum number of entries per listing page.
const PageSize = 1000

// List returns one page of the folders and objects directly under prefix.
func (c *Client) List(ctx context.Context, bucket, prefix, token string) (*Page, error) {
	in := &s3.ListObjectsV2Input{
		Bucket:    aws.String(bucket),
		Prefix:    aws.String(prefix),
		Delimiter: aws.String("/"),
		MaxKeys:   aws.Int32(PageSize),
	}
	if token != "" {
		in.ContinuationToken = aws.String(token)
	}
	resp, err := c.api.ListObjectsV2(ctx, in)
	if err != nil {
		return nil, wrapList(i18n.T("st.list"), err)
	}
	page := &Page{Prefix: prefix, Entries: []Entry{}}
	for _, p := range resp.CommonPrefixes {
		key := aws.ToString(p.Prefix)
		page.Entries = append(page.Entries, Entry{Key: key, Name: relName(prefix, key), IsDir: true})
	}
	for _, o := range resp.Contents {
		key := aws.ToString(o.Key)
		if key == prefix { // the folder marker object of the current folder itself
			continue
		}
		page.Entries = append(page.Entries, Entry{
			Key: key, Name: relName(prefix, key), Size: aws.ToInt64(o.Size), LastModified: fmtTime(o.LastModified),
		})
	}
	if aws.ToBool(resp.IsTruncated) {
		page.NextToken = aws.ToString(resp.NextContinuationToken)
	}
	return page, nil
}

// ListAll recursively lists every object under prefix.
func (c *Client) ListAll(ctx context.Context, bucket, prefix string) ([]Entry, error) {
	var out []Entry
	p := s3.NewListObjectsV2Paginator(c.api, &s3.ListObjectsV2Input{Bucket: aws.String(bucket), Prefix: aws.String(prefix)})
	for p.HasMorePages() {
		resp, err := p.NextPage(ctx)
		if err != nil {
			return nil, wrapList(i18n.T("st.list"), err)
		}
		for _, o := range resp.Contents {
			key := aws.ToString(o.Key)
			out = append(out, Entry{Key: key, Name: baseName(key), Size: aws.ToInt64(o.Size), LastModified: fmtTime(o.LastModified)})
		}
	}
	return out, nil
}

// CreateFolder creates folder name under prefix by writing an empty "name/" marker object.
func (c *Client) CreateFolder(ctx context.Context, bucket, prefix, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || strings.Contains(name, "/") {
		return "", i18n.Errorf("st.badfolder")
	}
	key := prefix + name + "/"
	_, err := c.api.PutObject(ctx, &s3.PutObjectInput{Bucket: aws.String(bucket), Key: aws.String(key), Body: strings.NewReader("")})
	if err != nil {
		return "", wrap(i18n.T("st.mkdir"), err)
	}
	return key, nil
}

// ExpandKeys expands folder keys (ending in "/") into the objects below them.
// Plain keys are returned as is; duplicates are removed.
func (c *Client) ExpandKeys(ctx context.Context, bucket string, keys []string) ([]Entry, error) {
	seen := map[string]bool{}
	var out []Entry
	for _, k := range keys {
		if strings.HasSuffix(k, "/") {
			all, err := c.ListAll(ctx, bucket, k)
			if err != nil {
				return nil, err
			}
			for _, e := range all {
				if !seen[e.Key] {
					seen[e.Key] = true
					out = append(out, e)
				}
			}
			continue
		}
		if !seen[k] {
			seen[k] = true
			out = append(out, Entry{Key: k, Name: baseName(k)})
		}
	}
	return out, nil
}

// deleteConcurrency is the number of parallel DeleteObject calls.
const deleteConcurrency = 8

// Delete deletes keys, recursing into folders. onProgress is called after each
// deleted object with the number deleted so far and the total.
//
// Objects are deleted one by one rather than with DeleteObjects: recent SDK
// versions send a CRC32 checksum with DeleteObjects, while some S3-compatible
// services only accept Content-MD5 there.
func (c *Client) Delete(ctx context.Context, bucket string, keys []string, onProgress func(done, total int)) (int, error) {
	entries, err := c.ExpandKeys(ctx, bucket, keys)
	if err != nil {
		return 0, err
	}
	total := len(entries)
	var (
		mu       sync.Mutex
		done     int
		firstErr error
		wg       sync.WaitGroup
		sem      = make(chan struct{}, deleteConcurrency)
	)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	for _, e := range entries {
		if ctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Add(1)
		go func(key string) {
			defer func() { <-sem; wg.Done() }()
			_, err := c.api.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if firstErr == nil {
					firstErr = wrap(i18n.T("st.delete", key), err)
					cancel()
				}
				return
			}
			done++
			if onProgress != nil {
				onProgress(done, total)
			}
		}(e.Key)
	}
	wg.Wait()
	if firstErr == nil && ctx.Err() != nil {
		firstErr = ctx.Err()
	}
	return done, firstErr
}

// Presign returns a time-limited GET URL for key.
func (c *Client) Presign(ctx context.Context, bucket, key string, expiry time.Duration) (string, error) {
	if expiry <= 0 || expiry > 7*24*time.Hour {
		return "", i18n.Errorf("st.expiry")
	}
	req, err := c.presign.PresignGetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)},
		s3.WithPresignExpires(expiry))
	if err != nil {
		return "", wrap(i18n.T("st.presign"), err)
	}
	return req.URL, nil
}

// ObjectHead is object metadata.
type ObjectHead struct {
	Size         int64  `json:"size"`
	ContentType  string `json:"contentType"`
	LastModified string `json:"lastModified"`
	ETag         string `json:"etag"`
}

// Head returns the metadata of key.
func (c *Client) Head(ctx context.Context, bucket, key string) (*ObjectHead, error) {
	resp, err := c.api.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil {
		return nil, wrap(i18n.T("st.head"), err)
	}
	return &ObjectHead{
		Size: aws.ToInt64(resp.ContentLength), ContentType: aws.ToString(resp.ContentType),
		LastModified: fmtTime(resp.LastModified), ETag: strings.Trim(aws.ToString(resp.ETag), `"`),
	}, nil
}

// ReadHead reads at most limit bytes from the start of key and returns them
// together with the full object size and its content type.
func (c *Client) ReadHead(ctx context.Context, bucket, key string, limit int64) ([]byte, int64, string, error) {
	in := &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)}
	if limit > 0 {
		in.Range = aws.String(fmt.Sprintf("bytes=0-%d", limit-1))
	}
	resp, err := c.api.GetObject(ctx, in)
	if err != nil {
		var ae smithy.APIError
		// A ranged GET on an empty object returns 416; retry without a range.
		if errors.As(err, &ae) && ae.ErrorCode() == "InvalidRange" {
			in.Range = nil
			resp, err = c.api.GetObject(ctx, in)
		}
		if err != nil {
			return nil, 0, "", wrap(i18n.T("st.read"), err)
		}
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, max(limit, 0)+1))
	if err != nil {
		return nil, 0, "", wrap(i18n.T("st.read"), err)
	}
	if limit > 0 && int64(len(data)) > limit {
		data = data[:limit]
	}
	total := aws.ToInt64(resp.ContentLength)
	if cr := aws.ToString(resp.ContentRange); cr != "" {
		if i := strings.LastIndex(cr, "/"); i >= 0 {
			if n, err := strconv.ParseInt(cr[i+1:], 10, 64); err == nil {
				total = n
			}
		}
	}
	return data, total, aws.ToString(resp.ContentType), nil
}

// relName returns the display name of key relative to the listing prefix.
// It also handles keys with empty segments such as "a//b".
func relName(prefix, key string) string {
	name := strings.TrimSuffix(strings.TrimPrefix(key, prefix), "/")
	if name == "" {
		return "(empty)"
	}
	return name
}

func baseName(key string) string {
	return path.Base(strings.TrimSuffix(key, "/"))
}

func fmtTime(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.Local().Format("2006-01-02 15:04:05")
}

// wrap turns an SDK error into a readable message prefixed with msg and,
// where possible, a hint about the likely cause. The original error is kept
// in the chain for errors.Is / errors.As.
func wrap(msg string, err error) error { return wrapAs(msg, err, i18n.T("hint.denied")) }

// wrapList is wrap for listing calls. Keys scoped to one bucket often may read
// and write objects but not list them, so a denied listing names the missing
// permission instead of the generic hint.
func wrapList(msg string, err error) error { return wrapAs(msg, err, i18n.T("hint.nolist")) }

func wrapAs(msg string, err error, deniedHint string) error {
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%s%s: %w", msg, i18n.T("hint.timeout"), err)
	}
	var ae smithy.APIError
	if errors.As(err, &ae) {
		hint := ""
		switch ae.ErrorCode() {
		case "AccessDenied", "Forbidden":
			hint = deniedHint
		case "SignatureDoesNotMatch":
			hint = i18n.T("hint.sig")
		case "InvalidAccessKeyId":
			hint = i18n.T("hint.ak")
		case "NoSuchBucket":
			hint = i18n.T("hint.nobucket")
		case "NoSuchKey", "NotFound":
			hint = i18n.T("hint.nokey")
		}
		return &apiError{msg: fmt.Sprintf("%s: %s %s%s", msg, ae.ErrorCode(), ae.ErrorMessage(), hint), err: err}
	}
	var ne net.Error
	if errors.As(err, &ne) {
		return fmt.Errorf("%s%s: %w", msg, i18n.T("hint.network"), err)
	}
	return fmt.Errorf("%s: %w", msg, err)
}

// apiError keeps the original SDK error in the chain while showing a compact message.
type apiError struct {
	msg string
	err error
}

func (e *apiError) Error() string { return e.msg }
func (e *apiError) Unwrap() error { return e.err }

// isAccessDenied reports whether err is a permission error (403).
func isAccessDenied(err error) bool {
	var ae smithy.APIError
	if errors.As(err, &ae) {
		switch ae.ErrorCode() {
		case "AccessDenied", "Forbidden":
			return true
		}
	}
	return false
}

// isNotFound reports whether err says that the object does not exist (404).
func isNotFound(err error) bool {
	var ae smithy.APIError
	if errors.As(err, &ae) {
		switch ae.ErrorCode() {
		case "NotFound", "NoSuchKey":
			return true
		}
	}
	return false
}
