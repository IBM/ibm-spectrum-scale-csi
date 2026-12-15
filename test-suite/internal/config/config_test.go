package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, body string, mode os.FileMode) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "env.json")
	if err := os.WriteFile(p, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoad(t *testing.T) {
	p := write(t, `{"gui":{"url":"https://g","user":"u","password":"p","insecure_skip_verify":true},
		"filesystem":"fs1","caps":["auth_negative"],
		"mount_test":{"enabled":true,"node":"n1","filesystem":"fs2"}}`, 0o600)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.GUI.URL != "https://g" || c.GUI.Password != "p" || !c.GUI.InsecureSkipVerify || c.Filesystem != "fs1" {
		t.Errorf("gui/filesystem not read: %+v", c)
	}
	if !c.MountTest.Enabled || c.MountTest.Node != "n1" || c.MountTest.Filesystem != "fs2" || c.Caps[0] != "auth_negative" {
		t.Errorf("mount_test/caps not read: %+v", c)
	}
}

func TestMountTestIsOffByDefault(t *testing.T) {
	c, err := Load(write(t, `{"gui":{"url":"u","user":"u","password":"p"}}`, 0o600))
	if err != nil {
		t.Fatal(err)
	}
	if c.MountTest.Enabled {
		t.Error("mount test must be off unless the user turns it on")
	}
}

func TestLoadRejectsTypos(t *testing.T) {
	_, err := Load(write(t, `{"mount_test":{"enable":true}}`, 0o600))
	if err == nil || !strings.Contains(err.Error(), "enable") {
		t.Errorf("a misspelled key must be an error, got %v", err)
	}
}

func TestLooseMode(t *testing.T) {
	if LooseMode(write(t, `{}`, 0o600)) {
		t.Error("0600 is not loose")
	}
	if !LooseMode(write(t, `{}`, 0o644)) {
		t.Error("0644 is loose")
	}
}

func TestFirst(t *testing.T) {
	if First("", "", "x", "y") != "x" || First("") != "" {
		t.Error("First must return the first non-empty value")
	}
}

func TestCOSOffByDefaultAndLoads(t *testing.T) {
	c, err := Load(write(t, `{"gui":{"url":"u"}}`, 0o600))
	if err != nil || c.COS.Enabled {
		t.Fatalf("COS must be off by default: %v %+v", err, c.COS)
	}
	c, err = Load(write(t, `{"cos":{"enabled":true,"endpoint":"https://s3:443","bucket":"b","access_key":"a","secret_key":"s","gateway_node":"gw1","mode":"sw"}}`, 0o600))
	if err != nil {
		t.Fatal(err)
	}
	k := c.COS
	if !k.Enabled || k.Endpoint != "https://s3:443" || k.Bucket != "b" || k.AccessKey != "a" || k.SecretKey != "s" || k.GatewayNode != "gw1" || k.Mode != "sw" {
		t.Errorf("cos section not read: %+v", k)
	}
}
