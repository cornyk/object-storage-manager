package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cornyk/object-storage-manager/internal/i18n"
	"github.com/cornyk/object-storage-manager/internal/storage"
)

func TestRunPool(t *testing.T) {
	var ran atomic.Int32
	if err := runPool(context.Background(), 10, func(ctx context.Context, i int) error { ran.Add(1); return nil }); err != nil {
		t.Fatal(err)
	}
	if ran.Load() != 10 {
		t.Fatalf("ran %d jobs, want 10", ran.Load())
	}

	// The first error stops scheduling further jobs and is returned.
	boom := errors.New("boom")
	ran.Store(0)
	err := runPool(context.Background(), 100, func(ctx context.Context, i int) error {
		ran.Add(1)
		if i == 0 {
			return boom
		}
		<-ctx.Done()
		return ctx.Err()
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
	if n := ran.Load(); n > fileConcurrency+1 {
		t.Fatalf("%d jobs started after the failure", n)
	}

	// Cancelling the parent context ends the pool with context.Canceled.
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	err = runPool(ctx, 100, func(ctx context.Context, i int) error { <-ctx.Done(); return ctx.Err() })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestLooksLikeText(t *testing.T) {
	cases := map[string]bool{
		"":                   true,
		"hello\nworld":       true,
		"中文内容":               true,
		"中文"[:4]:             true, // cut in the middle of a character
		"bin\x00ary":         false,
		"\xff\xfe\xfd\xfcab": false,
	}
	for in, want := range cases {
		if got := looksLikeText([]byte(in)); got != want {
			t.Errorf("looksLikeText(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestTaskTitle(t *testing.T) {
	defer i18n.Set(i18n.ZhCN)
	i18n.Set(i18n.En)
	if got := taskTitle(1, "a.txt"); got != "a.txt" {
		t.Errorf("got %q", got)
	}
	if got := taskTitle(3, "a.txt"); got != "a.txt and 2 more" {
		t.Errorf("got %q", got)
	}
}

func TestNormalizeSettings(t *testing.T) {
	got := normalizeSettings(Settings{Theme: "neon", Language: "zh_HK"})
	if got.Theme != "auto" || got.Language != i18n.ZhTW {
		t.Errorf("got %+v", got)
	}
	got = normalizeSettings(Settings{Theme: "dark"})
	if got.Theme != "dark" || got.Language != "" {
		t.Errorf("got %+v", got)
	}
}

// Two files with the same name from different folders must not race for one key.
func TestPlanUploadRejectsDuplicateKeys(t *testing.T) {
	dir := t.TempDir()
	var paths []string
	for _, d := range []string{"a", "b"} {
		p := filepath.Join(dir, d, "x.txt")
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(d), 0o644)
		paths = append(paths, p)
	}
	if _, err := planUpload("up/", paths); err == nil || !strings.Contains(err.Error(), "up/x.txt") {
		t.Fatalf("planUpload error = %v, want a duplicate-key error naming up/x.txt", err)
	}
	if plan, err := planUpload("up/", paths[:1]); err != nil || len(plan) != 1 {
		t.Fatalf("single file: %v, %v", plan, err)
	}
}

func TestWithoutKeys(t *testing.T) {
	plan := []storage.LocalFile{{Key: "a"}, {Key: "b"}, {Key: "c"}}
	got := withoutKeys(plan, []string{"b", "zzz"})
	if len(got) != 2 || got[0].Key != "a" || got[1].Key != "c" {
		t.Fatalf("withoutKeys = %+v", got)
	}
	if got := withoutKeys(plan, nil); len(got) != 3 {
		t.Fatalf("no keys: %+v", got)
	}
}
