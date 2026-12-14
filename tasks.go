package main

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/cornyk/object-storage-manager/internal/i18n"
	"github.com/cornyk/object-storage-manager/internal/storage"
)

// TaskInfo is the state of a background task, pushed to the frontend as the
// "task" event whenever it changes (throttled) and once when it ends.
type TaskInfo struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"` // upload | download | delete
	Title    string `json:"title"`
	Conn     string `json:"conn"`
	Bucket   string `json:"bucket"`
	Prefix   string `json:"prefix"`
	Unit     string `json:"unit"` // bytes | items
	Total    int64  `json:"total"`
	Done     int64  `json:"done"`
	Files    int    `json:"files"`
	Skipped  int    `json:"skipped"` // uploads: files left out because they already exist
	Status   string `json:"status"`  // running | done | error | cancelled
	Error    string `json:"error"`
	Location string `json:"location"`
}

type task struct {
	mu       sync.Mutex
	info     TaskInfo
	cancel   context.CancelFunc
	lastEmit time.Time
}

const (
	// emitInterval throttles progress events to keep the UI responsive.
	emitInterval = 150 * time.Millisecond
	// fileConcurrency is the number of files transferred in parallel.
	fileConcurrency = 4
	// planTimeout bounds the preparation of a transfer (listing folders),
	// which can take longer than an interactive request for big folders.
	planTimeout = 10 * time.Minute
	// maxConflicts is the most existing objects reported before an upload.
	maxConflicts = 200
	// maxConflictDirs is the most destination folders inspected before an
	// upload; beyond that the check reports itself as incomplete.
	maxConflictDirs = 1000
)

func (a *App) newTask(info TaskInfo) (*task, context.Context) {
	a.tasksMu.Lock()
	a.seq++
	info.ID = fmt.Sprintf("t%d", a.seq)
	info.Status = "running"
	ctx, cancel := context.WithCancel(a.ctx)
	t := &task{info: info, cancel: cancel}
	a.tasks[info.ID] = t
	a.tasksMu.Unlock()
	a.emit(t, true)
	return t, ctx
}

func (a *App) emit(t *task, force bool) {
	t.mu.Lock()
	if !force && time.Since(t.lastEmit) < emitInterval {
		t.mu.Unlock()
		return
	}
	t.lastEmit = time.Now()
	info := t.info
	t.mu.Unlock()
	runtime.EventsEmit(a.ctx, "task", info)
}

func (a *App) progress(t *task, delta int64) {
	t.mu.Lock()
	t.info.Done += delta
	t.mu.Unlock()
	a.emit(t, false)
}

func (a *App) finish(t *task, err error) {
	t.mu.Lock()
	switch {
	case err == nil:
		t.info.Status = "done"
		if t.info.Unit == "bytes" {
			t.info.Done = t.info.Total
		}
	case errors.Is(err, context.Canceled):
		t.info.Status = "cancelled"
	default:
		t.info.Status = "error"
		t.info.Error = err.Error()
	}
	t.mu.Unlock()
	t.cancel()
	a.emit(t, true)
	a.tasksMu.Lock()
	delete(a.tasks, t.info.ID)
	a.tasksMu.Unlock()
}

// CancelTask cancels a running task. Unknown or finished IDs are ignored.
func (a *App) CancelTask(id string) {
	a.tasksMu.Lock()
	t := a.tasks[id]
	a.tasksMu.Unlock()
	if t != nil {
		t.cancel()
	}
}

// runPool runs job(0..n-1) with at most fileConcurrency in parallel. The first
// error cancels the remaining jobs and is returned.
func runPool(ctx context.Context, n int, job func(ctx context.Context, i int) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		wg       sync.WaitGroup
		once     sync.Once
		firstErr error
		sem      = make(chan struct{}, fileConcurrency)
	)
	for i := 0; i < n; i++ {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
		}
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func(i int) {
			defer func() { <-sem; wg.Done() }()
			if err := job(ctx, i); err != nil {
				once.Do(func() { firstErr = err; cancel() })
			}
		}(i)
	}
	wg.Wait()
	if firstErr == nil {
		firstErr = ctx.Err()
	}
	return firstErr
}

// taskTitle names a task after the first selected item, e.g. "photos and 2 more".
func taskTitle(n int, first string) string {
	if n == 1 {
		return first
	}
	return i18n.T("app.titleN", first, n, n-1)
}

// ---------- Upload ----------

// PickPaths shows a native dialog to choose files (or one folder when folder
// is true) to upload. It returns an empty list when the user cancels.
func (a *App) PickPaths(folder bool) ([]string, error) {
	if folder {
		p, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: i18n.T("dlg.pickfolder")})
		if err != nil || p == "" {
			return []string{}, err
		}
		return []string{p}, nil
	}
	ps, err := runtime.OpenMultipleFilesDialog(a.ctx, runtime.OpenDialogOptions{Title: i18n.T("dlg.pickfiles")})
	if ps == nil {
		ps = []string{}
	}
	return ps, err
}

// UploadCheck summarises an upload before it starts.
type UploadCheck struct {
	Files     int      `json:"files"`
	Bytes     int64    `json:"bytes"`
	Conflicts []string `json:"conflicts"` // existing keys that would be overwritten (at most maxConflicts)
	// Incomplete is true when not every destination folder was inspected, so
	// more existing objects may be overwritten than Conflicts shows.
	Incomplete bool `json:"incomplete"`
}

// CheckUpload plans an upload and reports which objects it would overwrite,
// so the UI can ask for confirmation.
func (a *App) CheckUpload(conn, bucket, prefix string, paths []string) (*UploadCheck, error) {
	c, err := a.client(conn)
	if err != nil {
		return nil, err
	}
	plan, err := planUpload(prefix, paths)
	if err != nil {
		return nil, err
	}
	res := &UploadCheck{Files: len(plan)}
	for _, f := range plan {
		res.Bytes += f.Size
	}
	ctx, cancel := context.WithTimeout(a.ctx, planTimeout)
	defer cancel()
	complete := false
	if res.Conflicts, complete, err = c.ExistingKeys(ctx, bucket, plan, maxConflicts, maxConflictDirs); err != nil {
		return nil, err
	}
	res.Incomplete = !complete
	return res, nil
}

// Upload modes, chosen by the user when objects already exist.
const (
	UploadOverwrite = "overwrite" // replace existing objects
	UploadSkip      = "skip"      // leave existing objects alone, upload the rest
)

// UploadPaths uploads local files and folders to prefix as a background task
// and returns the task ID. mode is UploadOverwrite or UploadSkip.
func (a *App) UploadPaths(conn, bucket, prefix string, paths []string, mode string) (string, error) {
	if mode != UploadOverwrite && mode != UploadSkip {
		return "", i18n.Errorf("app.badmode", mode)
	}
	c, err := a.client(conn)
	if err != nil {
		return "", err
	}
	plan, err := planUpload(prefix, paths)
	if err != nil {
		return "", err
	}
	var total int64
	for _, f := range plan {
		total += f.Size
	}
	t, ctx := a.newTask(TaskInfo{
		Kind: "upload", Title: taskTitle(len(paths), filepath.Base(paths[0])), Conn: conn, Bucket: bucket, Prefix: prefix,
		Unit: "bytes", Total: total, Files: len(plan), Location: bucket + "/" + prefix,
	})
	go func() {
		todo := plan
		if mode == UploadSkip {
			// Unlike CheckUpload this inspects every folder: skipping must be exact.
			existing, _, err := c.ExistingKeys(ctx, bucket, plan, 0, 0)
			if err != nil {
				a.finish(t, err)
				return
			}
			todo = withoutKeys(plan, existing)
			t.mu.Lock()
			t.info.Skipped = len(plan) - len(todo)
			t.info.Files = len(todo)
			t.info.Total = 0
			for _, f := range todo {
				t.info.Total += f.Size
			}
			t.mu.Unlock()
			a.emit(t, true)
		}
		err := runPool(ctx, len(todo), func(ctx context.Context, i int) error {
			return c.UploadFile(ctx, bucket, todo[i], func(d int64) { a.progress(t, d) })
		})
		a.finish(t, err)
	}()
	return t.info.ID, nil
}

// withoutKeys returns the files of plan whose key is not in keys.
func withoutKeys(plan []storage.LocalFile, keys []string) []storage.LocalFile {
	skip := make(map[string]bool, len(keys))
	for _, k := range keys {
		skip[k] = true
	}
	out := make([]storage.LocalFile, 0, len(plan))
	for _, f := range plan {
		if !skip[f.Key] {
			out = append(out, f)
		}
	}
	return out
}

func planUpload(prefix string, paths []string) ([]storage.LocalFile, error) {
	if len(paths) == 0 {
		return nil, i18n.Errorf("app.nofiles")
	}
	plan, err := storage.PlanUpload(prefix, paths)
	if err != nil {
		return nil, i18n.Errorf("st.readlocal", err)
	}
	if len(plan) == 0 {
		return nil, i18n.Errorf("app.nofiles")
	}
	// Files with the same name from different folders would race for one key,
	// and which one survives would be random.
	seen := make(map[string]bool, len(plan))
	for _, f := range plan {
		if seen[f.Key] {
			return nil, i18n.Errorf("app.dupkey", f.Key)
		}
		seen[f.Key] = true
	}
	return plan, nil
}

// ---------- Download ----------

// Download downloads the selected keys as a background task. A single file
// opens a save dialog; several items or folders ask for a target folder.
// It returns the task ID, or "" when the user cancels the dialog.
func (a *App) Download(conn, bucket string, keys []string) (string, error) {
	c, err := a.client(conn)
	if err != nil {
		return "", err
	}
	if len(keys) == 0 {
		return "", i18n.Errorf("app.nosel")
	}

	single := len(keys) == 1 && !strings.HasSuffix(keys[0], "/")
	var location string
	if single {
		location, err = runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{Title: i18n.T("dlg.saveto"), DefaultFilename: path.Base(keys[0])})
	} else {
		location, err = runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: i18n.T("dlg.dldir"), CanCreateDirectories: true})
	}
	if err != nil || location == "" {
		return "", err
	}

	// The timeout starts after the dialog closes: the user may keep it open for a while.
	ctx, cancel := context.WithTimeout(a.ctx, planTimeout)
	defer cancel()
	var items []storage.DownloadItem
	if single {
		h, err := c.Head(ctx, bucket, keys[0])
		if err != nil {
			return "", err
		}
		items = []storage.DownloadItem{{Key: keys[0], Dest: location, Size: h.Size}}
	} else if items, err = c.PlanDownload(ctx, bucket, keys, location); err != nil {
		return "", err
	}
	if len(items) == 0 {
		return "", i18n.Errorf("app.emptyfolder")
	}

	var total int64
	for _, it := range items {
		total += it.Size
	}
	t, tctx := a.newTask(TaskInfo{
		Kind: "download", Title: taskTitle(len(keys), path.Base(strings.TrimSuffix(keys[0], "/"))), Conn: conn, Bucket: bucket,
		Unit: "bytes", Total: total, Files: len(items), Location: location,
	})
	go func() {
		err := runPool(tctx, len(items), func(ctx context.Context, i int) error {
			return c.DownloadFile(ctx, bucket, items[i].Key, items[i].Dest, func(d int64) { a.progress(t, d) })
		})
		a.finish(t, err)
	}()
	return t.info.ID, nil
}

// ---------- Delete ----------

// Delete deletes the selected keys (folders recursively) as a background task.
func (a *App) Delete(conn, bucket, prefix string, keys []string) (string, error) {
	c, err := a.client(conn)
	if err != nil {
		return "", err
	}
	if len(keys) == 0 {
		return "", i18n.Errorf("app.nosel")
	}
	t, ctx := a.newTask(TaskInfo{
		Kind: "delete", Title: taskTitle(len(keys), path.Base(strings.TrimSuffix(keys[0], "/"))), Conn: conn, Bucket: bucket, Prefix: prefix,
		Unit: "items", Location: bucket + "/" + prefix,
	})
	go func() {
		_, err := c.Delete(ctx, bucket, keys, func(done, total int) {
			t.mu.Lock()
			t.info.Done, t.info.Total, t.info.Files = int64(done), int64(total), total
			t.mu.Unlock()
			a.emit(t, false)
		})
		a.finish(t, err)
	}()
	return t.info.ID, nil
}
