package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
	"gopkg.in/yaml.v3"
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
	os.WriteFile(filepath.Join(a.Store.Paths.Config, "global_script.js"), []byte(`function main(c){
		c.rules=["MATCH,REJECT"];
		c.dns["fake-ip-filter"] = [...c.dns["fake-ip-filter"], "script.example"];
		return c;
	}`), 0600)
	c, _ := a.Store.Config()
	v := map[string]any{"rules": []any{"MATCH,DIRECT"}, "dns": map[string]any{
		"enable": true, "enhanced-mode": "fake-ip", "fake-ip-filter": []any{"*.lan", "+.example.com"},
		"nameserver": []any{"system"},
	}}
	b, e := a.Generate(c, v)
	if e != nil {
		t.Fatal(e)
	}
	var got map[string]any
	if e = yaml.Unmarshal(b, &got); e != nil {
		t.Fatal(e)
	}
	rules := got["rules"].([]any)
	if len(rules) != 3 || rules[0] != "DOMAIN-SUFFIX,example.com,DIRECT" || rules[2] != "MATCH,REJECT" {
		t.Fatal(rules)
	}
	dns := got["dns"].(map[string]any)
	filters, e := stringList(dns["fake-ip-filter"], "dns.fake-ip-filter")
	if e != nil || !slices.Equal(filters, []string{"*.lan", "+.example.com", "script.example"}) ||
		dns["nameserver"].([]any)[0] != "system" || dns["enable"] != true {
		t.Fatalf("unexpected DNS settings: %v", dns)
	}
	os.Remove(a.DirectPath())
	rules2, e := a.CheckDirect()
	if e != nil || len(rules2) != 0 {
		t.Fatal(rules2, e)
	}
}

func TestDirectDNSModes(t *testing.T) {
	rules, err := ParseDirect([]byte("Example.COM.\n203.0.113.10\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, mode string
		filter     any
		want       []string
	}{
		{"default", "", nil, []string{"dns.msftnsci.com", "www.msftnsci.com", "www.msftconnecttest.com", "+.example.com"}},
		{"blacklist", "BLACKLIST", []any{"*.lan"}, []string{"*.lan", "+.example.com"}},
		{"rule", "rule", []any{"MATCH,fake-ip"}, []string{"DOMAIN-SUFFIX,example.com,real-ip", "MATCH,fake-ip"}},
		{"empty rule", "rule", nil, []string{"DOMAIN-SUFFIX,example.com,real-ip"}},
		{"whitelist", "whitelist", []any{"+.example.com", "*.other.test", "rule-set:other"},
			[]string{"DOMAIN-SUFFIX,example.com,real-ip", "RULE-SET,other,fake-ip", "RULE-SET,clashtx-fake-ip-whitelist-1,fake-ip", "MATCH,real-ip"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dns := map[string]any{"enhanced-mode": "Fake-IP", "fake-ip-filter": tc.filter}
			if tc.mode != "" {
				dns["fake-ip-filter-mode"] = tc.mode
			}
			providers := map[string]any{"clashtx-fake-ip-whitelist": "existing", "other": "existing"}
			v := map[string]any{"dns": dns, "rule-providers": providers}
			if err := applyDirectDNS(v, rules); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(dns["fake-ip-filter"].([]string), tc.want) {
				t.Fatal(dns["fake-ip-filter"])
			}
			if tc.mode == "whitelist" {
				provider := providers["clashtx-fake-ip-whitelist-1"].(map[string]any)
				if dns["fake-ip-filter-mode"] != "rule" || providers["clashtx-fake-ip-whitelist"] != "existing" ||
					!slices.Equal(provider["payload"].([]string), []string{"+.example.com", "*.other.test"}) {
					t.Fatalf("whitelist policy was not preserved: %v %v", dns, providers)
				}
			} else if len(providers) != 2 {
				t.Fatalf("unexpected providers: %v", providers)
			}
		})
	}
	for _, dns := range []map[string]any{{"enhanced-mode": "redir-host"}, {"enhanced-mode": "fake-ip", "enable": false}} {
		if err := applyDirectDNS(map[string]any{"dns": dns}, rules); err != nil || dns["fake-ip-filter"] != nil {
			t.Fatalf("modified DNS outside Fake-IP mode: %v %v", dns, err)
		}
	}
}

func TestInitDirectKeepsExistingEntries(t *testing.T) {
	a := testApp(t)
	if err := os.Remove(a.DirectPath()); err != nil {
		t.Fatal(err)
	}
	if err := a.InitDirect(); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(a.DirectPath()); err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("expected a private DIRECT list: %v %v", info, err)
	}
	want := []byte("example.com\n")
	if err := os.WriteFile(a.DirectPath(), want, 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.InitDirect(); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(a.DirectPath()); err != nil || string(got) != string(want) {
		t.Fatalf("existing DIRECT list changed: %q %v", got, err)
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

func TestDirectExtendedSyntaxProxyListAndInfoNodeFilter(t *testing.T) {
	rules, err := ParseDirect([]byte("=exact.example.com\n~tsinghua\n@geosite:cn\n@geoip:private\n10.0.0.0/8\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"DOMAIN,exact.example.com,DIRECT",
		"DOMAIN-KEYWORD,tsinghua,DIRECT",
		"GEOSITE,cn,DIRECT",
		"GEOIP,private,DIRECT,no-resolve",
		"IP-CIDR,10.0.0.0/8,DIRECT,no-resolve",
	}
	if !slices.Equal(rules, want) {
		t.Fatalf("got %v, want %v", rules, want)
	}

	a := testApp(t)
	if err := os.WriteFile(a.DirectPath(), []byte("tsinghua.edu.cn\n=mirror.local\n10.0.0.0/8\n@geosite:cn\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(a.ProxyListPath(), []byte("openai.com\nchatgpt.com\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c, _ := a.Store.Config()
	v := map[string]any{
		"proxy-groups": []any{
			map[string]any{"name": "MainProxy", "type": "select", "proxies": []any{"NodeA"}},
			map[string]any{"name": "故障转移", "type": "fallback", "proxies": []any{"剩余流量：706 GB", "NodeA"}},
		},
		"rules": []any{"MATCH,MainProxy"},
	}
	b, err := a.Generate(c, v)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := yaml.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	gotRules, _ := stringList(got["rules"], "rules")
	wantRules := []string{
		"DOMAIN-SUFFIX,tsinghua.edu.cn,DIRECT",
		"DOMAIN,mirror.local,DIRECT",
		"IP-CIDR,10.0.0.0/8,DIRECT,no-resolve",
		"GEOSITE,cn,DIRECT",
		"DOMAIN-SUFFIX,openai.com,MainProxy",
		"DOMAIN-SUFFIX,chatgpt.com,MainProxy",
		"MATCH,MainProxy",
	}
	if !slices.Equal(gotRules, wantRules) {
		t.Fatalf("rules mismatch:\ngot:  %v\nwant: %v", gotRules, wantRules)
	}
	// Verify info node was filtered from fallback group
	groups := got["proxy-groups"].([]any)
	fb := groups[1].(map[string]any)
	fbProxies, _ := stringList(fb["proxies"], "proxies")
	if !slices.Equal(fbProxies, []string{"NodeA"}) {
		t.Fatalf("info node not filtered from fallback group: %v", fbProxies)
	}
	// Verify direct.txt entries sync into proxy.env NO_PROXY
	c.SystemProxyEnabled = true
	if err := a.SyncProxy(c); err != nil {
		t.Fatal(err)
	}
	envBytes, err := os.ReadFile(filepath.Join(a.Store.Paths.Config, "proxy.env"))
	if err != nil {
		t.Fatal(err)
	}
	envText := string(envBytes)
	if !strings.Contains(envText, ".tsinghua.edu.cn") || !strings.Contains(envText, "mirror.local") || !strings.Contains(envText, "10.0.0.0/8") {
		t.Fatalf("proxy.env missing direct.txt NO_PROXY entries: %s", envText)
	}
}
