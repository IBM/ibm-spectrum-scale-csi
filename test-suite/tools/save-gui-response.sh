#!/usr/bin/env bash
# Save ONE real GUI response (body only) into testdata/gui-apis/responses/<name>.<http>.json
#
# Usage:
#   TS_URL=https://gui TS_USER=u TS_PASSWORD=p [TS_INSECURE=1] \
#     ./tools/save-gui-response.sh <name> <path-with-query> [METHOD] [JSON-BODY]
#
# Examples:
#   ./tools/save-gui-response.sh filesystem.get.not_found /filesystems/csits-nosuch
#   ./tools/save-gui-response.sh filesystem.mount.ok /filesystems/fs1/mount PUT '{"nodes":["node1"]}'
#   ./tools/save-gui-response.sh job.get.ok '/jobs/1234?fields=:all:'
#
# METHOD defaults to GET (read-only). Anything else changes the cluster: you are asked to confirm
# unless TS_YES=1. If the response contains a job id (async call) the script prints the follow-up
# command to save the finished job; set TS_FOLLOW_JOB=1 to poll it and save it automatically as
# <name>.job.<http>.json. The password goes to curl via a config pipe, never on argv.
set -eu
: "${TS_URL:?set TS_URL}"; : "${TS_USER:?set TS_USER}"; : "${TS_PASSWORD:?set TS_PASSWORD}"
if [ "$#" -lt 2 ]; then
  echo "usage: $0 <name> <path-with-query> [METHOD] [JSON-BODY]" >&2
  echo "  e.g. $0 filesystem.list.ok /filesystems" >&2
  exit 2
fi
name="$1"; path="$2"; method="${3:-GET}"; body="${4:-}"
base="${TS_URL%/}/scalemgmt/v2"
dir="$(cd "$(dirname "$0")/.." && pwd)/testdata/gui-apis/responses"; mkdir -p "$dir"
# any value other than empty/0 skips TLS verification (curl -k)
tls=(); case "${TS_INSECURE:-0}" in 0|"") ;; *) tls=(-k) ;; esac

if [ "$method" != "GET" ] && [ "${TS_YES:-0}" != "1" ]; then
  echo "About to send: $method $base$path"; [ -n "$body" ] && echo "body: $body"
  read -r -p "This CHANGES the cluster. Type 'yes' to continue: " ans
  [ "$ans" = "yes" ] || { echo "aborted"; exit 1; }
fi

call() { # call <method> <url> <outfile> [body]
  local args=(-sS "${tls[@]}" -X "$1" -H 'Accept: application/json' -K <(printf 'user = "%s:%s"\n' "$TS_USER" "$TS_PASSWORD") -o "$3" -w '%{http_code}')
  [ -n "${4:-}" ] && args+=(-H 'Content-Type: application/json' -d "$4")
  curl "${args[@]}" "$2"
}

tmp="$(mktemp)"
code=$(call "$method" "$base$path" "$tmp" "$body")
out="$dir/$name.$code.json"; mv "$tmp" "$out"
echo "HTTP $code -> $out"; head -c 800 "$out"; echo

jid=$(sed -n 's/.*"[jJ]ob[iI][dD]" *: *\([0-9][0-9]*\).*/\1/p' "$out" | head -1)
if [ -n "$jid" ] && { [ "$code" = "202" ] || [ "$code" = "201" ]; }; then   # only for the call that CREATED the job
  echo "async job id: $jid"
  if [ "${TS_FOLLOW_JOB:-0}" = "1" ]; then
    st=""
    for i in $(seq 1 40); do        # up to ~2 minutes
      sleep 3; jt="$(mktemp)"; jc=$(call GET "$base/jobs/$jid?fields=:all:" "$jt")
      st=$(python3 -c 'import json,sys
try: print(json.load(open(sys.argv[1]))["jobs"][0]["status"])
except Exception: print("")' "$jt")
      [ "$st" = "RUNNING" ] || [ -z "$st" ] || break
    done
    jo="$dir/$name.job.$jc.json"; mv "$jt" "$jo"
    echo "job status ${st:-?} -> $jo"; head -c 800 "$jo"; echo
    [ "$st" = "RUNNING" ] && echo "WARNING: job still RUNNING after polling; the saved file is NOT final. Re-run: ./tools/save-gui-response.sh $name.job '/jobs/$jid?fields=:all:'"
  else
    echo "to save the finished job:  ./tools/save-gui-response.sh $name.job '/jobs/$jid?fields=:all:'"
  fi
fi
