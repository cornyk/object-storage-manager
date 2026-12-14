# shellcheck shell=bash
# Shared helper: start a throw-away SeaweedFS S3 server on a private Docker network.
#   start_test_s3 <network> <container>
# Sets S3_ENDPOINT (reachable from containers on <network>), S3_AK and S3_SK, and
# registers an EXIT trap that removes the container and the network.
# MinIO no longer publishes public Docker images; SeaweedFS is a path-style
# S3 implementation that works well for tests.

S3_IMAGE="${OSM_S3_IMAGE:-chrislusf/seaweedfs:4.57}"
S3_AK=osmtest
S3_SK=osmtestsecret
# Restricted identities for permission tests, limited to the bucket S3_PERM_BUCKET:
# S3_RW_* may read, write and list objects (typical "read/write on one bucket");
# S3_NOLIST_* may read and write objects but not list them. Neither may list buckets.
S3_PERM_BUCKET=osm-perm
S3_RW_AK=osmrw
S3_RW_SK=osmrwsecret
S3_NOLIST_AK=osmnolist
S3_NOLIST_SK=osmnolistsecret

start_test_s3() {
  local net="$1" name="$2"
  # Globals: the EXIT trap runs after this function has returned.
  _S3_NET="$net" _S3_NAME="$name"
  _s3_cleanup() {
    docker rm -f "$_S3_NAME" >/dev/null 2>&1 || true
    docker network rm "$_S3_NET" >/dev/null 2>&1 || true
    rm -f "${_S3_CONF:-}"
  }
  trap _s3_cleanup EXIT
  _s3_cleanup
  docker network create "$net" >/dev/null

  _S3_CONF="$(mktemp)"
  local b="$S3_PERM_BUCKET"
  printf '{"identities":[
    {"name":"admin","credentials":[{"accessKey":"%s","secretKey":"%s"}],"actions":["Admin","Read","Write","List","Tagging"]},
    {"name":"rw","credentials":[{"accessKey":"%s","secretKey":"%s"}],"actions":["Read:%s","Write:%s","List:%s"]},
    {"name":"nolist","credentials":[{"accessKey":"%s","secretKey":"%s"}],"actions":["Read:%s","Write:%s"]}]}' \
    "$S3_AK" "$S3_SK" "$S3_RW_AK" "$S3_RW_SK" "$b" "$b" "$b" "$S3_NOLIST_AK" "$S3_NOLIST_SK" "$b" "$b" >"$_S3_CONF"
  chmod 644 "$_S3_CONF"
  docker run -d --name "$name" --network "$net" -v "$_S3_CONF":/etc/s3.json:ro "$S3_IMAGE" \
    server -dir=/data -s3 -s3.port=8333 -s3.config=/etc/s3.json -master.volumeSizeLimitMB=64 >/dev/null

  echo "Waiting for the S3 server..."
  # Any HTTP response (even 403) means the S3 gateway is up.
  if ! docker run --rm --network "$net" alpine:3.24.4 sh -c \
    "for i in \$(seq 60); do wget -q -S -O /dev/null -T 2 http://$name:8333/ 2>&1 | grep -q 'HTTP/' && exit 0; sleep 1; done; exit 1"; then
    echo "S3 server did not start" >&2
    docker logs "$name" 2>&1 | tail -20 >&2
    return 1
  fi
  # shellcheck disable=SC2034 # used by the scripts that source this file
  S3_ENDPOINT="http://$name:8333"
}
