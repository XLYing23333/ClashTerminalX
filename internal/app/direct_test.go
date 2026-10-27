package app

import (
	"context"
	"golang.org/x/sys/unix"
	"gopkg.in/yaml.v3"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDirectParsing(t *testing.T) {
	rules, e := ParseDirect([]byte("# comment\nExample.COM. # note\nexample.com\n203.0.113.10\n2001:db8::1\n192.0.2.5/24\n"))
	if e != nil {
		t.Fatal(e)
	}
	want := []string{"DOMAIN-SUFFIX,example.com,DIRECT", "IP-CIDR,203.0.113.10/32,DIRECT,no-resolve", "IP-CIDR6,2001:db8::1/128,DIRECT,no-resolve", "IP-CIDR,192.0.2.0/24,DIRECT,no-resolve"}
	if strings.Join(rules, "\n") != strings.Join(want, "\n") {
		t.Fatal(rules)
	}
	for _, value := range []string{"http://example.com", "example.com:80", "bad_domain.com", "1.2.3.999", "a,,b", "2001:db8::1%eth0", "*.example.com"} {
		if _, e := ParseDirect([]byte("\n" + value)); e == nil || !strings.Contains(e.Error(), "line 2") {
			t.Fatalf("accepted %q: %v", value, e)
		}
	}
	if _, e := ParseDirect([]byte(strings.Repeat("x", int(DirectLimit)+1))); e == nil {
		t.Fatal("accepted oversized file")
	}
}
func TestDirectAfterScriptAndDNSPreserved(t *testing.T) {
	a := testApp(t)
	os.WriteFile(a.DirectPath(), []byte("example.com\n203.0.113.10"), 0600)
	os.WriteFile(filepath.Join(a.Store.Paths.Config, "global_script.js"), []byte(`function main(c){c.rules=["MATCH,REJECT"];return c}`), 0600)
	c, _ := a.Store.Config()
	v := map[string]any{"rules": []any{"MATCH,DIRECT"}, "dns": map[string]any{"fake-ip-filter": []any{"*.lan"}}}
	b, e := a.Generate(c, v)
	if e != nil {
		t.Fatal(e)
	}
	var got map[string]any
	yaml.Unmarshal(b, &got)
	rules := got["rules"].([]any)
	if len(rules) != 3 || rules[0] != "DOMAIN-SUFFIX,example.com,DIRECT" || rules[2] != "MATCH,REJECT" {
		t.Fatal(rules)
	}
	if got["dns"].(map[string]any)["fake-ip-filter"].([]any)[0] != "*.lan" {
		t.Fatal("DNS modified")
	}
	os.Remove(a.DirectPath())
	rules2, e := a.CheckDirect()
	if e != nil || len(rules2) != 0 {
		t.Fatal(rules2, e)
	}
}
func TestDirectRejectsSpecialFiles(t *testing.T) {
	a := testApp(t)
	os.Remove(a.DirectPath())
	target := filepath.Join(t.TempDir(), "target")
	os.WriteFile(target, []byte("example.com"), 0600)
	os.Symlink(target, a.DirectPath())
	if _, e := a.CheckDirect(); e == nil {
		t.Fatal("accepted symlink")
	}
	os.Remove(a.DirectPath())
	if e := unix.Mkfifo(a.DirectPath(), 0600); e != nil {
		t.Fatal(e)
	}
	start := time.Now()
	if _, e := a.CheckDirect(); e == nil {
		t.Fatal("accepted FIFO")
	}
	if time.Since(start) > time.Second {
		t.Fatal("FIFO blocked reader")
	}
}
func TestDirectWatchAndValidationRollback(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("root mutation")
	}
	a := testApp(t)
	c, _ := a.Store.Config()
	before, e := a.Generate(c, nil)
	if e != nil {
		t.Fatal(e)
	}
	a.Store.AtomicWrite(a.Store.Paths.Generated, before)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	defer func() { cancel(); <-done }()
	go func() { defer close(done); a.watchDirect(ctx, &BoundedLog{Store: a.Store}) }()
	time.Sleep(50 * time.Millisecond)
	// Same-size atomic replacement must be noticed.
	temp := a.DirectPath() + ".new"
	os.WriteFile(temp, []byte("example.com\n"), 0600)
	os.Rename(temp, a.DirectPath())
	wait := func(match func([]byte) bool) {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			b, _ := os.ReadFile(a.Store.Paths.Generated)
			if match(b) {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("watcher did not apply change")
	}
	wait(func(b []byte) bool { return strings.Contains(string(b), "DOMAIN-SUFFIX,example.com,DIRECT") })
	good, _ := os.ReadFile(a.Store.Paths.Generated)
	os.WriteFile(a.DirectPath(), []byte("https://bad"), 0600)
	time.Sleep(3200 * time.Millisecond)
	after, _ := os.ReadFile(a.Store.Paths.Generated)
	if string(after) != string(good) {
		t.Fatal("invalid edit changed runtime")
	}
	os.Remove(a.DirectPath())
	wait(func(b []byte) bool { return !strings.Contains(string(b), "DOMAIN-SUFFIX,example.com,DIRECT") })
	cancel()
}
