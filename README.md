# Object Storage Manager

[简体中文](README.zh-CN.md) · English

A small, fast desktop client for S3-compatible object storage — AWS S3, Cloudflare R2,
Alibaba Cloud OSS, Tencent Cloud COS, MinIO and anything else that speaks the S3 API.

Connections live in a local config file, so there is no server, no account and no
login: start the app, pick a bucket, get to work.

![Browsing a bucket in the light theme](docs/screenshots/browse-light-en.png)

<p align="center">
  <img src="docs/screenshots/browse-dark-zh-CN.png" width="49%" alt="Dark theme, Simplified Chinese">
  <img src="docs/screenshots/delete-modal.png" width="49%" alt="Delete confirmation">
</p>

## Features

- **Connections** that open one bucket each, optionally at a start folder, so keys
  limited to a bucket or folder just work. Add, edit, test and duplicate them in the
  app, or edit the YAML file by hand.
- **Browse** buckets as folders, with breadcrumbs, sorting, filtering and paging for large folders.
- **Upload** files and whole folders via dialog or drag-and-drop. Large files use parallel
  multipart upload. When files already exist you choose: skip them, overwrite all, or cancel.
- **Download** a file, a selection or entire folders. Partial files never appear on disk,
  and existing local files are never overwritten.
- **Delete** files and folders (recursively), **create folders**, and **copy pre-signed
  links** valid for 15 minutes up to 7 days.
- **Preview** images and text files right in the app.
- Every transfer is a background task with progress and **cancel**.
- **Adjustable layout**: drag the edges of the connection list and the preview
  (double-click an edge to reset it).
- **Light, dark or system theme**, and **English, Simplified Chinese and Traditional Chinese**.
- Native builds for **macOS (Intel and Apple silicon), Windows and Linux**, around 10–20 MB.

## Supported storage

Everything goes through the S3 API. The `type` field only selects sensible defaults:

| `type`  | Service                | Defaults and notes |
|---------|------------------------|--------------------|
| `s3`    | AWS S3                 | `endpoint` optional; region defaults to `us-east-1` |
| `r2`    | Cloudflare R2          | region `auto`, path-style |
| `oss`   | Alibaba Cloud OSS      | region inferred from the endpoint; virtual-hosted style only |
| `cos`   | Tencent Cloud COS      | region inferred from the endpoint; bucket names include the APPID (`name-1250000000`) |
| `minio` | MinIO, SeaweedFS, Ceph RGW, Garage… | path-style |
| `other` | any S3-compatible API  | you choose `region` and `path_style` |

## Installation

Download the package for your system from the
[Releases](../../releases) page.

| System | Package | Notes |
|--------|---------|-------|
| macOS (Apple silicon) | `osm-<version>-darwin-arm64.zip` | Unzip and move the app to Applications. The app is not notarized: the first time, right-click it and choose **Open**, or run `xattr -dr com.apple.quarantine "/Applications/Object Storage Manager.app"`. |
| macOS (Intel) | `osm-<version>-darwin-amd64.zip` | Same as above. |
| Windows 10/11 (x64) | `osm-<version>-windows-amd64.exe` | Uses the WebView2 runtime that ships with Windows 10/11. The binary is unsigned, so SmartScreen may ask once: **More info → Run anyway**. |
| Windows 11 (ARM) | `osm-<version>-windows-arm64.exe` | Same as above. |
| Debian 12+ / Ubuntu 22.04+ | `object-storage-manager_<version>_amd64.deb`<br>`object-storage-manager_<version>_arm64.deb` | `sudo apt install ./object-storage-manager_<version>_<arch>.deb` installs the dependencies and adds a menu entry. Remove with `sudo apt remove object-storage-manager`. |
| Other Linux | `osm-<version>-linux-amd64`<br>`osm-<version>-linux-arm64` | A single binary. Needs GTK 3, WebKit2GTK 4.1 and glibc 2.34+. Run `chmod +x` once. |

## Configuration

Each connection opens **one bucket**, optionally at a start folder. The app never
calls ListBuckets, so keys limited to a single bucket, or to one folder in it, work
as they are.

**In the app:** click **+** next to *Connections* to add one, or hover a connection
and click the pencil to edit, duplicate or delete it. **Test** checks the bucket and
start folder with the entered keys before you save. When editing, leave the secret
empty to keep the stored one: stored secrets are never shown in the app.

![Connection editor](docs/screenshots/conn-editor-en.png)

**In the config file:** connections live in a YAML file that you can also edit by hand
(**Open config** opens it in your text editor; click **Reload** afterwards). The app
only rewrites the entry you change and keeps your comments. On first start it writes
a commented template here:

| System  | Location |
|---------|----------|
| macOS   | `~/Library/Application Support/osm/config.yaml` |
| Windows | `%AppData%\osm\config.yaml` |
| Linux   | `~/.config/osm/config.yaml` (or `$XDG_CONFIG_HOME/osm/config.yaml`) |

Set `OSM_CONFIG=/path/to/config.yaml` to use a different file.

```yaml
connections:
  - name: Production R2
    type: r2
    endpoint: https://<account_id>.r2.cloudflarestorage.com
    bucket: images
    access_key_id: "..."
    secret_access_key: "..."

  - name: Team A logs on OSS
    type: oss
    endpoint: https://oss-cn-hangzhou.aliyuncs.com
    bucket: company-data
    prefix: team-a/logs          # the key may only access this folder
    access_key_id: "..."
    secret_access_key: "..."
```

| Field | Required | Description |
|-------|----------|-------------|
| `name` | yes | Display name, unique |
| `type` | no | See the table above; defaults to `other` |
| `endpoint` | for all but `s3` | `http(s)://` service URL |
| `region` | no | Defaults per type |
| `bucket` | yes | The bucket this connection opens |
| `prefix` | no | Start folder; browsing stays inside it |
| `access_key_id`, `secret_access_key` | yes | Credentials |
| `session_token` | no | For temporary credentials |
| `path_style` | no | Force path-style (`true`) or virtual-hosted (`false`) addressing |

### Permissions

A key scoped to the one bucket is enough; the app never needs to list buckets or
change bucket settings.

| Feature | AWS S3 / MinIO / R2 | Alibaba Cloud OSS | Tencent Cloud COS |
|---------|---------------------|-------------------|-------------------|
| Browse folders, test the connection | `s3:ListBucket` | `oss:ListObjects` | `cos:GetBucket` |
| Preview, download, pre-signed links | `s3:GetObject` | `oss:GetObject` | `cos:GetObject`, `cos:HeadObject` |
| Upload, new folder | `s3:PutObject` | `oss:PutObject` | `cos:PutObject` and the multipart upload actions |
| Clean up cancelled large uploads (optional) | `s3:AbortMultipartUpload` | `oss:AbortMultipartUpload` | `cos:AbortMultipartUpload` |
| Delete | `s3:DeleteObject` | `oss:DeleteObject` | `cos:DeleteObject` |

Without the list permission the app cannot show folder contents, so it is of little
use: it says which permission is missing, and only uploading still works. Ask for
the list permission on the bucket (or on the start folder) as well.

Unknown keys are rejected, so a typo such as `acess_key_id` is reported instead of
being silently ignored. UI preferences (theme, language) are stored next to the config
in `settings.json`.

> **Security:** credentials are stored in plain text in this file, readable only by
> your user (mode 0600). Use keys with the narrowest permissions that work for you,
> and never commit the file. Anyone holding a pre-signed link can download that
> object until the link expires.

## Keyboard shortcuts

| Action | Shortcut |
|--------|----------|
| Open folder / preview file | Double-click |
| Select several / a range | Ctrl/⌘-click, Shift-click |
| Select all | Ctrl/⌘ + A |
| Filter loaded items | Ctrl/⌘ + F |
| Refresh | F5, Ctrl/⌘ + R |
| Up one folder | Backspace |
| Delete selection | Delete, ⌘ + Backspace |
| Confirm / close dialog | Enter / Esc |

## Building from source

Requirements: Go 1.27+ and the [Wails](https://wails.io) CLI v2.17.2. There is no
frontend build step — the UI is plain HTML, CSS and JavaScript with a vendored copy
of Alpine.js, so Node.js is not needed.

```sh
go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.2
wails dev                                   # run with live reload
scripts/build.sh                            # release packages into dist/
```

- **macOS** builds both architectures with `scripts/build.sh darwin` (Xcode command line tools required).
- **Windows** builds can be cross-compiled from macOS or Linux (`scripts/build.sh windows`).
- **Linux** builds need `libgtk-3-dev` and `libwebkit2gtk-4.1-dev`, plus `-tags webkit2_41`.

No Go on your machine? Every script falls back to a Docker image with the full
toolchain: `scripts/dev.sh <command>` runs any command inside it, and
`scripts/build.sh` on Linux produces the Linux and Windows packages that way.
macOS packages can only be built on a Mac; the GitHub Actions workflow
([`.github/workflows/build.yml`](.github/workflows/build.yml)) builds every
package (macOS, Windows and Linux, each for x86-64 and ARM64) on every push and attaches them to a release for every `v*` tag.

## Development

```sh
scripts/test.sh        # all tests: unit, integration, UI (starts a SeaweedFS S3 server in Docker)
scripts/dev.sh go test ./...   # unit tests only
scripts/build.sh linux && scripts/gui-smoke.sh /tmp/shots   # screenshot the real app on Xvfb
```

```
main.go, app.go, tasks.go, preview.go, settings.go   Wails bindings (window.go.main.App)
internal/config    config file: locate, parse, validate, per-type defaults
internal/storage   S3 operations: listing, transfers, deletes, pre-signed URLs
internal/i18n      backend messages in zh-CN / zh-TW / en
frontend/          index.html, app.js (Alpine.js), i18n.js, icons.js, style.css
scripts/           build, test and screenshot helpers
```

See [CONTRIBUTING.md](CONTRIBUTING.md) before opening a pull request.

## Known limitations

- Rename and move are not supported yet (S3 has no rename; it is copy + delete).
- The filter box only searches items that are already loaded in the current folder.
- Text preview expects UTF-8; other encodings are reported as not previewable.
- Deleting a very large folder first lists every object in it, which takes a while.

## License

[MIT](LICENSE). Third-party components and their licenses are listed in
[THIRD_PARTY_NOTICES.txt](THIRD_PARTY_NOTICES.txt).
