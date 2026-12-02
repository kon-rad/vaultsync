#!/bin/sh
set -eu
cd "$(dirname "$0")/../.."
scratch=$(mktemp -d /tmp/vsync.XXXXXX)
pid=
cleanup() {
    if [ -n "$pid" ]; then kill "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true; fi
    rm -rf "$scratch"
}
trap cleanup EXIT
mkdir -p "$scratch/group" "$scratch/collection/clips"
dd if=/dev/urandom of="$scratch/collection/clips/original.bin" bs=65536 count=8 2>/dev/null
touch "$scratch/collection/empty"
go build -o "$scratch/bridge" ./macos/bridge
swiftc macos/Shared/Bridge.swift macos/Tests/BridgeSmoke.swift -o "$scratch/client"
VAULTSYNC_REMOTE="$scratch/collection" "$scratch/bridge" --group-container "$scratch/group" &
pid=$!
for _ in 1 2 3 4 5; do [ ! -S "$scratch/group/Bridge/vault.sock" ] || break; sleep 1; done
"$scratch/client" "$scratch"
