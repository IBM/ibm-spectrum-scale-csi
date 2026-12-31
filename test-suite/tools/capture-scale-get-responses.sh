#!/usr/bin/env bash
# READ-ONLY capture of real Scale REST API v3 responses for every GET endpoint in the
# saved OpenAPI spec (testdata/scale-apis/openapi/main.swagger.json).
#
# Only HTTP GET is issued. Nothing is created, changed or deleted on the cluster.
#
# Usage:
#   TS_SCALE_URL=https://host:46443 TS_SCALE_USER=root TS_SCALE_PASSWORD=... \
#   [TS_FS=fs1] [TS_INSECURE=1] ./capture-scale-get-responses.sh [outdir]
#
# Default outdir: testdata/scale-apis/openapi
#   get-endpoints.tsv            id, http code, kind (sync|lro), path called
#   get-responses/<id>.<http>.json   {"command": "<curl that produced it>", "http_status",
#                                     "kind", "response"} - command comes first
# Long-running operations (Google LRO) are followed until done; the stored file is the
# final operation (done/response/error). Path ids that cannot be discovered on the
# cluster are replaced by "none", so the stored answer is then the v3 error shape.
# Requires curl and jq. The password is passed to curl through a config file on a
# pipe, never on argv. Review the output before sharing (host/cluster names).
set -u

: "${TS_SCALE_URL:?set TS_SCALE_URL (e.g. https://host:46443)}"
: "${TS_SCALE_USER:?set TS_SCALE_USER}"
: "${TS_SCALE_PASSWORD:?set TS_SCALE_PASSWORD}"
FS="${TS_FS:-fs1}"
HERE="$(cd "$(dirname "$0")" && pwd)"
OUT="${1:-$HERE/../testdata/scale-apis/openapi}"
SPEC="$OUT/main.swagger.json"
BASE="${TS_SCALE_URL%/}/scalemgmt/v3"
RDIR="$OUT/get-responses"
[ -f "$SPEC" ] || { echo "missing $SPEC" >&2; exit 1; }
command -v jq >/dev/null || { echo "jq is required" >&2; exit 1; }
mkdir -p "$RDIR"

TLS=()
if [ "${TS_INSECURE:-0}" = "1" ]; then TLS=(-k); elif [ -n "${TS_CACERT:-}" ]; then TLS=(--cacert "$TS_CACERT"); fi

TMP="$(mktemp)"; trap 'rm -f "$TMP"' EXIT

# fetch <path-with-query>  -> body in $TMP, http code on stdout
fetch() {
  curl -sS "${TLS[@]}" -m 120 -X GET -H 'Accept: application/json' \
       -K <(printf 'user = "%s:%s"\n' "$TS_SCALE_USER" "$TS_SCALE_PASSWORD") \
       -o "$TMP" -w '%{http_code}' "$BASE$1" 2>/dev/null || echo "000"
}

urlenc() { jq -rn --arg v "$1" '$v|@uri'; }

# is_op: body in $TMP is a long-running operation
is_op() { jq -e 'type=="object" and has("name") and has("metadata") and has("done")' "$TMP" >/dev/null 2>&1; }

# follow: poll the operation in $TMP until done (max ~2 min)
follow() {
  local i name
  for i in $(seq 1 60); do
    [ "$(jq -r '.done // false' "$TMP")" = "true" ] && return 0
    name="$(jq -r '.name' "$TMP")"
    sleep 2
    fetch "/operations/$(urlenc "$name")" >/dev/null
  done
}

# first <path> <jq-expr>  -> first value, or "none"
first() {
  local v
  fetch "$1" >/dev/null
  is_op && follow
  v="$(jq -r "$2 // empty" "$TMP" 2>/dev/null | head -1)"
  echo "${v:-none}"
}

# ---- discover real ids so positive responses are captured -------------------------------
SNAP="$(first "/filesystems/$FS/snapshots" '.snapshots[0].name // .response.snapshots[0].name')"
DISK="$(first "/filesystems/$FS/disks" '.disks[0].name')"
NSD="$(first /nsds '.nsds[0].name')"
NODE="$(first /clusters '.clusters[0].nodes[0].admin_node_name')"
PROFILE="$(first /storageprofiles '.storageprofiles[0].name')"
EVENT="$(first '/health/events?type=ALL' '.all_events[0].event')"
APIKEY="$(first /perfmon/apikeys '.apikeys[0].name')"
MAPNAME="$(first /afmmappings '.mappings[0].name')"
OPID="$(first '/operations?page_size=1' '.operations[0].name')"
XCPID="$(first /xcp '.xcp_operations[0].id')"
ORCHID="$(first '/orchestrations?page_size=1' '.orchestrations[0].id')"
REMOTE="$(first /clusters/remote '.clusters[0].name')"

# resolve <path>: replace {placeholders}
resolve() {
  local p="$1" top
  top="$(printf '%s' "$p" | cut -d/ -f2)"
  p="${p//\{filesystem\}/$FS}"; p="${p//\{fs_name\}/$FS}"
  p="${p//\{fileset\}/root}";   p="${p//\{fileset_name\}/root}"
  p="${p//\{snapshot_name\}/$SNAP}"
  p="${p//\{pool_name\}/system}"
  p="${p//\{disk_name\}/$DISK}"; p="${p//\{device\}/$DISK}"
  p="${p//\{nsd_name\}/$NSD}"
  p="${p//\{node\}/$NODE}";     p="${p//\{node_name\}/$NODE}"
  p="${p//\{storageprofile\}/$PROFILE}"
  p="${p//\{event_name\}/$EVENT}"
  p="${p//\{key_name\}/$APIKEY}"
  p="${p//\{map_name\}/$MAPNAME}"
  p="${p//\{dirpath\}/%2F}"
  case "$top" in
    operations)   p="${p//\{id\}/$(urlenc "$OPID")}" ;;
    xcp)          p="${p//\{id\}/$XCPID}" ;;
    orchestrations) p="${p//\{id\}/$ORCHID}" ;;
    nodeclasses)  p="${p//\{name\}/all}" ;;
    clusters)     p="${p//\{name\}/$REMOTE}" ;;
  esac
  # anything left (bucket_name, server, volume, name, ...) cannot be discovered
  printf '%s' "$p" | sed -E 's/\{[A-Za-z_]+\}/none/g'
}

extra_query() {
  case "$1" in
    /health/events) printf '?type=ALL' ;;
  esac
}

printf 'id\thttp\tkind\tpath\n' > "$OUT/get-endpoints.tsv"
n=0
while IFS=$'\t' read -r id spath; do
  call="$(resolve "$spath")$(extra_query "$spath")"
  code="$(fetch "$call")"
  kind=sync
  if is_op; then kind=lro; follow; fi
  curlcmd="curl -k -i -u \"\$TS_SCALE_USER:\$TS_SCALE_PASSWORD\" -H 'accept: application/json' -X GET ${TS_SCALE_URL%/}/scalemgmt/v3$call"
  [ "$kind" = lro ] && curlcmd="$curlcmd   # long-running: then poll GET /operations/<url-encoded name> until done"
  if ! jq -e . "$TMP" >/dev/null 2>&1; then jq -Rs '{_raw: .}' "$TMP" > "$TMP.raw" && mv "$TMP.raw" "$TMP"; fi
  jq --arg c "$curlcmd" --argjson s "$code" --arg k "$kind" \
     '{command: $c, http_status: $s, kind: $k, response: .}' \
     "$TMP" > "$RDIR/$id.$code.json"
  printf '%s\t%s\t%s\t%s\n' "$id" "$code" "$kind" "$call" >> "$OUT/get-endpoints.tsv"
  printf '%-52s HTTP %-4s %-4s GET %s\n' "$id" "$code" "$kind" "$call"
  n=$((n+1))
done < <(jq -r '
  .paths | to_entries[] | select(.value.get) |
  [ ( .value.get.operationId | split("_") |
      ( .[0] | sub("Service$";"") | gsub("(?<a>[a-z0-9])(?<b>[A-Z])";"\(.a)_\(.b)") | ascii_downcase ) + "." +
      ( .[1:] | join("_") | gsub("(?<a>[a-z0-9])(?<b>[A-Z])";"\(.a)_\(.b)") | ascii_downcase ) ),
    (.key | sub("^/scalemgmt/v3";"")) ] | @tsv' "$SPEC")

echo "$n GET endpoints captured into $RDIR (index: $OUT/get-endpoints.tsv)"
