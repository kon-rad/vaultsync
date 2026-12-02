# VaultSync in Finder

The macOS companion displays one VaultSync collection as a read-only location in Finder. Browse names and sizes, double-click a file to download and open it, or use normal terminal commands inside the location. To upload, use the Go CLI on an ordinary folder or SD card. Finder edits, renames and deletes are disabled in this version.

## Build and connect

You need macOS 14 or later, Xcode, XcodeGen, Go, and rclone. Configure your collection and verify that `vaultsync ls` succeeds using the [CLI setup](../README.md). A normal Google Drive file supplies the MD5 digest required for verified Finder downloads. This version handles ordinary binary files. Export Google-native documents through Drive before archiving them.

1. From the repository root, build the bridge and generate the Xcode project.

   ```sh
   go build -o /tmp/vaultsync-finder-bridge ./macos/bridge
   cd macos
   xcodegen generate
   open VaultSyncFinder.xcodeproj
   ```

2. In Xcode, choose the same signing team for **VaultSyncFinder** and **VaultSyncProvider**. Set the project-level `VAULTSYNC_ID` to a bundle identifier owned by your team. In Signing & Capabilities, ensure that the app and extension share the same authorized App Group. Set `VAULTSYNC_GROUP` in both targets to that exact identifier if your group differs from the default. Build and run the **VaultSyncFinder** scheme. An unsigned build is sufficient for compilation checks. A provisioned app and extension are required for Finder use.

3. The app displays the full App Group directory. Run the following in Terminal, substituting your remote and the displayed path. Use this same remote whenever starting the bridge for this Finder location. Keep the process running while using Finder. If macOS asks for permission to access the group container, grant it to the process you launched.

   ```sh
   export VAULTSYNC_REMOTE='drive:VaultSync'
   /tmp/vaultsync-finder-bridge --group-container '/path/shown/in/the/app'
   ```

4. Click **Connect or refresh**. Enable the VaultSync File Provider in System Settings if prompted. Open **VaultSync** in Finder’s sidebar. Once connected you may close the app window. Select **Connect or refresh** after external uploads to request fresh folder and working-set listings.

## Use the location

Locate a folder in Finder, open Terminal there, and run `ls -lh` to list metadata. Double-clicking a file, reading it with `cat`, or copying it with `cp` requests the bytes. Use Finder’s **Remove Download** when available to evict a hydrated copy. An independent copy already made to Downloads stays in Downloads.

Cloud-only reads require a running bridge and access to the configured remote. Finder manages cached files and may initiate reads for previews. The CLI works independently of the File Provider. Use the CLI’s `get` when you want an explicit verified download.

## How it works

The Swift extension implements `NSFileProviderReplicatedExtension`. It requests a recursive catalog from a Go bridge over a Unix socket inside a mode-0700 directory in the shared App Group. The bridge imports the same Go library as the CLI and uses the rclone credentials of the user who launches it. Every location is bound to a digest of the configured remote name and collection path. Keep the account bound to that rclone remote consistent.

Opening a file streams bytes into File Provider’s temporary directory. The extension checks the requested content version, byte count, remote MD5 and successful stream completion before returning a file to macOS. Cancellation closes the socket and cancels the backend operation. Removing a local download uses Apple’s eviction mechanism. The bridge advertises archive entries without retaining an extra archive mirror.

Enumeration in this version reads the full catalog. Very large collections and high-latency remotes may take time to browse. There is no background push notification from Drive. Use the companion’s refresh button to signal remote changes. Production signing, notarized installer distribution and writable Finder documents are follow-up work.

## Verification

From the project root, run the protocol smoke test. It creates a temporary local rclone collection, builds the real Swift client and Go bridge, checks a multi-frame transfer and an empty file, and verifies that stale or deleted data fails hydration.

```sh
sh macos/Tests/smoke.sh
cd macos
xcodegen generate
xcodebuild -project VaultSyncFinder.xcodeproj -scheme VaultSyncFinder \
  -derivedDataPath /tmp/vaultsync-xcode CODE_SIGNING_ALLOWED=NO build
```

To verify system integration on a signed installation, upload a disposable clip through the CLI. Refresh Finder, list the file before opening it, open and play it, remove the download, then open it again. Test with the bridge stopped to confirm an unavailable cloud file reports a retrieval failure. These manual checks exercise macOS domain registration and hydration outside the protocol test.

## Troubleshooting

- **App Group unavailable** means the signed app’s entitlements, group identifier, or provisioning profile needs attention. Both targets must reference the same group.
- **Bridge unavailable** means the bridge is stopped, another user launched it, or its group path differs from the app’s. A crash may leave the socket file behind. With the old bridge stopped, remove only its leftover `Bridge/vault.sock` and restart.
- **Unix socket path too long** means the absolute socket path exceeds macOS’s Unix socket limit. Select a shorter authorized App Group identifier for both targets and regenerate the project.
- **Remote file changed** means the downloaded stream did not match the metadata macOS requested. Refresh the collection and retry.
