package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestVerificationBeforeRelease(t *testing.T) {
	if _, err := exec.LookPath("rclone"); err != nil {
		t.Skip("rclone unavailable")
	}
	base := t.TempDir()
	dirs := []string{"card", "spool", "remote"}
	for _, dir := range dirs {
		if err := os.Mkdir(filepath.Join(base, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	source, spool, remote := filepath.Join(base, "card"), filepath.Join(base, "spool"), filepath.Join(base, "remote")
	original := filepath.Join(source, "clip.mov")
	if err := os.WriteFile(original, []byte("original footage"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if err := queue(ctx, spool, source, remote, "camera"); err != nil {
			t.Fatal(err)
		}
	}
	jobs, _ := filepath.Glob(filepath.Join(spool, "ready-*"))
	if len(jobs) != 1 {
		t.Fatalf("found %d queued copies", len(jobs))
	}
	payload := filepath.Join(jobs[0], "payload")
	if err := os.WriteFile(payload, []byte("modified"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := drain(ctx, spool); err == nil {
		t.Fatal("corrupt payload was accepted")
	}
	if _, err := os.Stat(payload); err != nil {
		t.Fatal("failed transfer lost staged payload")
	}
	if err := os.WriteFile(payload, []byte("original footage"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := drain(ctx, spool); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{original, filepath.Join(remote, "camera", "clip.mov")} {
		data, err := os.ReadFile(f)
		if err != nil || string(data) != "original footage" {
			t.Fatalf("invalid contents %s: %v", f, err)
		}
	}
	if _, err := os.Stat(jobs[0]); !os.IsNotExist(err) {
		t.Fatal("verified job still present")
	}
}
