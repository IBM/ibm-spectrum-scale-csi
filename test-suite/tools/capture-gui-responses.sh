#!/usr/bin/env bash
# READ-ONLY capture of real GUI v2 responses, used to pin the contract in
# manifest/gui-apis.yaml (field names, JSON types, error text, job id wire name).
#
# Only HTTP GET is issued. Nothing is created, changed or deleted on the cluster.
#
# Usage:
#   TS_URL=https://gui.example.com TS_USER=admin TS_PASSWORD=... \
#   TS_FS=fs1 [TS_FILESET=existing-fileset] [TS_SNAPSHOT=existing-snap] \
#   [TS_NODE=gpfs-node-admin-name] [TS_DIR=relative/dir/in/fs] \
#   ./capture-gui-responses.sh [outdir]
#
# TS_FILESET / TS_SNAPSHOT / TS_NODE / TS_DIR are optional: without them the
# corresponding positive responses are skipped (negative responses still run).
# TLS: set TS_INSECURE=1 to skip verification, or TS_CACERT=/path/ca.pem.
# The password is passed to curl through a config file on a pipe, never on argv.
# Output files are plain JSON/text; review before sharing (they contain host/cluster names).
set -u

: "${TS_URL:?set TS_URL}"; : "${TS_USER:?set TS_USER}"; : "${TS_PASSWORD:?set TS_PASSWORD}"
: "${TS_FS:?set TS_FS (filesystem name)}"
OUT="${1:-./gui-apis/responses}"
BASE="${TS_URL%/}/scalemgmt/v2"
mkdir -p "$OUT"

TLS=()
if [ "${TS_INSECURE:-0}" = "1" ]; then TLS=(-k); elif [ -n "${TS_CACERT:-}" ]; then TLS=(--cacert "$TS_CACERT"); fi

enc() { printf '%s' "$1" | sed 's#/#%2F#g'; }

# get <name> <path-with-query> [user] [password]
get() {
  local name="$1" path="$2" user="${3:-$TS_USER}" pass="${4:-$TS_PASSWORD}" code
  code=$(curl -sS "${TLS[@]}" -X GET -H 'Accept: application/json' \
          -K <(printf 'user = "%s:%s"\n' "$user" "$pass") \
          -o "$OUT/$name.json" -w '%{http_code}' "$BASE$path" 2>"$OUT/$name.err") || code="curl-error"
  [ -s "$OUT/$name.err" ] || rm -f "$OUT/$name.err"
  printf '%-34s HTTP %-10s GET %s\n' "$name" "$code" "$path" | tee -a "$OUT/_index.txt"
}

: > "$OUT/_index.txt"
NOSUCH="csits-nosuch-$$"

# ---- positive responses (shape + types) --------------------------------------
get cluster                    "/cluster"
get config                     "/config"
get info                       "/info"
get nodes_gateway              "/nodes?fields=roles.gatewayNode"
get filesystems                "/filesystems"
get filesystem                 "/filesystems/$TS_FS"
UUID=$(sed -n 's/.*"uuid" *: *"\([^"]*\)".*/\1/p' "$OUT/filesystem.json" | head -1)
[ -n "$UUID" ] && get filesystem_by_uuid "/filesystems?filter=uuid=$UUID"
get pools                      "/filesystems/$TS_FS/pools"
POOL=$(sed -n 's/.*"storagePoolName" *: *"\([^"]*\)".*/\1/p' "$OUT/pools.json" | head -1)
[ -n "$POOL" ] && get pool     "/filesystems/$TS_FS/pools/$POOL"
get policy_partition_missing   "/filesystems/$TS_FS/partition/csi-defaultRule"
get quotas                     "/filesystems/$TS_FS/quotas"
get filesets_afm               "/filesystems/$TS_FS/filesets?fields=afm&filter=config.isInodeSpaceOwner=true"
get filesets_csi_independent   "/filesystems/$TS_FS/filesets?filter=config.isInodeSpaceOwner=true,config.comment='''Fileset%20created%20by%20IBM%20Container%20Storage%20Interface%20driver.*'''"
get filesets_inodespace_0      "/filesystems/$TS_FS/filesets?filter=config.inodeSpace=0"
get filesets_by_id_0           "/filesystems/$TS_FS/filesets?filter=config.id=0"
get jobs_recent                "/jobs?fields=:all:"          # shows jobs[] shape incl. jobId wire name, FAILED/COMPLETED responses
if [ -n "${TS_NODE:-}" ]; then
  get node_health            "/nodes/$TS_NODE/health/states?filter=state=HEALTHY,entityType=NODE,component=GPFS"
fi
if [ -n "${TS_FILESET:-}" ]; then
  get fileset                "/filesystems/$TS_FS/filesets/$TS_FILESET"
  get quota_fileset          "/filesystems/$TS_FS/quotas?filter=objectName=$TS_FILESET"
  get snapshots              "/filesystems/$TS_FS/filesets/$TS_FILESET/snapshots"
  get snapshots_latest       "/filesystems/$TS_FS/filesets/$TS_FILESET/snapshots/latest"
fi
if [ -n "${TS_FILESET:-}" ] && [ -n "${TS_SNAPSHOT:-}" ]; then
  get snapshot               "/filesystems/$TS_FS/filesets/$TS_FILESET/snapshots/$TS_SNAPSHOT"
fi
if [ -n "${TS_DIR:-}" ]; then
  get owner                  "/filesystems/$TS_FS/owner/$(enc "$TS_DIR")"
  # directory GET is async (CSI StatDirectory): returns 202 + jobs[]; the job result is captured below
  get directory_stat         "/filesystems/$TS_FS/directory/$(enc "$TS_DIR")"
  JID=$(sed -n 's/.*"[jJ]ob[iI][dD]" *: *\([0-9][0-9]*\).*/\1/p' "$OUT/directory_stat.json" | head -1)
  [ -n "$JID" ] && { sleep 3; get directory_stat_job "/jobs/$JID?fields=:all:"; }
fi

# ---- negative responses (error text CSI matches) -----------------------------
get err_filesystem_missing     "/filesystems/$NOSUCH"
get err_fileset_missing        "/filesystems/$TS_FS/filesets/$NOSUCH"
get err_snapshot_missing       "/filesystems/$TS_FS/filesets/${TS_FILESET:-$NOSUCH}/snapshots/$NOSUCH"
get err_pool_missing           "/filesystems/$TS_FS/pools/$NOSUCH"
get err_nodeclass_missing      "/nodeclasses/$NOSUCH"
get err_owner_missing          "/filesystems/$TS_FS/owner/$NOSUCH"
get err_job_missing            "/jobs/999999999?fields=:all:"
get err_bad_password           "/cluster" "$TS_USER" "definitely-wrong-$$"
get err_bad_user               "/cluster" "csits-nouser-$$" "x"

echo
echo "Done. Files in: $OUT   (index: $OUT/_index.txt)"
echo "Send back the *.json files (or paste them). Review for host/cluster names first."
