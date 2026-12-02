// Command vaultsync-stage separates safe card ejection from cloud verification.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"strings"

	"github.com/kon-rad/vaultsync"
)

type job struct {
	Remote string
	Path   string
	SHA256 string
}

func directory() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, "VaultSync", "staging")
	if override := os.Getenv("VAULTSYNC_STAGING"); override != "" {
		if !filepath.IsAbs(override) {
			return "", errors.New("VAULTSYNC_STAGING must be absolute")
		}
		dir = override
	}
	return dir, os.MkdirAll(dir, 0700)
}

func copyAndSync(dst string, in io.Reader) (string, error) {
	f, err := os.OpenFile(dst, os.O_EXCL|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), in)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	return hex.EncodeToString(h.Sum(nil)), errors.Join(err, closeErr)
}

func hash(name string) (string, error) {
	f, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), err
}

func stageOne(dir, source, remote, key string) error {
	tmp, err := os.MkdirTemp(dir, ".partial-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	f, err := os.Open(source)
	if err != nil {
		return err
	}
	payload := filepath.Join(tmp, "payload")
	copied, err := copyAndSync(payload, f)
	f.Close()
	if err != nil {
		return err
	}
	original, err := hash(source)
	if err != nil {
		return err
	}
	onDisk, err := hash(payload)
	if err != nil {
		return err
	}
	if original != copied || onDisk != copied {
		return fmt.Errorf("verification failed for %q", source)
	}
	j := job{remote, key, copied}
	data, err := json.Marshal(j)
	if err != nil {
		return err
	}
	_, err = copyAndSync(filepath.Join(tmp, "job.json"), strings.NewReader(string(data)))
	if err != nil {
		return err
	}
	digest := sha256.Sum256(data)
	ready := filepath.Join(dir, fmt.Sprintf("ready-%x", digest))
	if err = os.Rename(tmp, ready); err != nil {
		// The same immutable job may already have been queued by another run.
		if info, statErr := os.Stat(ready); statErr != nil || !info.IsDir() {
			return err
		}
		previous, hashErr := hash(filepath.Join(ready, "payload"))
		if hashErr != nil || previous != copied {
			return errors.Join(err, hashErr)
		}
	}
	return nil
}

func queue(ctx context.Context, dir, folder, remote, prefix string) error {
	if remote == "" {
		return errors.New("set VAULTSYNC_REMOTE before queueing")
	}
	if _, err := vaultsync.Open(remote); err != nil {
		return err
	}
	if !fs.ValidPath(prefix) || prefix == "." || strings.ContainsAny(prefix, "\\\r\n") {
		return errors.New("invalid collection prefix")
	}
	source, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return err
	}
	source, err = filepath.Abs(source)
	if err != nil {
		return err
	}
	canonical, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(source, canonical)
	if err != nil {
		return err
	}
	back, err := filepath.Rel(canonical, source)
	if err != nil {
		return err
	}
	if rel == "." || filepath.IsLocal(rel) || filepath.IsLocal(back) {
		return errors.New("source and staging directory overlap")
	}
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("source must be a directory")
	}
	count := 0
	err = filepath.WalkDir(source, func(name string, e fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if e.IsDir() || !e.Type().IsRegular() {
			return nil
		}
		relative, err := filepath.Rel(source, name)
		if err != nil {
			return err
		}
		if err := stageOne(dir, name, remote, path.Join(prefix, filepath.ToSlash(relative))); err != nil {
			return err
		}
		count++
		return nil
	})
	if err == nil {
		fmt.Printf("Local copies verified for %d files. Safe to eject the unchanged source card.\n", count)
	}
	return err
}

// A single drainer owns cleanup. A persistent POSIX advisory lock is released by
// the kernel on exit, including a crash during transfer.
func drain(ctx context.Context, dir string) error {
	release, err := lockDrain(filepath.Join(dir, ".drain.lock"))
	if err != nil {
		return err
	}
	defer release()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var failed error
	for _, e := range entries {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "ready-") {
			continue
		}
		err := drainOne(ctx, dir, e.Name())
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("%s: %w", e.Name(), err))
		}
	}
	return failed
}

func drainOne(ctx context.Context, dir, name string) error {
	base := filepath.Join(dir, name)
	data, err := os.ReadFile(filepath.Join(base, "job.json"))
	if err != nil {
		return err
	}
	if name != fmt.Sprintf("ready-%x", sha256.Sum256(data)) {
		return errors.New("invalid job receipt")
	}
	var j job
	if err = json.Unmarshal(data, &j); err != nil {
		return err
	}
	payload := filepath.Join(base, "payload")
	actual, err := hash(payload)
	if err != nil {
		return err
	}
	if actual != j.SHA256 {
		return errors.New("staged file checksum mismatch")
	}
	store, err := vaultsync.Open(j.Remote)
	if err != nil {
		return err
	}
	item, err := store.Put(ctx, payload, j.Path)
	if err != nil {
		return err
	}
	if err = store.Check(ctx, payload, item.Path); err != nil {
		return err
	}
	// A single atomic rename makes cleanup invisible to a concurrent enqueuer.
	garbage, err := os.MkdirTemp(dir, ".verified-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(garbage)
	if err = os.Rename(base, filepath.Join(garbage, "job")); err != nil {
		return err
	}
	fmt.Printf("Verified and released staged copy: %s\n", item.Path)
	return nil
}

func run() error {
	dir, err := directory()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	args := os.Args[1:]
	if len(args) == 3 && args[0] == "queue" {
		return queue(ctx, dir, args[1], os.Getenv("VAULTSYNC_REMOTE"), args[2])
	}
	if len(args) == 1 && args[0] == "drain" {
		return drain(ctx, dir)
	}
	return errors.New("usage: vaultsync-stage queue FOLDER PREFIX | drain")
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
