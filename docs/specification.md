# VaultSync technical specification

## User contract

A collection has one remote root. A Mac can upload source files, another machine can list the same collection, and either can fetch selected content. New data enters via an ordinary source directory, a mounted card or an explicit upload. The archive is append-oriented. A file disappearing from an input directory leaves the independent copy in the archive.

| User action | Where bytes live after success |
|---|---|
| List the archive | File bytes remain in the archive. The client receives metadata. |
| Upload or import | The source and a verified archive object both exist. |
| Download | The archive and an independent local working copy both exist. |
| Open an online-only Finder item | macOS can materialize the selected file. |
| Release a Finder download | macOS may evict managed bytes. The archive object and Finder entry remain. |

A collection targets regular binary or text files. Examples include photos, videos, PDFs and Markdown. Treat Google Workspace-native documents, shortcuts, duplicate Drive names, resource forks, extended attributes, symlinks and directory metadata as distinct filesystem capabilities. An application needing byte-identical backups should test the formats and metadata it relies on.

## Components and data flow

1. The public Go library accepts an archive root and relative item paths. Its rclone adapter invokes the executable with argument vectors. A named Google Drive remote uses rclone's OAuth configuration. An absolute local root provides an isolated acceptance-test fixture.
2. The CLI exposes library operations with process exit status, metadata on stdout for listings and bytes on stdout for streaming. A relative catalog path can be passed directly back to a transfer operation.
3. The importer walks a selected source tree and maps its relative file paths under an optional destination prefix. Its watch mode repeats reconciliation while running. An event log or a previously running service is unnecessary for detecting files present at restart.
4. The macOS companion registers a File Provider domain. Its extension requests metadata and content through a private per-user bridge. The user configures Drive access once through rclone. The bridge keeps credential handling outside the Finder extension. [Finder implementation and setup](../macos/README.md)

## Interface and identity

| Command | Inputs and intended behavior |
|---|---|
| `ls [PREFIX]` | Recursive directory inventory rooted at the selected prefix. Each item includes a collection-relative path and a file/directory discriminator. |
| `cat PATH` | Stream one object's bytes to stdout. A downstream consumer should check the process exit status. |
| `get PATH NEW_LOCAL_FILE` | Materialize one object at a caller-chosen local destination. Use a new filename. |
| `put LOCAL_FILE PATH` | Upload and verify a regular file. Report the actual archive path. |
| `check LOCAL_FILE PATH` | Compare the local and remote content and return failure for a mismatch. |
| `import FOLDER [PREFIX]` | Process the existing files under a folder or mounted card. |
| `watch FOLDER [PREFIX]` | Reconcile that tree repeatedly. `VAULTSYNC_INTERVAL` controls the interval. |

The catalog uses paths for CLI lookup. A user should place a VaultSync archive in its own Drive folder. Google Drive allows duplicate names, and a path-based command cannot select between arbitrary duplicate entries. For multi-machine imports, prefixes such as `shoots/camera-a` and `shoots/camera-b` give independent writers disjoint namespaces. The Go API carries a `context.Context` so callers can cancel work.

## Verification and recovery

The acceptance condition for an ordinary file is equal byte length and a matching content digest between the file being uploaded and the remote object. A matching filename or modification date is insufficient. Checksums detect accidental corruption; an MD5 match is unsuitable as proof against deliberately forged content. For a collision the archive should preserve the existing version and expose the saved version's path to the caller. A later retry of the same content should avoid creating additional copies.

| Condition | Required outcome |
|---|---|
| Drive offline, credentials rejected, quota exhausted | Report a transfer failure and retain the input for retry. |
| Input disappears during transfer | Keep completed archive objects. Return or surface the failure for the current file. Reinsert a card or restore the source, then retry. |
| Input changes while being copied | Avoid reporting a different version as verified. Retrying must preserve available source and archive versions. |
| Interrupted local download | Avoid presenting a partial download as a completed working copy. |
| Target local filename already exists | Preserve the existing file and report the conflict. |
| Source deletion, unplugged card | Retain the archived data. |

Watching is appropriate for completed files. Producers that control their import pipeline should finish writes in a separate staging directory, close the files, then publish them to the watched folder. A polling interval cannot establish that an unrelated application has finished editing. For important concurrent writers, publish into separate per-machine prefixes. Cross-machine transactional claims require an atomic backend primitive and a dedicated contention test.

## Finder, agents and disk usage

A read-only Finder domain supports browsing and on-demand content access. Metadata enumeration supplies names and sizes. Opening, previewing, copying or reading may materialize bytes. A plain watched directory retains its original files. The first implementation handles local archival through explicit file selection and verified uploads. The [staging helper](staging.md) owns the staged copy, so it can remove that copy after verified upload. The original card remains under the user’s control.

Agents should query a directory with `ls`, select by metadata, and issue a content read only when the question needs it. Content search across all remote files would download or index data and requires a separately defined workflow. [Agent operating instructions](../skills/vaultsync/SKILL.md)

## External interfaces

- [rclone Google Drive backend, scopes, hashes and duplicate names](https://rclone.org/drive/)
- [Apple File Provider lifecycle and eviction](https://developer.apple.com/documentation/fileprovider/synchronizing-the-file-provider-extension)
- [Google Drive upload protocols](https://developers.google.com/workspace/drive/api/guides/manage-uploads)

## Enrolled removable media

The macOS card helper binds the import rule to a selected volume UUID, source directory and destination prefix. Its user launchd job starts direct imports when the enrolled card is available. Device identity and the mounted volume path are resolved separately so another disk with the same display name cannot silently acquire the enrollment. Direct mode requires the card to stay attached through verification. [Card enrollment and diagnostics](card-import.md)
