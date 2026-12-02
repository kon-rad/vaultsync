# Working on VaultSync

VaultSync stores ordinary files in a user-selected archive and retrieves bytes on demand. The Go package owns transfer semantics. The CLI exposes them to users and agents. The macOS File Provider supplies a Finder view.

- Read the [specification](docs/specification.md) before changing path, verification, conflict, or cleanup behavior. Check the [implementation plan](docs/implementation-plan.md) for work that still needs a device or account test.
- Keep the command examples in the [README](README.md) and [agent skill](skills/vaultsync/SKILL.md) aligned with the normal CLI entry point.
- Use a fresh temporary directory and a local rclone backend for repeatable transfer tests. Never rely on credentials or a developer's personal remote in CI.
- Test retries, conflicting filenames, cancellation and source retention when changing transfers. A successful transfer must refer to the content verified at its reported remote path.
- Run `gofmt` on edited Go sources, `go test ./...` and `go vet ./...`. For changes under `macos/`, also build the app and extension and record which Finder interactions were exercised on a signed installation.
