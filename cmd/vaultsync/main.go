package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/kon-rad/vaultsync"
)

const usage = `usage: vaultsync COMMAND [ARGUMENTS]
Set VAULTSYNC_REMOTE to a configured rclone collection (e.g. drive:VaultSync).
  ls [PREFIX]               List remote metadata as JSON, recursively
  cat PATH                  Stream file contents to stdout
  get PATH NEW_LOCAL_FILE   Download and verify a new file
  put LOCAL_FILE PATH       Upload and verify; keep both conflicting versions
  check LOCAL_FILE PATH     Compare size and MD5; exit zero on match
  import FOLDER [PREFIX]    Upload a directory directly; keep the source
  watch FOLDER [PREFIX]     Poll for stable files; VAULTSYNC_INTERVAL defaults to 30s`

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	cmd, args := args[0], args[1:]
	if cmd == "help" || cmd == "--help" || cmd == "-h" {
		fmt.Println(usage)
		return nil
	}
	s, err := vaultsync.Open(os.Getenv("VAULTSYNC_REMOTE"))
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	switch cmd {
	case "ls":
		if len(args) > 1 {
			break
		}
		p := ""
		if len(args) == 1 {
			p = args[0]
		}
		items, err := s.List(ctx, p)
		if err != nil {
			return err
		}
		return enc.Encode(items)
	case "cat":
		if len(args) == 1 {
			return s.Cat(ctx, args[0], os.Stdout)
		}
	case "get":
		if len(args) == 2 {
			return s.Get(ctx, args[0], args[1])
		}
	case "check":
		if len(args) == 2 {
			return s.Check(ctx, args[0], args[1])
		}
	case "put":
		if len(args) == 2 {
			i, err := s.Put(ctx, args[0], args[1])
			if err != nil {
				return err
			}
			return enc.Encode(i)
		}
	case "watch", "import":
		if len(args) < 1 || len(args) > 2 {
			break
		}
		prefix := ""
		if len(args) == 2 {
			prefix = args[1]
		}
		report := func(i vaultsync.Item) {
			if err := enc.Encode(i); err != nil {
				fmt.Fprintln(os.Stderr, err)
			}
		}
		if cmd == "import" {
			return s.Import(ctx, args[0], prefix, report)
		}
		interval := 30 * time.Second
		if v := os.Getenv("VAULTSYNC_INTERVAL"); v != "" {
			interval, err = time.ParseDuration(v)
			if err != nil {
				return err
			}
		}
		return s.Watch(ctx, args[0], prefix, interval, report, func(err error) { fmt.Fprintln(os.Stderr, err) })
	}
	return errors.New(usage)
}
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		if errors.Is(err, context.Canceled) {
			os.Exit(130)
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
