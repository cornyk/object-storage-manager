# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.1.0] - 2026-12-11

### Added
- First release.
- Connections to AWS S3, Cloudflare R2, Alibaba Cloud OSS, Tencent Cloud COS, MinIO
  and other S3-compatible services from a local YAML config file.
- Folder browsing with paging, sorting and filtering.
- Upload of files and folders (dialog or drag-and-drop) with multipart upload and an
  existing-file check (skip existing / overwrite all / cancel); download of files,
  selections and folders; recursive delete; new folders; pre-signed links; image and
  text preview.
- Background tasks with progress and cancellation.
- Light, dark and system themes; English, Simplified Chinese and Traditional Chinese.
- Packages for macOS (amd64, arm64), Windows (amd64, arm64) and Linux (amd64, arm64;
  plain binary and .deb).
