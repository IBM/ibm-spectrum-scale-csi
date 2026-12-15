package cases

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/check"
	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/runner"
)

const mountOff = "the mount/unmount test is off (it changes the mount state of a node); " +
	"enable it with --mount-test, TS_MOUNT_TEST=1 or mount_test.enabled in the input file"

// mountReady returns a skip reason when the opt-in test cannot run, or "".
func mountReady(e *runner.Env) string {
	switch {
	case !e.MountTest:
		return mountOff
	case e.MountNode == "":
		return "mount test enabled but no node given: set --mount-node, TS_MOUNT_NODE or mount_test.node"
	case e.MountFS == "":
		return "mount test enabled but no filesystem is known"
	}
	return ""
}

func mountBody(e *runner.Env) map[string]any { return map[string]any{"nodes": []string{e.MountNode}} }

func mountPath(e *runner.Env, verb string) string {
	return "/filesystems/" + url.PathEscape(e.MountFS) + "/" + verb
}

// mountedOn reports whether the GUI lists the mount node in mount.nodesMountedReadWrite of the filesystem,
// which is how the driver decides that a filesystem is mounted on a node.
func mountedOn(ctx context.Context, e *runner.Env) (bool, error) {
	code, body, err := e.Client.Do(ctx, http.MethodGet, "/filesystems/"+url.PathEscape(e.MountFS), nil)
	if err != nil {
		return false, err
	}
	if code != http.StatusOK {
		return false, fmt.Errorf("GET /filesystems/%s: HTTP %d", e.MountFS, code)
	}
	root, err := check.Decode(body)
	if err != nil {
		return false, err
	}
	nodes, st := check.Resolve(root, "filesystems[0].mount.nodesMountedReadWrite[]")
	if st != check.Found {
		return false, fmt.Errorf("filesystems[0].mount.nodesMountedReadWrite is missing from the response")
	}
	for _, n := range nodes {
		if n == e.MountNode {
			return true, nil
		}
	}
	return false, nil
}

// mustBe checks that the mount state of the node is the expected one after a mount or unmount.
func mustBe(ctx context.Context, e *runner.Env, want bool, what string) error {
	got, err := mountedOn(ctx, e)
	if err != nil {
		return err
	}
	e.Logf("after %s: filesystem %s mounted on %s = %v", what, e.MountFS, e.MountNode, got)
	if got != want {
		return fmt.Errorf("after %s, %s is %smounted on %s (nodesMountedReadWrite), want %smounted [CSI: MountFilesystem, UnmountFilesystem, IsFilesystemMountedOnGUINode]",
			what, e.MountFS, map[bool]string{true: "", false: "not "}[got], e.MountNode, map[bool]string{true: "", false: "not "}[want])
	}
	return nil
}

// mountCases are opt-in and leave the node in the state it started in.
func mountCases() []runner.Case {
	return []runner.Case{
		c("filesystem.mount.ok", func(ctx context.Context, e *runner.Env) error {
			if why := mountReady(e); why != "" {
				return runner.Skipf("%s", why)
			}
			was, err := mountedOn(ctx, e)
			if err != nil {
				return err
			}
			e.State["mountWas"] = was
			e.State["mountTouched"] = true
			e.Logf("filesystem %s is currently mounted on %s: %v", e.MountFS, e.MountNode, was)
			if was {
				e.Logf("unmounting first so that the mount call under test has something to do (restored at the end)")
				if err := rawJob(ctx, e, http.MethodPut, mountPath(e, "unmount"), mountBody(e)); err != nil {
					return fmt.Errorf("could not unmount %s on %s before the test: %w", e.MountFS, e.MountNode, err)
				}
				if err := mustBe(ctx, e, false, "the preparatory unmount"); err != nil {
					return err
				}
			}
			if _, err := asyncStep(ctx, e, "filesystem.mount", "ok", "job_completed",
				req{method: http.MethodPut, path: mountPath(e, "mount"), body: mountBody(e)}); err != nil {
				return err
			}
			return mustBe(ctx, e, true, "mount")
		}),
		c("filesystem.unmount.ok", func(ctx context.Context, e *runner.Env) error {
			if why := mountReady(e); why != "" {
				return runner.Skipf("%s", why)
			}
			if t, _ := e.State["mountTouched"].(bool); !t {
				return runner.Skipf("filesystem.mount.ok did not run, so the mount state of the node is unknown")
			}
			if _, err := asyncStep(ctx, e, "filesystem.unmount", "ok", "job_completed",
				req{method: http.MethodPut, path: mountPath(e, "unmount"), body: mountBody(e)}); err != nil {
				return err
			}
			return mustBe(ctx, e, false, "unmount")
		}),
		// Always runs after the two above, whatever their outcome: put the node back as it was.
		c("filesystem.mount.restore", func(ctx context.Context, e *runner.Env) error {
			if t, _ := e.State["mountTouched"].(bool); !t {
				return runner.Skipf("nothing to restore: the mount test did not change anything")
			}
			was, _ := e.State["mountWas"].(bool)
			now, err := mountedOn(ctx, e)
			if err != nil {
				return err
			}
			if now == was {
				e.Logf("%s is already back to mounted=%v", e.MountNode, was)
				return nil
			}
			verb := "unmount"
			if was {
				verb = "mount"
			}
			e.Logf("restoring: %s %s on %s", verb, e.MountFS, e.MountNode)
			if err := rawJob(ctx, e, http.MethodPut, mountPath(e, verb), mountBody(e)); err != nil {
				return fmt.Errorf("could not restore: %s %s on %s: %w", verb, e.MountFS, e.MountNode, err)
			}
			return mustBe(ctx, e, was, "restore")
		}),
	}
}
