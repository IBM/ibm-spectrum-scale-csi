package cases

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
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
