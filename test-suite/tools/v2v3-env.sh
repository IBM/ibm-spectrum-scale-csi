# source this file: sets V2/V3 curl helpers from env.json (passwords stay out of the printed commands)
J="$(cd "$(dirname "${BASH_SOURCE[0]:-$0}")/.." && pwd)/env.json"
V2URL=$(jq -r .gui.url "$J");   V2USER=$(jq -r .gui.user "$J");   V2PASS=$(jq -r .gui.password "$J")
V3URL=$(jq -r .scale.url "$J"); V3USER=$(jq -r .scale.user "$J"); V3PASS=$(jq -r .scale.password "$J")
FS=$(jq -r .filesystem "$J")
v2() { curl -sk -u "$V2USER:$V2PASS" -H 'accept: application/json' -H 'Content-Type: application/json' "$@"; }
v3() { curl -sk -u "$V3USER:$V3PASS" -H 'accept: application/json' -H 'Content-Type: application/json' "$@"; }
V2="$V2URL/scalemgmt/v2"; V3="$V3URL/scalemgmt/v3"
