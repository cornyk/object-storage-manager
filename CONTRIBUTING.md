# Contributing

Thanks for helping! Bug reports, translations and pull requests are all welcome.
Issues and pull requests may be written in English or Chinese.

## Before you start

- For anything bigger than a small fix, please open an issue first so we can agree
  on the approach.
- Keep the project small: it is a focused desktop tool with no frontend build step
  and few dependencies. New dependencies need a good reason.

## Development setup

You need Go 1.27+ and the Wails CLI (`go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.2`),
or just Docker — `scripts/dev.sh <command>` runs any command in a container with the
full toolchain.

```sh
wails dev                          # run the app with live reload
scripts/test.sh                    # all tests, including integration tests (needs Docker)
scripts/dev.sh go test ./...       # unit tests only
```

On Linux, add `-tags webkit2_41` to `go` and `wails` commands (the Docker helper
already does).

## Pull request checklist

- `gofmt` clean, `go vet ./...` passes, and `scripts/test.sh` passes.
- Bug fixes come with a test that fails without the fix.
- **Every user-visible string is translated** into `zh-CN`, `zh-TW` and `en`:
  backend messages in `internal/i18n/i18n.go`, UI strings in `frontend/i18n.js`.
  `go test ./internal/i18n` checks that keys exist and that each call passes the
  right number of arguments.
- UI changes work in light and dark themes and at the minimum window size
  (860×520). Screenshots in the PR description help a lot.
- Code comments are in English.
- If you changed dependencies, run `scripts/gen-notices.sh` to refresh
  `THIRD_PARTY_NOTICES.txt`.
- Add a line to the "Unreleased" section of `CHANGELOG.md`.

## Testing against real providers

Integration tests run against SeaweedFS by default. To run them against another
S3-compatible service, create a throw-away key with permission to create and delete
buckets, then:

```sh
OSM_TEST_ENDPOINT=https://... OSM_TEST_TYPE=r2 OSM_TEST_AK=... OSM_TEST_SK=... \
  go test ./internal/storage -run Integration -count=1
```

The tests create a bucket named `osm-test-<timestamp>` and delete it afterwards.

## Releasing

1. Update `productVersion` in `wails.json` and move the "Unreleased" changelog
   entries under the new version.
2. Tag the commit `vX.Y.Z` and push the tag. The workflow builds all packages and
   creates the GitHub release.
