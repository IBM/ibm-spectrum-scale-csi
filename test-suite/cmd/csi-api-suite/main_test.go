package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestAskProceedOnlyAcceptsExplicitYes(t *testing.T) {
	for in, want := range map[string]bool{
		"y\n": true, "Y\n": true, "yes\n": true, " YES \n": true, "y": true,
		"\n": false, "": false, "n\n": false, "no\n": false, "yep\n": false, "ok\n": false,
	} {
		var out bytes.Buffer
		if got := askProceed(strings.NewReader(in), &out); got != want {
			t.Errorf("input %q: got %v, want %v", in, got, want)
		}
		if !strings.Contains(out.String(), "[y/N]") {
			t.Errorf("prompt must show the default: %q", out.String())
		}
	}
}
