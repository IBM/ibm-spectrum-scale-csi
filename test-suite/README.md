# CSI REST API compatibility test suite

Runs against a **live IBM Storage Scale REST API** and tells the API developers when a new version changes a
response in a way that affects the CSI driver.

One runner serves two APIs, both complete, chosen with `api` (or `--api`, `TS_API`):

| `api` | REST API | Base path | Manifest | Recorded responses | Status |
| --- | --- | --- | --- | --- | --- |
| `gui` (default) | GUI REST API v2 | `/scalemgmt/v2` | `manifest/gui-apis.yaml` | `testdata/gui-apis/responses/` | complete |
| `scale` | Scale REST API v3 (endpoints differ from v2) | set in its manifest | `manifest/scale-apis.yaml` | `testdata/scale-apis/responses/` | complete: every connector function is tested or listed as having no v3 call |

The base path is read from the manifest's `base_path`, so nothing in the runner is tied to `v2`.

Only the response fields the CSI driver actually reads are checked. A failure names:

- the endpoint (`METHOD path`) and the scenario,
- the CSI driver functions that depend on it,
- the field, with the expected and the actual value.

```text
GET /cluster ok [CSI: GetClusterId, GetClusterSummary]: field "cluster.clusterSummary.clusterId": want boolean, got json.Number (16613779074409871016)
```

(That line was produced by deliberately declaring the wrong type for the field in a scratch copy of the manifest.)

There is no offline mode. The files in `testdata/gui-apis/responses/` are recorded real GUI responses, not something the tests assert against.

## Quick start

```bash
cd test-suite
cp env.example.json env.json      # then fill in gui (or scale) url, user, password, and filesystem
chmod 600 env.json                # it holds a password; it is git-ignored
make run
```

`make run` reads `./env.json`, runs every case that is on by default, and writes a timestamped report to `reports/`.

Pick the API under test with `RUN_ARGS`:

```bash
make run RUN_ARGS='--api gui'      # GUI REST API v2 (the default)
make run RUN_ARGS='--api scale'    # Scale REST API v3
make run RUN_ARGS='--api scale --filter ^scaleapi-fset'   # only some cases
```

`--api gui` reads the `gui` block of `env.json`, `--api scale` reads the `scale` block.

Without a file, everything can come from the environment:

```bash
make run TS_URL=https://gui:443 TS_USER=admin TS_PASSWORD=... TS_FS=fs1 INSECURE=1
```

## Make targets

| Target | Needs a GUI | What it does |
| --- | --- | --- |
| `make build` | no | `go build ./...` and produces `bin/csi-api-suite` |
| `make vet` | no | `go vet ./...` |
| `make test` | no | unit tests (no network) |
| `make run` | yes | runs the suite. `CONFIG=file.json` picks another input file; `RUN_ARGS='--filter ^fileset'` passes flags |
| `make list-cases` | no | prints every case ID |
| `make cleanup-stale` | yes | deletes leftover `csits-*` filesets |
| `make check` | no | build + vet + test + manifest-check |

`make manifest-check` calls `tools/check-manifest.sh`, which does not exist yet, so `make manifest-check` and `make check` currently fail.
From the repository root the same targets are available as `make test-suite-<target>`.

## The input file: `env.json`

`env.example.json` lists **every** key. A key whose value is empty is ignored and its default applies.
Precedence: **flag > environment variable > file > default**. An unknown key is an error, so a typo cannot silently switch a setting off.

### Top level

| Key | Meaning | Empty means |
| --- | --- | --- |
| `api` | `gui` or `scale`, see the table at the top | `gui` |
| `filesystem` | Filesystem the suite runs against | required |
| `nodeclass` | Node class read by `nodeclass.get.ok` | `gatewayNodes` |
| `manifest` | Path to the contract file | `manifest/<api>-apis.yaml` |
| `filter` | Regular expression; only matching case IDs run | all cases |
| `case_timeout` | Time limit for one case, e.g. `90s`, `5m` | `5m` |
| `caps` | Extra capabilities to enable. None are currently in use | none |

### `gui`

| Key | Meaning | Empty means |
| --- | --- | --- |
| `url` | GUI address, e.g. `https://gui.example.com:443` | required |
| `user` | GUI user | required |
| `password` | GUI password | required |
| `insecure_skip_verify` | `true` skips TLS certificate checks (self-signed certificate) | `false` |

Environment: `TS_URL`, `TS_USER`, `TS_PASSWORD`, `TS_INSECURE=1`, `TS_FS`, `TS_NODECLASS`, `TS_CONFIG` (path of the input file).

### `scale`

Used with `--api scale`. Same keys as `gui`: `url` (the Scale REST API v3 address, port `46443`, for example `https://scale.example.com:46443`), `user`, `password` and `insecure_skip_verify`.

Environment: `TS_SCALE_URL`, `TS_SCALE_USER`, `TS_SCALE_PASSWORD`. `TS_INSECURE=1`, `TS_FS` and `TS_CONFIG` apply to both APIs.

### `output`

| Key | Meaning | Empty means |
| --- | --- | --- |
| `quiet` | `true` hides the per-request console log | `false` (every GUI call is logged) |
| `debug` | `true` also dumps the raw HTTP exchange; credentials are masked | `false` |
| `report_dir` | Directory for the timestamped JSON and HTML reports | `reports` |
| `no_report` | `true` writes no timestamped report | `false` |
| `record_responses` | `true` records the real GUI responses. **Default `false`**: recording is opt-in | `false` |
| `responses_dir` | Where recorded responses go once recording is on (`record_responses: true`) | `testdata/<api>-apis/responses` |
| `junit` | File for a JUnit XML summary | no file |
| `json` | File for a short JSON summary (no GUI responses) | no file |

On the command line, `--report-dir ""` switches the report off, and `--responses-dir DIR` switches response recording on for that run.

### `mount_test` (opt-in)

| Key | Meaning | Empty means |
| --- | --- | --- |
| `enabled` | `true` runs `filesystem.mount.ok` and `filesystem.unmount.ok` | `false` (skipped) |
| `node` | Node to mount and unmount on, named as the GUI names it (`adminNodeName`) | the cases skip |
| `filesystem` | Filesystem to mount and unmount | the top-level `filesystem` |

Environment: `TS_MOUNT_TEST=1`, `TS_MOUNT_NODE`, `TS_MOUNT_FS`. Flags: `--mount-test`, `--mount-node`.

### `cos` (opt-in, needs a real S3 endpoint)

| Key | Meaning | Empty means |
| --- | --- | --- |
| `enabled` | `true` runs the AFM/COS cases | `false` (skipped) |
| `endpoint` | S3 endpoint URL, e.g. `https://s3.example.com:443` | required once enabled |
| `bucket` | Existing bucket | required once enabled |
| `access_key` / `secret_key` | Bucket keys | required once enabled |
| `gateway_node` | AFM gateway node for the export map | first node the GUI reports with a gateway role |
| `mode` | AFM mode of the cache fileset | `ro` |

Environment: `TS_COS_TEST=1`, `TS_COS_ACCESS_KEY`, `TS_COS_SECRET_KEY` (use these to keep the keys out of the file). Flag: `--cos-test`.

## Command-line flags

```text
--config FILE            input file (default: TS_CONFIG, else ./env.json if it exists)
--api gui|scale          REST API under test (default gui)
--confirm                after the settings list, ask "proceed? [y/N]" before running
--filesystem NAME        filesystem under test
--filter REGEXP          only run case IDs that match
--list-cases             print case IDs and exit (no GUI needed)
--cleanup-stale          delete leftover csits-* filesets and exit
--caps a,b               extra capabilities (none currently in use)
--mount-test             run filesystem.mount/unmount      --mount-node NODE
--cos-test               run the AFM/COS cases
--insecure-skip-verify   skip TLS verification
--quiet / --debug        less / more console output
--report-dir DIR         timestamped reports (default reports; "" = off)
--responses-dir DIR      record real GUI responses into DIR (off unless record_responses is true or this is given)
--junit FILE / --json FILE
--manifest FILE / --nodeclass NAME / --case-timeout 5m
```

Exit code: `0` all cases passed or skipped, `1` at least one failed, `2` bad usage or configuration.
Credentials are never taken from flags, so they do not show in process listings.

## Settings shown at the start

Before the first request the suite prints every setting it will use and where each value came from, so a wrong
default or a stale `env.json` is visible before anything runs:

```text
Settings for this run (input file: env.json)
  api                gui                                              [file]
  filesystem         fs9                                              [flag]
  nodeclass          gatewayNodes                                     [default]
  manifest           manifest/gui-apis.yaml                           [default]
  responses dir      off                                              [file (record_responses=false)]
  ...
```

The source is `flag`, `env TS_<NAME>`, `file` or `default`. Passwords and keys show only as `set (hidden)`.
The list appears even with `--quiet` and is not printed by `--list-cases`.

The suite then carries on by itself. Add `--confirm` to stop and ask first:

```text
Proceed with these settings? [y/N]
```

Only `y` or `yes` continues; anything else, including Enter, exits with code 1 before any request is sent.
`--confirm` needs a terminal on stdin, so it fails fast (exit 2) in CI or when input is piped instead of waiting forever.

## What runs by default

| Group | Default | Why |
| --- | --- | --- |
| Read-only cases (cluster, config, info, nodes, filesystems, pools, filesets, quotas) | run | |
| `filesystem.set_policy.ok`, `filesystem.set_policy.restore` | run | install the CSI tier rule and the default rule on the filesystem under suite-owned partition names, read them back, then remove them (see below) |
| Fileset life cycle: create, update, link, unlink, quota, directory, symlink, snapshot, copy, delete | run | they create one `csits-<RunID>` fileset and delete it at the end |
| `cluster.get.unauthorized` (wrong password, 401), always listed and run **last** | run | the only wrong-password case; the others were removed because repeated bad logins can lock the GUI user |
| `filesystem.mount.ok`, `filesystem.unmount.ok` | **skip** | they change the mount state of a node. Enable with `mount_test` |
| AFM/COS cases (7) | **skip** | they need a real S3 endpoint. Enable with `cos` |
| `clone.prepare_target`, `clone.copy.*`, `cleanup.clone` | run, skip on a GUI without the `snapshotCloneCopy` route | clone a directory of the suite snapshot into a second fileset `csits-<RunID>-clone`, the one clone call the driver makes; the clone fileset is split off and deleted at the end |

The suite changes the cluster while it runs (fileset, directory, symlink, snapshot, quota). Everything it creates is named `csits-<RunID>...`
and is removed at the end, also after a failure. If a run is killed half-way, `make cleanup-stale` removes the leftover `csits-*` filesets.

## What runs for the Scale API (v3)

`--api scale` runs the cases in `internal/cases/scale_cases.go`, `scale_lifecycle_cases.go` and `scale_functions.go` against `manifest/scale-apis.yaml`. The manifest is endpoint based: each v3 call has its request fields, the response fields the driver reads, and its scenarios, including the error cases. The `apis:` section only maps the v2 fields to the v3 ones.

| Group | What is tested |
| --- | --- |
| Cluster and info | cluster id and name, time zone offset, version, copy (xcp) support, gateway nodes, node class, node health, operation polling (`/operations/{id}`, also a failed operation) |
| Filesystem and pools | list, get, find by uid, mount state, storage pools; a missing filesystem or pool |
| Fileset life cycle | one `csits-<RunID>-lc` fileset: create, get, update, quota set and read, snapshot create, get, list and delete, copy of a directory and of a snapshot path, unlink, link, delete (also delete while linked, which has to fail) |
| Dependent and AFM filesets | independent, dependent, AFM NFS and error scenarios of the create call |
| AFM / COS (needs `cos`) | export map, bucket keys, COS cache fileset and its state; then removed in reverse order |
| Functions with no v3 call | one `scaleapi-function.<name>` case each, listed last. **FAIL**: the driver needs it and v3 cannot do it (symlink create and delete, clone copy, policy partition check and set). **SKIP**: the driver does not need it (mount, unmount, refresh task, clone split, clone child) |

The 5 FAIL cases are expected for now, so a clean scale run exits with `1` until v3 offers an equivalent.
A unit test (`scale_coverage_test.go`) reads the connector interface of the driver and fails when a function is neither in the manifest nor in `scale_functions.go`.

Every v3 object is named `csits-<RunID>...` and is removed at the end, also after a failure.

## The policy case

`filesystem.set_policy.ok` does what the driver's `checkVolTierAndSetFilesystemPolicy` does, with the same requests:
`PUT /filesystems/{fs}/policies` for a tier rule (priority -5) and for the catch-all default rule (priority 5,
`SET POOL <first data tier>`). Both are read back and checked, then `filesystem.set_policy.restore` removes them with
`DELETE .../policies/partition/{name}`.

- The partitions are named `csits-<RunID>-tier` and `csits-<RunID>-default`, not the driver's `csi-T<tier>` and `csi-defaultRule`, so the case never overwrites or removes a partition the real driver installed, and it never needs to skip.
- Removing the last partition makes `mmchpolicy` leave `RULE 'default' SET POOL 'system'` as the filesystem policy. The REST API has no call that removes the base policy, so a comment-only policy is not restored.
- If the install fails half-way, or the run is interrupted, the partitions installed so far are removed before the case returns.
- If the removal itself fails, the case FAILS and names the partitions to delete by hand.

## Reports

At the end of every run, two files are written with the finish time in the name, as `DD-MM-YYYY-HH-MM-SS` in UTC (here 10 December 2026, 23:59:36):

```text
reports/csi-api-suite-10-12-2026-23-59-36.json
reports/csi-api-suite-10-12-2026-23-59-36.html
```

- **JSON**: run metadata (GUI, user, filesystem, GUI server version, times), totals, and for every case each GUI call with method, path, request body, HTTP code, **full response**, and duration.
- **HTML**: one self-contained page with the same content. Each case is a collapsible row; failed cases are open.
- Reports never overwrite each other. `reports/` is git-ignored.
- GUI passwords are never recorded. `accessKey` and `secretKey` values are masked in the console, the reports and the recorded responses.

The time in the name is UTC, so it can differ from your local clock, and the day comes first, so sort by modification date rather than by name.

Console output uses `=== RUN`, `--- PASS | FAIL | SKIP`, and a one-line total.

## Recorded GUI responses

Recording is **off by default** (`output.record_responses` is `false`). Turn it on with `"record_responses": true` in `env.json`, or `--responses-dir DIR` for one run.
The first real GUI response of each scenario is then saved to `testdata/gui-apis/responses/<endpoint>.<scenario>.<http>.json`.
An existing file is **never overwritten**, so the recorded responses stay a baseline for later GUI versions. To record one again, delete the file.
Responses are saved even when the check of that response fails.

## How a case works

1. The case sends the request to the live GUI. Async calls (HTTP 201/202) are followed through `GET /jobs/{id}?fields=:all:` until the job is no longer `RUNNING`, the same way the driver does.
2. The response is matched to a scenario of the endpoint in `manifest/gui-apis.yaml` (`ok`, `not_found`, `job_completed`, ...).
3. The checker asserts the HTTP code, then each field the driver reads: that it is present when `required`, and that its type is the one the driver expects.
   Fields the driver does not read are not checked, and neither are unknown extra keys.

### The manifest

`manifest/<api>-apis.yaml` is the contract (`gui-apis.yaml` for the GUI v2 API, `scale-apis.yaml` for the Scale v3 API; same format). For each REST call the driver makes it lists the request fields, the response fields the driver reads
(`required: true` = the GUI must return it), the driver functions that use it (`csi_functions`), and the scenarios.
The header of the file explains every convention. To add a field the driver now reads, add it to `response_fields` of that endpoint.

## Layout

```text
cmd/csi-api-suite/        command line entry point
internal/config/          env.json loading and flag/env/file/default merging
internal/runner/          case runner, console, JSON/JUnit/HTML reports
internal/gui/             GUI REST client, job polling, secret masking
internal/check/           response checker (types, required fields, scenarios)
internal/manifest/        manifest loader
internal/cases/           the cases: read-only, fileset life cycle, mount, COS, clean-up
manifest/<api>-apis.yaml   the contract, one per API
testdata/<api>-apis/responses/  recorded real responses (one directory per API)
tools/                    curl helpers to capture a GUI response by hand
```

## Known issues and gaps

- **`tools/check-manifest.sh` does not exist**, so `make manifest-check` and `make check` fail. The drift check between driver code and manifest is not done.
- **F5**: the route the driver calls for `filesystem.policy_partition.get` (`/filesystems/{fs}/partition/{name}`) is not served by the GUI (HTTP 404); the GUI serves `/policies/partition/{name}`.
  The case passes while the GUI keeps answering 404 and fails if that changes.
- The unknown-field filter on `GET /filesets` returns HTTP 200 with an empty list, unlike `/filesystems` and `/quotas`, which return 400. The manifest records the observed behaviour.
- The GUI AFM/COS cases were built from the driver code and have not been run against a real object store. The Scale (v3) AFM/COS cases have been run against a live cluster with an S3 endpoint.
- **Scale API (v3) gaps** (the driver needs these, v3 cannot do them): symlink create and delete, clone copy (`xcp:enable` has no clone flag, so a copy from a snapshot path is a full copy), and the policy partition check and set (v3 replaces the whole policy). They show as FAIL in every scale run.
- v3 `GET /filesystems/{fs}` has no local/remote `type` field; the driver reads it.
- v3 has no server side filter on fileset or quota lists (the quota filter also matches user and group entries); callers filter on the client. A v3 quota limit is plain bytes, a unit suffix is HTTP 400.
- The v3 COS cache fileset call fails with `verify_keys` and `tmpdir`, which the v2 call accepts; the suite leaves them out.
- `routes.served`, `cross_checks`, `info.paths` route checks and the `http.*` cases described in the manifest header are not implemented.

## Adding a case

Cases live in `internal/cases/`. The helpers in `helpers.go` cover the common shapes:

- `simple(endpointID, scenario, request)` sends one request and checks it against that scenario.
- `capture(...)` is the same and also stores values (for example the filesystem UUID) for later cases.
- `asyncCase(endpointID, acceptScenario, jobScenario, request)` sends an async request, waits for the job and checks both responses.
- `when(case, condition)` skips the case unless the condition holds; `runner.Skipf` skips from inside a case.

Add the scenario to the endpoint in the manifest, register the case in `All()`, and run `make test` and a live `make run`.

## Adding a case for the Scale API (v3)

1. Add the endpoint (method, path, `csi_functions`, `request_fields`, `response_fields`, `scenarios`) to `manifest/scale-apis.yaml`. A call that answers with an operation is `async: true`; a failed operation is HTTP 200 with `kind: async_failed` and `expect: {metadata.status: FAILED, error.httpcode: ..., error.status: ...}`.
2. Write the case in `internal/cases/scale_cases.go` or `scale_lifecycle_cases.go`. `simple` sends one request, `opCase` / `opStep` wait for the operation, `rawOp` is for set-up and clean-up without a check.
3. Add the call to `ScaleAll()` and run `make test` and `make run RUN_ARGS='--api scale'`. Recorded responses go to `testdata/scale-apis/responses/` when recording is on.

The client, the checker, the report writers and the recording code are shared with the GUI API.
