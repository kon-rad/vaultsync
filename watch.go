package vaultsync

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// Report receives the verified remote item for each successfully processed file.
type Report func(Item)

func (s *Store) sourceDir(folder, prefix string) (string, error) {
	if !valid(prefix, true) {
		return "", fmt.Errorf("invalid prefix %q", prefix)
	}
	abs, err := filepath.Abs(folder)
	if err != nil {
		return "", err
	}
	fi, err := os.Lstat(abs)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("expected directory: %s", abs)
	}
	if s.local {
		a, err := filepath.EvalSymlinks(abs)
		if err != nil {
			return "", err
		}
		b, err := filepath.EvalSymlinks(s.root)
		if err != nil {
			return "", fmt.Errorf("local remote root must exist: %w", err)
		}
		if a == b || containsPath(a, b) || containsPath(b, a) {
			return "", errors.New("source and local remote directories overlap")
		}
	}
	return abs, nil
}

func containsPath(parent, child string) bool {
	relative, err := filepath.Rel(parent, child)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

type observation struct {
	info os.FileInfo
	done bool
}

func (s *Store) scan(ctx context.Context, folder, prefix string, prior map[string]observation, report Report) (map[string]observation, error) {
	next := make(map[string]observation)
	abs, err := s.sourceDir(folder, prefix)
	if err != nil {
		return next, err
	}
	var failed error
	err = filepath.WalkDir(abs, func(f string, entry fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			failed = errors.Join(failed, walkErr)
			return nil
		}
		if entry.IsDir() || !entry.Type().IsRegular() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			failed = errors.Join(failed, err)
			return nil
		}
		key, err := filepath.Rel(abs, f)
		if err != nil {
			return err
		}
		if prior != nil {
			obs, ok := prior[key]
			if !ok || !sameVersion(info, obs.info) {
				next[key] = observation{info: info}
				return nil
			}
			if obs.done {
				next[key] = obs
				return nil
			}
		}
		remote, err := s.Put(ctx, f, path.Join(prefix, filepath.ToSlash(key)))
		next[key] = observation{info: info, done: err == nil}
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("%s: %w", key, err))
			return nil
		}
		if report != nil {
			report(remote)
		}
		return nil
	})
	return next, errors.Join(err, failed)
}

// Import recursively archives regular files, preserving relative paths. It
// skips symlinks and never modifies the source. Failed files can be retried.
func (s *Store) Import(ctx context.Context, folder, prefix string, report Report) error {
	_, err := s.scan(ctx, folder, prefix, nil, report)
	return err
}

// Watch reconciles a directory periodically. A file must be stable across two
// scans before upload. Errors are reported and retried. Missing source trees
// are retried too, allowing an explicitly configured removable mount to return.
func (s *Store) Watch(ctx context.Context, folder, prefix string, interval time.Duration, report Report, onError func(error)) error {
	if interval <= 0 {
		return errors.New("watch interval must be positive")
	}
	if !valid(prefix, true) {
		return fmt.Errorf("invalid prefix %q", prefix)
	}
	previous := make(map[string]observation)
	for {
		next, err := s.scan(ctx, folder, prefix, previous, report)
		previous = next
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil && onError != nil {
			onError(err)
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}
