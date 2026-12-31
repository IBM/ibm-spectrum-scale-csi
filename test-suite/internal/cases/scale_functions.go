package cases

import (
	"context"
	"fmt"

	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/runner"
)

// scaleFunctionPrefix starts the ID of every case that reports a driver function with no usable v3 call.
const scaleFunctionPrefix = "scaleapi-function."

// scaleFn is one connector function that is not covered by a v3 call.
//   - notRequired: the driver does not need it, so the case SKIPs.
//   - otherwise: the driver needs it and v3 cannot do it, so the case FAILs.
type scaleFn struct {
	name        string
	notRequired bool
	why         string
}

// Failed first, skipped last, so the skipped ones close the report.
var scaleFunctions = []scaleFn{
	{name: "CreateSymLink", why: "v3 has no symlink API (only :link/:unlink for filesets)"},
	{name: "DeleteSymLnk", why: "v3 has no symlink API (only :link/:unlink for filesets)"},
	{name: "CreateSnapshotCloneCopy", why: "v2 runs mmxcp --clone-copy; v3 xcp:enable only makes a full copy, not a clone"},
	{name: "CheckIfDefaultPolicyPartitionExists", why: "v3 policy has no partitions (GET/PATCH /filesystems/{fs}/policy is one whole policy)"},
	{name: "SetFilesystemPolicy", why: "v2 sets a policy partition with a priority; v3 PATCH /filesystems/{fs}/policy replaces the whole policy and has no partition or priority"},

	{name: "FilesetRefreshTask", notRequired: true, why: "not required; v3 has no refresh-task endpoint"},
	{name: "MountFilesystem", notRequired: true, why: "not required; skipped on purpose"},
	{name: "UnmountFilesystem", notRequired: true, why: "not required; skipped on purpose"},
	{name: "CreateSnapshotCloneSplit", notRequired: true, why: "not required; the driver never calls it"},
	{name: "GetSnapshotCloneChild", notRequired: true, why: "not required; the driver never calls it"},
}

// scaleFunctionCases returns one case per function in scaleFunctions. They run after every other case.
func scaleFunctionCases() []runner.Case {
	cs := make([]runner.Case, 0, len(scaleFunctions))
	for _, f := range scaleFunctions {
		cs = append(cs, runner.Case{
			ID: scaleFunctionPrefix + f.name,
			Run: func(context.Context, *runner.Env) error {
				if f.notRequired {
					return runner.Skipf("%s", f.why)
				}
				return fmt.Errorf("%s has no v3 equivalent: %s", f.name, f.why)
			},
		})
	}
	return cs
}
