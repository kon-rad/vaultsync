# Automatic SD card import on macOS

Install the two binaries into a persistent directory on your PATH, configure your rclone Drive remote, then insert your card. In a logged-in desktop session run:

```sh
go install ./cmd/vaultsync ./cmd/vaultsync-card
export PATH="$(go env GOPATH)/bin:$PATH"
export VAULTSYNC_REMOTE='drive:VaultSync'
vaultsync-card enroll '/Volumes/CAMERA' DCIM footage
tail -f "$HOME/Library/Logs/VaultSync/card.log"
```

This opts in one volume UUID, its mount path, one source directory relative to the mount root, and a collection prefix. Use a dedicated prefix per camera if their names overlap. The worker runs at login, checks the mount every five seconds, imports an already-inserted card at startup, and retries a failed import after a minute. Leave the card inserted and the footage unchanged until verification completes. Each successful import logs a safe-to-eject message. On a fast reinsertion that the polling interval misses, or after adding files to a mounted card, run the manual import command below.

```sh
vaultsync import '/Volumes/CAMERA/DCIM' footage
vaultsync-card disable
```

Disabling removes the login job and its enrollment. Enroll again if the mount name or UUID changes after reformatting. The worker stores the remote name, binary paths and optional rclone config path in a private LaunchAgent plist. Use a named rclone remote with credentials in rclone's config; never embed secrets in a remote argument. macOS may require permission for the worker to read removable volumes. Review the log for access errors. Keeping the card until verification finishes avoids a full staging copy on the Mac. VaultSync leaves card originals in place.
