package vaultsync

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T) (*Store, string, string) {
	t.Helper()
	if _, err := exec.LookPath("rclone"); err != nil {
		t.Skip("requires rclone")
	}
	remote := t.TempDir()
	s, err := Open(remote)
	if err != nil {
		t.Fatal(err)
	}
	return s, remote, t.TempDir()
}
func write(t *testing.T, name, content string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestArchiveRoundTripAndConflict(t *testing.T) {
	s, _, src := fixture(t)
	ctx := context.Background()
	in := filepath.Join(src, "clip")
	write(t, in, "footage A")
	first, err := s.Put(ctx, in, "camera/-clip.mov")
	if err != nil {
		t.Fatal(err)
	}
	if first.Path != "camera/-clip.mov" || first.MD5 == "" {
		t.Fatalf("first %#v", first)
	}
	out := filepath.Join(src, "restored")
	if err = s.Get(ctx, first.Path, out); err != nil {
		t.Fatal(err)
	}
	if err = s.Check(ctx, out, first.Path); err != nil {
		t.Fatal(err)
	}
	if err = s.Get(ctx, first.Path, out); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("overwrote destination: %v", err)
	}
	write(t, in, "footage B")
	second, err := s.Put(ctx, in, first.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(second.Path, ".conflict-") {
		t.Fatal(second)
	}
	retry, err := s.Put(ctx, in, first.Path)
	if err != nil || retry.Path != second.Path {
		t.Fatalf("retry %v %v", retry, err)
	}
	items, err := s.List(ctx, "camera")
	if err != nil || len(items) != 2 {
		t.Fatalf("list: %v %v", items, err)
	}
	var old bytes.Buffer
	if err = s.Cat(ctx, first.Path, &old); err != nil || old.String() != "footage A" {
		t.Fatalf("old: %q %v", old.String(), err)
	}
}
func TestScopeAndUnsafeInputs(t *testing.T) {
	s, remote, src := fixture(t)
	ctx := context.Background()
	for _, bad := range []string{"", "../a", "/absolute", "a//b", "a/../b", "a\\b"} {
		if _, err := s.target(bad, false); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	if err := os.Symlink(src, filepath.Join(remote, "escape")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.target("escape/file", false); err == nil {
		t.Fatal("followed remote symlink")
	}
	if !containsPath(string(filepath.Separator), remote) {
		t.Fatal("filesystem root overlap not recognized")
	}
	if err := s.Import(ctx, remote, "", nil); err == nil {
		t.Fatal("overlapping remote accepted")
	}
	if err := os.Symlink(remote, filepath.Join(src, "loop")); err != nil {
		t.Fatal(err)
	}
	if err := s.Import(ctx, src, "", nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Get(ctx, "missing", filepath.Join(src, "new")); err == nil {
		t.Fatal("missing download succeeded")
	}
	if files, _ := os.ReadDir(src); len(files) != 1 {
		t.Fatal("temporary download leaked", files)
	}
}
func TestWatchImportsAfterMountAndKeepsSource(t *testing.T) {
	s, _, dir := fixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	mount := filepath.Join(dir, "card")
	done := make(chan error, 1)
	errorsSeen := make(chan error, 1)
	uploaded := make(chan Item, 1)
	go func() {
		done <- s.Watch(ctx, mount, "card", 30*time.Millisecond, func(i Item) { uploaded <- i }, func(err error) {
			select {
			case errorsSeen <- err:
			default:
			}
		})
	}()
	select {
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	case <-errorsSeen:
	}
	if err := os.Mkdir(mount, 0700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(mount, "camera.mov")
	write(t, source, "camera")
	select {
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	case i := <-uploaded:
		if i.Path != "card/camera.mov" {
			t.Fatal(i)
		}
	}
	cancel()
	if !errors.Is(<-done, context.Canceled) {
		t.Fatal("watch did not stop on cancel")
	}
	if _, err := os.Stat(source); err != nil {
		t.Fatal(err)
	}
}
