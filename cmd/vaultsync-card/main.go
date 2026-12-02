// Command vaultsync-card imports an enrolled macOS volume when it is mounted.
package main

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/kon-rad/vaultsync"
)

const label = "org.vaultsync.card"
const usage = "vaultsync-card enroll /Volumes/CARD RELATIVE_SOURCE COLLECTION | disable"

func volumeUUID(mount string) (string, error) {
	info, err := exec.Command("/usr/sbin/diskutil", "info", "-plist", mount).Output()
	if err != nil {
		return "", err
	}
	value := func(key string) (string, error) {
		cmd := exec.Command("/usr/bin/plutil", "-extract", key, "raw", "-o", "-", "-")
		cmd.Stdin = bytes.NewReader(info)
		out, err := cmd.Output()
		return strings.TrimSpace(string(out)), err
	}
	point, err := value("MountPoint")
	if err != nil || point != mount {
		return "", errors.New("path is not the mounted volume root")
	}
	id, err := value("VolumeUUID")
	if err != nil || id == "" {
		return "", errors.New("volume has no readable UUID")
	}
	return id, nil
}

func xmlText(s string) string {
	var out bytes.Buffer
	_ = xml.EscapeText(&out, []byte(s))
	return out.String()
}

func plist(args []string, env map[string]string, logfile string) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>Label</key><string>` + label + `</string><key>RunAtLoad</key><true/><key>KeepAlive</key><true/><key>ProgramArguments</key><array>`)
	for _, arg := range args {
		b.WriteString("<string>" + xmlText(arg) + "</string>")
	}
	b.WriteString("</array><key>EnvironmentVariables</key><dict>")
	for k, v := range env {
		b.WriteString("<key>" + xmlText(k) + "</key><string>" + xmlText(v) + "</string>")
	}
	b.WriteString("</dict><key>StandardErrorPath</key><string>" + xmlText(logfile) + "</string></dict></plist>")
	return b.String()
}

func service(action string, args ...string) error {
	cmd := exec.Command("/bin/launchctl", append([]string{action}, args...)...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

func install(mount, subdir, collection, file, home, domain string) error {
	if mount != filepath.Clean(mount) || filepath.Dir(mount) != "/Volumes" || !filepath.IsLocal(subdir) || !filepath.IsLocal(collection) {
		return errors.New("use a mounted /Volumes/NAME and relative source and collection paths")
	}
	source := filepath.Join(mount, subdir)
	resolved, err := filepath.EvalSymlinks(source)
	if err != nil || source != resolved {
		return errors.New("source must exist and contain no symbolic links")
	}
	fi, err := os.Stat(source)
	if err != nil || !fi.IsDir() {
		return errors.New("source must be a directory")
	}
	id, err := volumeUUID(mount)
	if err != nil {
		return err
	}
	remote := os.Getenv("VAULTSYNC_REMOTE")
	if remote == "" {
		return errors.New("set VAULTSYNC_REMOTE before enrollment")
	}
	if _, err := vaultsync.Open(remote); err != nil {
		return err
	}
	cli, err := exec.LookPath("vaultsync")
	if err != nil {
		return err
	}
	if _, err := exec.LookPath("rclone"); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		return err
	}
	logdir := filepath.Join(home, "Library", "Logs", "VaultSync")
	if err := os.MkdirAll(logdir, 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_EXCL|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf("create enrollment (disable existing enrollment before replacing): %w", err)
	}
	args := []string{self, "run", mount, id, subdir, collection, cli}
	env := map[string]string{"VAULTSYNC_REMOTE": remote, "PATH": os.Getenv("PATH")}
	if cfg := os.Getenv("RCLONE_CONFIG"); cfg != "" {
		env["RCLONE_CONFIG"] = cfg
	}
	_, err = f.WriteString(plist(args, env, filepath.Join(logdir, "card.log")))
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(file)
		return err
	}
	return service("bootstrap", domain, file)
}

// Wait for a new mount, retry failed imports, and leave the original card intact.
func monitor(mount, id, subdir, collection, cli string) {
	var completed os.FileInfo
	for {
		info, err := os.Stat(mount)
		if err != nil {
			completed = nil
		} else if completed == nil || !os.SameFile(completed, info) {
			current, err := volumeUUID(mount)
			source := filepath.Join(mount, subdir)
			resolved, pathErr := filepath.EvalSymlinks(source)
			if err == nil && current == id && pathErr == nil && resolved == source {
				cmd := exec.Command(cli, "import", source, collection)
				cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
				if err := cmd.Run(); err == nil {
					after, checkErr := os.Stat(mount)
					mountedUUID, uuidErr := volumeUUID(mount)
					if checkErr == nil && uuidErr == nil && mountedUUID == id && os.SameFile(info, after) {
						log.Print("import verified; safe to eject")
						completed = info
					} else {
						log.Print("volume changed during import; reinsert the enrolled card to verify")
					}
				} else {
					log.Printf("import incomplete, retrying: %v", err)
					time.Sleep(time.Minute)
				}
			}
		}
		time.Sleep(5 * time.Second)
	}
}

func run(args []string) error {
	if runtime.GOOS != "darwin" {
		return errors.New("vaultsync-card requires macOS")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	file := filepath.Join(home, "Library", "LaunchAgents", label+".plist")
	domain := "gui/" + strconv.Itoa(os.Getuid())
	switch {
	case len(args) == 4 && args[0] == "enroll":
		return install(args[1], args[2], args[3], file, home, domain)
	case len(args) == 1 && args[0] == "disable":
		if _, err := os.Stat(file); err != nil {
			return err
		}
		if exec.Command("/bin/launchctl", "print", domain+"/"+label).Run() == nil {
			if err := service("bootout", domain+"/"+label); err != nil {
				return err
			}
		}
		return os.Remove(file)
	case len(args) == 6 && args[0] == "run":
		monitor(args[1], args[2], args[3], args[4], args[5])
		return nil
	default:
		return errors.New(usage)
	}
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}
