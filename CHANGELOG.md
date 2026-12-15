# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.1.1] - unreleased

### Added
- Disconnect button, next to the refresh button and on the connection in the list: it
  goes back to the choice of a connection.
- Resizable connection list and preview: drag the divider, double-click to reset.

### Changed
- The app no longer opens the connection by itself when there is only one.
- Editing a connection that is not open no longer opens it.
- The macOS app is named "Object Storage Manager.app" instead of
  "object-storage-manager.app". Delete the old one after installing this version.

### Fixed
- Windows: the text in the opened language list touched the left border.
- The preview could show the file of the previous connection when both have that path.
- Comments were lost when a connection was added to a config file that held nothing else,
  or with a comment behind `connections:`.

## [0.1.0] - 2026-12-11

### Added
- First release.
- Connections to AWS S3, Cloudflare R2, Alibaba Cloud OSS, Tencent Cloud COS, MinIO
  and other S3-compatible services. Each connection opens one bucket, optionally at a
  start folder (no ListBuckets permission needed). Connections are stored in a local
  YAML file that can be edited in the app (add, edit, test, duplicate, delete) or by
  hand. Keys scoped to one bucket are enough; without the list permission the app
  names the missing permission, and uploads still check for existing objects.
- Folder browsing with paging, sorting and filtering.
- Upload of files and folders (dialog or drag-and-drop) with multipart upload and an
  existing-file check (skip existing / overwrite all / cancel); download of files,
  selections and folders; recursive delete; new folders; pre-signed links; image and
  text preview.
- Background tasks with progress and cancellation.
- Light, dark and system themes; English, Simplified Chinese and Traditional Chinese.
- Packages for macOS (amd64, arm64), Windows (amd64, arm64) and Linux (amd64, arm64;
  plain binary and .deb).
