package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	for _, k := range []string{"CLASHTX_HOME", "CLASHTX_CONFIG_DIR", "CLASHTX_DATA_DIR", "CLASHTX_CACHE_DIR", "SUDO_UID"} {
		t.Setenv(k, "")
	}
	u, e := user.Current()
	if e != nil {
		t.Fatal(e)
	}
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)
	s, e := NewStore(Owner{uid, gid, u.Username, u.HomeDir}, filepath.Join(t.TempDir(), ".clashtx"))
	if e != nil {
		t.Fatal(e)
	}
	return s
}
func testApp(t *testing.T) *App {
	a := New(testStore(t))
	a.validate = func([]byte) error { return nil }
	return a
}
func TestStoreConcurrentCrossInstance(t *testing.T) {
	s := testStore(t)
	other, e := NewStore(s.Owner, s.Paths.Home)
	if e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			target := s
			if i%2 == 0 {
				target = other
			}
			if e := target.Edit(func(c *Config) error { c.SelectedNodes[strconv.Itoa(i)] = "节点"; return nil }); e != nil {
				t.Error(e)
			}
		}(i)
	}
	wg.Wait()
	c, e := s.Config()
	if e != nil || len(c.SelectedNodes) != 40 {
		t.Fatalf("lost concurrent writes: %d %v", len(c.SelectedNodes), e)
	}
	for _, p := range []string{s.Paths.Home, s.Paths.ConfigFile} {
		st, e := os.Stat(p)
		if e != nil {
			t.Fatal(e)
		}
		if st.Mode().Perm()&0077 != 0 {
			t.Fatalf("public permissions %s", p)
		}
	}
}
func TestCorruptConfigPreserved(t *testing.T) {
	s := testStore(t)
	b := []byte("{broken")
	if e := os.WriteFile(s.Paths.ConfigFile, b, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := s.Config(); e == nil {
		t.Fatal("accepted corrupt JSON")
	}
	got, _ := os.ReadFile(s.Paths.ConfigFile)
	if !bytes.Equal(got, b) {
		t.Fatal("corrupt file changed")
	}
}
func TestSymlinkRejection(t *testing.T) {
	s := testStore(t)
	target := filepath.Join(t.TempDir(), "target")
	os.WriteFile(target, []byte("unchanged"), 0600)
	p := filepath.Join(s.Paths.Config, "link")
	os.Symlink(target, p)
	if e := s.AtomicWrite(p, []byte("changed")); e == nil {
		t.Fatal("accepted symbolic link")
	}
	b, _ := os.ReadFile(target)
	if string(b) != "unchanged" {
		t.Fatal("target overwritten")
	}
	if _, e := s.SubscriptionPath("../escape.yaml"); e == nil {
		t.Fatal("accepted traversal")
	}
}
func TestControllerAndProxyValidation(t *testing.T) {
	for _, v := range []string{"127.0.0.1:19090", "[::1]:19090", "localhost:19090"} {
		if _, e := ControllerAddress(v); e != nil {
			t.Fatal(e)
		}
	}
	for _, v := range []string{"0.0.0.0:19090", "example.com:19090", "127.0.0.1:0", "127.0.0.1:65536", "127.0.0.1:1junk"} {
		if _, e := ControllerAddress(v); e == nil {
			t.Fatalf("accepted %s", v)
		}
	}
	for _, v := range []string{"host;touch", "x\nexport BAD=1", ""} {
		if e := ValidateProxy(v, 7897, "localhost"); e == nil {
			t.Fatalf("accepted host %q", v)
		}
	}
}
func TestScriptTimeoutAndManagedFields(t *testing.T) {
	_, e := ApplyScript(map[string]any{}, []byte("function main(c) { while(true) {} }"), 20*time.Millisecond)
	if e == nil {
		t.Fatal("infinite script succeeded")
	}
	a := testApp(t)
	script := `function main(c) { c.rules=['MATCH,DIRECT']; c.secret='stolen'; c['external-controller']='0.0.0.0:1'; c['log-level']='debug'; c['mixed-port']=1; c.tun={enable:true}; }`
	if e = os.WriteFile(filepath.Join(a.Store.Paths.Config, "global_script.js"), []byte(script), 0600); e != nil {
		t.Fatal(e)
	}
	c, _ := a.Store.Config()
	b, e := a.Generate(c, nil)
	if e != nil {
		t.Fatal(e)
	}
	var v map[string]any
	yaml.Unmarshal(b, &v)
	if v["secret"] != c.Secret || v["external-controller"] != c.ExternalController || v["log-level"] != "warning" || v["mixed-port"] != c.MixedPort {
		t.Fatalf("script changed managed fields: %v", v)
	}
	if v["tun"].(map[string]any)["enable"] != false {
		t.Fatal("script enabled TUN")
	}
	if _, e = ApplyScript(map[string]any{}, []byte("function main(c){return [];}"), time.Second); e == nil {
		t.Fatal("accepted array result")
	}
	if _, e = ApplyScript(map[string]any{}, []byte("function main(c){return require('fs');}"), time.Second); e == nil {
		t.Fatal("filesystem API exposed")
	}
}
func TestSubscriptionValidationRollback(t *testing.T) {
	a := testApp(t)
	payload := "proxies: []\nrules: ['MATCH,DIRECT']\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, payload) }))
	defer server.Close()
	if e := a.SaveSubscription("中文订阅", server.URL); e != nil {
		t.Fatal(e)
	}
	if e := a.Activate("中文订阅"); e != nil {
		t.Fatal(e)
	}
	c, _ := a.Store.Config()
	p, _ := a.Store.SubscriptionPath(c.Subscriptions[0].File)
	before, _ := os.ReadFile(p)
	configBefore, _ := os.ReadFile(a.Store.Paths.ConfigFile)
	generatedBefore, _ := os.ReadFile(a.Store.Paths.Generated)
	a.validate = func([]byte) error { return errors.New("invalid candidate") }
	payload = "proxies: []\nrules: ['MATCH,REJECT']\n"
	if e := a.RefreshSubscription("中文订阅"); e == nil {
		t.Fatal("invalid candidate succeeded")
	}
	after, _ := os.ReadFile(p)
	configAfter, _ := os.ReadFile(a.Store.Paths.ConfigFile)
	generatedAfter, _ := os.ReadFile(a.Store.Paths.Generated)
	if !bytes.Equal(before, after) || !bytes.Equal(configBefore, configAfter) || !bytes.Equal(generatedBefore, generatedAfter) {
		t.Fatal("failed candidate changed committed files")
	}
	payload = "<html>wrong</html>"
	if e := a.RefreshSubscription("中文订阅"); e == nil {
		t.Fatal("HTML accepted")
	}
}
func TestProxyShellQuotingAndTunMutualExclusion(t *testing.T) {
	a := testApp(t)
	c, _ := a.Store.Config()
	c.SystemProxyEnabled = true
	c.SystemProxyNoProxy = "foo'$(touch /tmp/should-never-run)"
	if e := a.SyncProxy(c); e != nil {
		t.Fatal(e)
	}
	b, _ := os.ReadFile(filepath.Join(a.Store.Paths.Config, "proxy.env"))
	if !strings.Contains(string(b), `'"'"'`) {
		t.Fatal("unquoted shell input")
	}
	c.NetworkMode = "tun"
	if e := a.SyncProxy(c); e != nil {
		t.Fatal(e)
	}
	if fileExists(filepath.Join(a.Store.Paths.Config, "proxy.env")) {
		t.Fatal("TUN retained proxy env")
	}
}

func TestNonRootUserModeAllowsSystemRejectsTunAndAvoidsPortConflict(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("non-root user mode test")
	}
	a := testApp(t)
	if a.HasSystemd() {
		t.Fatal("non-root user mode must not use system systemd")
	}
	if err := a.SetNetwork("system"); err != nil {
		t.Fatalf("non-root system mode failed: %v", err)
	}
	if err := a.SetNetwork("tun"); err == nil {
		t.Fatal("non-root TUN mode should be rejected")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:7897")
	if err == nil {
		defer ln.Close()
		u, _ := user.Current()
		uid, _ := strconv.Atoi(u.Uid)
		gid, _ := strconv.Atoi(u.Gid)
		s2, err := NewStore(Owner{uid, gid, u.Username, u.HomeDir}, filepath.Join(t.TempDir(), "fresh"))
		if err != nil {
			t.Fatal(err)
		}
		c2, _ := s2.Config()
		if c2.MixedPort == 7897 {
			t.Fatal("fresh store did not avoid occupied port 7897")
		}
	}
}
func TestBoundedLogAndClean(t *testing.T) {
	a := testApp(t)
	l := &BoundedLog{Store: a.Store, Limit: 64, Backups: 3}
	data := bytes.Repeat([]byte("x"), 1000)
	n, e := io.Copy(l, bytes.NewReader(data))
	if e != nil || n != int64(len(data)) {
		t.Fatalf("log broke output draining: %d %v", n, e)
	}
	entries, e := os.ReadDir(a.Store.Paths.Logs)
	if e != nil {
		t.Fatal(e)
	}
	if len(entries) != 4 {
		t.Fatalf("%d log files", len(entries))
	}
	for _, entry := range entries {
		st, _ := entry.Info()
		if st.Size() > 64 {
			t.Fatal("log exceeds limit")
		}
	}
	_, count, e := a.CleanLogs()
	if e != nil || count != 3 {
		t.Fatalf("clean %d %v", count, e)
	}
	if _, e = l.Write([]byte("recovered")); e != nil {
		t.Fatal(e)
	}
}
func TestIdentityAndListener(t *testing.T) {
	id, e := ProcessIdentity(os.Getpid())
	if e != nil {
		t.Fatal(e)
	}
	if !identityMatches(id) {
		t.Fatal("self identity mismatch")
	}
	id.Start = "0"
	if identityMatches(id) {
		t.Fatal("PID reuse not rejected")
	}
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	if !listenerOwned(os.Getpid(), l.Addr().String()) {
		t.Fatal("own listener not detected")
	}
	if listenerOwned(1, l.Addr().String()) {
		t.Fatal("foreign listener accepted")
	}
}
func TestMigratePreservesSource(t *testing.T) {
	a := testApp(t)
	from := t.TempDir()
	os.MkdirAll(filepath.Join(from, "config", "subscriptions"), 0700)
	old := Defaults()
	old.Subscriptions = []Subscription{{Name: "旧订阅", URL: "https://example.com/sub", File: "legacy.yaml"}}
	active := "旧订阅"
	old.ActiveSubscription = &active
	b, _ := json.Marshal(old)
	os.WriteFile(filepath.Join(from, "config", "config.json"), b, 0600)
	os.WriteFile(filepath.Join(from, "config", "subscriptions", "legacy.yaml"), []byte("proxies: []\n"), 0600)
	os.WriteFile(filepath.Join(from, "config", "global_script.py"), []byte("raise Exception('must not execute')"), 0600)
	if e := a.Migrate(from); e != nil {
		t.Fatal(e)
	}
	c, _ := a.Store.Config()
	if len(c.Subscriptions) != 1 || c.Subscriptions[0].File == "legacy.yaml" || len(c.MigrationWarnings) != 1 {
		t.Fatal("migration incomplete")
	}
	if !fileExists(filepath.Join(from, "config", "subscriptions", "legacy.yaml")) {
		t.Fatal("source deleted")
	}
	if fileExists(a.Store.Paths.PID) {
		t.Fatal("PID imported")
	}
}

func TestIdentitySurvivesAtomicExecutableReplacement(t *testing.T) {
	binary, e := os.ReadFile("/bin/sleep")
	if e != nil {
		t.Fatal(e)
	}
	p := filepath.Join(t.TempDir(), "owned-core")
	if e = os.WriteFile(p, binary, 0700); e != nil {
		t.Fatal(e)
	}
	cmd := exec.Command(p, "60")
	if e = cmd.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	id, e := ProcessIdentity(cmd.Process.Pid)
	if e != nil {
		t.Fatal(e)
	}
	next := p + ".new"
	os.WriteFile(next, binary, 0700)
	if e = os.Rename(next, p); e != nil {
		t.Fatal(e)
	}
	if !identityMatches(id) {
		now, e := ProcessIdentity(cmd.Process.Pid)
		t.Fatalf("package replacement invalidated identity: before=%+v after=%+v error=%v", id, now, e)
	}
}

func TestLogFailureDoesNotBlockAndRecovers(t *testing.T) {
	a := testApp(t)
	path := filepath.Join(a.Store.Paths.Logs, "mihomo.log")
	target := filepath.Join(t.TempDir(), "protected")
	os.WriteFile(target, []byte("keep"), 0600)
	os.Symlink(target, path)
	l := &BoundedLog{Store: a.Store, Limit: 64, Backups: 3}
	if n, e := l.Write([]byte("discard")); e != nil || n != 7 {
		t.Fatalf("log failure blocked drain: %d %v", n, e)
	}
	os.Remove(path)
	if n, e := l.Write([]byte("recovered")); e != nil || n != 9 {
		t.Fatal(n, e)
	}
	b, _ := os.ReadFile(path)
	if string(b) != "recovered" {
		t.Fatal("did not resume logging")
	}
}

func TestOwnerUsesAccountDatabase(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("sudo context")
	}
	u, e := user.Current()
	if e != nil {
		t.Fatal(e)
	}
	t.Setenv("SUDO_UID", u.Uid)
	t.Setenv("SUDO_USER", "untrusted-name")
	t.Setenv("HOME", "/fake-home")
	owner, e := ResolveOwner("")
	if e != nil || owner.Name != u.Username || owner.Home != u.HomeDir {
		t.Fatal(owner, e)
	}
	t.Setenv("SUDO_UID", "not-a-number")
	if _, e = ResolveOwner(""); e == nil {
		t.Fatal("accepted invalid UID")
	}
}

func TestDelayPersistsSuccessfulResult(t *testing.T) {
	a := testApp(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("missing core secret")
		}
		if !strings.HasPrefix(r.URL.Path, "/proxies/中文节点/delay") {
			t.Error(r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"delay":42}`)
	}))
	defer server.Close()
	a.verify = func(Config) error { return nil }
	if e := a.Store.Edit(func(c *Config) error { c.ExternalController = strings.TrimPrefix(server.URL, "http://"); return nil }); e != nil {
		t.Fatal(e)
	}
	if delay, e := a.Delay("中文节点", true); e != nil || delay != 42 {
		t.Fatal(delay, e)
	}
	state, e := a.Store.State()
	if e != nil || state.LastLatency["中文节点"] != 42 {
		t.Fatal(state, e)
	}
}
