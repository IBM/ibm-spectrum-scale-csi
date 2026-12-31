package cases

import (
	"context"
	"strings"
	"testing"

	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/runner"
)

func TestPolicyPartitionsAreSuiteOwned(t *testing.T) {
	e := &runner.Env{FS: "fs1", RunID: "r1", State: map[string]any{}}
	if !strings.HasPrefix(tierPartition(e), StalePrefix) {
		t.Errorf("%s would not be recognised as a suite object", tierPartition(e))
	}
	if !strings.HasPrefix(defaultPartition(e), StalePrefix) {
		t.Errorf("%s would not be recognised as a suite object", defaultPartition(e))
	}
	for _, p := range []string{tierPartition(e), defaultPartition(e)} {
		if p == "csi-defaultRule" || strings.HasPrefix(p, "csi-T") {
			t.Errorf("%s is a name the real driver uses; the suite must never touch it", p)
		}
	}
	if tierPartition(e) == defaultPartition(e) {
		t.Error("the two partitions must differ")
	}
	if got := policyPath(e, "csits-r1-tier"); got != "/filesystems/fs1/policies/partition/csits-r1-tier" {
		t.Errorf("unexpected path %s", got)
	}
}

func TestSetPolicyRunsByDefault(t *testing.T) {
	ids := map[string]bool{}
	for _, c := range All() {
		ids[c.ID] = true
	}
	for _, want := range []string{"filesystem.set_policy.ok", "filesystem.set_policy.restore"} {
		if !ids[want] {
			t.Errorf("%s must be part of every run", want)
		}
	}
}

func TestRestoreSkipsWhenNothingWasInstalled(t *testing.T) {
	e := &runner.Env{FS: "fs1", RunID: "r1", State: map[string]any{}}
	res := runner.Run(context.Background(), e, policyCases()[1:], runner.Options{})
	if len(res) != 1 || res[0].Status != runner.Skip || !strings.Contains(res[0].Message, "nothing to remove") {
		t.Errorf("restore must skip when nothing was installed: %+v", res)
	}
}
