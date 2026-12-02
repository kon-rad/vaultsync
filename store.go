// Package vaultsync archives ordinary files to an rclone remote and retrieves
// them on demand. Configure a Google Drive remote with rclone config first.
package vaultsync

import (
	"bytes"
	"context"
	"crypto/md5" // Used to compare the checksum returned by Google Drive.
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Item is a catalog entry. Path is relative to the collection root.
type Item struct {
	Path     string    `json:"path"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
	IsDir    bool      `json:"isDir"`
	ID       string    `json:"id"`
	MD5      string    `json:"md5,omitempty"`
}

// Store addresses a single collection on a configured rclone remote.
type Store struct {
	root, binary string
	local        bool
}

var remoteName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_. -]*$`)

// Open selects an rclone remote such as "drive:VaultSync", or an absolute
// local directory for testing. Inline rclone connection strings are excluded.
func Open(remote string) (*Store, error) {
	bin, err := exec.LookPath("rclone")
	if err != nil {
		return nil, fmt.Errorf("rclone executable: %w", err)
	}
	if filepath.IsAbs(remote) {
		return &Store{filepath.Clean(remote), bin, true}, nil
	}
	name, sub, ok := strings.Cut(remote, ":")
	if !ok || !remoteName.MatchString(name) || !valid(sub, true) {
		return nil, errors.New("expected a named rclone remote such as drive:VaultSync or an absolute local directory")
	}
	return &Store{remote, bin, false}, nil
}

func valid(p string, allowRoot bool) bool {
	if p == "" {
		return allowRoot
	}
	return fs.ValidPath(p) && p != "." && !strings.ContainsAny(p, "\\\x00\r\n")
}
func (s *Store) target(p string, allowRoot bool) (string, error) {
	if !valid(p, allowRoot) {
		return "", fmt.Errorf("invalid collection path %q", p)
	}
	if p == "" {
		return s.root, nil
	}
	if s.local {
		current := s.root
		for _, part := range strings.Split(p, "/") {
			current = filepath.Join(current, part)
			info, err := os.Lstat(current)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return "", err
			}
			if err == nil && info.Mode()&os.ModeSymlink != 0 {
				return "", fmt.Errorf("symbolic link in collection path %q", p)
			}
		}
		return current, nil
	}
	if strings.HasSuffix(s.root, ":") {
		return s.root + p, nil
	}
	return s.root + "/" + p, nil
}
func (s *Store) run(ctx context.Context, out io.Writer, args ...string) error {
	cmd := exec.CommandContext(ctx, s.binary, args...)
	cmd.Stdout = out
	var diagnostic bytes.Buffer
	cmd.Stderr = &diagnostic
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("rclone %s: %w: %s", args[0], err, strings.TrimSpace(diagnostic.String()))
	}
	return nil
}

type record struct {
	Path    string
	Size    int64
	ModTime time.Time
	IsDir   bool
	ID      string
	Hashes  map[string]string
}

func (r record) item(p string) Item {
	id := r.ID
	if id == "" {
		id = p
	}
	return Item{p, r.Size, r.ModTime, r.IsDir, id, r.Hashes["md5"]}
}

// List returns recursive metadata for the directory prefix. The empty prefix
// selects the collection root. Duplicate paths require resolution in Drive.
func (s *Store) List(ctx context.Context, prefix string) ([]Item, error) {
	target, err := s.target(prefix, true)
	if err != nil {
		return nil, err
	}
	var data bytes.Buffer
	if err = s.run(ctx, &data, "lsjson", "-R", "--hash", "--hash-type", "MD5", "--", target); err != nil {
		return nil, err
	}
	var records []record
	if err = json.Unmarshal(data.Bytes(), &records); err != nil {
		return nil, err
	}
	items := make([]Item, 0, len(records))
	seen := make(map[string]bool)
	for _, r := range records {
		if !valid(r.Path, false) {
			return nil, fmt.Errorf("invalid remote path %q", r.Path)
		}
		p := path.Join(prefix, r.Path)
		if seen[p] {
			return nil, fmt.Errorf("ambiguous remote path %q; resolve duplicate names in the remote collection", p)
		}
		seen[p] = true
		items = append(items, r.item(p))
	}
	return items, nil
}
func (s *Store) stat(ctx context.Context, p string) (Item, error) {
	t, err := s.target(p, false)
	if err != nil {
		return Item{}, err
	}
	var buf bytes.Buffer
	err = s.run(ctx, &buf, "lsjson", "--stat", "--hash", "--hash-type", "MD5", "--", t)
	var exit *exec.ExitError
	if errors.As(err, &exit) && (exit.ExitCode() == 3 || exit.ExitCode() == 4) {
		return Item{}, fs.ErrNotExist
	}
	if err != nil {
		return Item{}, err
	}
	// Older rclone versions encode a missing item as JSON null with exit code 0.
	var r *record
	if err = json.Unmarshal(buf.Bytes(), &r); err != nil {
		return Item{}, err
	}
	if r == nil {
		return Item{}, fs.ErrNotExist
	}
	return r.item(p), nil
}

type digest struct {
	info     os.FileInfo
	md5, sha string
}

func hashFile(ctx context.Context, name string) (digest, error) {
	info, err := os.Lstat(name)
	if err != nil {
		return digest{}, err
	}
	if !info.Mode().IsRegular() {
		return digest{}, fmt.Errorf("expected regular file: %s", name)
	}
	f, err := os.Open(name)
	if err != nil {
		return digest{}, err
	}
	defer f.Close()
	md, sha := md5.New(), sha256.New()
	w := io.MultiWriter(md, sha)
	buf := make([]byte, 256*1024)
	for {
		if err = ctx.Err(); err != nil {
			return digest{}, err
		}
		n, readErr := f.Read(buf)
		if n > 0 {
			_, _ = w.Write(buf[:n])
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return digest{}, readErr
		}
	}
	d := digest{info, hex.EncodeToString(md.Sum(nil)), hex.EncodeToString(sha.Sum(nil))}
	return d, d.unchanged(name)
}
func (d digest) unchanged(name string) error {
	now, err := os.Lstat(name)
	if err != nil {
		return err
	}
	if !sameVersion(now, d.info) {
		return fmt.Errorf("source changed during operation: %s", name)
	}
	return nil
}
func sameVersion(a, b os.FileInfo) bool {
	return os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime()) && a.Mode() == b.Mode()
}
func (d digest) matches(i Item) bool {
	return !i.IsDir && i.Size == d.info.Size() && i.MD5 != "" && strings.EqualFold(i.MD5, d.md5)
}

// Check compares local size and MD5 against the remote binary object.
func (s *Store) Check(ctx context.Context, local, p string) error {
	d, err := hashFile(ctx, local)
	if err != nil {
		return err
	}
	i, err := s.stat(ctx, p)
	if err != nil {
		return err
	}
	if !d.matches(i) {
		return fmt.Errorf("remote size or MD5 differs or is unavailable for %q", p)
	}
	return d.unchanged(local)
}

// Keep the version filename within common 255-byte component limits, including
// for a long original name or a multibyte character at the cut point.
func conflictPath(p, sum string) string {
	base := path.Base(p)
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	suffix := ".conflict-" + sum
	if len(ext)+len(suffix) > 255 {
		ext = ""
	}
	budget := 255 - len(suffix) - len(ext)
	if len(stem) > budget {
		stem = stem[:budget]
		for !utf8.ValidString(stem) {
			stem = stem[:len(stem)-1]
		}
	}
	return path.Join(path.Dir(p), stem+suffix+ext)
}

// Put retains the source and archives its contents. When a different file
// already owns the requested name, the new version gets a SHA-256 suffix.
func (s *Store) Put(ctx context.Context, local, p string) (Item, error) {
	if _, err := s.target(p, false); err != nil {
		return Item{}, err
	}
	src, err := filepath.Abs(local)
	if err != nil {
		return Item{}, err
	}
	d, err := hashFile(ctx, src)
	if err != nil {
		return Item{}, err
	}
	i, err := s.stat(ctx, p)
	if err == nil && !d.matches(i) {
		p = conflictPath(p, d.sha)
		i, err = s.stat(ctx, p)
	}
	if err == nil {
		if !d.matches(i) {
			return Item{}, fmt.Errorf("conflict path occupied by different data: %q", p)
		}
		return i, d.unchanged(src)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return Item{}, err
	}
	dest, err := s.target(p, false)
	if err != nil {
		return Item{}, err
	}
	if err = s.run(ctx, io.Discard, "copyto", "--ignore-existing", "--", src, dest); err != nil {
		return Item{}, err
	}
	i, err = s.stat(ctx, p)
	if err != nil {
		return Item{}, err
	}
	if !d.matches(i) {
		return Item{}, fmt.Errorf("upload verification failed for %q; source retained", p)
	}
	return i, d.unchanged(src)
}

// Cat streams remote bytes to w. Use Get for verified file publication.
func (s *Store) Cat(ctx context.Context, p string, w io.Writer) error {
	t, err := s.target(p, false)
	if err != nil {
		return err
	}
	i, err := s.stat(ctx, p)
	if err != nil {
		return err
	}
	if i.IsDir {
		return fmt.Errorf("cannot stream directory %q", p)
	}
	return s.run(ctx, w, "cat", "--", t)
}

// Get verifies downloaded bytes before publishing a new destination file.
// An existing destination is never replaced, including under concurrent gets.
func (s *Store) Get(ctx context.Context, p, local string) error {
	if _, err := os.Lstat(local); err == nil {
		return fs.ErrExist
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(local), ".vaultsync-")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	defer temp.Close()
	if err = s.Cat(ctx, p, temp); err != nil {
		return err
	}
	if err = temp.Sync(); err != nil {
		return err
	}
	if err = temp.Close(); err != nil {
		return err
	}
	if err = s.Check(ctx, temp.Name(), p); err != nil {
		return err
	}
	return os.Link(temp.Name(), local)
}
