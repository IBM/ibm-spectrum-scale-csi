package cases

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/runner"
)

// Scale REST API v3 cases that follow one fileset through its life, the way the driver treats a volume:
// create it, change it, set a quota, snapshot it, copy from it and from the snapshot, unlink it, delete it.
// The fileset is csits-<RunID>-lc and is removed again (also after a failure, by the teardown).

const (
	lcSnap    = "csits-snap" // the snapshot of the lifecycle fileset; the fileset is unique per run, so the name can be fixed
	lcComment = "csits-updated"
	lcHard    = "2147483648" // 2 GiB, in bytes: v3 takes plain integer bytes
	lcSoft    = "1073741824" // 1 GiB
)

func lcName(e *runner.Env) string { return sName(e, "lc") }

// opCase is one call of an endpoint that answers with a long-running operation: id = endpoint.scenario.
func opCase(endpointID, scenario string, mkr mkReq) runner.Case {
	return c(endpointID+"."+scenario, func(ctx context.Context, e *runner.Env) error {
		r, err := mkr(e)
		if err != nil {
			return err
		}
		_, err = opStep(ctx, e, endpointID, scenario, r)
		return err
	})
}

// lcReq builds a request on the lifecycle fileset; the case is skipped when prepare did not create it.
func lcReq(method string, f func(e *runner.Env, fset string) (string, any)) mkReq {
	return mk(method, func(e *runner.Env) (string, any, error) {
		n, err := need(e, "lc")
		if err != nil {
			return "", nil, err
		}
		p, b := f(e, n)
		return p, b, nil
	})
}

func lcGet(suffix string) mkReq {
	return lcReq("GET", func(e *runner.Env, n string) (string, any) { return fsetPath(e, n) + suffix, nil })
}

func quotaBody(name, hard, soft string) map[string]any {
	return map[string]any{"type": "QUOTA_TYPE_FILESET", "name": name, "block_hard_limit_bytes": hard, "block_soft_limit_bytes": soft}
}

func scaleLifecycleCases() []runner.Case {
	mountOf := func(e *runner.Env) string { return str(e, "s.mount") } // read by prepare
	copyReq := func(body func(e *runner.Env, n string) map[string]any) mkReq {
		return lcReq("PATCH", func(e *runner.Env, n string) (string, any) { return "/xcp:enable", body(e, n) })
	}
	return []runner.Case{
		c("scaleapi-lifecycle.prepare", func(ctx context.Context, e *runner.Env) error {
			mount, err := scaleMount(ctx, e)
			if err != nil {
				return err
			}
			name := lcName(e)
			track(e, name)
			code, b, err := rawOp(ctx, e, http.MethodPost, fsBase(e)+"/filesets", map[string]any{
				"name": name, "comment": csiFilesetComment, "inode_space_designation": "new",
				"max_inodes": "100000", "alloc_inodes": "1024", "path": mount + "/" + name})
			if st := opError(b); err != nil || code != http.StatusOK || st != "" {
				return fmt.Errorf("create %s: HTTP %d %s %s %v", name, code, st, b, err)
			}
			e.State["lc"] = name
			for _, d := range []string{"src", "dst1", "dst2"} { // a copy needs its target directory to exist
				code, b, err := rawOp(ctx, e, http.MethodPost, fsBase(e)+"/directory/"+enc(name+"/"+d),
					map[string]any{"uid": 0, "gid": 0, "permissions": uint32(0750)})
				if err != nil || code >= 300 {
					return fmt.Errorf("create directory %s/%s: HTTP %d %s %v", name, d, code, b, err)
				}
			}
			return nil
		}),

		// --- fileset: get, update ---
		simple("scaleapi-fset.1", "ok", lcGet("?view=LONG")),
		opCase("scaleapi-fset.2", "ok", lcReq("PATCH", func(e *runner.Env, n string) (string, any) {
			return fsetPath(e, n), map[string]any{"comment": lcComment, "max_inodes": "200000"}
		})),
		simple("scaleapi-fset.1", "updated", lcGet("?view=LONG")),
		opCase("scaleapi-fset.2", "not_found", mk("PATCH", func(e *runner.Env) (string, any, error) {
			return fsetPath(e, nosuch(e)), map[string]any{"comment": "x"}, nil
		})),

		// --- quota: read before, set, read after, and the refused requests ---
		simple("scaleapi-quota.3", "initial", lcReq("GET", func(e *runner.Env, n string) (string, any) {
			return fsBase(e) + "/quotas?filter=" + url.QueryEscape("name="+n), nil
		})),
		opCase("scaleapi-quota.1", "ok", lcReq("PUT", func(e *runner.Env, n string) (string, any) {
			return fsBase(e) + "/quotas", quotaBody(n, lcHard, lcSoft)
		})),
		simple("scaleapi-quota.3", "after_set", lcReq("GET", func(e *runner.Env, n string) (string, any) {
			return fsBase(e) + "/quotas?filter=" + url.QueryEscape("name="+n), nil
		})),
		opCase("scaleapi-quota.1", "fileset_not_found", mk("PUT", func(e *runner.Env) (string, any, error) {
			return fsBase(e) + "/quotas", quotaBody(nosuch(e), lcHard, lcSoft), nil
		})),
		opCase("scaleapi-quota.1", "soft_above_hard", lcReq("PUT", func(e *runner.Env, n string) (string, any) {
			return fsBase(e) + "/quotas", quotaBody(n, lcSoft, lcHard)
		})),
		opCase("scaleapi-quota.1", "unit_suffix", lcReq("PUT", func(e *runner.Env, n string) (string, any) {
			return fsBase(e) + "/quotas", quotaBody(n, "2G", "1G")
		})),

		// --- snapshot: create, get, list ---
		c("scaleapi-snap.4.ok", func(ctx context.Context, e *runner.Env) error {
			n, err := need(e, "lc")
			if err != nil {
				return err
			}
			e.State["lc.snap"] = true // the teardown removes it if a later case does not
			_, err = opStep(ctx, e, "scaleapi-snap.4", "ok", req{method: "POST", path: fsetPath(e, n) + "/snapshots", body: map[string]any{"name": lcSnap}})
			return err
		}),
		simple("scaleapi-snap.2", "ok", lcGet("/snapshots/"+lcSnap)),
		simple("scaleapi-snap.1", "ok", lcGet("/snapshots")),

		// --- copy and clone: a directory, and a snapshot path (v3 has no clone flag, so that is a full copy) ---
		opCase("scaleapi-copy.1", "ok_dir", copyReq(func(e *runner.Env, n string) map[string]any {
			return map[string]any{"source": mountOf(e) + "/" + n + "/src", "target": mountOf(e) + "/" + n + "/dst1"}
		})),
		opCase("scaleapi-copy.1", "ok_snapshot", copyReq(func(e *runner.Env, n string) map[string]any {
			return map[string]any{"source": "src", "snapshot_device": e.FS, "snapshot_fileset_name": n, "snapshot_name": lcSnap,
				"target": mountOf(e) + "/" + n + "/dst2"}
		})),
		opCase("scaleapi-copy.1", "source_missing", copyReq(func(e *runner.Env, n string) map[string]any {
			return map[string]any{"source": mountOf(e) + "/" + n + "/nosuch", "target": mountOf(e) + "/" + n + "/dst1"}
		})),
		opCase("scaleapi-copy.1", "target_missing", copyReq(func(e *runner.Env, n string) map[string]any {
			return map[string]any{"source": mountOf(e) + "/" + n + "/src", "target": mountOf(e) + "/" + n + "/nosuch"}
		})),
		opCase("scaleapi-copy.1", "unknown_field", copyReq(func(e *runner.Env, n string) map[string]any {
			return map[string]any{"source": mountOf(e) + "/" + n + "/src", "targetPath": mountOf(e) + "/" + n + "/dst1"} // v2 name
		})),

		// --- snapshot delete ---
		c("scaleapi-snap.3.ok", func(ctx context.Context, e *runner.Env) error {
			n, err := need(e, "lc")
			if err != nil {
				return err
			}
			if _, err = opStep(ctx, e, "scaleapi-snap.3", "ok", req{method: "DELETE", path: fsetPath(e, n) + "/snapshots/" + lcSnap}); err == nil {
				e.State["lc.snap"] = false
			}
			return err
		}),
		simple("scaleapi-snap.2", "not_found", lcGet("/snapshots/"+lcSnap)),

		// --- unlink, link, delete: a linked fileset cannot be deleted ---
		opCase("scaleapi-fset.3", "linked", lcReq("DELETE", func(e *runner.Env, n string) (string, any) {
			return fsetPath(e, n) + "?force=true", nil
		})),
		opCase("scaleapi-fset.6", "ok", lcReq("POST", func(e *runner.Env, n string) (string, any) {
			return fsetPath(e, n) + ":unlink", map[string]any{}
		})),
		simple("scaleapi-fset.1", "unlinked", lcGet("?view=LONG")),
		opCase("scaleapi-fset.5", "ok", lcReq("POST", func(e *runner.Env, n string) (string, any) {
			return fsetPath(e, n) + ":link", map[string]any{"junction_path": mountOf(e) + "/" + n}
		})),
		opCase("scaleapi-fset.5", "not_found", mk("POST", func(e *runner.Env) (string, any, error) {
			return fsetPath(e, nosuch(e)) + ":link", map[string]any{"junction_path": mountOf(e) + "/" + nosuch(e)}, nil
		})),
		opCase("scaleapi-fset.6", "force", lcReq("POST", func(e *runner.Env, n string) (string, any) {
			return fsetPath(e, n) + ":unlink", map[string]any{"force": true}
		})),
		opCase("scaleapi-fset.3", "ok", lcReq("DELETE", func(e *runner.Env, n string) (string, any) {
			return fsetPath(e, n) + "?force=true", nil
		})),
		simple("scaleapi-fset.1", "not_found", lcGet("?view=LONG")),
		opCase("scaleapi-fset.3", "not_found", lcReq("DELETE", func(e *runner.Env, n string) (string, any) {
			return fsetPath(e, n) + "?force=true", nil
		})),
		opCase("scaleapi-fset.6", "not_found", mk("POST", func(e *runner.Env) (string, any, error) {
			return fsetPath(e, nosuch(e)) + ":unlink", map[string]any{}, nil
		})),
	}
}

// scaleCOSCases follow the driver's order for a COS cache fileset: export map, bucket keys, cache fileset;
// then they undo it in reverse. They need the opt-in cos settings of the input file and skip without them.
func scaleCOSCases() []runner.Case {
	mapName := func(e *runner.Env) string { return sName(e, "cos-map") }
	fset := func(e *runner.Env) string { return sName(e, "cos") }
	bucket := func(e *runner.Env) string { return url.PathEscape(e.COS.Bucket) }
	gated := func(id string, f func(ctx context.Context, e *runner.Env) error) runner.Case {
		return c(id, func(ctx context.Context, e *runner.Env) error {
			if why := cosReady(e); why != "" {
				return runner.Skipf("%s", why)
			}
			return f(ctx, e)
		})
	}
	step1 := func(id, scenario string, mkr mkReq, after func(e *runner.Env)) runner.Case {
		return gated(id+"."+scenario, func(ctx context.Context, e *runner.Env) error {
			r, err := mkr(e)
			if err != nil {
				return err
			}
			if _, err = step(ctx, e, id, scenario, r); err == nil && after != nil {
				after(e)
			}
			return err
		})
	}
	return []runner.Case{
		step1("scaleapi-afm.1", "ok", mk("POST", func(e *runner.Env) (string, any, error) {
			u, err := cosEndpoint(e)
			if err != nil {
				return "", nil, err
			}
			e.State["cos.map"] = mapName(e) // removed by the teardown if a later case does not
			return "/afmmappings", map[string]any{"config": map[string]any{"name": mapName(e), "export_map": []string{u.Hostname() + "/" + cosGateway(e)}}}, nil
		}), nil),
		step1("scaleapi-afm.4", "ok", mk("PUT", func(e *runner.Env) (string, any, error) {
			e.State["cos.keys"] = true
			return "/buckets/" + bucket(e) + "/afmcos/setcoskeys", map[string]any{
				"bucket_accesskey": e.COS.AccessKey, "bucket_secretkey": e.COS.SecretKey, "bucket_exportmap": mapName(e)}, nil
		}), nil),
		gated("scaleapi-afm.6.ok", func(ctx context.Context, e *runner.Env) error {
			u, err := cosEndpoint(e)
			if err != nil {
				return err
			}
			port := u.Port()
			if port == "" {
				port = "443" // defaultS3Port in the driver
			}
			track(e, fset(e))
			mode := e.COS.Mode
			if mode == "" {
				mode = "iw"
			}
			// The driver points the fileset at the export map name, not at the S3 host. verify_keys and tmpdir fail on v3, so they are left out.
			_, err = opStep(ctx, e, "scaleapi-afm.6", "ok", req{method: "PUT", path: fsetPath(e, fset(e)) + "/afmcos/configure", body: map[string]any{
				"endpoint": u.Scheme + "://" + mapName(e) + ":" + port, "bucket": e.COS.Bucket, "object_fs": true, "mode": mode, "makeactive": true}})
			return err
		}),
		step1("scaleapi-afm.3", "ok", getf(func(e *runner.Env) string { return fsetPath(e, fset(e)) + "/afm/state" }), nil),

		// Undo in reverse: the fileset depends on the keys and the map.
		gated("scaleapi-afm.cleanup_fileset", func(ctx context.Context, e *runner.Env) error {
			p := fsetPath(e, fset(e))
			_, _, _ = rawOp(ctx, e, http.MethodPost, p+":unlink", map[string]any{"force": true})
			code, b, err := rawOp(ctx, e, http.MethodDelete, p+"?force=true", nil)
			if st := opError(b); err != nil || code != http.StatusOK || st != "" {
				return fmt.Errorf("could not delete the cache fileset %s: HTTP %d %s %v", fset(e), code, st, err)
			}
			return nil
		}),
		step1("scaleapi-afm.5", "ok", mk("DELETE", func(e *runner.Env) (string, any, error) {
			return "/buckets/" + bucket(e) + "/afmcos/delcoskeys?bucket_exportmap=" + url.QueryEscape(mapName(e)), nil, nil
		}), func(e *runner.Env) { e.State["cos.keys"] = false }),
		step1("scaleapi-afm.5", "not_set", mk("DELETE", func(e *runner.Env) (string, any, error) {
			return "/buckets/" + bucket(e) + "/afmcos/delcoskeys?bucket_exportmap=" + url.QueryEscape(mapName(e)), nil, nil
		}), nil),
		step1("scaleapi-afm.2", "ok", mk("DELETE", func(e *runner.Env) (string, any, error) {
			return "/afmmappings/" + url.PathEscape(mapName(e)), nil, nil
		}), func(e *runner.Env) { e.State["cos.map"] = "" }),
		step1("scaleapi-afm.2", "not_found", mk("DELETE", func(e *runner.Env) (string, any, error) {
			return "/afmmappings/" + url.PathEscape(mapName(e)), nil, nil
		}), nil),
	}
}
