package cases

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/check"
	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/gui"
	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/runner"
)

func policyPath(e *runner.Env, partition string) string {
	return fsBase(e) + "/policies/partition/" + url.PathEscape(partition)
}

// The suite's own stand-ins for the driver's partitions csi-T<tier> and csi-defaultRule: the same request
// shape (rule text, priority -5 and 5), but csits-<RunID> names. They are unique to this run, so the case
// can never overwrite or delete a partition the real driver installed.
func tierPartition(e *runner.Env) string    { return "csits-" + e.RunID + "-tier" }
func defaultPartition(e *runner.Env) string { return "csits-" + e.RunID + "-default" }

// partitionExists reports whether a policy partition is installed. The GUI answers 200 with an empty
// policy while the filesystem has no policy at all, and 400 "Failed to read policy partition" once one is
// installed; both mean the partition is absent (see the filesystem.policy_partition.get entry).
func partitionExists(ctx context.Context, e *runner.Env, name string) (bool, string, error) {
	code, body, err := e.Client.Do(ctx, http.MethodGet, policyPath(e, name), nil)
	if err != nil {
		return false, "", err
	}
	switch {
	case code == http.StatusOK:
		v, ok := val(body, "policies[0].policy")
		if !ok {
			return false, "", fmt.Errorf("GET %s: no policies[0].policy in the response", policyPath(e, name))
		}
		p := fmt.Sprint(v)
		return p != "", p, nil
	case code == http.StatusBadRequest && strings.Contains(string(body), "Failed to read policy partition"):
		return false, "", nil
	}
	return false, "", fmt.Errorf("GET %s: HTTP %d", policyPath(e, name), code)
}

// firstDataTier does what the driver's GetFirstDataTier does: the first pool other than "system" that
// holds data, else "system".
func firstDataTier(ctx context.Context, e *runner.Env) (string, error) {
	code, body, err := e.Client.Do(ctx, http.MethodGet, fsBase(e)+"/pools", nil)
	if err != nil {
		return "", err
	}
	if code != http.StatusOK {
		return "", fmt.Errorf("GET %s/pools: HTTP %d", fsBase(e), code)
	}
	root, err := check.Decode(body)
	if err != nil {
		return "", err
	}
	names, _ := check.Resolve(root, "storagePool[].storagePoolName")
	for _, n := range names {
		name := fmt.Sprint(n)
		if name == "system" {
			continue
		}
		c, b, err := e.Client.Do(ctx, http.MethodGet, fsBase(e)+"/pools/"+url.PathEscape(name), nil)
		if err != nil {
			return "", err
		}
		if c != http.StatusOK {
			return "", fmt.Errorf("GET pool %s: HTTP %d", name, c)
		}
		if v, ok := val(b, "storagePool[0].totalDataInKB"); ok {
			if kb, err := strconv.ParseInt(fmt.Sprint(v), 10, 64); err == nil && kb > 0 {
				return name, nil
			}
		}
	}
	return "system", nil
}

// policyCases install a tier rule and the default rule the way the driver does, then remove them again.
// They run every time and change the placement policy of the filesystem under test only for the length of
// the case. Both partitions are named csits-<RunID>-..., so a partition the real driver installed
// (csi-T<tier>, csi-defaultRule) is never touched.
func policyCases() []runner.Case {
	return []runner.Case{
		c("filesystem.set_policy.ok", func(ctx context.Context, e *runner.Env) error {
			tier, err := firstDataTier(ctx, e)
			if err != nil {
				return err
			}
			e.Logf("first data tier of %s: %s", e.FS, tier)

			// 1. tier rule, as the driver sets it for a storage class with a tier (priority -5)
			tierRule := map[string]any{
				"policy":    fmt.Sprintf("RULE 'csits-T%s' SET POOL '%s' WHERE FILESET_NAME LIKE 'csits-%%-T%scsi%%'", tier, tier, tier),
				"partition": tierPartition(e),
				"priority":  -5,
			}
			// 2. default rule, the catch-all for files that match no tier rule (priority 5)
			defaultRule := map[string]any{
				"policy":    fmt.Sprintf("RULE 'csits-defaultRule' SET POOL '%s'", tier),
				"partition": defaultPartition(e),
				"priority":  5,
			}
			// If anything below fails, or the run is interrupted (Ctrl-C), or --filter leaves out the restore case,
			// take back what was installed so far. A fresh context is used because ctx may already be cancelled.
			ok := false
			defer func() {
				if ok {
					return
				}
				rctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
				defer cancel()
				if err := removePartitions(rctx, e); err != nil {
					e.Logf("clean-up after a failed install: %v", err)
				}
			}()
			installed, _ := e.State["policyPartitions"].([]string)
			for _, body := range []map[string]any{tierRule, defaultRule} {
				name := body["partition"].(string)
				installed = append(installed, name) // recorded first, so restore also covers a half-done install
				e.State["policyPartitions"] = installed
				e.Logf("installing partition %s: %v", name, body["policy"])
				if _, err := asyncStep(ctx, e, "filesystem.set_policy", "ok", "job_completed",
					req{method: http.MethodPut, path: fsBase(e) + "/policies", body: body}); err != nil {
					return err
				}
			}

			// read both back: the partition must now exist and hold the rule that was sent
			for _, body := range []map[string]any{tierRule, defaultRule} {
				name := body["partition"].(string)
				code, b, err := send(ctx, e, req{method: http.MethodGet, path: policyPath(e, name)})
				if err != nil {
					return err
				}
				if err := verify(e, "filesystem.policy_partition.get", "alt_ok", code, b); err != nil {
					return err
				}
				got, _ := val(b, "policies[0].policy")
				if !strings.Contains(fmt.Sprint(got), fmt.Sprint(body["policy"])) {
					return fmt.Errorf("partition %s holds %q, want it to contain the rule %q", name, got, body["policy"])
				}
				e.Logf("partition %s is installed and holds the rule", name)
			}
			ok = true // left in place on purpose: filesystem.set_policy.restore removes it and reports on it
			return nil
		}),

		// Always runs after the case above, whatever its outcome: remove what the suite installed.
		c("filesystem.set_policy.restore", func(ctx context.Context, e *runner.Env) error {
			if parts, _ := e.State["policyPartitions"].([]string); len(parts) == 0 {
				return runner.Skipf("nothing to remove: filesystem.set_policy.ok did not install anything")
			}
			return removePartitions(ctx, e)
		}),
	}
}

// removePartitions deletes every partition the suite installed, newest first, and checks each is gone.
// It is safe to call twice: a partition that is already gone is skipped.
func removePartitions(ctx context.Context, e *runner.Env) error {
	parts, _ := e.State["policyPartitions"].([]string)
	var failed []string
	for i := len(parts) - 1; i >= 0; i-- {
		name := parts[i]
		there, _, err := partitionExists(ctx, e, name)
		if err != nil {
			failed = append(failed, fmt.Sprintf("%s: %v", name, err))
			continue
		}
		if !there {
			e.Logf("partition %s is not installed, nothing to remove", name)
			continue
		}
		e.Logf("removing partition %s", name)
		if err := deletePartition(ctx, e, name); err != nil {
			failed = append(failed, fmt.Sprintf("%s: %v", name, err))
			continue
		}
		if still, _, err := partitionExists(ctx, e, name); err != nil || still {
			failed = append(failed, fmt.Sprintf("%s: still installed after the delete", name))
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("could not remove: %s; remove them by hand with DELETE %s/policies/partition/<name>", strings.Join(failed, "; "), fsBase(e))
	}
	return nil
}

// deletePartition removes one policy partition and waits for the job when the GUI starts one.
func deletePartition(ctx context.Context, e *runner.Env, name string) error {
	code, body, err := e.Client.Do(ctx, http.MethodDelete, policyPath(e, name), nil)
	if err != nil {
		return err
	}
	if code != http.StatusOK && code != http.StatusAccepted && code != http.StatusNoContent {
		return fmt.Errorf("DELETE %s: HTTP %d", policyPath(e, name), code)
	}
	id, err := gui.JobID(body)
	if err != nil { // no job: the GUI deleted it synchronously
		return nil
	}
	_, jb, err := e.Client.WaitJob(ctx, id)
	if err != nil {
		return err
	}
	if v, ok := val(jb, "jobs[0].status"); !ok || v != "COMPLETED" {
		return fmt.Errorf("DELETE %s: job %s ended as %v", policyPath(e, name), id, v)
	}
	return nil
}
