package cases

import (
	"context"
	"strings"
	"testing"
)

func TestScaleFunctionCasesAreLastAndSkippedAreAtTheEnd(t *testing.T) {
	all := ScaleAll()
	n := len(scaleFunctions)
	tail := all[len(all)-n:]
	seenSkip := false
	for i, c := range tail {
		if c.ID != scaleFunctionPrefix+scaleFunctions[i].name {
			t.Fatalf("tail[%d] = %s, want %s%s", i, c.ID, scaleFunctionPrefix, scaleFunctions[i].name)
		}
		err := c.Run(context.Background(), nil)
		var skipped bool
		if err == nil {
			t.Fatalf("%s: must not pass", c.ID)
		}
		skipped = !strings.Contains(err.Error(), "no v3 equivalent")
		if scaleFunctions[i].notRequired != skipped {
			t.Errorf("%s: notRequired=%v but skipped=%v (%v)", c.ID, scaleFunctions[i].notRequired, skipped, err)
		}
		if seenSkip && !skipped {
			t.Errorf("%s fails after a skipped function; skipped ones must close the report", c.ID)
		}
		seenSkip = seenSkip || skipped
	}
}
