# Stage footage for later upload

For a slow network or an early card ejection, queue a stable, finished camera directory into a private spool on the Mac. Install the helper with `go install ./cmd/vaultsync-stage`. It requires rclone on PATH. The queue step can run offline.

```sh
export VAULTSYNC_REMOTE='drive:VaultSync'
vaultsync-stage queue /Volumes/CAMERA/DCIM footage
# Eject only after the local verification success message.
vaultsync-stage drain
```

Queue stores file bytes, the destination remote and path, and a SHA-256 checksum. The command re-reads the card and the staged copy before reporting local verification. It skips symlinks and requires the source to remain unchanged during import. On an error keep the card; retrying reuses completed jobs. Queueing temporarily needs space for the imported data. Drain verifies the staged checksum, uploads, compares the returned remote file to the local bytes, and removes only its verified spool entry. An interruption before remote verification leaves the job for the next drain. Originals on the card or in an ordinary watched directory stay in place.

The spool defaults to the user config directory under `VaultSync/staging`. Override it with an absolute `VAULTSYNC_STAGING` pointing to a private directory separate from your source. Keep rclone's named remote associated with the same account until the queue drains. A hard crash can leave hidden temporary directories outside the ready queue. Staged mode currently requires an explicit drain invocation. For automatic direct imports see [card import](card-import.md).
