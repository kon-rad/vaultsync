---
name: vaultsync
description: Browse a VaultSync archive by metadata, fetch or stream a selected file, verify an upload, and import a mounted SD card through the VaultSync CLI.
---

# Use a VaultSync archive

Resolve the collection from the user's request or the existing `VAULTSYNC_REMOTE` setting. It is a named rclone remote folder such as `drive:VaultSync`, or an absolute local test root. Use the same environment for every command in a task. A configured archive path is sufficient; leave authentication to rclone.

## Answer inventory and content questions

Run `vaultsync ls` for the root or `vaultsync ls "drone"` for a directory. The result is a JSON array. Filter by `path`, `size`, `modified` or `isDir`. For example, this lists candidate videos without fetching their contents:

```sh
vaultsync ls drone | jq '[.[] | select(.isDir == false and (.path | ascii_downcase | endswith(".mov")))]'
```

Quote paths, including those containing spaces. Treat every filename as data when constructing program arguments. Read a selected text file with `vaultsync cat "notes/field.txt"`. Capture stdout for the bytes and check the command's exit status. To obtain a working copy, pass a **new local filename** to `vaultsync get "notes/field.txt" "/path/to/copy.txt"`. Pipe or direct binary data to its intended consumer.

## Upload or import

- `vaultsync put "/path/to/clip.mov" "drone/clip.mov"` uploads one file. Record the returned path, which may differ when another version already occupies the requested name.
- `vaultsync check "/path/to/clip.mov" "drone/clip.mov"` compares source and archive. Supply the actual returned path when verifying a particular upload.
- `vaultsync import "/Volumes/CAMERA/DCIM" "drone/shoot-01"` imports a mounted card directly. Use the user's intended card and destination. For a missing card or failed transfer, report which import is incomplete. A verified transfer leaves the source intact.
- `vaultsync watch "/path/to/folder" "incoming"` runs continuously. Use it when ongoing watching is requested. A one-time import completes and exits.

For offline ingest with early ejection, use `vaultsync-stage queue /Volumes/CARD/DCIM drone` and wait for local verification. The later `vaultsync-stage drain` uploads the queue and releases verified staging copies.

For automatic import on card insertion, use the macOS `vaultsync-card` helper only when ongoing enrollment is requested. With the remote set, run `vaultsync-card enroll /Volumes/CARD DCIM drone` using the actual mount point, source folder and destination prefix. `vaultsync-card disable` turns off the job.

An ordinary local folder has no cloud placeholders. The Finder-managed collection can expose remote filenames to regular file tools, and content reads can fetch large files. Prefer the metadata CLI for inventory questions. Report the verified path or specific failure. A successful upload does not authorize deleting a source or erasing a card.
