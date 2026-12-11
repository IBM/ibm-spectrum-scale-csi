package cases

import (
	"context"
	"fmt"
	"net/http"

	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/gui"
	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/runner"
)

const (
	csiComment  = "Fileset created by IBM Container Storage Interface driver."
	csiFilter   = "?filter=config.isInodeSpaceOwner=true,config.comment='''Fileset%20created%20by%20IBM%20Container%20Storage%20Interface%20driver.*'''"
	quotaBytes  = "104857600" // 100 MiB
	dirName     = "csits-dir"
	linkName    = "csits-lnk"
	snapName    = "csits-snap"
	missingFset = "csits-nosuch"
)

func fsetName(e *runner.Env) string { return "csits-" + e.RunID }

// withFset builds a request for an object of the suite fileset; it skips when the fileset was not created.
func withFset(method string, f func(e *runner.Env, fset string) (string, any)) mkReq {
	return mk(method, func(e *runner.Env) (string, any, error) {
		fset, err := need(e, "fsetOK")
		if err != nil {
			return "", nil, err
		}
		p, b := f(e, fset)
		return p, b, nil
	})
}

func onFset(method, suffix string, body any) mkReq {
	return withFset(method, func(e *runner.Env, fset string) (string, any) { return fsetPath(e, fset) + suffix, body })
}

func onMissing(method, suffix string, body any) mkReq {
	return mk(method, func(e *runner.Env) (string, any, error) {
		return fsetPath(e, nosuch(e)) + suffix, body, nil
	})
}

func mountOf(e *runner.Env) string { s, _ := e.State["mount"].(string); return s }

// needMount skips cases that build absolute paths when filesystem.get did not report a mount point.
func needMount(e *runner.Env) string {
	if mountOf(e) == "" {
		return "the filesystem mount point is unknown (filesystem.get.ok did not pass)"
	}
	return ""
}

func createBody(name, inodeSpace string) map[string]any {
	return map[string]any{
		"filesetName": name, "comment": csiComment, "inodeSpace": inodeSpace,
		"maxNumInodes": "100000", "allocInodes": "1024",
	}
}

func filesetCases() []runner.Case {
	listPath := getf(func(e *runner.Env) string { return fsBase(e) + "/filesets" })
	inodeFilter := func(n string) mkReq {
		return mk("GET", func(e *runner.Env) (string, any, error) {
			if n == "" {
				v, err := need(e, "inodeSpace")
				return fsBase(e) + "/filesets?filter=config.inodeSpace=" + v, nil, err
			}
			return fsBase(e) + "/filesets?filter=config.inodeSpace=" + n, nil, nil
		})
	}
	byID := func(id string) mkReq {
		return mk("GET", func(e *runner.Env) (string, any, error) {
			if id == "" {
				v, err := need(e, "fsetID")
				return fsBase(e) + "/filesets?filter=config.id=" + v, nil, err
			}
			return fsBase(e) + "/filesets?filter=config.id=" + id, nil, nil
		})
	}
	badFilter := getf(func(e *runner.Env) string { return fsBase(e) + "/filesets?filter=nosuchfield=1" })
	afmList := getf(func(e *runner.Env) string {
		return fsBase(e) + "/filesets?fields=afm&filter=config.isInodeSpaceOwner=true"
	})
	csiList := getf(func(e *runner.Env) string { return fsBase(e) + "/filesets" + csiFilter })
	quotas := getf(func(e *runner.Env) string { return fsBase(e) + "/quotas" })
	quotaFor := func(name func(e *runner.Env) string) mkReq {
		return mk("GET", func(e *runner.Env) (string, any, error) {
			return fsBase(e) + "/quotas?filter=objectName=" + name(e), nil, nil
		})
	}
	suiteFset := func(e *runner.Env) string { return fsetName(e) }
	setQuota := func(object func(e *runner.Env) string) mkReq {
		return mk("POST", func(e *runner.Env) (string, any, error) {
			return fsBase(e) + "/quotas", map[string]any{
				"operationType": "setQuota", "quotaType": "fileset", "objectName": object(e),
				"blockHardLimit": quotaBytes, "blockSoftLimit": quotaBytes,
			}, nil
		})
	}
	refresh := mk("POST", func(*runner.Env) (string, any, error) {
		return "/refreshTask/enqueue?taskId=FILESETS&maxDelay=0", nil, nil
	})
	linkBody := func(e *runner.Env, fset string) any { return map[string]any{"path": mountOf(e) + "/" + fset} }

	cs := []runner.Case{
		simple("fileset.list", "before_create", listPath),
		simple("fileset.list", "fs_not_found", get("/filesystems/csits-nosuch/filesets")),

		c("fileset.create.ok", func(ctx context.Context, e *runner.Env) error {
			e.State["fset"] = fsetName(e)
			_, err := asyncStep(ctx, e, "fileset.create", "ok", "job_completed",
				req{method: "POST", path: fsBase(e) + "/filesets", body: createBody(fsetName(e), "new")})
			if err == nil {
				e.State["fsetOK"] = fsetName(e)
			}
			return err
		}),
		simple("fileset.create", "duplicate", withFset("POST", func(e *runner.Env, f string) (string, any) {
			return fsBase(e) + "/filesets", createBody(f, "new")
		})),
		simple("fileset.create", "bad_inodespace", mk("POST", func(e *runner.Env) (string, any, error) {
			return fsBase(e) + "/filesets", createBody(fsetName(e)+"-x", "csits-nosuch-parent"), nil
		})),
		simple("fileset.create", "fs_not_found", mk("POST", func(e *runner.Env) (string, any, error) {
			return "/filesystems/csits-nosuch/filesets", createBody(fsetName(e)+"-y", "new"), nil
		})),

		c("job.get.ok", func(ctx context.Context, e *runner.Env) error {
			id, err := need(e, "lastJob")
			if err != nil {
				return err
			}
			_, err = step(ctx, e, "job.get", "ok", req{method: "GET", path: "/jobs/" + id + "?fields=:all:"})
			return err
		}),

		capture("fileset.get", "ok", onFset("GET", "", nil), func(e *runner.Env, b []byte) {
			if v, ok := val(b, "filesets[0].config.id"); ok {
				e.State["fsetID"] = fmt.Sprint(v)
			}
			if v, ok := val(b, "filesets[0].config.inodeSpace"); ok {
				e.State["inodeSpace"] = fmt.Sprint(v)
			}
		}),
		simple("fileset.get", "not_found", onMissing("GET", "", nil)),
		simple("fileset.get", "fs_not_found", get("/filesystems/csits-nosuch/filesets/root")),

		simple("fileset.list_csi_independent", "ok", csiList),
		simple("fileset.list_csi_independent", "bad_filter", badFilter),
		simple("fileset.list_by_inodespace", "ok", inodeFilter("")),
		simple("fileset.list_by_inodespace", "empty", inodeFilter("999999")),
		simple("fileset.list_afm", "ok_no_afm", afmList),
		simple("fileset.get_by_id", "match", byID("")),
		simple("fileset.get_by_id", "no_match", byID("999999")),
		simple("refresh_task.filesets", "ok", refresh),
		simple("refresh_task.filesets", "bad_task", mk("POST", func(*runner.Env) (string, any, error) {
			return "/refreshTask/enqueue?taskId=NOSUCHTASK&maxDelay=0", nil, nil
		})),

		// update
		asyncCase("fileset.update", "ok", "job_completed", withFset("PUT", func(e *runner.Env, f string) (string, any) {
			return fsetPath(e, f), map[string]any{"maxNumInodes": "200000", "comment": "csits updated comment"}
		})),
		asyncCase("fileset.update", "empty_body", "empty_body_job_completed", onFset("PUT", "", map[string]any{})),
		simple("fileset.update", "not_found", onMissing("PUT", "", map[string]any{"comment": "x"})),
		simple("fileset.get", "after_update", onFset("GET", "", nil)),

		// link / unlink. The GUI links a new fileset at <mount>/<name> when it is created.
		when(asyncCase("fileset.link", "already_linked", "already_linked_job", withFset("POST", func(e *runner.Env, f string) (string, any) {
			return fsetPath(e, f) + "/link", linkBody(e, f)
		})), needMount),
		simple("fileset.link", "not_found", onMissing("POST", "/link", map[string]any{"path": "/nonexistent"})),
		asyncCase("fileset.unlink", "ok", "job_completed", onFset("DELETE", "/link", nil)),
		simple("fileset.get", "unlinked", onFset("GET", "", nil)),
		asyncCase("fileset.unlink", "already_unlinked", "already_unlinked_job", onFset("DELETE", "/link", nil)),
		when(asyncCase("fileset.link", "ok", "job_completed", withFset("POST", func(e *runner.Env, f string) (string, any) {
			return fsetPath(e, f) + "/link", linkBody(e, f)
		})), needMount),
		asyncCase("fileset.unlink", "force", "job_completed", onFset("DELETE", "/link?force=True", nil)),
		when(c("fileset.relink", func(ctx context.Context, e *runner.Env) error {
			// Not a contract check: put the fileset back so the directory, snapshot and copy cases can use it.
			f, err := need(e, "fsetOK")
			if err != nil {
				return err
			}
			return rawJob(ctx, e, http.MethodPost, fsetPath(e, f)+"/link", linkBody(e, f))
		}), needMount),
		simple("fileset.unlink", "not_found", onMissing("DELETE", "/link", nil)),

		// quota
		when(simple("quota.list", "ok", quotas), needQuota),
		when(simple("quota.list", "fs_not_found", get("/filesystems/csits-nosuch/quotas")), needQuota),
		when(simple("quota.get_for_fileset", "no_quota", quotaFor(suiteFset)), needQuota),
		when(simple("quota.get_for_fileset", "bad_filter", getf(func(e *runner.Env) string {
			return fsBase(e) + "/quotas?filter=nosuchfield=1"
		})), needQuota),
		when(simple("quota.get_for_fileset", "unknown_object", quotaFor(func(e *runner.Env) string { return nosuch(e) })), needQuota),
		when(asyncCase("quota.set", "ok", "job_completed", setQuota(suiteFset)), func(e *runner.Env) string {
			if why := needQuota(e); why != "" {
				return why
			}
			if _, err := need(e, "fsetOK"); err != nil {
				return "the suite fileset was not created"
			}
			return ""
		}),
		when(simple("quota.get_for_fileset", "ok", quotaFor(suiteFset)), needQuota),
		when(asyncCase("quota.set", "bad_object", "job_failed", setQuota(func(e *runner.Env) string { return nosuch(e) })), needQuota),
		when(simple("quota.set", "fs_not_found", mk("POST", func(e *runner.Env) (string, any, error) {
			return "/filesystems/csits-nosuch/quotas", map[string]any{
				"operationType": "setQuota", "quotaType": "fileset", "objectName": "x",
				"blockHardLimit": quotaBytes, "blockSoftLimit": quotaBytes,
			}, nil
		})), needQuota),

		// directory / owner / symlink, all inside the suite fileset (paths are relative to the filesystem root)
		asyncCase("directory.create", "ok", "job_completed", dirReq("POST", "", map[string]any{"uid": "0", "gid": "0", "permissions": "755"})),
		asyncCase("directory.stat", "ok", "job_completed", dirReq("GET", "", nil)),
		simple("owner.get", "ok", withFset("GET", func(e *runner.Env, f string) (string, any) {
			return fsBase(e) + "/owner/" + enc(f+"/"+dirName), nil
		})),
		simple("owner.get", "not_found", mk("GET", func(e *runner.Env) (string, any, error) {
			return fsBase(e) + "/owner/" + enc(fsetName(e)+"/"+nosuch(e)), nil, nil
		})),
		asyncCase("symlink.create", "ok", "job_completed", withFset("POST", func(e *runner.Env, f string) (string, any) {
			return fsBase(e) + "/symlink/" + enc(f+"/"+linkName), map[string]any{"filesystemName": e.FS, "relativePath": f + "/" + dirName}
		})),
		asyncCase("symlink.delete", "ok", "job_completed", withFset("DELETE", func(e *runner.Env, f string) (string, any) {
			return fsBase(e) + "/symlink/" + enc(f+"/"+linkName), nil
		})),

		// snapshots
		asyncCase("snapshot.create", "ok", "job_completed", onFset("POST", "/snapshots", map[string]any{"snapshotName": snapName})),
		simple("snapshot.list", "ok", onFset("GET", "/snapshots", nil)),
		simple("snapshot.get", "ok", onFset("GET", "/snapshots/"+snapName, nil)),
		simple("snapshot.get", "not_found", onFset("GET", "/snapshots/"+missingFset, nil)),
		simple("snapshot.latest", "ok", onFset("GET", "/snapshots/latest", nil)),

		// The driver creates the copy target directory before it copies (MakeDirectoryV2); the GUI rejects a missing target.
		when(c("copy.prepare_targets", func(ctx context.Context, e *runner.Env) error {
			f, err := need(e, "fsetOK")
			if err != nil {
				return err
			}
			for _, tag := range []string{"snap", "fset", "dir"} {
				p := fsBase(e) + "/directory/" + enc(f+"/csits-copy-"+tag)
				if err := rawJob(ctx, e, http.MethodPost, p, map[string]any{"uid": "0", "gid": "0", "permissions": "755"}); err != nil {
					return err
				}
			}
			return nil
		}), needSnapCopy),

		// copy: needs a GUI that serves the snapshotCopy route (CSI decides on it the same way)
		when(asyncCase("copy.snapshot_path", "ok", "job_completed", withFset("PUT", func(e *runner.Env, f string) (string, any) {
			return fsetPath(e, f) + "/snapshotCopy/" + snapName + "/path/" + enc(dirName), copyBody(e, f, "snap")
		})), needSnapCopy),
		when(asyncCase("copy.fileset_path", "ok", "job_completed", withFset("PUT", func(e *runner.Env, f string) (string, any) {
			return fsetPath(e, f) + "/directoryCopy/" + enc(dirName), copyBody(e, f, "fset")
		})), needSnapCopy),
		when(asyncCase("copy.directory_path", "ok", "job_completed", withFset("PUT", func(e *runner.Env, f string) (string, any) {
			return fsBase(e) + "/directoryCopy/" + enc(f+"/"+dirName), copyBody(e, f, "dir")
		})), needSnapCopy),

		skipCase("clone.copy.ok", "needs a snapshot-clone target fileset; not exercised by the suite yet"),
		skipCase("clone.split.ok", "needs a clone fileset; not exercised by the suite yet"),
		skipCase("clone.childs.ok", "needs a clone fileset; not exercised by the suite yet"),
	}

	// Wrong-password cases for the fileset and quota endpoints (opt-in, see CapAuthNegative).
	cs = append(cs,
		unauth("fileset.list", "unauthorized", listPath, true),
		unauth("fileset.create", "unauthorized", mk("POST", func(e *runner.Env) (string, any, error) {
			return fsBase(e) + "/filesets", createBody("csits-unauth", "new"), nil
		}), true),
		unauth("fileset.get", "unauthorized", getf(func(e *runner.Env) string { return fsetPath(e, "root") }), true),
		unauth("fileset.update", "unauthorized", mk("PUT", func(e *runner.Env) (string, any, error) {
			return fsetPath(e, "root"), map[string]any{}, nil
		}), true),
		unauth("fileset.list_csi_independent", "unauthorized", csiList, true),
		unauth("fileset.list_by_inodespace", "unauthorized", inodeFilter("0"), true),
		unauth("fileset.list_afm", "unauthorized", afmList, true),
		unauth("fileset.get_by_id", "unauthorized", byID("0"), true),
		unauth("refresh_task.filesets", "unauthorized", refresh, true),
		unauth("quota.list", "unauthorized", quotas, true),
		unauth("quota.get_for_fileset", "unauthorized", quotaFor(func(*runner.Env) string { return "root" }), true),
		unauth("quota.set", "unauthorized", setQuota(func(*runner.Env) string { return "root" }), true),
	)
	return cs
}

func dirReq(method, query string, body any) mkReq {
	return withFset(method, func(e *runner.Env, f string) (string, any) {
		return fsBase(e) + "/directory/" + enc(f+"/"+dirName) + query, body
	})
}

// copyBody is the request body the driver sends for a copy; the target is a new directory in the suite fileset.
func copyBody(e *runner.Env, fset, tag string) any {
	return map[string]any{"targetPath": mountOf(e) + "/" + fset + "/csits-copy-" + tag}
}

// teardownCases remove everything the suite created. They always run, even after earlier failures.
func teardownCases() []runner.Case {
	return []runner.Case{
		asyncCase("snapshot.delete", "ok", "job_completed", onFset("DELETE", "/snapshots/"+snapName, nil)),
		c("cleanup.copies", func(ctx context.Context, e *runner.Env) error {
			f, err := need(e, "fsetOK")
			if err != nil {
				return err
			}
			for _, tag := range []string{"snap", "fset", "dir"} {
				p := fsBase(e) + "/directory/" + enc(f+"/csits-copy-"+tag) + "?safe=True"
				_ = rawJob(ctx, e, http.MethodDelete, p, nil) // best effort: the copy may not exist
			}
			return nil
		}),
		asyncCase("directory.delete", "ok", "job_completed", dirReq("DELETE", "?safe=True", nil)),
		simple("fileset.delete", "not_found", mk("DELETE", func(e *runner.Env) (string, any, error) {
			return fsetPath(e, nosuch(e)) + "?force_unlink=false", nil, nil
		})),
		c("cleanup.unlink", func(ctx context.Context, e *runner.Env) error {
			f, err := need(e, "fset")
			if err != nil {
				return err
			}
			// fileset.delete.ok expects an unlinked fileset; an error here only means it already is.
			_ = rawJob(ctx, e, http.MethodDelete, fsetPath(e, f)+"/link", nil)
			return nil
		}),
		c("fileset.delete.ok", func(ctx context.Context, e *runner.Env) error {
			f, err := need(e, "fset")
			if err != nil {
				return err
			}
			_, err = asyncStep(ctx, e, "fileset.delete", "ok", "job_completed",
				req{method: "DELETE", path: fsetPath(e, f) + "?force_unlink=false"})
			return err
		}),
		simple("fileset.get", "after_delete", mk("GET", func(e *runner.Env) (string, any, error) {
			f, err := need(e, "fset")
			return fsetPath(e, f), nil, err
		})),
	}
}

// rawJob sends one call and waits for its job without checking the response against the manifest.
// It is used for set-up and clean-up steps that are not themselves a contract under test.
func rawJob(ctx context.Context, e *runner.Env, method, path string, body any) error {
	code, b, err := e.Client.Do(ctx, method, path, body)
	if err != nil {
		return err
	}
	if code != http.StatusAccepted && code != http.StatusOK {
		return fmt.Errorf("%s %s: HTTP %d", method, path, code)
	}
	id, err := gui.JobID(b)
	if err != nil {
		return err
	}
	_, _, err = e.Client.WaitJob(ctx, id)
	return err
}
