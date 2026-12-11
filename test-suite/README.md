# CSI REST API compatibility test suite

Runs against a **live IBM Storage Scale GUI** (REST API v2) and tells the GUI developers when a new GUI
version changes a response in a way that affects the CSI driver.

Only the response fields the CSI driver actually reads are checked. A failure names:

- the endpoint (`METHOD path`) and the scenario,
- the CSI driver functions that depend on it,
- the field, with the expected and the actual value.

```text
GET /cluster ok [CSI: GetClusterId, GetClusterSummary]: field "cluster.clusterSummary.clusterId": want boolean, got json.Number (16613779074409871016)
```

(That line was produced by deliberately declaring the wrong type for the field in a scratch copy of the manifest.)

There is no offline mode. The files in `testdata/gui-samples/` are recordings, not something the tests assert against.

## Quick start

```bash
cd test-suite
cp env.example.json env.json      # then fill in gui.url, gui.user, gui.password, filesystem
chmod 600 env.json                # it holds a password; it is git-ignored
make run
```

`make run` reads `./env.json`, runs every case that is on by default, and writes a timestamped report to `reports/`.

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
| `filesystem` | Filesystem the suite runs against | required |
| `nodeclass` | Node class read by `nodeclass.get.ok` | `gatewayNodes` |
| `manifest` | Path to the contract file | `manifest/endpoints.yaml` |
| `filter` | Regular expression; only matching case IDs run | all cases |
| `case_timeout` | Time limit for one case, e.g. `90s`, `5m` | `5m` |
| `caps` | Extra capabilities to enable. The only one in use is `"auth_negative"` | none |

### `gui`

| Key | Meaning | Empty means |
| --- | --- | --- |
| `url` | GUI address, e.g. `https://gui.example.com:443` | required |
| `user` | GUI user | required |
| `password` | GUI password | required |
| `insecure_skip_verify` | `true` skips TLS certificate checks (self-signed certificate) | `false` |

Environment: `TS_URL`, `TS_USER`, `TS_PASSWORD`, `TS_INSECURE=1`, `TS_FS`, `TS_NODECLASS`, `TS_CONFIG` (path of the input file).

### `output`

| Key | Meaning | Empty means |
| --- | --- | --- |
| `quiet` | `true` hides the per-request console log | `false` (every GUI call is logged) |
| `debug` | `true` also dumps the raw HTTP exchange; credentials are masked | `false` |
| `report_dir` | Directory for the timestamped JSON and HTML reports | `reports` |
| `no_report` | `true` writes no timestamped report | `false` |
| `no_samples` | `true` records no samples. **Default `true`**: recording is opt-in. Set `false` to record | `true` |
| `samples_dir` | Where samples go once recording is on (`no_samples: false`) | `testdata/gui-samples` |
| `junit` | File for a JUnit XML summary | no file |
| `json` | File for a short JSON summary (no GUI responses) | no file |

On the command line, `--report-dir ""` switches the report off, and `--samples-dir DIR` switches sample recording on for that run.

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
--filesystem NAME        filesystem under test
--filter REGEXP          only run case IDs that match
--list-cases             print case IDs and exit (no GUI needed)
--cleanup-stale          delete leftover csits-* filesets and exit
--caps a,b               extra capabilities (auth_negative)
--mount-test             run filesystem.mount/unmount      --mount-node NODE
--cos-test               run the AFM/COS cases
--insecure-skip-verify   skip TLS verification
--quiet / --debug        less / more console output
--report-dir DIR         timestamped reports (default reports; "" = off)
--samples-dir DIR        record GUI responses as samples into DIR (off unless no_samples is false or this is given)
--junit FILE / --json FILE
--manifest FILE / --nodeclass NAME / --case-timeout 5m
```

Exit code: `0` all cases passed or skipped, `1` at least one failed, `2` bad usage or configuration.
Credentials are never taken from flags, so they do not show in process listings.

## What runs by default

| Group | Default | Why |
| --- | --- | --- |
| Read-only cases (cluster, config, info, nodes, filesystems, pools, filesets, quotas) | run | |
| Fileset life cycle: create, update, link, unlink, quota, directory, symlink, snapshot, copy, delete | run | they create one `csits-<RunID>` fileset and delete it at the end |
| Wrong-password (401) cases, 23 of them, always listed and run **last** | **skip**, except `cluster.get.unauthorized` | repeated bad logins can lock the GUI user. Enable with `caps: ["auth_negative"]` or `--caps auth_negative`; `make run` never does |
| `filesystem.mount.ok`, `filesystem.unmount.ok` | **skip** | they change the mount state of a node. Enable with `mount_test` |
| AFM/COS cases (7) | **skip** | they need a real S3 endpoint. Enable with `cos` |
| `filesystem.set_policy.ok` | **skip** | skipped for now: it installs a placement-policy partition |
| `clone.copy.ok`, `clone.split.ok`, `clone.childs.ok` | **skip** | the clone fileset set-up is not built yet |

The suite changes the cluster while it runs (fileset, directory, symlink, snapshot, quota). Everything it creates is named `csits-<RunID>...`
and is removed at the end, also after a failure. If a run is killed half-way, `make cleanup-stale` removes the leftover `csits-*` filesets.

## Reports

At the end of every run, two files are written with the finish time in the name, as `DD-MM-YYYY-HH-MM-SS` in UTC (here 10 December 2026, 23:59:36):

```text
reports/csi-api-suite-10-12-2026-23-59-36.json
reports/csi-api-suite-10-12-2026-23-59-36.html
```

- **JSON**: run metadata (GUI, user, filesystem, GUI server version, times), totals, and for every case each GUI call with method, path, request body, HTTP code, **full response**, and duration.
- **HTML**: one self-contained page with the same content. Each case is a collapsible row; failed cases are open.
- Reports never overwrite each other. `reports/` is git-ignored.
- GUI passwords are never recorded. `accessKey` and `secretKey` values are masked in the console, the reports and the samples.

The time in the name is UTC, so it can differ from your local clock, and the day comes first, so sort by modification date rather than by name.

Console output uses `=== RUN`, `--- PASS | FAIL | SKIP`, and a one-line total.

## Recorded samples

Recording is **off by default** (`output.no_samples` is `true`). Turn it on with `"no_samples": false` in `env.json`, or `--samples-dir DIR` for one run.
The first real GUI response of each scenario is then saved to `testdata/gui-samples/<endpoint>.<scenario>.<http>.json`.
An existing file is **never overwritten**, so the samples stay a baseline for later GUI versions. To record one again, delete the file.
Samples are saved even when the check of that response fails.

## How a case works

1. The case sends the request to the live GUI. Async calls (HTTP 201/202) are followed through `GET /jobs/{id}?fields=:all:` until the job is no longer `RUNNING`, the same way the driver does.
2. The response is matched to a scenario of the endpoint in `manifest/endpoints.yaml` (`ok`, `not_found`, `job_completed`, ...).
3. The checker asserts the HTTP code, then each field the driver reads: that it is present when `required`, and that its type is the one the driver expects.
   Fields the driver does not read are not checked, and neither are unknown extra keys.

### The manifest

`manifest/endpoints.yaml` is the contract. For each REST call the driver makes it lists the request fields, the response fields the driver reads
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
manifest/endpoints.yaml   the contract
testdata/gui-samples/     recorded GUI responses
tools/                    curl helpers to capture a sample by hand
```

## Known issues and gaps

- **`tools/check-manifest.sh` does not exist**, so `make manifest-check` and `make check` fail. The drift check between driver code and manifest is not done.
- **F5**: the route the driver calls for `filesystem.policy_partition.get` (`/filesystems/{fs}/partition/{name}`) is not served by the GUI (HTTP 404); the GUI serves `/policies/partition/{name}`.
  The case passes while the GUI keeps answering 404 and fails if that changes.
- The unknown-field filter on `GET /filesets` returns HTTP 200 with an empty list, unlike `/filesystems` and `/quotas`, which return 400. The manifest records the observed behaviour.
- The AFM/COS cases were built from the driver code and have not been run against a real object store.
- `routes.served`, `cross_checks`, `info.paths` route checks and the `http.*` cases described in the manifest header are not implemented.

## Adding a case

Cases live in `internal/cases/`. The helpers in `helpers.go` cover the common shapes:

- `simple(endpointID, scenario, request)` sends one request and checks it against that scenario.
- `capture(...)` is the same and also stores values (for example the filesystem UUID) for later cases.
- `asyncCase(endpointID, acceptScenario, jobScenario, request)` sends an async request, waits for the job and checks both responses.
- `when(case, condition)` skips the case unless the condition holds; `runner.Skipf` skips from inside a case.

Add the scenario to the endpoint in the manifest, register the case in `All()`, and run `make test` and a live `make run`.
