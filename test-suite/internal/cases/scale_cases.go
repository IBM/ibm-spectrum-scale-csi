package cases

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/check"
	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/runner"
)

// The cases of the Scale REST API v3 (--api scale). Case ids are the endpoint ids of manifest/scale-apis.yaml
// plus the scenario: scaleapi-<N>.<M>.<scenario>, where api-N is a GUI v2 API and scaleapi-N.M one of the v3
// calls that replace it. Everything the cases create is named csits-<RunID>-... and removed again.

const csiFilesetComment = "Fileset created by IBM Container Storage Interface driver" // what the driver sends as comment

// ScaleAll returns every Scale REST API v3 case in execution order, wrong-password cases last.
func ScaleAll() []runner.Case {
	var cs []runner.Case
	cs = append(cs, scaleClusterCases()...)
	cs = append(cs, scaleFilesystemCases()...)
	cs = append(cs, scaleFilesetCases()...)
	cs = append(cs, scaleQuotaCases()...)
	cs = append(cs, scaleDirectoryCases()...)
	cs = append(cs, scaleAFMCases()...)
	cs = append(cs, scaleLifecycleCases()...)
	cs = append(cs, scaleCOSCases()...)
	cs = append(cs, api1Cases()...)
	cs = append(cs, scaleTeardown()...)
	return append(unauthorizedLast(cs), scaleFunctionCases()...)
}

func scaleClusterCases() []runner.Case {
	return []runner.Case{
		capture("scaleapi-cluster.1", "ok", get("/clusters"), func(e *runner.Env, b []byte) {
			if v, ok := val(b, "clusters[0].cluster_id"); ok {
				e.State["clusterId"] = fmt.Sprint(v)
			}
		}),
		simple("scaleapi-config.1", "ok", get("/nodes/status")),
		simple("scaleapi-info.1", "ok", get("/version")),
		simple("scaleapi-info.2", "ok", get("/xcp")),
		capture("scaleapi-nodes.1", "ok", get("/clusters"), func(e *runner.Env, b []byte) {
			root, err := check.Decode(b)
			if err != nil {
				return
			}
			nodes, st := check.Resolve(root, "clusters[0].nodes[]")
			if st != check.Found {
				return
			}
			for _, n := range nodes {
				m, ok := n.(map[string]any)
				if !ok {
					continue
				}
				if str(e, "firstNode") == "" {
					e.State["firstNode"] = fmt.Sprint(m["admin_node_name"]) // the node the health case asks about
				}
				desigs, _ := m["node_designations"].([]any)
				for _, d := range desigs {
					if fmt.Sprint(d) == "gateway" {
						if name := fmt.Sprint(m["admin_node_name"]); name != "" {
							e.State["gatewayNode"] = name
							e.Logf("found gateway node: %s", name)
							return
						}
					}
				}
			}
		}),
		simple("scaleapi-nodeclass.1", "ok", getf(func(e *runner.Env) string {
			nc := e.NodeClass
			if nc == "" || nc == "gatewayNodes" {
				nc = "all"
			}
			return "/nodeclasses/" + url.PathEscape(nc)
		})),
		simple("scaleapi-nodeclass.1", "not_found", getf(func(e *runner.Env) string { return "/nodeclasses/" + nosuch(e) })),
		simple("scaleapi-node-health.1", "ok", getf(func(e *runner.Env) string {
			return "/health/node?node_name=" + url.QueryEscape(str(e, "firstNode"))
		})),
	}
}

func scaleFilesystemCases() []runner.Case {
	return []runner.Case{
		simple("scaleapi-fs.1", "ok", get("/filesystems")),
		simple("scaleapi-fs.2", "ok", getf(func(e *runner.Env) string { return fsBase(e) })),
		simple("scaleapi-fs.2", "not_found", get("/filesystems/csits-nosuch")),
		simple("scaleapi-fs.3", "match", get("/filesystems")),
		simple("scaleapi-fs.7", "ok", getf(func(e *runner.Env) string { return fsBase(e) + ":mount" })),
		simple("scaleapi-fs.7", "not_found", get("/filesystems/csits-nosuch:mount")),
		simple("scaleapi-pool.1", "ok", getf(func(e *runner.Env) string { return fsBase(e) + "/storagepools" })),
		simple("scaleapi-pool.2", "ok", getf(func(e *runner.Env) string { return fsBase(e) + "/storagepools/system" })),
		simple("scaleapi-pool.1", "fs_not_found", get("/filesystems/csits-nosuch/storagepools")),
		simple("scaleapi-pool.2", "not_found", getf(func(e *runner.Env) string { return fsBase(e) + "/storagepools/" + nosuch(e) })),
	}
}

func scaleFilesetCases() []runner.Case {
	return []runner.Case{
		simple("scaleapi-fset.4", "ok", getf(func(e *runner.Env) string { return fsBase(e) + "/filesets" })),
	}
}

func scaleQuotaCases() []runner.Case {
	return []runner.Case{
		simple("scaleapi-quota.2", "ok", getf(func(e *runner.Env) string { return fsBase(e) + "/quotas" })),
	}
}

func scaleDirectoryCases() []runner.Case {
	dirName := func(e *runner.Env) string { return enc("/csits-" + e.RunID + "-testdir") }
	return []runner.Case{
		simple("scaleapi-dir.1", "ok", getf(func(e *runner.Env) string { return fsBase(e) + "/directory/%2F/stat" })),
		simple("scaleapi-dir.2", "ok", getf(func(e *runner.Env) string { return fsBase(e) + "/directory/%2F" })),
		simple("scaleapi-dir.3", "ok", mk("POST", func(e *runner.Env) (string, any, error) {
			return fsBase(e) + "/directory/" + dirName(e), map[string]any{"uid": 0, "gid": 0, "permissions": uint32(0770)}, nil
		})),
		simple("scaleapi-dir.4", "ok", mk("DELETE", func(e *runner.Env) (string, any, error) {
			return fsBase(e) + "/directory/" + dirName(e), nil, nil
		})),
	}
}

func scaleAFMCases() []runner.Case {
	return []runner.Case{
		simple("scaleapi-afm.3", "not_afm", getf(func(e *runner.Env) string { return fsetPath(e, "root") + "/afm/state" })),
	}
}

func sName(e *runner.Env, tag string) string { return "csits-" + e.RunID + "-" + tag }

// scaleMount returns the mount point of the filesystem under test, read once from GET /filesystems/{fs}.
func scaleMount(ctx context.Context, e *runner.Env) (string, error) {
	if m := str(e, "s.mount"); m != "" {
		return m, nil
	}
	code, body, err := e.Client.Do(ctx, http.MethodGet, fsBase(e), nil)
	if err != nil {
		return "", err
	}
	m, ok := val(body, "default_mount_point")
	if code != http.StatusOK || !ok || fmt.Sprint(m) == "" {
		return "", fmt.Errorf("GET %s: HTTP %d, no default_mount_point in %s", fsBase(e), code, body)
	}
	e.State["s.mount"] = strings.TrimRight(fmt.Sprint(m), "/")
	return str(e, "s.mount"), nil
}

// track remembers an object the teardown has to remove (once; the teardown removes the last one first).
func track(e *runner.Env, name string) {
	names, _ := e.State["s.created"].([]string)
	for _, n := range names {
		if n == name {
			return
		}
	}
	e.State["s.created"] = append(names, name)
}

// createFilesetV3 is one POST /filesystems/{fs}/filesets. It sends {name: csits-<RunID>-<tag>, comment} plus
// whatever build adds (build may replace name). tracked says that the call may leave a fileset behind.
type createFilesetV3 struct {
	scenario string
	tag      string
	tracked  bool
	build    func(ctx context.Context, e *runner.Env, mount string) (map[string]any, error)
	after    func(e *runner.Env, name string, body []byte)
	badAuth  bool
	fsPath   string // replaces the filesystem path, for the unknown filesystem case
}

func (k createFilesetV3) run() runner.Case {
	return c("scaleapi-1.1."+k.scenario, func(ctx context.Context, e *runner.Env) error {
		mount, err := scaleMount(ctx, e)
		if err != nil {
			return err
		}
		name := sName(e, k.tag)
		b := map[string]any{"name": name, "comment": csiFilesetComment}
		if k.build != nil {
			extra, err := k.build(ctx, e, mount)
			if err != nil {
				return err
			}
			for key, v := range extra {
				b[key] = v
			}
		}
		if k.tracked {
			track(e, name)
		}
		path := fsBase(e) + "/filesets"
		if k.fsPath != "" {
			path = k.fsPath
		}
		body, err := opStep(ctx, e, "scaleapi-1.1", k.scenario, req{method: "POST", path: path, body: b, badAuth: k.badAuth})
		if err == nil && k.after != nil {
			k.after(e, name, body)
		}
		return err
	})
}

// api1Cases covers api-1 (v2 fileset.create): create the fileset in v3 and read back what v2 verified.
func api1Cases() []runner.Case {
	needInd := func(e *runner.Env) (string, error) { return need(e, "a1.ind") }
	return []runner.Case{
		createFilesetV3{scenario: "ok_independent", tag: "a1-ind", tracked: true,
			build: func(_ context.Context, e *runner.Env, mount string) (map[string]any, error) {
				return map[string]any{"inode_space_designation": "new", "max_inodes": "100000", "alloc_inodes": "1024",
					"path": mount + "/" + sName(e, "a1-ind"), "uid": 1000, "gid": 2000, "permissions": "750"}, nil
			},
			after: func(e *runner.Env, name string, body []byte) {
				e.State["a1.ind"] = name
				if v, ok := val(body, "name"); ok {
					e.State["a1.op"] = fmt.Sprint(v)
				}
			}}.run(),

		simple("scaleapi-1.2", "ok_done", mk("GET", func(e *runner.Env) (string, any, error) {
			op, err := need(e, "a1.op")
			return "/operations/" + url.QueryEscape(op), nil, err
		})),
		simple("scaleapi-job.1", "ok", mk("GET", func(e *runner.Env) (string, any, error) {
			op, err := need(e, "a1.op")
			return "/operations/" + url.QueryEscape(op), nil, err
		})),
		simple("scaleapi-1.3", "ok", mk("GET", func(e *runner.Env) (string, any, error) {
			n, err := needInd(e)
			return fsetPath(e, n) + "?view=FULL", nil, err
		})),
		simple("scaleapi-1.4", "ok", mk("GET", func(e *runner.Env) (string, any, error) {
			n, err := needInd(e)
			return fsBase(e) + "/directory/" + enc("/"+n) + "/stat", nil, err
		})),

		createFilesetV3{scenario: "ok_dependent_root", tag: "a1-dr", tracked: true,
			build: func(_ context.Context, e *runner.Env, mount string) (map[string]any, error) {
				return map[string]any{"inode_space_designation": "root", "path": mount + "/" + sName(e, "a1-dr")}, nil
			}}.run(),
		createFilesetV3{scenario: "ok_dependent_parent", tag: "a1-dp", tracked: true,
			build: func(_ context.Context, e *runner.Env, mount string) (map[string]any, error) {
				p, err := needInd(e)
				return map[string]any{"inode_space_designation": p, "path": mount + "/" + p + "/" + sName(e, "a1-dp")}, err
			}}.run(),
		a1AFMCase(),

		createFilesetV3{scenario: "duplicate", tag: "a1-ind",
			build: func(_ context.Context, e *runner.Env, _ string) (map[string]any, error) {
				_, err := needInd(e)
				return map[string]any{"inode_space_designation": "new"}, err
			},
			after: func(e *runner.Env, _ string, body []byte) {
				if v, ok := val(body, "name"); ok {
					e.State["a1.failop"] = fmt.Sprint(v) // a failed operation, polled again by scaleapi-job.1.failed
				}
			}}.run(),
		simple("scaleapi-job.1", "failed", mk("GET", func(e *runner.Env) (string, any, error) {
			op, err := need(e, "a1.failop")
			return "/operations/" + url.QueryEscape(op), nil, err
		})),

		createFilesetV3{scenario: "bad_parent", tag: "a1-bp", tracked: true,
			build: func(_ context.Context, e *runner.Env, _ string) (map[string]any, error) {
				return map[string]any{"inode_space_designation": nosuch(e)}, nil
			}}.run(),
		createFilesetV3{scenario: "parent_dir_missing", tag: "a1-pd", tracked: true,
			build: func(_ context.Context, e *runner.Env, mount string) (map[string]any, error) {
				return map[string]any{"inode_space_designation": "new", "path": mount + "/" + nosuch(e) + "/" + sName(e, "a1-pd")}, nil
			}}.run(),
		// The create fails but the fileset stays behind, UNLINKED; it is tracked so the teardown removes it.
		createFilesetV3{scenario: "dependent_outside_parent", tag: "a1-dop", tracked: true,
			build: func(_ context.Context, e *runner.Env, mount string) (map[string]any, error) {
				p, err := needInd(e)
				return map[string]any{"inode_space_designation": p, "path": mount + "/" + sName(e, "a1-dop")}, err
			}}.run(),
		createFilesetV3{scenario: "permissions_without_path", tag: "a1-pp", tracked: true,
			build: func(_ context.Context, _ *runner.Env, _ string) (map[string]any, error) {
				return map[string]any{"inode_space_designation": "new", "permissions": "750"}, nil // permissions need path
			}}.run(),
		createFilesetV3{scenario: "bad_name", tag: "a1-bn",
			build: func(_ context.Context, e *runner.Env, _ string) (map[string]any, error) {
				return map[string]any{"name": "csits bad name!", "inode_space_designation": "new"}, nil
			}}.run(),
		createFilesetV3{scenario: "fs_not_found", tag: "a1-nf", fsPath: "/filesystems/csits-nosuch/filesets",
			build: func(_ context.Context, e *runner.Env, _ string) (map[string]any, error) {
				return map[string]any{"inode_space_designation": "new"}, nil
			}}.run(),
		createFilesetV3{scenario: "unknown_field", tag: "a1-uf",
			build: func(_ context.Context, e *runner.Env, _ string) (map[string]any, error) {
				return map[string]any{"inode_space_designation": "new", "owner": "1000:2000"}, nil // owner is the v2 field name
			}}.run(),

		simple("scaleapi-1.2", "bad_name", get("/operations/bm9zdWNo")),
		simple("scaleapi-1.3", "not_found", getf(func(e *runner.Env) string { return fsetPath(e, nosuch(e)) + "?view=FULL" })),
		simple("scaleapi-1.3", "fs_not_found", get("/filesystems/csits-nosuch/filesets/root?view=FULL")),
		simple("scaleapi-1.4", "not_found", getf(func(e *runner.Env) string { return fsBase(e) + "/directory/" + enc("/"+nosuch(e)) + "/stat" })),
	}
}

// a1AFMCase creates an AFM read-only fileset whose target is an NFS export map, the way the driver creates a
// cache fileset. It needs the opt-in COS settings only for a gateway node and a host name for the export map.
func a1AFMCase() runner.Case {
	return c("scaleapi-1.1.ok_afm_nfs", func(ctx context.Context, e *runner.Env) error {
		if why := cosReady(e); why != "" {
			return runner.Skipf("%s", why)
		}
		ind, err := need(e, "a1.ind")
		if err != nil {
			return err
		}
		mount, err := scaleMount(ctx, e)
		if err != nil {
			return err
		}
		u, err := cosEndpoint(e)
		if err != nil {
			return err
		}
		m := sName(e, "a1-map")
		e.State["s.map"] = m // removed by the teardown
		code, b, err := rawOp(ctx, e, http.MethodPost, "/afmmappings",
			map[string]any{"config": map[string]any{"name": m, "export_map": []string{u.Hostname() + "/" + cosGateway(e)}}})
		if err != nil || code != http.StatusOK {
			return fmt.Errorf("POST /afmmappings: HTTP %d %s %v", code, b, err)
		}
		name := sName(e, "a1-afm")
		track(e, name)
		_, err = opStep(ctx, e, "scaleapi-1.1", "ok_afm_nfs", req{method: "POST", path: fsBase(e) + "/filesets", body: map[string]any{
			"name": name, "comment": csiFilesetComment, "inode_space_designation": "new", "path": mount + "/" + name,
			"afm_parameters": map[string]any{"afmMode": "ro", "afmTarget": "nfs://" + m + mount + "/" + ind},
		}})
		return err
	})
}

// opError returns the failure of an operation body: "" when it is not FAILED, else its error.status.
func opError(body []byte) string {
	if st, _ := val(body, "metadata.status"); st != "FAILED" {
		return ""
	}
	if s, ok := val(body, "error.status"); ok {
		return fmt.Sprint(s)
	}
	return "FAILED"
}

// scaleTeardown removes everything the cases created, newest first, then proves nothing is left.
func scaleTeardown() []runner.Case {
	return []runner.Case{
		c("scaleapi-cleanup.filesets", func(ctx context.Context, e *runner.Env) error {
			names, _ := e.State["s.created"].([]string)
			var left []string
			if on, _ := e.State["lc.snap"].(bool); on { // a snapshot blocks the delete of its fileset
				_, _, _ = rawOp(ctx, e, http.MethodDelete, fsetPath(e, str(e, "lc"))+"/snapshots/"+lcSnap, nil)
			}
			for i := len(names) - 1; i >= 0; i-- {
				p := fsetPath(e, names[i])
				// A fileset must be unlinked before it is deleted; the unlink fails when it already is, or is gone.
				_, _, _ = rawOp(ctx, e, http.MethodPost, p+":unlink", map[string]any{"force": true})
				code, b, err := rawOp(ctx, e, http.MethodDelete, p, nil)
				if st := opError(b); err != nil || code != http.StatusOK || (st != "" && st != "NOT_FOUND") {
					left = append(left, fmt.Sprintf("%s (HTTP %d, %s, %v)", names[i], code, st, err))
				}
			}
			if on, _ := e.State["cos.keys"].(bool); on { // the COS cases did not get to remove them
				if code, b, err := rawOp(ctx, e, http.MethodDelete, "/buckets/"+url.PathEscape(e.COS.Bucket)+"/afmcos/delcoskeys?bucket_exportmap="+url.QueryEscape(str(e, "cos.map")), nil); err != nil || code >= 300 {
					left = append(left, fmt.Sprintf("bucket keys (HTTP %d %s %v)", code, b, err))
				}
			}
			if m := str(e, "cos.map"); m != "" {
				if code, b, err := rawOp(ctx, e, http.MethodDelete, "/afmmappings/"+url.PathEscape(m), nil); err != nil || code >= 300 {
					left = append(left, fmt.Sprintf("export map %s (HTTP %d %s %v)", m, code, b, err))
				}
			}
			if m := str(e, "s.map"); m != "" {
				if code, b, err := rawOp(ctx, e, http.MethodDelete, "/afmmappings/"+url.PathEscape(m), nil); err != nil || code >= 300 {
					left = append(left, fmt.Sprintf("export map %s (HTTP %d %s %v)", m, code, b, err))
				}
			}
			if len(left) > 0 {
				return fmt.Errorf("could not remove: %s", strings.Join(left, "; "))
			}
			return nil
		}),
		c("scaleapi-cleanup.verify", func(ctx context.Context, e *runner.Env) error {
			code, b, err := rawOp(ctx, e, http.MethodGet, fsBase(e)+"/filesets", nil)
			if err != nil || code != http.StatusOK {
				return fmt.Errorf("GET %s/filesets: HTTP %d %s %v", fsBase(e), code, b, err)
			}
			root, err := check.Decode(b)
			if err != nil {
				return err
			}
			var left []string
			names, _ := check.Resolve(root, "response.filesets[].name")
			for _, n := range names {
				if strings.HasPrefix(fmt.Sprint(n), "csits-"+e.RunID) {
					left = append(left, fmt.Sprint(n))
				}
			}
			if len(left) > 0 {
				return fmt.Errorf("filesets left on %s: %s", e.FS, strings.Join(left, ", "))
			}
			return nil
		}),
	}
}
