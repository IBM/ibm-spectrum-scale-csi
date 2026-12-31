package cases

import (
	"context"
	"net/http"

	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/runner"
)

// The driver's only snapshot-clone call is CreateSnapshotCloneCopy (controllerserver.go,
// copyVolumeContentWithSnapshotClone): it clones a directory of a fileset snapshot into a directory of
// another fileset. The suite does the same with its own fileset, its snapshot and one extra target fileset.

func cloneFset(e *runner.Env) string { return "csits-" + e.RunID + "-clone" }

// cloneTarget is the directory the clone lands in, <mount>/<fileset>/<fileset>-data as the driver builds it.
func cloneTarget(e *runner.Env) string {
	return mountOf(e) + "/" + cloneFset(e) + "/" + cloneFset(e) + "-data"
}

// needClone skips the clone cases when this GUI does not serve the snapshotCloneCopy route.
func needClone(e *runner.Env) string {
	if why := needMount(e); why != "" {
		return why
	}
	if on, _ := e.State["snapClone"].(bool); !on {
		return "this GUI does not serve the snapshotCloneCopy route"
	}
	return ""
}

// cloneReq is PUT .../snapshotCloneCopy/{snap}/path/{srcpath} on the suite fileset, with the driver's body.
func cloneReq(body func(e *runner.Env) any) mkReq {
	return withFset("PUT", func(e *runner.Env, f string) (string, any) {
		src := mountOf(e) + "/" + f + "/.snapshots/" + snapName + "/" + dirName
		return fsetPath(e, f) + "/snapshotCloneCopy/" + snapName + "/path/" + enc(src), body(e)
	})
}

func cloneCases() []runner.Case {
	full := func(target func(e *runner.Env) string) func(e *runner.Env) any {
		return func(e *runner.Env) any {
			return map[string]any{"targetFilesystem": e.FS, "targetFileset": target(e), "targetPath": cloneTarget(e)}
		}
	}
	return []runner.Case{
		// The driver creates the target fileset and its <name>-data directory before it clones into it.
		when(c("clone.prepare_target", func(ctx context.Context, e *runner.Env) error {
			if _, err := need(e, "fsetOK"); err != nil {
				return err
			}
			e.State["cloneFset"] = cloneFset(e) // recorded first, so cleanup.clone also covers a half-done set-up
			if err := rawJob(ctx, e, http.MethodPost, fsBase(e)+"/filesets", createBody(cloneFset(e), "new")); err != nil {
				return err
			}
			return rawJob(ctx, e, http.MethodPost, fsBase(e)+"/directory/"+enc(cloneFset(e)+"/"+cloneFset(e)+"-data"),
				map[string]any{"uid": "0", "gid": "0", "permissions": "755"})
		}), needClone),

		when(asyncCase("clone.copy", "ok", "job_completed", cloneReq(full(cloneFset))), needClone),
		when(simple("clone.copy", "target_not_found", cloneReq(full(nosuch))), needClone),
		when(simple("clone.copy", "empty_body", cloneReq(func(*runner.Env) any { return map[string]any{} })), needClone),
	}
}

// cleanupClone removes the clone target fileset. A clone stays attached to the snapshot it was cloned from,
// so it is split off first; that lets snapshot.delete.ok run afterwards. Each step is best effort except the
// final delete, which is reported.
func cleanupClone() runner.Case {
	return c("cleanup.clone", func(ctx context.Context, e *runner.Env) error {
		f := str(e, "cloneFset")
		if f == "" {
			return runner.Skipf("no clone target fileset was created")
		}
		_ = rawJob(ctx, e, http.MethodPut, fsetPath(e, f)+"/snapshotCloneSplit", nil)
		_ = rawJob(ctx, e, http.MethodDelete, fsetPath(e, f)+"/link", nil)
		return rawJob(ctx, e, http.MethodDelete, fsetPath(e, f)+"?force_unlink=false", nil)
	})
}
