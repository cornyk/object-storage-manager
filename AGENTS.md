# Agent notes

Desktop client for S3-compatible object storage. Go + Wails v2 backend, plain
HTML/CSS/JS frontend (Alpine.js, no build step). See README.md for the user view and
CONTRIBUTING.md for the PR checklist.

## Commands (verified)

| Task | Command |
|------|---------|
| Unit tests | `scripts/dev.sh go test ./...` |
| All tests incl. integration (Docker) | `scripts/test.sh` |
| Vet / format | `scripts/dev.sh go vet ./...`, `scripts/dev.sh gofmt -l .` |
| Linux + Windows packages | `scripts/build.sh` (on Linux, via Docker): Linux amd64/arm64 binaries and .deb, Windows amd64/arm64 |
| macOS packages | `scripts/build.sh darwin` (macOS only) or the GitHub Actions workflow |
| GUI screenshots on Xvfb | `scripts/build.sh linux && scripts/gui-smoke.sh <dir> [scripts/gui-steps/readme.sh]` |
| Third-party notices | `scripts/gen-notices.sh` |

`scripts/dev.sh` runs commands in the `osm-dev` image (Go 1.27, Wails CLI, GTK/WebKit2GTK 4.1)
and sets `-tags=webkit2_41`. The host does not need Go. linux/arm64 is cross-compiled in a
separate `osm-dev-arm64` image (`build/docker/Dockerfile.arm64`), because the arm64 WebKit
dev packages conflict with the amd64 ones. `scripts/package-deb.sh` builds the .deb files;
the menu entry and icons are in `build/linux/`.

## Layout

- `main.go` – Wails setup; `app.go` config + browsing; `tasks.go` uploads/downloads/deletes
  as background tasks; `preview.go`; `settings.go` theme/language.
- `internal/config` – config location, strict YAML parsing, per-type defaults;
  `edit.go` rewrites single entries of the YAML node tree for the connection editor
  (keeps comments, never returns secrets, refuses to touch a file that does not parse).
- `internal/storage` – all S3 calls (aws-sdk-go-v2). UI-agnostic and tested against SeaweedFS.
- `internal/i18n` – backend messages; `frontend/i18n.js` – UI strings. Keep the three
  languages (zh-CN, zh-TW, en) in sync; tests check keys and argument counts.
- `frontend/` – `index.html`, `app.js` (one Alpine component), `icons.js`, `style.css`
  (theme tokens on `:root`, dark via `data-theme` or `prefers-color-scheme`).

## Conventions

- Code comments in English. User-visible text always through i18n.
- Credentials never reach the frontend (`ConnInfo` has no secrets).
- S3-compatibility: checksums `WhenRequired`; deletes use per-object `DeleteObject`
  (DeleteObjects sends CRC32 instead of Content-MD5 on recent SDKs).
- Downloads go through `SafeJoin` (no path traversal) and a `.osm-part` temp file.
- MinIO no longer publishes Docker images; tests use SeaweedFS (`scripts/lib-s3.sh`).
