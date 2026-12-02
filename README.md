# VaultSync

Store files on Google Drive, list them from another machine, and fetch just the ones you need. VaultSync includes a Go library, a CLI and a macOS Finder companion. A Google One account uses its normal Drive storage. The CLI works without Google Drive for desktop.

## Install the CLI

Install Go and rclone, then build from this checkout. On a Mac with Homebrew:

```sh
brew install go rclone
git clone https://github.com/kon-rad/vaultsync.git
cd vaultsync
mkdir -p "$HOME/.local/bin"
go build -o "$HOME/.local/bin/vaultsync" ./cmd/vaultsync
export PATH="$HOME/.local/bin:$PATH"
```

The CLI and Go library call the `rclone` executable. Keep it on the runtime PATH. For a local trial, skip account setup and point `VAULTSYNC_REMOTE` at an empty absolute directory.

## Try a round trip without an account

```sh
trial=$(mktemp -d)
mkdir "$trial/archive"
export VAULTSYNC_REMOTE="$trial/archive"
printf 'First VaultSync file\n' > "$trial/hello.txt"
vaultsync put "$trial/hello.txt" "demo/hello.txt"
vaultsync ls demo
vaultsync get "demo/hello.txt" "$trial/restored.txt"
cmp "$trial/hello.txt" "$trial/restored.txt"
```

A successful `cmp` exits silently. The source, archive and downloaded copy are separate files. The example leaves them in the temporary directory for inspection.

## Connect Google Drive

1. Create a desktop OAuth client with the Google Drive API enabled. Run `rclone config`, add a remote named `drive`, choose the Google Drive backend, enter your client details, and sign in through your browser. For a new VaultSync-only collection, the `drive.file` scope limits access to files created by that application. On a second machine, authorize the same account with the same client. [rclone Google Drive setup and scopes](https://rclone.org/drive/)
2. Create the archive folder and select it in this shell:

   ```sh
   rclone mkdir drive:VaultSync
   export VAULTSYNC_REMOTE='drive:VaultSync'
   vaultsync ls
   ```

3. On each additional machine, install the CLI, configure its remote and set `VAULTSYNC_REMOTE` to the same folder. Keep credentials in rclone's user configuration. The source tree and agent prompts only need the remote name.

## Upload, browse and download

```sh
vaultsync put "$HOME/Movies/Forest flight.mov" "drone/Forest flight.mov"
vaultsync ls drone
vaultsync get "drone/Forest flight.mov" "$HOME/Downloads/Forest flight.mov"
vaultsync check "$HOME/Downloads/Forest flight.mov" "drone/Forest flight.mov"
```

Remote paths are relative to the archive root. Supply a fresh **filename**, including its parent directory, to `get`. Use the path reported by the upload if a collision produced a second filename. `ls` returns recursive JSON metadata. For streaming file bytes to a program, use `vaultsync cat "notes/field.txt"`.

## Watch a folder or import a card

```sh
VAULTSYNC_INTERVAL=30s vaultsync watch "$HOME/Movies/Drone" drone
```

Leave this command running. It waits for each file to be stable across two scans before uploading, and retries transfer errors on subsequent scans. Stop it with Control-C and rerun it to pick up files added while it was stopped. Deleting a source leaves its archived version available. For an unattended Mac, follow [Watch at login](docs/watch-at-login.md) to install a user LaunchAgent.

For a one-time direct import, use the path of the **mounted card**. A shoot-specific destination helps keep repeated camera filenames recognizable:

```sh
vaultsync import "/Volumes/CAMERA/DCIM" "drone/forest-flight"
vaultsync ls "drone/forest-flight"
```

Keep the card inserted until the import succeeds. Direct import reads the card in place, so the Mac does not need space for a second card-sized copy. The originals stay on the card. A failed or interrupted import can be retried. If you want the card back before the upload finishes, use `vaultsync-stage queue /Volumes/CAMERA/DCIM drone/forest-flight`. Eject after the local copy is verified. Run `vaultsync-stage drain` when online to upload, verify, and release the staging copies. [Offline staging](docs/staging.md)

On macOS, `vaultsync-card enroll /Volumes/CARD DCIM drone` enrolls an individual card for direct import on insertion. The helper records the card’s volume identity. See [automatic card import](docs/card-import.md) for installation, status and disabling the job.

## Find files without downloading them

```sh
vaultsync ls drone | jq -r '.[] | select(.isDir == false) | .path'
```

Use the catalog to find names, sizes and modification times. For content searches, select individual paths and stream them with `cat`. On a CLI-only machine, shell `ls` shows local files. With the macOS File Provider registered, Finder and shell `ls` can also show remote entries in its managed location. Opening an entry can download it. Regular watched folders keep their originals.

## Further reading

- [Specification](docs/specification.md) describes archive semantics and how the components fit together.
- [Implementation plan](docs/implementation-plan.md) defines acceptance tests and release gates.
- [Agent skill](skills/vaultsync/SKILL.md) covers metadata queries and verified transfers. Copy the entire `skills/vaultsync` directory into your agent's skill directory to install it.
- [Finder setup](macos/README.md) covers building and registering the read-only provider and starting its per-user bridge. This developer setup requires a Mac.

## Embed the Go library

Install the module with `go get github.com/kon-rad/vaultsync` in your application. Open one archive root and use the same relative paths as the CLI. For example, a library caller can stream a text file to a writer:

```go
package example

import (
    "context"
    "io"

    "github.com/kon-rad/vaultsync"
)

func ReadNote(ctx context.Context, remote string, output io.Writer) error {
    archive, err := vaultsync.Open(remote)
    if err != nil {
        return err
    }
    return archive.Cat(ctx, "notes/field.txt", output)
}
```

Run `go doc .` in the checkout for the exported API.
