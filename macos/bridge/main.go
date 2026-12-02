// The Finder bridge serves one VaultSync collection over a user-private Unix socket.
package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/kon-rad/vaultsync"
)

type request struct {
	Op   string `json:"op"`
	Path string `json:"path"`
}

type reply struct {
	OK         bool   `json:"ok"`
	Error      string `json:"error,omitempty"`
	Collection string `json:"collection,omitempty"`
}

func header(w io.Writer, err error) error {
	r := reply{OK: err == nil}
	if err != nil {
		r.Error = err.Error()
	}
	return json.NewEncoder(w).Encode(r)
}

// Frames distinguish a successful empty fetch from a failed or interrupted stream.
type framedWriter struct{ dst io.Writer }

func (w framedWriter) Write(p []byte) (int, error) {
	n := 0
	for len(p) > 0 {
		count := min(len(p), 262144)
		if err := binary.Write(w.dst, binary.BigEndian, uint32(count)); err != nil {
			return n, err
		}
		sent, err := w.dst.Write(p[:count])
		n += sent
		if err != nil {
			return n, err
		}
		if sent != count {
			return n, io.ErrShortWrite
		}
		p = p[count:]
	}
	return n, nil
}

func serve(ctx context.Context, c net.Conn, store *vaultsync.Store, collection string) {
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	var req request
	line, err := bufio.NewReaderSize(c, 8192).ReadSlice('\n')
	if err != nil || json.Unmarshal(line, &req) != nil {
		_ = header(c, errors.New("invalid request"))
		return
	}
	_ = c.SetReadDeadline(time.Time{})
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() { var b [1]byte; _, _ = c.Read(b[:]); cancel() }()
	switch req.Op {
	case "list":
		items, err := store.List(ctx, "")
		if err != nil {
			_ = header(c, err)
			return
		}
		if json.NewEncoder(c).Encode(reply{OK: true, Collection: collection}) == nil {
			_ = json.NewEncoder(c).Encode(items)
		}
	case "fetch":
		if json.NewEncoder(c).Encode(reply{OK: true, Collection: collection}) != nil {
			return
		}
		err := store.Cat(ctx, req.Path, framedWriter{c})
		if binary.Write(c, binary.BigEndian, uint32(0)) == nil {
			_ = header(c, err)
		}
	default:
		_ = header(c, errors.New("unsupported operation"))
	}
}

func run() error {
	group := flag.String("group-container", "", "absolute app group container path shown by VaultSync Finder")
	flag.Parse()
	if !filepath.IsAbs(*group) {
		return errors.New("--group-container requires the path shown in the app")
	}
	info, err := os.Stat(*group)
	if err != nil || !info.IsDir() {
		return errors.New("app group container does not exist")
	}
	remote := os.Getenv("VAULTSYNC_REMOTE")
	collection := fmt.Sprintf("%x", sha256.Sum256([]byte(remote)))
	store, err := vaultsync.Open(remote)
	if err != nil {
		return fmt.Errorf("open VAULTSYNC_REMOTE: %w", err)
	}
	dir := filepath.Join(*group, "Bridge")
	if err := os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
		return err
	}
	info, err = os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("%s must be a private directory (0700)", dir)
	}
	socket := filepath.Join(dir, "vault.sock")
	l, err := net.Listen("unix", socket)
	if err != nil {
		return fmt.Errorf("listen at %q: %w", socket, err)
	}
	defer l.Close()
	if err := os.Chmod(socket, 0600); err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	go func() { <-ctx.Done(); _ = l.Close() }()
	log.Print("Finder bridge ready")
	slots := make(chan struct{}, 8)
	for {
		c, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		select {
		case slots <- struct{}{}:
			go func() { defer func() { <-slots }(); serve(ctx, c, store, collection) }()
		default:
			_ = header(c, errors.New("bridge busy; retry"))
			_ = c.Close()
		}
	}
}
func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
