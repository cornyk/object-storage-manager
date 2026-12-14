package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"os"
	"path"
	"path/filepath"
	goruntime "runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/s3/manager"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/cornyk/object-storage-manager/internal/i18n"
)

// Progress is called with the number of bytes transferred since the last call.
type Progress func(delta int64)

// LocalFile is a local file and the object key it will be uploaded to.
type LocalFile struct {
	Path string
	Key  string
	Size int64
}

// PlanUpload expands local files and folders into an upload plan under prefix.
// Folders keep their own name and relative structure; symlinks inside folders
// and OS metadata files (.DS_Store, Thumbs.db, desktop.ini) are skipped.
func PlanUpload(prefix string, paths []string) ([]LocalFile, error) {
	var out []LocalFile
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			out = append(out, LocalFile{Path: p, Key: prefix + filepath.Base(p), Size: info.Size()})
			continue
		}
		// A symlinked folder is walked through its target but keeps its own name.
		walkRoot := p
		if real, err := filepath.EvalSymlinks(p); err == nil {
			walkRoot = real
		}
		name := filepath.Base(filepath.Clean(p))
		err = filepath.WalkDir(walkRoot, func(fp string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !d.Type().IsRegular() || isJunkFile(d.Name()) {
				return nil
			}
			rel, err := filepath.Rel(walkRoot, fp)
			if err != nil {
				return err
			}
			rel = filepath.Join(name, rel)
			fi, err := d.Info()
			if err != nil {
				return err
			}
			out = append(out, LocalFile{Path: fp, Key: prefix + filepath.ToSlash(rel), Size: fi.Size()})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func isJunkFile(name string) bool {
	return name == ".DS_Store" || name == "Thumbs.db" || name == "desktop.ini"
}

// Multipart settings. S3 allows at most 10,000 parts of at least 5 MiB each;
// we stay below 9,000 parts to leave headroom.
const (
	minPartSize     = 8 << 20
	maxParts        = 9000
	partConcurrency = 4
	mib             = 1 << 20
)

// partSizeFor returns a part size that keeps an upload of size bytes under maxParts.
func partSizeFor(size int64) int64 {
	ps := int64(minPartSize)
	if need := (size + maxParts - 1) / maxParts; need > ps {
		ps = (need + mib - 1) / mib * mib // round up to a whole MiB
	}
	return ps
}

// UploadFile uploads one local file; large files use multipart upload.
func (c *Client) UploadFile(ctx context.Context, bucket string, f LocalFile, progress Progress) error {
	fh, err := os.Open(f.Path)
	if err != nil {
		return err
	}
	defer fh.Close()
	return c.Upload(ctx, bucket, f.Key, fh, f.Size, progress)
}

// Upload uploads size bytes from r to key. The content type is derived from
// the key's extension. Failed or cancelled multipart uploads are aborted
// (see abortUpload).
//
// r is wrapped to report progress, which hides io.Seeker from the uploader,
// so each in-flight part is buffered in memory (partConcurrency × part size).
func (c *Client) Upload(ctx context.Context, bucket, key string, r io.Reader, size int64, progress Progress) error {
	up := manager.NewUploader(c.api, func(u *manager.Uploader) {
		u.PartSize = partSizeFor(size)
		u.Concurrency = partConcurrency
	})
	in := &s3.PutObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
		Body:   &progressReader{r: r, fn: progress},
	}
	if ct := mime.TypeByExtension(strings.ToLower(path.Ext(key))); ct != "" {
		in.ContentType = aws.String(ct)
	}
	if _, err := up.Upload(ctx, in); err != nil {
		c.abortUpload(ctx, bucket, key, err)
		return wrap(i18n.T("st.upload", key), err)
	}
	return nil
}

// abortTimeout bounds the clean-up request sent after a failed multipart upload.
const abortTimeout = 30 * time.Second

// abortUpload aborts the multipart upload behind err, if any. The uploader
// tries this itself, but with the context of the upload: when the user cancels,
// that request never leaves and the uploaded parts stay in the bucket, invisible
// and billed. So it is repeated here with a context that outlives the cancellation.
func (c *Client) abortUpload(ctx context.Context, bucket, key string, err error) {
	var mf manager.MultiUploadFailure
	if !errors.As(err, &mf) || mf.UploadID() == "" {
		return
	}
	actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), abortTimeout)
	defer cancel()
	// Best effort: an upload the uploader already aborted returns NoSuchUpload.
	_, _ = c.api.AbortMultipartUpload(actx, &s3.AbortMultipartUploadInput{
		Bucket: aws.String(bucket), Key: aws.String(key), UploadId: aws.String(mf.UploadID()),
	})
}

type progressReader struct {
	r  io.Reader
	fn Progress
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 && p.fn != nil {
		p.fn(int64(n))
	}
	return n, err
}

// partSuffix marks incomplete downloads.
const partSuffix = ".osm-part"

// DownloadFile downloads key to dest. Data is written to a temporary file that
// is renamed into place on success and removed on failure or cancellation, so
// dest never contains a partial file.
func (c *Client) DownloadFile(ctx context.Context, bucket, key, dest string, progress Progress) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	tmp := dest + partSuffix
	fh, err := os.Create(tmp)
	if err != nil {
		return err
	}
	dl := manager.NewDownloader(c.api, func(d *manager.Downloader) {
		d.PartSize = minPartSize
		d.Concurrency = partConcurrency
	})
	_, err = dl.Download(ctx, &progressWriterAt{w: fh, fn: progress}, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if closeErr := fh.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(tmp)
		return wrap(i18n.T("st.download", key), err)
	}
	if err := os.Rename(tmp, dest); err != nil {
		// On Windows, Rename fails when dest exists (the user already confirmed
		// overwriting it in the save dialog), so remove it and retry.
		if rmErr := os.Remove(dest); rmErr == nil {
			err = os.Rename(tmp, dest)
		}
		if err != nil {
			os.Remove(tmp)
			return err
		}
	}
	return nil
}

type progressWriterAt struct {
	w  io.WriterAt
	fn Progress
}

func (p *progressWriterAt) WriteAt(b []byte, off int64) (int, error) {
	n, err := p.w.WriteAt(b, off)
	if n > 0 && p.fn != nil {
		p.fn(int64(n))
	}
	return n, err
}

// DownloadItem is one object of a download plan.
type DownloadItem struct {
	Key  string
	Dest string
	Size int64
}

// PlanDownload expands the selected keys (folders end in "/") into a download
// plan under destDir:
//   - a folder becomes a local sub-folder with the same name;
//   - existing local files are never overwritten; a " (1)" suffix is added;
//   - keys that would escape destDir (e.g. containing "..") are rejected.
func (c *Client) PlanDownload(ctx context.Context, bucket string, keys []string, destDir string) ([]DownloadItem, error) {
	var out []DownloadItem
	used := map[string]bool{}
	add := func(key, rel string, size int64) error {
		dest, err := SafeJoin(destDir, rel)
		if err != nil {
			return i18n.Errorf("st.unsafe", key)
		}
		dest = uniquePath(dest, used)
		used[planKey(dest)] = true
		out = append(out, DownloadItem{Key: key, Dest: dest, Size: size})
		return nil
	}

	var files []string
	for _, k := range keys {
		if !strings.HasSuffix(k, "/") {
			files = append(files, k)
			continue
		}
		all, err := c.ListAll(ctx, bucket, k)
		if err != nil {
			return nil, err
		}
		parent := parentPrefix(k)
		for _, e := range all {
			if strings.HasSuffix(e.Key, "/") { // folder marker
				continue
			}
			if err := add(e.Key, strings.TrimPrefix(e.Key, parent), e.Size); err != nil {
				return nil, err
			}
		}
	}

	sizes, err := c.objectSizes(ctx, bucket, files)
	if err != nil {
		return nil, err
	}
	for _, k := range files {
		if err := add(k, baseName(k), sizes[k]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// objectSizes returns the size of each key. Keys are grouped by parent folder
// and looked up with one listing per folder instead of one HEAD per object.
// Keys that may not list objects fall back to HEAD requests.
func (c *Client) objectSizes(ctx context.Context, bucket string, keys []string) (map[string]int64, error) {
	sizes := make(map[string]int64, len(keys))
	if len(keys) == 0 {
		return sizes, nil
	}
	want := map[string]bool{}
	dirs := map[string]bool{}
	for _, k := range keys {
		want[k] = true
		dirs[parentPrefix(k)] = true
	}
listing:
	for d := range dirs {
		p := s3.NewListObjectsV2Paginator(c.api, &s3.ListObjectsV2Input{Bucket: aws.String(bucket), Prefix: aws.String(d), Delimiter: aws.String("/")})
		for p.HasMorePages() {
			resp, err := p.NextPage(ctx)
			if isAccessDenied(err) {
				break listing // no list permission: HEAD every key below
			}
			if err != nil {
				return nil, wrapList(i18n.T("st.list"), err)
			}
			for _, o := range resp.Contents {
				if k := aws.ToString(o.Key); want[k] {
					sizes[k] = aws.ToInt64(o.Size)
				}
			}
		}
	}
	// Anything not found by listing (no permission, eventual consistency) falls
	// back to HEAD, which also reports a clear error for keys that no longer exist.
	var missing []string
	for _, k := range keys {
		if _, ok := sizes[k]; !ok {
			missing = append(missing, k)
		}
	}
	err := c.headEach(ctx, bucket, missing, func(key string, h *ObjectHead, err error) error {
		if err != nil {
			return err
		}
		sizes[key] = h.Size
		return nil
	})
	return sizes, err
}

// headConcurrency is the number of parallel HEAD requests used when listing is
// not allowed.
const headConcurrency = 16

// headEach sends HEAD for every key, headConcurrency at a time, and calls fn
// with each result (one call at a time). The first error fn returns stops the
// remaining requests and is returned.
func (c *Client) headEach(ctx context.Context, bucket string, keys []string, fn func(key string, h *ObjectHead, err error) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		firstErr error
		sem      = make(chan struct{}, headConcurrency)
	)
	for _, k := range keys {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
		}
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func(key string) {
			defer func() { <-sem; wg.Done() }()
			h, err := c.Head(ctx, bucket, key)
			mu.Lock()
			defer mu.Unlock()
			if firstErr != nil {
				return
			}
			if err := fn(key, h, err); err != nil {
				firstErr = err
				cancel()
			}
		}(k)
	}
	wg.Wait()
	if firstErr == nil && ctx.Err() != nil && !errors.Is(ctx.Err(), context.Canceled) {
		firstErr = ctx.Err()
	}
	return firstErr
}

// parentPrefix returns the folder prefix containing key ("a/b/c" → "a/b/", "a/b/" → "a/").
func parentPrefix(key string) string {
	k := strings.TrimSuffix(key, "/")
	return k[:strings.LastIndex(k, "/")+1]
}

// SafeJoin joins the object-relative path rel onto base. It rejects absolute
// paths and anything that would resolve outside base. On Windows, characters
// that are invalid in file names are replaced with "_".
func SafeJoin(base, rel string) (string, error) {
	rel = strings.ReplaceAll(rel, "\\", "/")
	if rel == "" || strings.HasPrefix(rel, "/") || filepath.IsAbs(rel) || filepath.VolumeName(rel) != "" {
		return "", errors.New("empty or absolute path")
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == ".." {
			return "", errors.New("path contains ..")
		}
	}
	if goruntime.GOOS == "windows" {
		rel = sanitizeWindows(rel)
	}
	joined := filepath.Join(base, filepath.FromSlash(rel))
	r, err := filepath.Rel(base, joined)
	if err != nil || r == "." || !filepath.IsLocal(r) {
		return "", errors.New("path escapes the target folder")
	}
	return joined, nil
}

// sanitizeWindows replaces characters that are invalid in Windows file names
// and trims trailing dots and spaces from each path segment.
func sanitizeWindows(rel string) string {
	segs := strings.Split(rel, "/")
	for i, seg := range segs {
		clean := strings.Map(func(r rune) rune {
			if r < 32 || strings.ContainsRune(`<>:"|?*`, r) {
				return '_'
			}
			return r
		}, seg)
		clean = strings.TrimRight(clean, ". ")
		if clean == "" && seg != "" {
			clean = "_"
		}
		if isReservedWindowsName(clean) {
			clean = "_" + clean
		}
		segs[i] = clean
	}
	return strings.Join(segs, "/")
}

// isReservedWindowsName reports whether name is a DOS device name such as
// "NUL" or "com1.txt". Writing to one of those reaches the device instead of a
// file, so the data would be lost without an error.
func isReservedWindowsName(name string) bool {
	stem, _, _ := strings.Cut(name, ".")
	switch stem = strings.ToUpper(strings.TrimRight(stem, " ")); stem {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	// COM1–COM9 and LPT1–LPT9, including the superscript digits Windows also
	// accepts. 0 is included as well: renaming one harmless name costs nothing.
	r := []rune(stem)
	return len(r) == 4 && (strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT")) &&
		strings.ContainsRune("0123456789¹²³", r[3])
}

// caseInsensitiveFS is true where file names are usually case-insensitive
// (default macOS and Windows file systems): "A.txt" and "a.txt" are one file.
var caseInsensitiveFS = goruntime.GOOS == "darwin" || goruntime.GOOS == "windows"

// planKey is how a planned destination is remembered, so that two objects
// whose names differ only in case do not end up in the same local file.
func planKey(p string) string {
	if caseInsensitiveFS {
		return strings.ToLower(p)
	}
	return p
}

// uniquePath returns p, or "name (N).ext" if p already exists on disk or is
// already used by the current plan.
func uniquePath(p string, used map[string]bool) string {
	exists := func(x string) bool {
		if used[planKey(x)] {
			return true
		}
		_, err := os.Lstat(x)
		return err == nil
	}
	if !exists(p) {
		return p
	}
	ext := filepath.Ext(p)
	stem := strings.TrimSuffix(p, ext)
	for i := 1; ; i++ {
		cand := fmt.Sprintf("%s (%d)%s", stem, i, ext)
		if !exists(cand) {
			return cand
		}
	}
}

// maxHeadChecks bounds the HEAD requests of a capped ExistingKeys call made
// with keys that may not list objects.
const maxHeadChecks = 2000

// ExistingKeys returns the keys of plan that already exist in the bucket,
// sorted. Like objectSizes it lists each destination folder once instead of
// issuing a HEAD per file; keys without list permission fall back to HEAD.
//
// limit caps the number of keys returned and maxDirs the number of folders
// inspected (and, without list permission, the number of HEAD requests); 0
// means no cap. complete is false when the answer may miss existing objects:
// folders or files were left out because of the caps, or a HEAD request was
// denied, which some services answer instead of "not found" when the key may
// not list objects.
func (c *Client) ExistingKeys(ctx context.Context, bucket string, plan []LocalFile, limit, maxDirs int) (keys []string, complete bool, err error) {
	want := make(map[string]bool, len(plan))
	byDir := map[string][]string{}
	for _, f := range plan {
		want[f.Key] = true
		d := parentPrefix(f.Key)
		byDir[d] = append(byDir[d], f.Key)
	}
	ordered := make([]string, 0, len(byDir))
	for d := range byDir {
		ordered = append(ordered, d)
	}
	sort.Strings(ordered)
	complete = true
	if maxDirs > 0 && len(ordered) > maxDirs {
		ordered, complete = ordered[:maxDirs], false
	}
	out := []string{}
	canList, heads := true, 0
	for _, d := range ordered {
		if canList {
			found, err := c.existingByListing(ctx, bucket, d, want)
			switch {
			case isAccessDenied(err):
				canList = false
			case err != nil:
				return nil, false, err
			default:
				out = append(out, found...)
			}
		}
		if !canList {
			candidates := byDir[d]
			if maxDirs > 0 && heads+len(candidates) > maxHeadChecks {
				candidates, complete = candidates[:max(maxHeadChecks-heads, 0)], false
			}
			heads += len(candidates)
			err := c.headEach(ctx, bucket, candidates, func(key string, _ *ObjectHead, err error) error {
				switch {
				case err == nil:
					out = append(out, key)
				case isNotFound(err):
				case isAccessDenied(err):
					complete = false // cannot tell "missing" from "forbidden"
				default:
					return err
				}
				return nil
			})
			if err != nil {
				return nil, false, err
			}
			if maxDirs > 0 && heads >= maxHeadChecks {
				complete = false
				break
			}
		}
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	sort.Strings(out)
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, complete, nil
}

// existingByListing returns the keys in want that exist directly in folder dir.
// A denied listing is returned unwrapped so the caller can fall back to HEAD.
func (c *Client) existingByListing(ctx context.Context, bucket, dir string, want map[string]bool) ([]string, error) {
	var found []string
	p := s3.NewListObjectsV2Paginator(c.api, &s3.ListObjectsV2Input{Bucket: aws.String(bucket), Prefix: aws.String(dir), Delimiter: aws.String("/")})
	for p.HasMorePages() {
		resp, err := p.NextPage(ctx)
		if isAccessDenied(err) {
			return nil, err
		}
		if err != nil {
			return nil, wrapList(i18n.T("st.list"), err)
		}
		for _, o := range resp.Contents {
			if k := aws.ToString(o.Key); want[k] {
				found = append(found, k)
			}
		}
	}
	return found, nil
}
