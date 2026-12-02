# VaultSync in Finder

The macOS companion displays one VaultSync archive as a read-only location in Finder. Browse names and sizes, double-click a file to download and open it, or use normal terminal commands inside the location. Upload through the Go CLI from an ordinary folder or SD card. Finder edits, renames and deletes are disabled in this version.

## Build

Use macOS 14 or later, Xcode, XcodeGen, Go, and rclone. Configure your collection and verify `vaultsync ls` using the [CLI setup](../README.md). Finder retrieves ordinary files with a remote MD5 checksum. Export Google-native documents before archiving them.

1. From the repository root, build the bridge and generate the Xcode project.

   ```sh
   go build -o /tmp/vaultsync-finder-bridge ./macos/bridge
   cd macos
   xcodegen generate
   open VaultSyncFinder.xcodeproj
   ```

2. Select the same signing team for **VaultSyncFinder** and **VaultSyncProvider**. Set the project-level `VAULTSYNC_ID` to a bundle identifier owned by your team. In Signing & Capabilities, ensure that the app and extension share the same authorized App Group. Set `VAULTSYNC_GROUP` to that identifier if your group differs from the default.
3. Build and run the **VaultSyncFinder** scheme. Use a signed host and extension for Finder.

## Pair and enable

The bridge accesses Drive with your existing rclone account. It listens exclusively on loopback, chooses a new port and TLS certificate per launch, and creates a private pairing file for the companion. Keep the bridge running while accessing cloud files in Finder. The pairing file is a credential and should stay off synced folders and out of logs.

In Terminal, choose an unused pairing file. Use the same path when selecting the file in the app.

```sh
export VAULTSYNC_REMOTE='drive:VaultSync'
/tmp/vaultsync-finder-bridge --pair-file "$HOME/.vaultsync-finder-pair.json"
```

Click **Choose pairing file** and select the generated file. Use Command-Shift-G in the picker to enter the path. Click **Connect or refresh**. Enable VaultSync in macOS System Settings under **General → Login Items & Extensions → File Providers** if required. Once connected, you may close the app window.

Alternatively, set up a signed build entirely from Terminal up to the macOS approval step:

```sh
app='/path/to/VaultSyncFinder.app/Contents/MacOS/VaultSyncFinder'
"$app" --pair < "$HOME/.vaultsync-finder-pair.json"
"$app" --connect
"$app" --location
```

After a bridge restart, pair the new file and connect again. A clean shutdown removes the bridge’s pairing file. After a crash, choose a fresh file path or remove the old file once you establish its bridge has stopped.

## Use the location

`--location` prints the actual path managed by File Provider. After enabling the extension, list files there with `ls -lh`. Opening a file, reading it with `cat`, or copying it with `cp` requests the bytes. To release the cached content, use **Remove Download** in Finder or the host’s eviction command:

```sh
"$app" --evict 'clips/flight.mov'
```

An independent copy already made to Downloads stays in Downloads. The CLI’s `vaultsync get` works independently of Finder. Cloud-only reads require the bridge and network access to the remote. Finder may read bytes for previews.

Select **Connect or refresh** after external uploads to request fresh listings. To remove the local domain and pairing, run `"$app" --disconnect` while its bridge is running. The archive remains available on the remote.

## Architecture

The Swift extension implements `NSFileProviderReplicatedExtension`. Its requests reach the Go library through a TLS 1.3 bridge bound to 127.0.0.1. The signed app validates the supplied pairing against the running bridge before saving it in the shared App Group. The extension verifies the server certificate fingerprint before sending its per-run bearer credential. The bridge itself needs no App Group access. Each domain is bound to the configured remote name and collection path. Keep the account behind that remote consistent.

Opening a file streams it into File Provider’s temporary directory. The extension checks the requested version, byte count, MD5 and successful transfer completion before returning it to macOS. Cancelling closes the channel and cancels the backend operation. Removing a local download uses Apple’s eviction mechanism.

Enumeration reads the full catalog on request. Large collections may take time to browse. The bridge currently supports one collection per pairing and the app exposes one paired bridge at a time. Push notifications, writable Finder documents and a notarized installer remain follow-up work.

## Verification

From the project root:

```sh
sh macos/Tests/smoke.sh
cd macos
xcodegen generate
xcodebuild -project VaultSyncFinder.xcodeproj -scheme VaultSyncFinder \
  -derivedDataPath /tmp/vaultsync-xcode CODE_SIGNING_ALLOWED=NO build
```

The protocol test launches a real Go bridge against a disposable local rclone collection. It checks certificate and token rejection, lists metadata through Swift, fetches a multi-frame file and an empty file, and rejects changed bytes and a deleted empty file.

For a system test, pair the signed app with a disposable collection, connect, enable the File Provider, and run `ls -lO` on a cloud-only file. Read it, evict it, confirm the `dataless` flag returns, and read it again. Signed pairing, registration, location resolution and disconnection were exercised on the development Mac. System hydration there requires enabling the provider; macOS reported File Provider error -2011 while it was disabled.

## Troubleshooting

- **Pairing failed** means the bridge stopped, the pairing is stale, the certificate pin differs, or the remote listing failed. Use the current pairing file and run `vaultsync ls` against the same remote.
- **App Group unavailable** means the signed host’s group identifier, entitlements or provisioning needs attention. Both targets must use the same group.
- **Sync is not enabled** or a new mount that times out during listing means macOS may still require the File Provider switch. Enable VaultSync and refresh.
- **Remote file changed** means the bytes did not match the requested version. Refresh and retry.
