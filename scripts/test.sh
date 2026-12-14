#!/usr/bin/env bash
# Run all tests: unit tests plus integration tests against a local
# S3-compatible server (SeaweedFS, see scripts/lib-s3.sh).
# Usage: scripts/test.sh [extra go test flags]
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
# shellcheck source=scripts/lib-s3.sh
source "$ROOT/scripts/lib-s3.sh"

NET=osm-test-net
start_test_s3 "$NET" osm-test-s3

OSM_DOCKER_ARGS="--network $NET -e OSM_TEST_ENDPOINT=$S3_ENDPOINT -e OSM_TEST_AK=$S3_AK -e OSM_TEST_SK=$S3_SK" \
  "$ROOT/scripts/dev.sh" go test ./... "$@"
