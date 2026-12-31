# v2 vs v3 curl commands (live cluster, one function at a time)

Every command below was run against the live cluster. Steps are appended as we go.

## Setup (run once per shell)

```bash
cd test-suite
source tools/v2v3-env.sh      # reads env.json; sets V2URL V2USER V2PASS V3URL V3USER V3PASS FS V2 V3
```

After that, the exact commands are plain curl (`-k` because of the self-signed cert):

```bash
# v2 (GUI REST v2)  base: $V2 = https://9.30.42.20:443/scalemgmt/v2
curl -sk -u "$V2USER:$V2PASS" -H 'accept: application/json' -H 'Content-Type: application/json' <METHOD/URL/BODY>
# v3 (Scale REST v3) base: $V3 = https://9.30.42.20:46443/scalemgmt/v3
curl -sk -u "$V3USER:$V3PASS" -H 'accept: application/json' -H 'Content-Type: application/json' <METHOD/URL/BODY>
```

**Gotcha: no output at all?** The variables are only set in the shell where you ran `source tools/v2v3-env.sh`.
In a fresh terminal `$V3` is empty, curl gets a malformed URL, exits 3, and `-s` hides the message.
Check with `echo "$V3"` (should print `https://9.30.42.20:46443/scalemgmt/v3`), or drop `-s` to see the error.
A duplicate create is not an HTTP error: v3 answers 200 with `metadata.status=FAILED`,
`error.httpcode=409`, `error.status=ALREADY_EXISTS`.

Test objects are named `cmp-*` so they never clash with the suite's `csits-*` objects.
All commands below use filesystem `fs1` (`$FS`).

---

## Step 1. Create fileset (driver: `CreateFileset`)

### 1a. Independent fileset, no path (v2 auto-links, v3 does NOT link)

v2:
```bash
curl -sk -u "$V2USER:$V2PASS" -H 'accept: application/json' -H 'Content-Type: application/json' \
  -X POST "$V2/filesystems/fs1/filesets" \
  -d '{"filesetName":"cmp-v2","comment":"cmp","inodeSpace":"new","maxNumInodes":"100000","allocInodes":"1024"}'
# -> HTTP 202 {"jobs":[{"jobId":<id>,"status":"RUNNING"}]}
curl -sk -u "$V2USER:$V2PASS" "$V2/jobs/<jobId>"            # poll until jobs[0].status = COMPLETED
curl -sk -u "$V2USER:$V2PASS" "$V2/filesystems/fs1/filesets/cmp-v2"
# observed: path=/ibm/fs1/cmp-v2  status=Linked
```

v3:
```bash
curl -sk -u "$V3USER:$V3PASS" -H 'accept: application/json' -H 'Content-Type: application/json' \
  -X POST "$V3/filesystems/fs1/filesets" \
  -d '{"name":"cmp-v3","comment":"cmp","inode_space_designation":"new","max_inodes":"100000","alloc_inodes":"1024"}'
# -> operation; "name" is the base64 operation id, metadata.status=DONE, done=true already in this response
curl -sk -u "$V3USER:$V3PASS" "$V3/operations/<operation name>"   # only needed if done is not true
curl -sk -u "$V3USER:$V3PASS" "$V3/filesystems/fs1/filesets/cmp-v3"
# observed: path="--"  status=FILESETSTATUS_UNLINKED
```

### 1b. Independent fileset with path, owner, permissions (as CSI does with volDirBasePath/uid/gid/permissions)

v2:
```bash
curl -sk -u "$V2USER:$V2PASS" -H 'accept: application/json' -H 'Content-Type: application/json' \
  -X POST "$V2/filesystems/fs1/filesets" \
  -d '{"filesetName":"cmp-v2b","comment":"cmp","inodeSpace":"new","maxNumInodes":"100000","allocInodes":"1024","path":"/ibm/fs1/cmp-v2b","owner":"1000:1000","permissions":"750"}'
curl -sk -u "$V2USER:$V2PASS" "$V2/jobs/<jobId>"
curl -sk -u "$V2USER:$V2PASS" "$V2/filesystems/fs1/filesets/cmp-v2b"
curl -sk -u "$V2USER:$V2PASS" "$V2/filesystems/fs1/owner/cmp-v2b"          # -> uid 1000, gid 1000
```

v3:
```bash
curl -sk -u "$V3USER:$V3PASS" -H 'accept: application/json' -H 'Content-Type: application/json' \
  -X POST "$V3/filesystems/fs1/filesets" \
  -d '{"name":"cmp-v3b","comment":"cmp","inode_space_designation":"new","max_inodes":"100000","alloc_inodes":"1024","path":"/ibm/fs1/cmp-v3b","uid":1000,"gid":1000,"permissions":"750"}'
curl -sk -u "$V3USER:$V3PASS" "$V3/filesystems/fs1/filesets/cmp-v3b"
curl -sk -u "$V3USER:$V3PASS" "$V3/filesystems/fs1/directory/%2Fcmp-v3b/stat"   # -> uid 1000, gid 1000, mode 16872 (040750)
```

### Step 1 findings

| | v2 | v3 |
|---|---|---|
| name | `filesetName` | `name` |
| inode space | `inodeSpace` | `inode_space_designation` |
| inode limits | `maxNumInodes`, `allocInodes` | `max_inodes`, `alloc_inodes` |
| owner | `"owner":"uid:gid"` (string) | `"uid":N,"gid":N` (integers) |
| response | 202 + `jobs[0].jobId`, poll `/jobs/{id}` | 200 + operation (`name`, `metadata.status`, `done`, `response`), poll `/operations/{id}` |
| link | always linked at `/ibm/fs1/<name>` | unlinked (`path:"--"`) unless `path` is sent |
| GET after create | full config (comment, maxNumInodes, rootInode, created) | sparse: `comment` null, `max_inodes` "0", `root_inode` "", `create_time` null (only the default view; `?view=LONG` returns everything, see step 2) |

---

## Step 2. Get / list / update fileset
Drivers: `ListFileset`, `GetFileSetUid`, `GetFileSetResponseFromName`, `CheckIfFilesetExist`, `IsFilesetLinked`,
`ListCSIIndependentFilesets`, `GetFilesetsInodeSpace`, `GetFileSetResponseFromId`/`GetFileSetNameFromId`,
`CheckFilesetWithAFMTarget`, `UpdateFileset`.

Prep (v3 fileset that is linked and has a comment/inodes):
```bash
curl -sk -u "$V3USER:$V3PASS" -H 'Content-Type: application/json' -X POST "$V3/filesystems/fs1/filesets" \
  -d '{"name":"cmp-v3b","comment":"cmp","inode_space_designation":"new","max_inodes":"100000","alloc_inodes":"1024","path":"/ibm/fs1/cmp-v3b"}'
```

### 2a. Get one fileset (`ListFileset`, `GetFileSetUid`, `IsFilesetLinked`)
```bash
# v2: full config in one call
curl -sk -u "$V2USER:$V2PASS" "$V2/filesystems/fs1/filesets/cmp-v2"
#   -> filesets[0].filesetName, config.id, config.path, config.status ("Linked"), config.inodeSpace, config.isInodeSpaceOwner, config.comment

# v3 default view is sparse (comment null, max_inodes "0", inode_space null, root_inode "", create_time null)
curl -sk -u "$V3USER:$V3PASS" "$V3/filesystems/fs1/filesets/cmp-v3b"
# v3 needs view=LONG (or FULL) to get what v2 returns
curl -sk -u "$V3USER:$V3PASS" "$V3/filesystems/fs1/filesets/cmp-v3b?view=LONG"
#   -> name, id, status (FILESETSTATUS_LINKED), path, comment, max_inodes, alloc_inodes, root_inode, inode_space, create_time, parent_id, is_inode_space_owner
# views: BASIC (name,status,path,id) | ATTRIBUTES | LONG | AFM | FULL. v3 GET of one fileset is a plain object (no operation wrapper).
```

### 2b. Fileset not found (`ListFileset` / `CheckIfFilesetExist` match on the message)
```bash
curl -sk -u "$V2USER:$V2PASS" -w '\nhttp=%{http_code}\n' "$V2/filesystems/fs1/filesets/cmp-nosuch"
#   http=400  {"status":{"code":400,"message":"Invalid value in 'filesetName'"}}
curl -sk -u "$V3USER:$V3PASS" -w '\nhttp=%{http_code}\n' "$V3/filesystems/fs1/filesets/cmp-nosuch"
#   http=404  {"httpcode":404,"message":"fileset 'cmp-nosuch' does not exist","status":"NOT_FOUND",...}
```

### 2c. List with filters
```bash
# v2 ListCSIIndependentFilesets (server-side filter)
curl -sk -u "$V2USER:$V2PASS" -G "$V2/filesystems/fs1/filesets" \
  --data-urlencode "filter=config.isInodeSpaceOwner=true,config.comment='''cmp.*'''"
# v2 GetFilesetsInodeSpace / GetFileSetResponseFromId
curl -sk -u "$V2USER:$V2PASS" "$V2/filesystems/fs1/filesets?filter=config.inodeSpace=13"
curl -sk -u "$V2USER:$V2PASS" "$V2/filesystems/fs1/filesets?filter=config.id=21"

# v3: NO filter parameter (only view, page_size, page_token). The list answer is an operation wrapper:
# filesets are in .response.filesets and the paging cursor in .response.next_page_token.
curl -sk -u "$V3USER:$V3PASS" "$V3/filesystems/fs1/filesets?view=LONG&page_size=2"
curl -sk -u "$V3USER:$V3PASS" -G "$V3/filesystems/fs1/filesets" --data-urlencode view=LONG --data-urlencode page_size=2 --data-urlencode "page_token=<next_page_token>"
# so every v2 filter becomes client side on view=LONG:
curl -sk -u "$V3USER:$V3PASS" "$V3/filesystems/fs1/filesets?view=LONG&page_size=1000" \
  | jq -c '[.response.filesets[]|select(.is_inode_space_owner==true and (.comment//""|test("^cmp")))|.name]'   # ListCSIIndependentFilesets
#   select(.inode_space==15)  -> GetFilesetsInodeSpace      select(.id==23) -> GetFileSetResponseFromId
# v3 AFM view for CheckFilesetWithAFMTarget (afm_parameters.afmTarget replaces v2 afm.afmTarget):
curl -sk -u "$V3USER:$V3PASS" "$V3/filesystems/fs1/filesets?view=AFM&page_size=1000" \
  | jq -c '[.response.filesets[]|select(.afm_associated==true)|{name,t:.afm_parameters.afmTarget}]'
```
Observed: v3 `page_size=2` pages were [root, fset-1] -> token `Mg==` -> [test-fileset, csits-manual-01] -> token `NA==` (base64 of the offset).

### 2d. Update (`UpdateFileset`: comment + max inodes)
```bash
# v2: PUT, job
curl -sk -u "$V2USER:$V2PASS" -H 'Content-Type: application/json' -X PUT "$V2/filesystems/fs1/filesets/cmp-v2" \
  -d '{"maxNumInodes":"200000","comment":"cmp updated"}'
curl -sk -u "$V2USER:$V2PASS" "$V2/jobs/<jobId>"      # mmchfileset 'fs1' 'cmp-v2' -t 'cmp updated' --inode-limit '200000'

# v3: PATCH (the manifest says PUT for scaleapi-fset.2: that is wrong, the spec only has PATCH), operation already DONE
curl -sk -u "$V3USER:$V3PASS" -H 'Content-Type: application/json' -X PATCH "$V3/filesystems/fs1/filesets/cmp-v3b" \
  -d '{"max_inodes":"200000","comment":"cmp updated"}'
curl -sk -u "$V3USER:$V3PASS" "$V3/filesystems/fs1/filesets/cmp-v3b?view=LONG"   # comment "cmp updated", max_inodes 200704
```
Both sides round the inode limit up (200000 -> 200704).

### Step 2 findings
| function | v2 | v3 |
|---|---|---|
| get one | `GET /filesets/{n}` full | `GET /filesets/{n}?view=LONG` (default view is sparse) |
| not found | HTTP 400, message `Invalid value in 'filesetName'` | HTTP 404, `status:NOT_FOUND`, `message: fileset 'x' does not exist` |
| linked? | `config.path` not `""`/`"--"` | `path` not `"--"` (same rule), or `status==FILESETSTATUS_LINKED` |
| id / inode space / owner flag | `config.id`, `config.inodeSpace`, `config.isInodeSpaceOwner` | `id`, `inode_space`, `is_inode_space_owner` (need LONG) |
| list filters | server side `filter=...` | none: page + filter in the client |
| list response | `{filesets:[..], paging}` | operation wrapper: `.response.filesets`, `.response.next_page_token` |
| update | `PUT` -> job | `PATCH` -> operation (DONE immediately) |
| AFM target | `afm.afmTarget` (`fields=afm`) | `afm_parameters.afmTarget` (`view=AFM`) |

---

## Step 3. Link / unlink fileset
Drivers: `LinkFileset`, `UnlinkFileset(force)`. Run on `cmp-v2` (v2) and `cmp-v3b` (v3), both linked at start.

**zsh gotcha:** write `"${B}:link"`, never `"$B:link"`. In zsh `$B:l` is the lowercase modifier, so `$B:link` becomes `...cmp-v3bink`
and v3 answers `404 url mapping not found`. Use braces around the variable whenever `:link` / `:unlink` follows it.

### 3a. v2 (`POST /link` body `{"path"}`, `DELETE /link[?force=True]`) -> job, poll `/jobs/{id}`
```bash
curl -sk -u "$V2USER:$V2PASS" -H 'Content-Type: application/json' -X POST "$V2/filesystems/fs1/filesets/cmp-v2/link" -d '{"path":"/ibm/fs1/cmp-v2"}'
curl -sk -u "$V2USER:$V2PASS" -X DELETE "$V2/filesystems/fs1/filesets/cmp-v2/link"
curl -sk -u "$V2USER:$V2PASS" -X DELETE "$V2/filesystems/fs1/filesets/cmp-v2/link?force=True"
curl -sk -u "$V2USER:$V2PASS" "$V2/jobs/<jobId>"
curl -sk -u "$V2USER:$V2PASS" "$V2/filesystems/fs1/filesets/cmp-v2"     # config.status Linked/Unlinked, config.path
```
Observed (HTTP is 202 on submit, the job decides):

| action | job result |
|---|---|
| link, already linked | `FAILED` `EFSSG0076C Fileset cmp-v2 is already linked.` |
| unlink | `COMPLETED` `mmunlinkfileset 'fs1' 'cmp-v2'` -> status `Unlinked`, path `--` |
| unlink, already unlinked | `FAILED` `EFSSG0449C Fileset "cmp-v2" is not linked` |
| link | `COMPLETED` -> `Linked`, `/ibm/fs1/cmp-v2` |
| unlink `?force=True` | `COMPLETED` `mmunlinkfileset ... -f` |

### 3b. v3 (`POST :link` body `{"junction_path"}`, `POST :unlink` body `{"force":bool}`)
```bash
B="$V3/filesystems/fs1/filesets/cmp-v3b"
curl -sk -u "$V3USER:$V3PASS" -H 'Content-Type: application/json' -X POST "${B}:link"   -d '{"junction_path":"/ibm/fs1/cmp-v3b"}'
curl -sk -u "$V3USER:$V3PASS" -H 'Content-Type: application/json' -X POST "${B}:unlink" -d '{}'
curl -sk -u "$V3USER:$V3PASS" -H 'Content-Type: application/json' -X POST "${B}:unlink" -d '{"force":true}'
curl -sk -u "$V3USER:$V3PASS" "$B"     # status FILESETSTATUS_LINKED / FILESETSTATUS_UNLINKED, path "--" when unlinked
```
Observed:

| action | result |
|---|---|
| link, already linked | HTTP 200, returns the Fileset object (`status:FILESETSTATUS_LINKED`), NO error |
| link with the v2 field `{"path":...}` | HTTP 400 `BAD_JSON` `unknown field "path"` |
| unlink | operation `status:DONE`, `done:true` -> `FILESETSTATUS_UNLINKED`, path `--` |
| unlink, already unlinked | operation `DONE`, NO error |
| link (unlinked fileset) | Fileset object, `FILESETSTATUS_LINKED`, path `/ibm/fs1/cmp-v3b` |
| unlink `{"force":true}` | operation `DONE` |
| link, fileset missing | HTTP 404 `NOT_FOUND` `fileset 'cmp-nosuch' does not exist` |

### Step 3 findings

| | v2 | v3 |
|---|---|---|
| link | `POST /filesets/{n}/link` `{"path"}` -> job | `POST /filesets/{n}:link` `{"junction_path"}` -> returns the Fileset (synchronous, no operation to poll) |
| unlink | `DELETE /filesets/{n}/link[?force=True]` -> job | `POST /filesets/{n}:unlink` `{"force":bool}` -> operation (DONE at once) |
| already linked / unlinked | job FAILED (EFSSG0076C / EFSSG0449C) | success, idempotent |
| missing fileset | HTTP 400 (job rejected) | HTTP 404 NOT_FOUND |

---


## Step 4. Fileset quota
Drivers: `SetFilesetQuota`, `GetFilesetQuotaDetails`, `ListFilesetQuota`, `CheckIfFSQuotaEnabled`.
fs1 has fileset quotas enforced (`quotasEnforced: user;group;fileset`) but `perfilesetQuotas:false`.

### 4a. Check quota is enabled (`CheckIfFSQuotaEnabled`: any 200 on the quota list)
```bash
curl -sk -u "$V2USER:$V2PASS" -w '\nhttp=%{http_code}\n' "$V2/filesystems/fs1/quotas"      # 200
curl -sk -u "$V3USER:$V3PASS" "$V3/filesystems/fs1/quotas?page_size=1000"                   # operation, .response.quotas[], .response.next_page_token
curl -sk -u "$V2USER:$V2PASS" "$V2/filesystems/fs1" | jq '.filesystems[0].quota'           # quotasEnforced "user;group;fileset"
```

### 4b. Read a fileset quota (`GetFilesetQuotaDetails`, `ListFilesetQuota`)
```bash
# v2: server-side filter. No quota set yet -> quotas:[]  (CSI treats this as "no quota")
curl -sk -u "$V2USER:$V2PASS" "$V2/filesystems/fs1/quotas?filter=objectName=cmp-v2"
# v3: filter name=<fileset>. Even before a quota is set the entry exists: entry_type INITIAL, all limits "0"
curl -sk -u "$V3USER:$V3PASS" -G "$V3/filesystems/fs1/quotas" --data-urlencode 'filter=name=cmp-v3b'
#   unknown name -> done, .response.quotas empty
# NOT the equivalent: GET /filesystems/fs1/filesets/{f}/quotas is for per-fileset USER/GROUP quotas.
#   on fs1 it fails: FAILED_PRECONDITION "per-fileset quota not enabled on 'fs1'"
```

### 4c. Set a fileset quota (`SetFilesetQuota`; hard 2 GiB, soft 1 GiB)
```bash
# v2: units in the string (the driver sends/reads K), job
curl -sk -u "$V2USER:$V2PASS" -H 'Content-Type: application/json' -X POST "$V2/filesystems/fs1/quotas" \
  -d '{"operationType":"setQuota","quotaType":"fileset","objectName":"cmp-v2","blockHardLimit":"2097152K","blockSoftLimit":"1048576K"}'
curl -sk -u "$V2USER:$V2PASS" "$V2/jobs/<jobId>"     # mmsetquota 'fs1:cmp-v2' --block '1048576K:2097152K'
curl -sk -u "$V2USER:$V2PASS" "$V2/filesystems/fs1/quotas?filter=objectName=cmp-v2"   # blockQuota 1048576 (soft), blockLimit 2097152 (hard), in KiB

# v3: PUT, plain integer BYTES as strings, operation already DONE
curl -sk -u "$V3USER:$V3PASS" -H 'Content-Type: application/json' -X PUT "$V3/filesystems/fs1/quotas" \
  -d '{"type":"QUOTA_TYPE_FILESET","name":"cmp-v3b","block_hard_limit_bytes":"2147483648","block_soft_limit_bytes":"1073741824"}'
curl -sk -u "$V3USER:$V3PASS" -G "$V3/filesystems/fs1/quotas" --data-urlencode 'filter=name=cmp-v3b'   # entry_type EXPLICIT, limits in bytes
```

### 4d. Errors
| case | v2 | v3 |
|---|---|---|
| unit suffix in limit | accepted (`2097152K`, `2G`) | HTTP 400 `BAD_JSON` `invalid value for int64 field blockHardLimitBytes: "2G"` (bytes only) |
| v2 field names (`quotaType`, `objectName`, `blockHardLimit`) | n/a | HTTP 400 `BAD_JSON` `unknown field "quotaType"` |
| fileset missing | HTTP 202, job `FAILED` `EFSSP1101C ... "cmp-nosuch" ... is invalid` | operation `FAILED` `INVALID_ARGUMENT` `invalid fileset name cmp-nosuch for setting quota limit` |
| soft > hard | job `FAILED` `EFSSP1205C ... min Hard limit must be greater than soft Limit` | operation `FAILED` `INVALID_ARGUMENT`, `field_violations` `block hard limit .. is less than block soft limit ..` |
| filesystem missing (list) | HTTP 400 `Invalid value in 'filesystem'` | operation `FAILED` `filesystem 'nofs' is not registered in the cluster` |

### Step 4 findings
| | v2 | v3 |
|---|---|---|
| set | `POST /quotas` `{operationType:setQuota, quotaType:fileset, objectName, blockHardLimit, blockSoftLimit}` -> job | `PUT /quotas` `{type:QUOTA_TYPE_FILESET, name, block_hard_limit_bytes, block_soft_limit_bytes}` -> operation (DONE) |
| units | strings with suffix, read back in KiB (`blockLimit` int) | int64 strings in bytes, both set and read |
| `ListFilesetQuota` result | `blockLimit>0` -> `"<n>K"` | `block_hard_limit_bytes` is a string; convert (bytes/1024 -> `"<n>K"`) |
| no quota set | empty list | an `INITIAL` entry with limits `"0"` (so "no quota" must be `limit == "0"`, not "no entry") |
| list wrapper | `{quotas, paging}` | operation: `.response.quotas`, `.response.next_page_token` |

---


## Step 5. Directory and symlink
Drivers: `MakeDirectory`, `MakeDirectoryV2`, `StatDirectory`, `CheckIfFileDirPresent`, `DeleteDirectory(safe)`, `CreateSymLink`, `DeleteSymLnk`.
Paths are relative to the filesystem mount (`/ibm/fs1`), and every `/` in the path must be `%2F` on both APIs (a literal `/` does not match in v3: stat answers with empty fields).
Run on the linked filesets `cmp-v2` (v2) and `cmp-v3b` (v3). A directory call on an UNLINKED fileset fails with `no such file or directory`.

**zsh gotcha 2:** do not use `echo "$JSON"` to pass job output to jq: zsh's `echo` expands `\n` inside the JSON and jq fails with "control characters". Use `printf '%s' "$JSON" | jq ...`.

### 5a. Create directory (`MakeDirectory`, `MakeDirectoryV2`)
```bash
# v2: POST, job (runs: mkdir -p, chown, mmputacl). permissions is an OCTAL STRING. uid/gid strings, or user/group names
curl -sk -u "$V2USER:$V2PASS" -H 'Content-Type: application/json' -X POST "$V2/filesystems/fs1/directory/cmp-v2%2Fd7" \
  -d '{"uid":"1000","gid":"1000","permissions":"750"}'
curl -sk -u "$V2USER:$V2PASS" -H 'Content-Type: application/json' -X POST "$V2/filesystems/fs1/directory/cmp-v2%2Fd8" \
  -d '{"user":"root","group":"root","permissions":"755"}'
curl -sk -u "$V2USER:$V2PASS" "$V2/jobs/<jobId>"

# v3: POST, SYNCHRONOUS, returns {"dir_path":"/ibm/fs1/cmp-v3b/d3"}. uid/gid are integers, permissions is a DECIMAL INTEGER (0..511)
curl -sk -u "$V3USER:$V3PASS" -H 'Content-Type: application/json' -X POST "$V3/filesystems/fs1/directory/cmp-v3b%2Fd3" \
  -d '{"uid":1000,"gid":1000,"permissions":488}'        # 488 = octal 0750
curl -sk -u "$V3USER:$V3PASS" -H 'Content-Type: application/json' -X POST "$V3/filesystems/fs1/directory/cmp-v3b%2Fd5" \
  -d '{"user_name":"root","group_name":"root","permissions":493}'   # 493 = octal 0755
# parents: v3 needs "recursive":true (v2 always does mkdir -p)
curl -sk -u "$V3USER:$V3PASS" -H 'Content-Type: application/json' -X POST "$V3/filesystems/fs1/directory/cmp-v3b%2Fnope2%2Fchild" \
  -d '{"uid":0,"gid":0,"recursive":true}'
```

### 5b. Create errors
| case | v2 | v3 |
|---|---|---|
| exists | job `FAILED` `EFSSG0762C The junction path ".../d1" already exists` (driver treats as success) | HTTP 409 `ALREADY_EXISTS` `mkdir ...: file exists` |
| missing parent | succeeds (`mkdir -p`) | HTTP 400 `INVALID_ARGUMENT` `mkdir ...: no such file or directory` unless `recursive:true` |
| no uid/gid/user/group in body | accepted (driver sends `uid:"0",gid:"0"`) | HTTP 400 `must specify at least one of uid, gid, UserName, or GroupName` |
| `"permissions":"750"` / `750` | octal string, OK | HTTP 400 `only permission values 0 - 511 are allowed` (string "750" is read as decimal 750). Send `488`. |
| uid as string `"0"` | required form | accepted (v3 coerces) |
| default mode (no permissions) | ACL `owner/group rwx, everyone x` | mode 0771 (505) |
| on an unlinked fileset | n/a | HTTP 400/404 `no such file or directory` |

### 5c. Stat / exists (`StatDirectory`, `CheckIfFileDirPresent`)
```bash
# v2 StatDirectory: GET directory -> job, jobs[0].result.stdout[0] is free text from /usr/bin/stat
curl -sk -u "$V2USER:$V2PASS" "$V2/filesystems/fs1/directory/cmp-v2%2Fd7"
curl -sk -u "$V2USER:$V2PASS" "$V2/jobs/<jobId>"
# v2 CheckIfFileDirPresent: GET owner (sync)  -> {"owner":{"gid":1000,"uid":1000}}; missing -> HTTP 400 "File not found"
curl -sk -u "$V2USER:$V2PASS" "$V2/filesystems/fs1/owner/cmp-v2%2Fd7"
curl -sk -u "$V2USER:$V2PASS" "$V2/filesystems/fs1/owner/cmp-v2%2Fzzz"

# v3: one structured call replaces both
curl -sk -u "$V3USER:$V3PASS" "$V3/filesystems/fs1/directory/cmp-v3b%2Fd3/stat"
#   {"dirpath":"/ibm/fs1/cmp-v3b/d3","mode":16872,"uid":1000,"gid":1000,"nlink":"2","size":"4096",...}   mode&0777 = 0750
#   missing -> HTTP 404 NOT_FOUND "stat /ibm/fs1/cmp-v3b/zzz: no such file or directory"
curl -sk -u "$V3USER:$V3PASS" "$V3/filesystems/fs1/directory/cmp-v3b?page_size=3"    # list: {"contents":[{"name":"/ibm/fs1/cmp-v3b/d1"}...],"next_page_token"}
```
There is no v3 `owner` endpoint (not needed: stat has uid/gid) and `StatDirectory` text must be replaced by the structured stat.

### 5d. Delete directory (`DeleteDirectory(safe)`)
```bash
# v2: safe=True -> rmdir (fails if not empty), no flag -> rm -rf. Job.
curl -sk -u "$V2USER:$V2PASS" -X DELETE "$V2/filesystems/fs1/directory/cmp-v2%2Fd7?safe=True"
curl -sk -u "$V2USER:$V2PASS" -X DELETE "$V2/filesystems/fs1/directory/cmp-v2%2Fd6"
# v3: no force -> remove only if empty, force=true -> recursive. Operation DONE at once.
curl -sk -u "$V3USER:$V3PASS" -X DELETE "$V3/filesystems/fs1/directory/cmp-v3b%2Fd1"
curl -sk -u "$V3USER:$V3PASS" -X DELETE "$V3/filesystems/fs1/directory/cmp-v3b%2Fnope2?force=true"
```
| case | v2 | v3 |
|---|---|---|
| safe/empty | `safe=True` -> job ran `rmdir` | no `force` -> `DONE` |
| recursive | no flag -> `rm -rf` | `force=true` -> `DONE` |
| non empty without recursion | `rmdir` job `FAILED` `EFSSG0053C ... Directory not empty` | operation `FAILED` HTTP 409 `ABORTED` `failed to remove directory` |
| already deleted | job `FAILED` `EFSSG0264C ... does not exist` (driver treats as success) | operation `FAILED` 409 `ABORTED` `failed to remove directory 'cmp-v3b/d3'` (NOT a 404 and not success; the driver must stat first or treat this as success) |

### 5e. Symlinks (`CreateSymLink`, `DeleteSymLnk`): v2 only
```bash
curl -sk -u "$V2USER:$V2PASS" -H 'Content-Type: application/json' -X POST "$V2/filesystems/fs1/symlink/cmp-v2%2Fslink" \
  -d '{"filesystemName":"fs1","relativePath":"cmp-v2/d7"}'      # job: ln -s '/ibm/fs1/cmp-v2/d7' '/ibm/fs1/cmp-v2/slink'
curl -sk -u "$V2USER:$V2PASS" -X DELETE "$V2/filesystems/fs1/symlink/cmp-v2%2Fslink"   # job: unlink '/ibm/fs1/cmp-v2/slink'
```
Create again -> job `FAILED` `EFSSG0762C ... already exists` (driver treats as success). Delete again -> `FAILED` `EFSSG2006C ... does not exist or is not a symbolic link` (driver treats as success).
**v3: no symlink endpoint exists** (no path or definition matching `symlink` in `main.swagger.json`; the only `link` paths are fileset `:link` / `:unlink`).
So `CreateSymLink` / `DeleteSymLnk` have no v3 counterpart: the v3 connector would have to keep calling v2 for these, or the driver must create the link another way.

### Step 5 findings
| | v2 | v3 |
|---|---|---|
| mkdir | job, `mkdir -p` + chown + ACL; octal-string perms | sync, `{dir_path}`; integer decimal perms (0..511); needs uid/gid/user_name/group_name; `recursive` for parents |
| exists / stat | `GET owner` (sync, 400 "File not found") and `GET directory` (job + text) | `GET directory/{p}/stat` structured; 404 NOT_FOUND |
| rmdir | `?safe=True` | no `force` |
| rm -rf | no flag | `?force=true` |
| duplicate / missing | failures that the driver maps (EFSSG0762C / EFSSG0264C) | 409 ALREADY_EXISTS on create; delete of a missing dir gives 409 ABORTED, not 404 |
| symlink | create / delete jobs | NOT AVAILABLE |

---


## Step 6. Snapshot
Drivers: `CreateSnapshot`, `DeleteSnapshot`, `CheckIfSnapshotExist`, `GetSnapshotUid`, `GetSnapshotCreateTimestamp`,
`ListFilesetSnapshots`, `GetLatestFilesetSnapshots`. Run on `cmp-v2` (v2) and `cmp-v3b` (v3). `cmp-snap2` is kept on both for the clone/copy step.

### 6a. Create (`CreateSnapshot`)
```bash
# v2: job. field snapshotName
curl -sk -u "$V2USER:$V2PASS" -H 'Content-Type: application/json' -X POST "$V2/filesystems/fs1/filesets/cmp-v2/snapshots" -d '{"snapshotName":"cmp-snap1"}'
curl -sk -u "$V2USER:$V2PASS" "$V2/jobs/<jobId>"     # mmcrsnapshot 'fs1' 'cmp-v2:cmp-snap1'

# v3: operation already DONE. field is "name"  ("snapshotName" and "snapshot_name" are both HTTP 400 BAD_JSON unknown field)
curl -sk -u "$V3USER:$V3PASS" -H 'Content-Type: application/json' -X POST "$V3/filesystems/fs1/filesets/cmp-v3b/snapshots" -d '{"name":"cmp-snap1"}'
#   response: {"name":"cmp-snap1","status":"SNAPSHOTSTATUS_UNSPECIFIED"} only (id, create_time come from a later GET)
```
Duplicate: v2 job `FAILED` `EFSSP1102C ... "cmp-snap1" ... is already in use` (driver treats as success).
v3 operation `FAILED`, `error.httpcode 500`, `status INTERNAL`, `fileset snapshot creation failed: create snapshot err 17`
(errno 17 = EEXIST, NOT an ALREADY_EXISTS status, so the driver has to match the message `err 17`).
NOTE: `scale-apis.yaml` (scaleapi-snap.4) sends `snapshot_name`; that is why that case fails. The field is `name`.

### 6b. Get one (`CheckIfSnapshotExist`, `GetSnapshotUid`, `GetSnapshotCreateTimestamp`)
```bash
curl -sk -u "$V2USER:$V2PASS" "$V2/filesystems/fs1/filesets/cmp-v2/snapshots/cmp-snap1"
#   snapshots[0]: snapshotName, snapID 10, status "Valid", created "2026-12-30 15:29:46,000" (cluster local time, no zone)
curl -sk -u "$V3USER:$V3PASS" "$V3/filesystems/fs1/filesets/cmp-v3b/snapshots/cmp-snap1"
#   v3 GET is an operation wrapper: .response = {name, id 12, status SNAPSHOTSTATUS_VALID, create_time "2026-12-30T23:30:03Z" (UTC RFC3339), fileset_name}
#   ?view=BASIC/LONG/FULL gave the same fields on this cluster
```
Not found: v2 HTTP 400 `Invalid value in 'snapshotName'`. v3 **HTTP 200** with `metadata.status FAILED`, `error.httpcode 404`, `error.status NOT_FOUND`, `snapshot named cmp-nosuch does not exist.`
(so `CheckIfSnapshotExist` must look at `.error.status`, not at the HTTP status).

Timestamp: `getSnapshotCreateTimestamp` in `controllerserver.go` replaces `,000` with the cluster timezone offset (from `GetTimeZoneOffset`) and parses
`2006-01-02 15:04:05-07:00`. v3 already returns UTC RFC3339 (`2026-12-30T23:30:03Z`): parse with `time.RFC3339`, no timezone offset call needed
(this is also why `scaleapi-config.1` expecting `config.clusterConfig.timeZoneOffset` is not needed for snapshots).
The v2 time (15:29:46) and the v3 time (23:30:03Z) are the same clock: cluster is UTC-8.

### 6c. List / latest (`ListFilesetSnapshots`, `GetLatestFilesetSnapshots`)
```bash
curl -sk -u "$V2USER:$V2PASS" "$V2/filesystems/fs1/filesets/cmp-v2/snapshots"          # names only (snapID/created are null in the list)
curl -sk -u "$V2USER:$V2PASS" "$V2/filesystems/fs1/filesets/cmp-v2/snapshots/latest"   # newest only: cmp-snap2, snapID 11, created
curl -sk -u "$V3USER:$V3PASS" "$V3/filesystems/fs1/filesets/cmp-v3b/snapshots?page_size=10"
#   .response.snapshots[] = {name,id,status,create_time}, .response.next_page_token  (full details, no /latest endpoint)
#   latest = client side: max(create_time) or max(id)
curl -sk -u "$V3USER:$V3PASS" "$V3/filesystems/fs1/filesets/cmp-v3b/snapshots?fast=true"   # query flag, same data here
```
Fileset missing: v2 HTTP 400 `Invalid value in 'filesetName'`; v3 operation `FAILED` `404 NOT_FOUND` `fileset named cmp-nosuch does not exist.`
`GET /filesystems/fs1/snapshots` (filesystem level) returned 0 entries here: it lists filesystem-level snapshots, not fileset ones.

### 6d. Delete (`DeleteSnapshot`)
```bash
curl -sk -u "$V2USER:$V2PASS" -X DELETE "$V2/filesystems/fs1/filesets/cmp-v2/snapshots/cmp-snap1"   # job: mmdelsnapshot 'fs1' 'cmp-v2:cmp-snap1'
curl -sk -u "$V3USER:$V3PASS" -X DELETE "$V3/filesystems/fs1/filesets/cmp-v3b/snapshots/cmp-snap1" # operation DONE, response {name}
```
Delete again: v2 job `FAILED` `EFSSG0497C Snapshot cmp-snap1 does not exist.`; v3 operation `FAILED` `500 INTERNAL` `fileset snapshot deletion failed: delete snapshot err 2` (errno 2 = ENOENT).
`rest_v2.DeleteSnapshot` returns that error as is (no special case for `EFSSG0497C`), so a v3 delete would need the same or an explicit `err 2` mapping if the caller must stay idempotent (not checked in the callers).

### Step 6 findings
| | v2 | v3 |
|---|---|---|
| create body | `{"snapshotName"}` | `{"name"}` |
| create result | job | operation DONE (sync) |
| duplicate create | `EFSSP1102C` (mapped to success) | `500 INTERNAL ... err 17` (match on message) |
| get | plain, `snapID`, `created` local time without zone | operation wrapper, `id`, `create_time` UTC RFC3339 |
| not found | HTTP 400 `Invalid value in 'snapshotName'` | HTTP 200, `.error.status NOT_FOUND` (404) inside the operation |
| list | names only; details need GET | full details in the list, `next_page_token` |
| latest | `/snapshots/latest` | none: sort client side |
| delete missing | `EFSSG0497C` | `500 INTERNAL ... err 2` |
| timestamp | needs `GetTimeZoneOffset` | UTC, no offset needed |

---


## Step 7. Copy and clone (volume clone, snapshot restore)
Drivers: `CopyFilesetPath`, `CopyDirectoryPath`, `CopyFsetSnapshotPath`, `CreateSnapshotCloneCopy`, `CreateSnapshotCloneSplit`, `GetSnapshotCloneChild`.

Where the driver uses them (`controllerserver.go`):
| connector call | caller | use |
|---|---|---|
| `CopyFilesetPath` (line 2003) | `copyVolumeContent` | PVC clone, source is a fileset-based volume |
| `CopyDirectoryPath` (lines 1858, 2025) | PVC clone / volume-from-volume paths | source is a directory (lightweight) volume |
| `CopyFsetSnapshotPath` (line 1781) | `copySnapContent` | create volume from snapshot |
| `CreateSnapshotCloneCopy` (line 1954) | `copyVolumeContentWithSnapshotClone` | PVC clone using fileset snapshot + mmclone |
| `CreateSnapshotCloneSplit`, `GetSnapshotCloneChild` | **nobody** | defined in `rest_v2.go` and declared in the `SpectrumScaleConnector` interface only (dead code) |

Data setup used: `cmp-v2/src/{sub1,sub2}` and `cmp-v3b/src/{sub1,sub2}` (directories only, there is no REST call to write file contents), targets `copy1..copy3` already created
(the driver creates the target directory first), and snapshot `cmp-snap3` taken AFTER `src` existed. Success was checked by listing the target directory.

### 7a. v2 copy: PUT, job; `targetPath` must be ABSOLUTE, source relative
```bash
# CopyFilesetPath: source relative to the fileset
curl -sk -u "$V2USER:$V2PASS" -H 'Content-Type: application/json' -X PUT "$V2/filesystems/fs1/filesets/cmp-v2/directoryCopy/src" -d '{"targetPath":"/ibm/fs1/cmp-v2/copy1"}'
#   job cmd: mmxcp enable --source '/ibm/fs1/cmp-v2/src' --target '/ibm/fs1/cmp-v2/copy1'
# CopyDirectoryPath: source relative to the filesystem, "/" -> %2F
curl -sk -u "$V2USER:$V2PASS" -H 'Content-Type: application/json' -X PUT "$V2/filesystems/fs1/directoryCopy/cmp-v2%2Fsrc" -d '{"targetPath":"/ibm/fs1/cmp-v2/copy2"}'
# CopyFsetSnapshotPath
curl -sk -u "$V2USER:$V2PASS" -H 'Content-Type: application/json' -X PUT "$V2/filesystems/fs1/filesets/cmp-v2/snapshotCopy/cmp-snap3/path/src" -d '{"targetPath":"/ibm/fs1/cmp-v2/copy3"}'
#   job cmd: mmxcp enable --source 'src' --snapshot 'fs1:cmp-v2:cmp-snap3' --target '/ibm/fs1/cmp-v2/copy3'
curl -sk -u "$V2USER:$V2PASS" "$V2/jobs/<jobId>?fields=:all:"
```
A relative `targetPath` (`copy1`) is rejected up front: HTTP 400 `EFSSG0252C The path "copy1" does not belong to a cluster file system`.
Optional `"nodeclassName":"<class>"`; invalid -> HTTP 400 `Invalid nodeclass name: nosuchclass`.

### 7b. v3 copy: `PATCH /xcp:enable` (the same `mmxcp`), ASYNC operation, poll `/operations/{id}`
```bash
# directory copy (CopyFilesetPath / CopyDirectoryPath): both paths ABSOLUTE
curl -sk -u "$V3USER:$V3PASS" -H 'Content-Type: application/json' -X PATCH "$V3/xcp:enable" \
  -d '{"source":"/ibm/fs1/cmp-v3b/src","target":"/ibm/fs1/cmp-v3b/copy1"}'
# snapshot copy (CopyFsetSnapshotPath): source relative to the snapshot, snapshot given as 3 fields
curl -sk -u "$V3USER:$V3PASS" -H 'Content-Type: application/json' -X PATCH "$V3/xcp:enable" \
  -d '{"source":"src","snapshot_device":"fs1","snapshot_fileset_name":"cmp-v3b","snapshot_name":"cmp-snap3","target":"/ibm/fs1/cmp-v3b/copy3"}'
# poll: submit returns {"name":"<op id>","metadata":{"status":"RUNNING"},"done":false}
curl -sk -u "$V3USER:$V3PASS" "$V3/operations/<op id>"          # done:true, metadata.status DONE|FAILED, .response.command_output, .error{httpcode,status,message}
curl -sk -u "$V3USER:$V3PASS" "$V3/operations/<op id>/output"   # {"bytes":"<base64 of the mmxcp output>"}
curl -sk -u "$V3USER:$V3PASS" "$V3/xcp"                          # list of currently running xcp operations (empty when idle)
```
Required fields: `source`, `target`. Optional: `nodes` (list of node names; replaces `nodeclassName`), `qos`, `force`, `hard_links`, `copy_attributes`, `max_files`, thread options.
Result in my run: all copies finished `DONE`, with `sub1`, `sub2` in the target, output `[I] Successfully completed running parallel copy command.`

### 7c. Copy errors
| case | v2 | v3 |
|---|---|---|
| source missing | job `FAILED` `EFSSG0264C The path ... does not exist.` | operation `FAILED`, `error.httpcode 409`, `status ABORTED`, message contains `[E] Source path: ... does not exist.` + `exit status 6` |
| target dir missing | job `FAILED` `EFSSG0264C The path .../nodir does not exist.` | operation `FAILED` 409 ABORTED `[E] Target path: ... does not exist.` (the target is only validated inside the async operation) |
| relative target/source | HTTP 400 `EFSSG0252C ... does not belong to a cluster file system` | operation `FAILED` 409 ABORTED `Unable to find the device associated with path: cmp-v3b/src` |
| snapshot missing | job `FAILED` `EFSSG0497C Snapshot nosnap does not exist.` | operation `FAILED` 409 ABORTED `[E] Source path: /ibm/fs1/cmp-v3b/.snapshots/nosnap/src does not exist.` |
| bad node list | HTTP 400 `Invalid nodeclass name: nosuchclass` (synchronous) | operation `FAILED` 409 ABORTED `mmxcp: Incorrect node nosuchnode specified for command.` |
| v2 field name `targetPath` | n/a | HTTP 400 `BAD_JSON` `unknown field "targetPath"` (v3 field is `target`) |
In v3 every error is the same `409 ABORTED` carrying the raw `mmxcp` text, so error handling is a substring match on that text.

### 7d. Snapshot clone copy (`CreateSnapshotCloneCopy`)
Source: absolute path under `.snapshots`; target: an existing fileset and directory (the driver creates the fileset and `<vol>-data` first).
```bash
# create target fileset + data dir
curl -sk -u "$V2USER:$V2PASS" -H 'Content-Type: application/json' -X POST "$V2/filesystems/fs1/filesets" -d '{"filesetName":"cmp-v2c","comment":"cmp","inodeSpace":"new","maxNumInodes":"100000","allocInodes":"1024","path":"/ibm/fs1/cmp-v2c"}'
curl -sk -u "$V2USER:$V2PASS" -H 'Content-Type: application/json' -X POST "$V2/filesystems/fs1/directory/cmp-v2c%2Fcmp-v2c-data" -d '{"uid":"0","gid":"0"}'
# v2 clone copy ("/" in the source -> %2F)
curl -sk -u "$V2USER:$V2PASS" -H 'Content-Type: application/json' -X PUT \
  "$V2/filesystems/fs1/filesets/cmp-v2/snapshotCloneCopy/cmp-snap3/path/%2Fibm%2Ffs1%2Fcmp-v2%2F.snapshots%2Fcmp-snap3%2Fsrc" \
  -d '{"targetFilesystem":"fs1","targetFileset":"cmp-v2c","targetPath":"/ibm/fs1/cmp-v2c/cmp-v2c-data"}'
#   job cmd: mmxcp enable --clone-copy --source '/ibm/fs1/cmp-v2/.snapshots/cmp-snap3/src' --target '/ibm/fs1/cmp-v2c/cmp-v2c-data'  -> COMPLETED, target has sub1, sub2
```
Running it again also returned `COMPLETED` (idempotent; the driver's `EFSSP1102C` handling was not triggered).

v3: `xcp:enable` has **no clone flag**. `clone_copy`, `clone`, `copy_clone` are all HTTP 400 `BAD_JSON` `unknown field`.
The closest v3 call is a plain copy from the `.snapshots` path, which works but is a FULL data copy, not an `mmclone` (no space sharing):
```bash
curl -sk -u "$V3USER:$V3PASS" -H 'Content-Type: application/json' -X PATCH "$V3/xcp:enable" \
  -d '{"source":"/ibm/fs1/cmp-v3b/.snapshots/cmp-snap3/src","target":"/ibm/fs1/cmp-v3b/copy2"}'     # DONE, target has sub1, sub2
```
Not tested: `CreateSnapshotCloneSplit` and `GetSnapshotCloneChild` (unused by the driver, v3 has no endpoint; v2-style paths on the v3 server answer 500 `route was not registered`).

### Step 7 findings
| function | v2 | v3 |
|---|---|---|
| `CopyFilesetPath`, `CopyDirectoryPath` | `PUT .../directoryCopy/{src}` `{targetPath}` -> job (`mmxcp enable`) | `PATCH /xcp:enable` `{source, target}` (both absolute) -> async operation |
| `CopyFsetSnapshotPath` | `PUT .../snapshotCopy/{snap}/path/{src}` -> job (`--snapshot fs:fset:snap`) | `PATCH /xcp:enable` `{source, snapshot_device, snapshot_fileset_name, snapshot_name, target}` |
| node class | `nodeclassName` (validated synchronously) | `nodes` (list of node names, validated inside the operation) |
| `CreateSnapshotCloneCopy` | `PUT .../snapshotCloneCopy/...` -> job (`mmxcp enable --clone-copy`) | NO equivalent (no clone flag); plain xcp copy gives a full copy, not a clone |
| `CreateSnapshotCloneSplit`, `GetSnapshotCloneChild` | exist but unused | none (and not needed) |
| job tracking | numeric job id returned by the copy call (`(int statusCode, uint64 jobID)`) and passed to `WaitForJobCompletionWithResp` | operation `name` is a string, so the `CopyFilesetPath`/`CopyDirectoryPath`/`CopyFsetSnapshotPath` return type and `WaitForJobCompletionWithResp(statusCode, uint64)` need a string id for v3 |
| errors | EFSSG codes in `result.stderr` | one `409 ABORTED` with raw mmxcp text |

---


## Step 8. Delete fileset (`DeleteFileset`)
The driver sends `DELETE .../filesets/{n}?force_unlink=false` and treats HTTP 400 `Invalid value in 'fsetName'` (already gone) as success.

### 8a. v2
```bash
# job; it runs the unlink itself: mmunlinkfileset 'fs1' '<f>' ; mmdelfileset 'fs1' '<f>' -f --qos 'maintenance'
curl -sk -u "$V2USER:$V2PASS" -X DELETE "$V2/filesystems/fs1/filesets/cmp-v2c?force_unlink=false"
curl -sk -u "$V2USER:$V2PASS" "$V2/jobs/<jobId>?fields=:all:"
```
| case | result |
|---|---|
| linked fileset, no snapshots | job `COMPLETED` (unlink + delete in one job) |
| fileset with snapshots | job `FAILED` `EFSSP1000C ... The fileset has at least one snapshot associated` |
| fileset already deleted | HTTP 400 `Invalid value in 'fsetName'` (synchronous, driver maps to success). Note the other fileset calls say `'filesetName'`; delete says `'fsetName'` |

### 8b. v3: no automatic unlink, `force` does NOT unlink
```bash
F="$V3/filesystems/fs1/filesets"
curl -sk -u "$V3USER:$V3PASS" -H 'Content-Type: application/json' -X POST "${F}/cmp-v3:unlink" -d '{}'      # (or {"force":true})
curl -sk -u "$V3USER:$V3PASS" -X DELETE "$F/cmp-v3"                  # DONE
curl -sk -u "$V3USER:$V3PASS" -X DELETE "$F/cmp-v3b?force=true"      # delete a fileset that still has directories
```
| case | result (operation `FAILED` unless stated) |
|---|---|
| linked fileset, with or without `force=true` | `400 FAILED_PRECONDITION` `fileset cmp-v3 must be unlinked to be deleted.` |
| unlink while files are open | `400 FAILED_PRECONDITION` `there are still open files in the fileset ... consider ... using the -f option to force unlink` -> unlink with `{"force":true}` |
| unlinked, has snapshots | NOT observed: my first unlink attempt failed on open files, so the "has snapshots" case never reached the snapshot check. Delete the snapshots first, as v2 requires |
| unlinked, no snapshots, contains directories/files, no force | `400 FAILED_PRECONDITION` `fileset cmp-v3b contains user files and cannot be deleted unless the -f option is specified.` |
| unlinked, `?force=true` | operation `DONE`; `GET` then returns HTTP 404 |
| fileset missing | operation `FAILED` `404 NOT_FOUND` `fileset 'cmp-v3' does not exist` (in the operation; the HTTP status of the DELETE is 200) |

### Step 8 findings
| | v2 | v3 |
|---|---|---|
| delete a linked fileset | works (job does unlink + `mmdelfileset -f`) | fails: must unlink first |
| `force` | `force_unlink=false` is what the driver sends | `force=true` means `mmdelfileset -f` (delete although it contains user files); it does not unlink |
| open files | not tested on v2 | unlink fails; `{"force":true}` on `:unlink` is needed |
| missing fileset | HTTP 400 `Invalid value in 'fsetName'` | operation `FAILED` 404 `NOT_FOUND` (HTTP 200) |
| a v3 `DeleteFileset` must | n/a | `unlink (force)` -> `delete (force=true)` -> map `404 NOT_FOUND` to success |

### Fileset refresh task (`FilesetRefreshTask`)
Used at `controllerserver.go:696`. v2: `POST /scalemgmt/v2/refreshTask/enqueue?taskId=FILESETS&maxDelay=0`.
v3 has no refresh-task endpoint (only `/clusters/remote/{name}/refresh`, which is unrelated). Not tested (you said it is not required).

---

## Step 9. Cluster info, version, timezone, filesystem details, health, nodeclass

All read-only. Run `source tools/v2v3-env.sh` first.

### 9a. Cluster id / summary (`GetClusterId`, `GetClusterSummary`)
```bash
curl -sk -u "$V2USER:$V2PASS" "$V2/cluster"  | jq .cluster.clusterSummary
curl -sk -u "$V3USER:$V3PASS" "$V3/clusters" | jq '.clusters[0]'
```
| | v2 | v3 |
|---|---|---|
| id | `cluster.clusterSummary.clusterId` (number) | `clusters[0].cluster_id` (**string**) |
| name | `clusterName` | `cluster_name` |
| other | `primaryServer`, `rcpPath`, `repositoryType`, `uidDomain` | `domain_name`, `repository_type`, `remote_shell_cmd`, `nodes[]`; `primary_server` / `secondary_server` are **empty** |
The driver formats the id with `%v`, so the string id works.

### 9b. Scale version (`GetScaleVersion`)
```bash
curl -sk -u "$V2USER:$V2PASS" "$V2/info"    | jq .info.serverVersion      # "6.0.2-0"
curl -sk -u "$V3USER:$V3PASS" "$V3/version"                                # {"name":"scaleadmd","version":"6.0.2.0",...}
```
`assembledScaleVersion` splits on "." and needs >= 3 parts. v3 `6.0.2.0` gives `602` cleanly.

### 9c. Time zone offset (`GetTimeZoneOffset`)
```bash
curl -sk -u "$V2USER:$V2PASS" "$V2/config" | jq .config.clusterConfig.timeZoneOffset   # "-08:00"
curl -sk -u "$V3USER:$V3PASS" "$V3/nodes/status" | jq '.nodes_status_detail_list[0].details|{timezone,timezone_offset}'
```
v3 `/config/cluster` has no timezone (and `/config/cluster/timeZoneOffset` returns `unknown attribute`). Source is `/nodes/status` -> `details.timezone_offset`.
This is why the manifest case `scaleapi-config.1` fails (it expects the v2 path).

### 9d. Filesystem details / mount (`GetFilesystemDetails`, `GetFilesystemMountDetails`, `GetFilesystemMountpoint`, `IsFilesystemMountedOnGUINode`)
```bash
curl -sk -u "$V2USER:$V2PASS" "$V2/filesystems/$FS"  | jq '.filesystems[0]|{mount,uuid,type}'
curl -sk -u "$V3USER:$V3PASS" "$V3/filesystems/$FS"  | jq '{name,default_mount_point,uid,quotas_enforced,perfileset_quotas,num_nodes}'
curl -sk -u "$V3USER:$V3PASS" "$V3/filesystems/${FS}:mount"      # mount state
curl -sk -u "$V3USER:$V3PASS" "$V3/filesystems/nosuch:mount"     # 404 filesystem 'nosuch' is not registered in the cluster
curl -sk -u "$V2USER:$V2PASS" "$V2/filesystems/nosuch"           # 400 Invalid value in filesystemName
```
| | v2 `GET /filesystems/{fs}` | v3 |
|---|---|---|
| mount point | `mount.mountPoint` | `default_mount_point` |
| mounted? | `mount.status == "mounted"` | `GET /filesystems/{fs}:mount` -> `mounted:true` |
| nodes mounted | `mount.nodesMountedReadWrite[]` | `:mount` -> `mounts[].node_name` with `mount_mode:"RW_MOUNT"` |
| uuid / type | `uuid`, `type:"local"` | **not present** (`uid` only; no local/remote type) |
`/filesystems/remote` returns 404 on v3.

### 9e. List filesystems (`ListFilesystems`)
```bash
curl -sk -u "$V2USER:$V2PASS" "$V2/filesystems"                   # names only (mount points empty)
curl -sk -u "$V2USER:$V2PASS" "$V2/filesystems?fields=:all:"      # with mount points
curl -sk -u "$V3USER:$V3PASS" "$V3/filesystems"                   # [{name, default_mount_point}] directly
```
The v2 default call returns no mount points, so `controllerserver.go:3293` matches `HasPrefix(path, "")`. v3 returns them without extra parameters.

### 9f. Snapshot support (`IsSnapshotSupported`)
```bash
curl -sk -u "$V2USER:$V2PASS" "$V2/info" | jq -c '.info.paths|keys[]|select(test("filesets/.*/snapshotCopy"))'
curl -sk -u "$V3USER:$V3PASS" -w ' [%{http_code}]\n' "$V3/xcp"    # {"xcp_operations":[]} [200]
```
v2: the driver checks that `info.paths["/filesystems/{filesystemName}/filesets/{filesetName}/snapshotCopy/{snapshotName}"]` exists. On this cluster it does (so the result is true).
v3: there is no path list. Use `GET /xcp` returning 200 (xcp present) or `GET /version`.

### 9g. Node health (`IsNodeComponentHealthy`, `identityserver.go:61`)
```bash
W=bnp-moscluster-worker-1.fyre.ibm.com
curl -sk -u "$V2USER:$V2PASS" "$V2/nodes/$W/health/states?filter=state=HEALTHY,entityType=NODE,component=GPFS" | jq -c '.states'
curl -sk -u "$V3USER:$V3PASS" "$V3/health/node?node_name=$W" | jq -c '.node_health.states[]|{component,status}'
curl -sk -u "$V3USER:$V3PASS" "$V3/nodes/status" | jq -c '.nodes_status_detail_list[]|{node_status_SType}'
```
v3 `/health/node?node_name=` returns `node_health.states[]` with `component` (NODE, GPFS, NETWORK, ...), `entity_type`, `status` ("HEALTHY"). There is no server-side `filter`, so filter client-side (`component=="GPFS" && entity_type=="NODE" && status=="HEALTHY"`). `/nodes/status` gives `node_status_SType: NODE_ACTIVE_STATE` as a coarser check.

### 9h. Nodeclass (`IsValidNodeclass`)
```bash
curl -sk -u "$V2USER:$V2PASS" "$V2/nodeclasses/GUI_MGMT_SERVERS"   # nodeclassName, type, memberNodes, memberClasses, allMembers
curl -sk -u "$V2USER:$V2PASS" "$V2/nodeclasses/nosuch"             # 400 Invalid value in nodeclassName
curl -sk -u "$V3USER:$V3PASS" "$V3/nodeclasses/GUI_MGMT_SERVERS"   # {name, members[], subclasses[]}
curl -sk -u "$V3USER:$V3PASS" "$V3/nodeclasses/nosuch"             # 404 NOT_FOUND nodeclass 'nosuch' not found on this cluster
```
Missing: v2 HTTP 400, v3 HTTP 404 `NOT_FOUND`.

---

## Step 10. Gateway nodes, AFM export map, COS bucket keys, COS cache fileset

Test values come from `env.json` (`cos.endpoint` `http://9.30.54.40:9000`, bucket `fvt-ocp`, gateway `bnp-moscluster-worker-1.fyre.ibm.com`).
```bash
AK=$(jq -r .cos.access_key env.json); SK=$(jq -r .cos.secret_key env.json); GW=$(jq -r .cos.gateway_node env.json)
H='Content-Type: application/json'
```

### 10a. Gateway nodes (`GetGatewayNode`, `ListGatewayNodes`)
```bash
curl -sk -u "$V2USER:$V2PASS" "$V2/nodes?fields=roles.gatewayNode" | jq -c '.nodes[]|{adminNodeName,g:.roles.gatewayNode}'
curl -sk -u "$V3USER:$V3PASS" "$V3/clusters" | jq -c '.clusters[0].nodes[]|{admin_node_name,node_designations}'
```
v3 has no `GET /nodes` (404 `url mapping not found`). Use `GET /clusters` -> `clusters[0].nodes[]` where `node_designations` contains `"gateway"`.
(`/nodes/status` has no role information.)

### 10b. AFM export map (`CreateCacheVolumeNodeMapping`, `DeleteCacheVolumeNodeMapping`)
```bash
# v2 (async job)
curl -sk -u "$V2USER:$V2PASS" -H "$H" -X POST "$V2/nodes/afm/mapping" -d "{\"mapName\":\"cmp-map-v2\",\"exportMap\":[\"10.1.1.1/$GW\"],\"noServerResolution\":true}"   # job: mmafmconfig add
curl -sk -u "$V2USER:$V2PASS" "$V2/nodes/afm/mapping/cmp-map-v2"
curl -sk -u "$V2USER:$V2PASS" -X DELETE "$V2/nodes/afm/mapping/cmp-map-v2"                                                                                         # job: mmafmconfig delete
# v3 (synchronous; no job)
curl -sk -u "$V3USER:$V3PASS" -H "$H" -X POST "$V3/afmmappings" -d "{\"config\":{\"name\":\"cmp-map-v3\",\"export_map\":[\"10.1.1.1/$GW\"]}}"
curl -sk -u "$V3USER:$V3PASS" "$V3/afmmappings/cmp-map-v3"
curl -sk -u "$V3USER:$V3PASS" -X DELETE "$V3/afmmappings/cmp-map-v3"          # returns the deleted map
```
| | v2 | v3 |
|---|---|---|
| create body | `{mapName, exportMap[], noServerResolution}` | `{config:{name, export_map[]}}` (no `noServerResolution`; a made-up IP works) |
| mode | async job (202) | synchronous, HTTP 200 returns `{name, export_map}` |
| list/get | `.mappings[].mapName`, `.exportMap` | `.mappings[].name`, `.export_map`; has `next_page_token` |
| duplicate create | job `FAILED` `AFM target map X is already defined` (the driver treats it as success) | HTTP 409 `ALREADY_EXISTS` `afm config map 'X' already exists` |
| delete missing | HTTP 400 `Invalid value in 'mappingName': 'X'` (the driver treats it as success) | HTTP 404 `NOT_FOUND` `afm config map 'X' not found` |
| get missing | 400 `Invalid value in 'mapping'` | 404 `NOT_FOUND` |
A v3 `DeleteCacheVolumeNodeMapping` must treat 404 as success; a v3 create must treat 409 as success.
(v2 gotcha: a delete sent right after a delete that is still running returns 202 and then does nothing; wait for the job.)

### 10c. COS bucket keys (`SetBucketKeys`, `DeleteBucketKeys`)
```bash
# v2 (async job). Key id is "<bucket>:<exportMap>"
curl -sk -u "$V2USER:$V2PASS" -H "$H" -X PUT "$V2/bucket/keys" -d "{\"bucket\":\"fvt-ocp\",\"accessKey\":\"$AK\",\"secretKey\":\"$SK\",\"server\":\"cmp-cos-v2\"}"
curl -sk -u "$V2USER:$V2PASS" "$V2/bucket"
curl -sk -u "$V2USER:$V2PASS" -X DELETE "$V2/bucket/keys/fvt-ocp:cmp-cos-v2"        # driver passes "<bucket>:<map>" (controllerserver.go:3004)
# v3 (synchronous)
curl -sk -u "$V3USER:$V3PASS" -H "$H" -X PUT "$V3/buckets/fvt-ocp/afmcos/setcoskeys" -d "{\"bucket_accesskey\":\"$AK\",\"bucket_secretkey\":\"$SK\",\"bucket_exportmap\":\"cmp-cos-v3\"}"
curl -sk -u "$V3USER:$V3PASS" "$V3/buckets/fvt-ocp/afmcos/getcoskeys?bucket_exportmap=cmp-cos-v3"
curl -sk -u "$V3USER:$V3PASS" "$V3/buckets/afmcos/listcoskeys"
curl -sk -u "$V3USER:$V3PASS" -X DELETE "$V3/buckets/fvt-ocp/afmcos/delcoskeys?bucket_exportmap=cmp-cos-v3"
```
| | v2 | v3 |
|---|---|---|
| set body | `{bucket, accessKey, secretKey, server}` (`server` = export map) | `{bucket_accesskey, bucket_secretkey, bucket_exportmap}`; the bucket goes in the path |
| set command | `mmafmcoskeys 'bkt:map' set` | response `Keys are set for the bucket 'bkt'`; a second set updates in place |
| list name | `all_bucket[].bucket` + `.endpoint` (the map) | `buckets[].bucket_name` = `"bkt:map"`, `export_map` empty |
| delete id | path `bucket:map` | path = bucket, query `bucket_exportmap=map` |
| delete with bucket only | job COMPLETED but **nothing is deleted** (silent no-op) | n/a: v3 400 `keys are not set for the bucket.` when the `bucket_exportmap` query is missing |
| delete missing | job COMPLETED | HTTP 400 `INVALID_ARGUMENT` `keys are not set for the bucket.` |
A v3 `DeleteBucketKeys` has to split the driver's `"bucket:map"` into path and `bucket_exportmap`. Treat 400 `keys are not set` as success.

### 10d. COS cache fileset (`CreateS3CacheFileset`)
```bash
# v2 (async job; mmafmcosconfig)
curl -sk -u "$V2USER:$V2PASS" -H "$H" -X POST "$V2/filesystems/$FS/filesets/cos" -d '{"filesetName":"cmp-cos-v2","mode":"iw","useObjectFs":true,"bucket":"fvt-ocp","endpoint":"http://cmp-cos-v2:9000","verifyKeys":true,"makeActive":true,"tmpDir":".csi-tmp"}'
# v3 (operation; mmafmcosconfig). The fileset name is in the PATH and the fileset is created
curl -sk -u "$V3USER:$V3PASS" -H "$H" -X PUT "$V3/filesystems/$FS/filesets/cmp-cos-v3c/afmcos/configure" -d '{"endpoint":"http://cmp-cos-v3:9000","bucket":"fvt-ocp","object_fs":true,"mode":"iw","makeactive":true}'
curl -sk -u "$V3USER:$V3PASS" "$V3/operations/<id>"                                   # poll
curl -sk -u "$V3USER:$V3PASS" "$V3/filesystems/$FS/filesets/cmp-cos-v3c/afm/state"   # cache_state Active
```
| v2 field | v3 field | note |
|---|---|---|
| `filesetName` | path `{fileset}` | |
| `endpoint`, `bucket`, `mode` | same names | `endpoint` is `http://<exportMapName>:<port>` in both |
| `useObjectFs` | `object_fs` | |
| `makeActive` | `makeactive` | without it the cache stays `Inactive` |
| `useSslCertVerify` | `ssl_cert_verify` | not tested |
| `uid`, `gid`, `permission`, `dir` | `uid`, `gid`, `perm`, `dir` | not tested |
| `verifyKeys` | `verify_keys` | **v3 FAILED**: `bucket fvt-ocp is not acceesable from given keys`. v2 with the same map and keys works (`mmafmcosconfig --verify-keys`). Omit it on v3 |
| `tmpDir` | `tmpdir` | **v3 FAILED**: `tslspolicy failed to execute` (relative `.cachevolumetmp` and absolute `/ibm/fs1/.csi-tmp` both). v2 accepted `.csi-tmp`. Omit it on v3 |

Not in the swagger: `makeactive`, `verify_keys`, `tmpdir`, `ssl_cert_verify` are accepted by the server and echoed in `operation_details.fileset_config`, but the spec lists only `acls, auto_remove, azure, bucket, convert, directory_object, endpoint, fast_readdir, fast_readdir2, force, gcs, gid, lazy_migrate, mode, new_bucket, object_fs, perm, prefix, quota_blocks, quota_files, remote_update, uid, vhb, xattr`.
A failed v3 configure **leaves the fileset behind** (linked, `Inactive`): clean it up (see below).
v3 duplicate: not tested; the v2 driver ignores `EFSSP1102C` (fileset exists).

Check: v2 `GET /filesystems/fs1/filesets/{f}` has `afm.afmState`, `afm.cacheState`, `afm.afmTarget`. v3 `GET .../afm/state` returns an operation whose `response.fileset` has `cache_state`, `fileset_target`, `gateway_node`. The v3 fileset GET (even `view=LONG`) did not return `afm_parameters`.

### 10e. Cleanup of the COS objects (order: fileset, keys, map)
```bash
F="$V3/filesystems/$FS/filesets"
curl -sk -u "$V3USER:$V3PASS" -H "$H" -X POST "${F}/cmp-cos-v3:unlink" -d '{"force":true}'     # use ${F}/${f}: in zsh, "$f:unlink" is a modifier!
curl -sk -u "$V3USER:$V3PASS" -X DELETE "$F/cmp-cos-v3?force=true"
curl -sk -u "$V2USER:$V2PASS" -X DELETE "$V2/filesystems/$FS/filesets/cmp-cos-v2?force_unlink=false"   # v2: job does mmunlinkfileset + mmdelfileset -f
curl -sk -u "$V3USER:$V3PASS" -X DELETE "$V3/buckets/fvt-ocp/afmcos/delcoskeys?bucket_exportmap=cmp-cos-v3"
curl -sk -u "$V3USER:$V3PASS" -X DELETE "$V3/afmmappings/cmp-cos-v3"
```
Left on the cluster and not mine: `csits-20261224t010341-cos-exportmap` (map) and its key `fvt-ocp:csits-20261224t010341-cos-exportmap`, from an earlier suite run.

---

## Step 11. Policy and tiers (`SetFilesystemPolicy`, `DoesTierExist`, `GetTierInfoFromName`, `GetFirstDataTier`, `CheckIfDefaultPolicyPartitionExists`)

### 11a. Tiers / pools (read-only)
```bash
curl -sk -u "$V2USER:$V2PASS" "$V2/filesystems/$FS/pools"                 # storagePool[]: only storagePoolName
curl -sk -u "$V2USER:$V2PASS" "$V2/filesystems/$FS/pools/system"          # + totalDataInKB, freeDataInKB
curl -sk -u "$V2USER:$V2PASS" "$V2/filesystems/$FS/pools/nosuch"          # 400 Invalid value in 'storagePool'
curl -sk -u "$V3USER:$V3PASS" "$V3/filesystems/$FS/storagepools"          # storage_pools[]: full details in the list
curl -sk -u "$V3USER:$V3PASS" "$V3/filesystems/$FS/storagepools/system"
curl -sk -u "$V3USER:$V3PASS" "$V3/filesystems/$FS/storagepools/nosuch"   # 404 NOT_FOUND storage pool 'nosuch' does not exist in filesystem 'fs1'
```
| | v2 | v3 |
|---|---|---|
| list | `storagePool[]` (names; `totalDataInKB` is null in the list) | `storage_pools[]` with everything, `next_page_token` |
| name | `storagePoolName` | `name` |
| size | `totalDataInKB` (KB, number) | `total_data` (**bytes, string**), `free_data`, `total_metadata`, `free_metadata` |
| missing | HTTP 400 | HTTP 404 `NOT_FOUND` |
`GetFirstDataTier` = first pool that is not `system` and has `total_data > 0`, else `"system"`. On v3 this needs only the list call (convert the string to a number). On this cluster only `system` exists, so `DoesTierExist` is true for `system` only.

### 11b. Policy and partitions
The driver's `CheckIfDefaultPolicyPartitionExists` calls `GET /filesystems/{fs}/partition/{name}`; on this cluster that URL returns **404 "The requested URL was not found"** for every name (the real v2 path is `/filesystems/{fs}/policies/partition/{name}`), so the check is always false and the driver sets the default partition on every create.
```bash
# save first
curl -sk -u "$V3USER:$V3PASS" "$V3/filesystems/$FS/policy" > /tmp/policy-save/fs1-policy-v3.json
# v2: set a partition (async job; mmchpolicy --partition)
curl -sk -u "$V2USER:$V2PASS" -H "$H" -X PUT "$V2/filesystems/$FS/policies" -d "{\"policy\":\"RULE 'cmp-v2' SET POOL 'system' WHERE FILESET_NAME LIKE 'cmp-nomatch-%'\",\"partition\":\"cmp-v2\",\"priority\":-5}"
curl -sk -u "$V2USER:$V2PASS" "$V2/filesystems/$FS/policies"                              # main policy only (partition not shown)
curl -sk -u "$V2USER:$V2PASS" "$V2/filesystems/$FS/policies/partition/cmp-v2"             # 200 with the partition text; missing: 400 "Failed to read policy partition"
curl -sk -u "$V2USER:$V2PASS" -X DELETE "$V2/filesystems/$FS/policies/partition/cmp-v2"   # job: mmchpolicy PARTITION --partition cmp-v2 --delete
# v3: the WHOLE policy (base64), no partitions
P=$(printf "RULE 'cmp-v3' SET POOL 'system' WHERE FILESET_NAME LIKE 'cmp-nomatch-%%'\n" | base64)
curl -sk -u "$V3USER:$V3PASS" -H "$H" -X PATCH "$V3/filesystems/$FS/policy?test_only=true" -d "{\"policy_contents\":\"$P\"}"   # validate only
curl -sk -u "$V3USER:$V3PASS" -H "$H" -X PATCH "$V3/filesystems/$FS/policy" -d "{\"policy_contents\":\"$P\"}"                 # install
curl -sk -u "$V3USER:$V3PASS" "$V3/filesystems/$FS/policy" | jq '{policy_version_number,p:(.policy_contents|@base64d)}'
# restore
curl -sk -u "$V3USER:$V3PASS" -H "$H" -X PATCH "$V3/filesystems/$FS/policy" -d "{\"policy_contents\":\"$(jq -r .policy_contents /tmp/policy-save/fs1-policy-v3.json)\"}"
```
| | v2 | v3 |
|---|---|---|
| set | `PUT /policies {policy, partition, priority}` (async) = `mmchpolicy --partition P --priority N` | `PATCH /policy {policy_contents}` is synchronous, replaces the **whole** policy. No `partition`, no `priority` |
| encoding | plain text | **base64** (`policy_contents`); the GET returns it base64 as well |
| validate | none | `?test_only=true` returns the would-be policy (`policy_version_number` 0), nothing is installed. A bad rule returns 400 `[E] Error while validating policy ... PCSQLERR` |
| version | none | `policy_version_number` increments on every install (12 -> 14 -> 15 -> 16 here) |
| get partition | `GET /policies/partition/{name}` | **no equivalent** |
| delete partition | `DELETE /policies/partition/{name}` | **no equivalent** (rewrite the whole policy) |
| others see it | partitions do not show in `GET /policies` | a v3 install did not touch the v2 partition `cmp-v2` |
A v3 `SetFilesystemPolicy` must do read-modify-write: GET the policy, decode it, replace or append the `RULE 'csi-T<tier>'`/`csi-defaultRule` lines, PATCH it back. A v3 `CheckIfDefaultPolicyPartitionExists` = "the decoded policy contains `RULE 'csi-defaultRule'`".
Priorities (-5 tier rules before 5 default rule) are lost and have to be expressed by rule order.

Restored after this test: `fs1` policy is the original `/* DEFAULT */ ...` text (saved in `/tmp/policy-save/`). The v2 partition `cmp-v2` is deleted.

---
