# VaultSync implementation and verification plan

## Delivery boundaries

The first release targets personal Drive archives of ordinary files, a portable Go CLI, direct SD imports, and a read-only macOS Finder collection. The intended outputs are buildable source, usage instructions, a reusable agent skill and a reproducible local acceptance path. Each phase below has a check a maintainer can run independently. Hardware, Google-account and interactive Finder checks require their corresponding environments.

| Phase | Deliverable | Acceptance check |
|---|---|---|
| 1. Transfer core | Archive root, relative paths, rclone adapter, Go library and CLI | On a fresh local root, put, list, get, then compare the bytes. Repeat an identical upload. Submit different content under the same requested name and fetch both versions. |
| 2. Folder and card import | Tree import, repeated foreground reconciliation and macOS card enrollment | Start the watcher on a disposable tree, add and edit a file, restart it, and confirm each intended version is retrievable. Mount a test card, enroll it, unplug it, then reinsert and verify the imported files. |
| 3. Finder integration | Swift containing app, replicated provider, per-user bridge and development build instructions | Build on macOS. With a signed installation and a configured archive, register the domain, enumerate it, double-click a cloud-only item, compare the materialized bytes, remove the download, then reopen it. |
| 4. Agent and contributor experience | Machine-readable listings, operator examples, agent skill and public API documentation | Start from a fresh checkout and a local backend. Follow the README, run the agent's metadata filter, then fetch a selected object by its returned path. |
| 5. Production qualification | Evidence from two Google Drive clients, a physical card and signed Finder interactions | Record versions, quotas/errors encountered, the acceptance results below and any known limits. Release packaging can then carry the tested platform versions and configuration. |

## Reproducible acceptance sequence

1. Install the versions required by `go.mod` and a recent rclone. Run `go test ./...`, `go vet ./...`, and build the CLI. The [README](../README.md) contains a local-backend smoke test.
2. Repeat the CLI round trip on a disposable Google Drive folder authorized on two machines. Upload on A, list on B, restore on B, compare source and destination hashes, and confirm that the original upload remains visible in Drive.
3. Interrupt a large upload while the card remains attached. Retry it, inspect the returned path, verify the checksum and confirm that a retry produces one verified result for those bytes. Keep the resumable-transfer claim scoped to the rclone/Drive versions tested; restarting a new process may resend data.
4. Use two inputs with equal names and different content. Test both sequentially, then concurrently from two clients. Verify preservation of both sources and inspect the resulting Drive entries for duplicates and ambiguous lookup. Keep this separate from the local-backend concurrency test.
5. Follow the [card setup](card-import.md) on a disposable volume. Verify enrollment, insertion, successful direct import, duplicate insertion and disconnect during upload. Check that a second volume with the same label does not pick up the rule.
6. Follow the [Finder setup](../macos/README.md). Check normal `ls` of the provider directory, byte-for-byte retrieval, second open after eviction, cancellation during retrieval, and failure when an online-only item is opened offline. Confirm that read-only items retain that capability in Finder.
7. Repeat the metadata example with an agent and verify that inventory queries transfer metadata only. Test a path with spaces using JSON-aware tooling and verify that forbidden paths such as `../outside` fail. Report test failures and unexercised paths with the release record.

## Subsequent work

| Capability | Design decision and evidence needed |
|---|---|
| Offline catalog and incremental inventory | Persist Drive change tokens and a paginated inventory transactionally. Exercise token expiry, resume and rebuilt state against a large collection before claiming offline metadata availability. |
| Coordinated writers and editable Finder files | Define object-ID and revision semantics for rename, delete, conflict copies and pending edits. Test concurrent edits from Finder and another machine before enabling write capabilities. |
| Qualification of offline SD staging | Exercise the [staging helper](staging.md) on a large card. Verify the exact staged bytes and release only owned copies after verified upload. Simulate crashes before and after each transition and fill the staging disk. |
| Distribution of the macOS companion | Produce a signed, notarized build from a known revision. Install on a clean Mac, validate entitlements and test upgrade while cloud-only items exist. |

The initial archive remains useful while these capabilities are in development. Each additional capability has a data-integrity or platform check before it becomes part of the user contract.
