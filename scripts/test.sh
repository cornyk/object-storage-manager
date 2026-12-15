#!/usr/bin/env bash
# Run the tests: unit tests plus integration tests against a local
# S3-compatible server (SeaweedFS, see scripts/lib-s3.sh).
# Usage: scripts/test.sh                              everything that must pass before a commit or a
#                                                     release: format, vet, all Go and UI tests;
#                                                     skipped tests count as failures
#        scripts/test.sh <go test flags>              Go tests only, e.g. -run Integration
set -euo pipefail
full=0; [ $# -gt 0 ] || full=1
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
# shellcheck source=scripts/lib-s3.sh
source "$ROOT/scripts/lib-s3.sh"

NET=osm-test-net
start_test_s3 "$NET" osm-test-s3

with_servers() {
  OSM_DOCKER_ARGS="--network $NET -e OSM_TEST_ENDPOINT=$S3_ENDPOINT -e OSM_TEST_AK=$S3_AK -e OSM_TEST_SK=$S3_SK \
  -e OSM_TEST_PERM_BUCKET=$S3_PERM_BUCKET -e OSM_TEST_RW_AK=$S3_RW_AK -e OSM_TEST_RW_SK=$S3_RW_SK \
  -e OSM_TEST_NOLIST_AK=$S3_NOLIST_AK -e OSM_TEST_NOLIST_SK=$S3_NOLIST_SK" \
    "$ROOT/scripts/dev.sh" "$@"
}
if [ "$full" = 1 ]; then
  # shellcheck source=scripts/lib-fulltest.sh
  source "$ROOT/scripts/lib-fulltest.sh"
  full_tests with_servers
else
  with_servers go test ./... "$@"
fi
