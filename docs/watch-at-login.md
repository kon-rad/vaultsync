# Watch an ordinary folder at Mac login

The foreground `vaultsync watch` command stops when its process exits. For continuous uploads from one directory, launchd can run the same command after you sign in. Finish the [CLI setup](../README.md), check that the local folder exists, and test the watch command in a terminal first.

The following macOS example creates a per-user LaunchAgent. Change `VAULTSYNC_SOURCE`, `VAULTSYNC_PREFIX` and `VAULTSYNC_REMOTE` before running it. Use a stable installed location for both executables. Python 3 writes the plist so spaces and other characters in paths are encoded correctly.

```sh
export VAULTSYNC_SOURCE="$HOME/Movies/Drone"
export VAULTSYNC_PREFIX='drone'
export VAULTSYNC_REMOTE='drive:VaultSync'

python3 - <<'PY'
import os, pathlib, plistlib, shutil

home = pathlib.Path.home()
label = "local.vaultsync.watch"
plist = home / "Library/LaunchAgents" / (label + ".plist")
log = home / "Library/Logs/VaultSync"
source = pathlib.Path(os.environ["VAULTSYNC_SOURCE"]).resolve(strict=True)
cli, rclone = shutil.which("vaultsync"), shutil.which("rclone")
if not source.is_dir() or not cli or not rclone:
    raise SystemExit("Install vaultsync and rclone and select an existing source directory")
plist.parent.mkdir(exist_ok=True, parents=True)
log.mkdir(exist_ok=True, parents=True)
env = {
    "VAULTSYNC_REMOTE": os.environ["VAULTSYNC_REMOTE"],
    "PATH": str(pathlib.Path(rclone).parent) + ":/usr/bin:/bin",
}
if "RCLONE_CONFIG" in os.environ:
    env["RCLONE_CONFIG"] = os.environ["RCLONE_CONFIG"]
with plist.open("xb") as output:
    plistlib.dump({
        "Label": label,
        "ProgramArguments": [cli, "watch", str(source), os.environ["VAULTSYNC_PREFIX"]],
        "EnvironmentVariables": env,
        "RunAtLoad": True,
        "KeepAlive": True,
        "StandardOutPath": str(log / "watch.log"),
        "StandardErrorPath": str(log / "watch-errors.log"),
    }, output)
PY
```

Start the job and inspect its output:

```sh
launchctl bootstrap "gui/$(id -u)" "$HOME/Library/LaunchAgents/local.vaultsync.watch.plist"
launchctl print "gui/$(id -u)/local.vaultsync.watch"
tail -f "$HOME/Library/Logs/VaultSync/watch.log"
```

A successful upload writes metadata to the log. Transfer or permission failures go to `watch-errors.log`. The source is sampled twice before a stable file is uploaded. The Mac must be awake with access to the source and remote. A protected directory or removable volume may require granting access to the process in macOS settings.

To stop watching and remove the login job:

```sh
launchctl bootout "gui/$(id -u)/local.vaultsync.watch"
rm "$HOME/Library/LaunchAgents/local.vaultsync.watch.plist"
```

This removes the job definition. Archived files stay in Drive and ordinary source files stay in the watched folder. For a specific card that comes and goes, use [card enrollment](card-import.md).
