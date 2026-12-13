# Auto Snapshot Backup (`community.tool.auto-snapshot`)

An L3 Sidecar plugin for [Reims-Go](https://github.com/Nwflower/Reims-Go) that
creates restore points for your macOS virtual machines automatically after they
stop, and lets you snapshot a VM on demand from the plugin commands.

## Features

- **Auto snapshot after stop** — when a VM finishes shutting down, the sidecar
  creates a restore point named `<prefix>-YYYYMMDD-HHMMSS` (default prefix `auto`).
- **Manual commands**
  - `snapshot-now` — create a restore point for the selected VM now.
  - `list` — list all restore points for the selected VM.
  - `status` — review retention count, name prefix, and auto-snapshot switches.
- **Retention warning** — when the number of plugin-owned automatic snapshots
  exceeds the configured limit, you get a Reims-Go notification prompting manual
  cleanup.

## Permissions

| Permission    | Level | Why it is needed                                            |
| ------------- | ----- | ------------------------------------------------------------ |
| `vm:read`     | low   | List VMs and read existing snapshots.                       |
| `vm:control`  | high  | Create restore points.                                       |
| `ui:notify`   | low   | Show success / failure / retention notifications.          |

The plugin does **not** request QMP access, process spawn, filesystem access, or
network access.

## Current limitations

- The Reims-Go Host API does **not** expose a snapshot-delete method yet. Old
  snapshots cannot be removed automatically; clean them up manually in the
  Reims-Go VM snapshot panel.
- Restore to a snapshot is intentionally not exposed as a command here; use the
  built-in restore action in Reims-Go.

## Configuration

Settings are declared in `plugin.json` (`app` scope). The sidecar keeps a local
copy under its data directory in `config.json` with the following defaults:

| Key               | Type    | Default | Meaning                                             |
| ----------------- | ------- | ------- | --------------------------------------------------- |
| `afterStop`       | boolean | `true`  | Create a snapshot automatically after a VM stops.    |
| `keepCount`       | integer | `5`     | Warn when automatic snapshots exceed this count.    |
| `prefix`          | string  | `auto`  | Prefix for automatically generated snapshot names.   |
| `notifyOnSuccess` | boolean | `true`  | Notify on snapshot success or failure.               |

## Build & package

This sidecar depends only on the Go standard library.

```powershell
go build -o bin/auto-snapshot.exe ./cmd/auto-snapshot
```

Then pack and verify with the Reims-Go CLI:

```powershell
reims-go plugin doctor ./staging
reims-go plugin pack -out community.tool.auto-snapshot-<version>.zip ./staging
```

The bundled GitHub Actions workflow builds the Windows sidecar, packs the plugin,
runs the doctor gate, and publishes the `.zip` to a GitHub Release on `v*` tags.

## License

Apache-2.0.
