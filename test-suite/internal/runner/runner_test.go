package runner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	cases := []Case{
		{ID: "a.pass", Run: func(context.Context, *Env) error { return nil }},
		{ID: "a.fail", Run: func(context.Context, *Env) error { return errors.New("boom") }},
		{ID: "a.skip", Run: func(context.Context, *Env) error { return Skipf("nope") }},
		{ID: "a.panic", Run: func(context.Context, *Env) error { panic("x") }},
		{ID: "a.needs", Requires: []string{"quota_enabled"}, Run: func(context.Context, *Env) error { return nil }},
		{ID: "b.other", Run: func(context.Context, *Env) error { return nil }},
	}
	got := Run(context.Background(), &Env{}, cases, Options{Filter: regexp.MustCompile(`^a\.`)})
	want := []Status{Pass, Fail, Skip, Fail, Skip}
	if len(got) != len(want) {
		t.Fatalf("got %d results, want %d", len(got), len(want))
	}
	for i, w := range want {
		if got[i].Status != w {
			t.Errorf("%s: got %s, want %s", got[i].ID, got[i].Status, w)
		}
	}

	caps := Run(context.Background(), &Env{}, cases[4:5], Options{Caps: map[string]bool{"quota_enabled": true}})
	if caps[0].Status != Pass {
		t.Errorf("enabled capability: got %s, want PASS", caps[0].Status)
	}
}

func TestSaveResponseWritesOnce(t *testing.T) {
	dir := t.TempDir()
	e := &Env{ResponsesDir: dir}

	e.SaveResponse("cluster.get.ok", 200, []byte(`{"v":1,"secretKey":"s3cr3t"}`))
	path := filepath.Join(dir, "cluster.get.ok.200.json")
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), "s3cr3t") {
		t.Errorf("secret saved: %s", got)
	}

	e.SaveResponse("cluster.get.ok", 200, []byte(`{"v":2}`)) // a later run must not change the baseline
	again, _ := os.ReadFile(path)
	if string(again) != string(got) {
		t.Errorf("recorded response overwritten: %s -> %s", got, again)
	}

	(&Env{}).SaveResponse("x", 200, []byte(`{}`)) // ResponsesDir empty: no-op, no panic
}
