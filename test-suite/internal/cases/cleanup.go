package cases

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/check"
	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/gui"
)

// StalePrefix marks every object the suite creates.
const StalePrefix = "csits-"

// CleanupStale deletes leftover csits-* filesets in fsName (the GUI unlinks a linked fileset itself).
func CleanupStale(ctx context.Context, c *gui.Client, fsName string, out io.Writer) error {
	base := "/filesystems/" + url.PathEscape(fsName) + "/filesets"
	code, body, err := c.Do(ctx, http.MethodGet, base, nil)
	if err != nil {
		return err
	}
	if code != http.StatusOK {
		return fmt.Errorf("list filesets: HTTP %d", code)
	}
	root, err := check.Decode(body)
	if err != nil {
		return err
	}
	vals, st := check.Resolve(root, "filesets[].filesetName")
	if st != check.Found {
		return fmt.Errorf("list filesets: no filesets[].filesetName in response")
	}
	n := 0
	for _, v := range vals {
		name, _ := v.(string)
		if !strings.HasPrefix(name, StalePrefix) {
			continue
		}
		n++
		code, body, err := c.Do(ctx, http.MethodDelete, base+"/"+url.PathEscape(name)+"?force_unlink=false", nil)
		if err != nil {
			return err
		}
		if code != http.StatusOK && code != http.StatusAccepted {
			fmt.Fprintf(out, "FAIL  %s: delete HTTP %d\n", name, code)
			continue
		}
		jobID, err := gui.JobID(body)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if _, _, err := c.WaitJob(ctx, jobID); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		fmt.Fprintf(out, "deleted %s\n", name)
	}
	fmt.Fprintf(out, "%d stale fileset(s) processed\n", n)
	return nil
}

// staleV3 matches what a run names its objects: csits-<RunID>-..., RunID like 20261214t093253. A name such as
// csits-manual-01 that somebody else made does not match, so it is never touched.
var staleV3 = regexp.MustCompile(`^csits-\d{8}t\d{6}-`)

// CleanupStaleV3 deletes leftover csits-<RunID>-* filesets of the Scale REST API v3 in fsName: unlink, wait, delete, wait.
func CleanupStaleV3(ctx context.Context, c *gui.Client, fsName string, out io.Writer) error {
	base := "/filesystems/" + url.PathEscape(fsName) + "/filesets"
	code, body, err := c.Do(ctx, http.MethodGet, base, nil)
	if err == nil {
		code, body, err = c.WaitOperation(ctx, code, body)
	}
	if err != nil {
		return err
	}
	if code != http.StatusOK {
		return fmt.Errorf("list filesets: HTTP %d", code)
	}
	root, err := check.Decode(body)
	if err != nil {
		return err
	}
	vals, st := check.Resolve(root, "response.filesets[].name")
	if st != check.Found {
		return fmt.Errorf("list filesets: no response.filesets[].name in response")
	}
	n := 0
	for _, v := range vals {
		name, _ := v.(string)
		if !staleV3.MatchString(name) {
			continue
		}
		n++
		p := base + "/" + url.PathEscape(name)
		for _, call := range []struct{ method, path string }{{http.MethodPost, p + ":unlink"}, {http.MethodDelete, p}} {
			code, body, err := c.Do(ctx, call.method, call.path, nil)
			if err == nil {
				code, body, err = c.WaitOperation(ctx, code, body)
			}
			if err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			if st, _ := val(body, "error.status"); call.method == http.MethodDelete && (code != http.StatusOK || st != nil) {
				fmt.Fprintf(out, "FAIL  %s: delete HTTP %d %s\n", name, code, body)
				break
			}
		}
		fmt.Fprintf(out, "processed %s\n", name)
	}
	fmt.Fprintf(out, "%d stale fileset(s) processed\n", n)
	return nil
}
