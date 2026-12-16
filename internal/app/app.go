package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/sys/unix"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type App struct {
	Store       *Store
	Root        string
	progressMu  sync.Mutex
	progress    Progress
	validate    func([]byte) error
	verify      func(Config) error
	coreMu      sync.Mutex
	coreJob     CoreUpdateStatus
	releaseURL  string
	managedDir  string
	versionMu   sync.Mutex
	versionKey  string
	versionText string
}
type Progress struct {
	Running bool    `json:"running"`
	Done    int     `json:"done"`
	Total   int     `json:"total"`
	Current *string `json:"current"`
	Result  any     `json:"result"`
	Error   *string `json:"error"`
}

func New(store *Store) *App {
	exe, _ := os.Executable()
	root := filepath.Dir(exe)
	if x := os.Getenv("CLASHTX_ROOT"); x != "" {
		root = x
	}
	return &App{Store: store, Root: root}
}
func (a *App) APIWith(c Config, method, path string, body, out any, timeout time.Duration) error {
	if a.verify != nil {
		if e := a.verify(c); e != nil {
			return e
		}
	} else if e := a.AssertOwner(c); e != nil {
		return e
	}
	addr, e := ControllerAddress(c.ExternalController)
	if e != nil {
		return e
	}
	var data []byte
	if body != nil {
		data, e = json.Marshal(body)
		if e != nil {
			return e
		}
	}
	req, e := http.NewRequest(method, "http://"+addr+path, bytes.NewReader(data))
	if e != nil {
		return e
	}
	req.Header.Set("Authorization", "Bearer "+c.Secret)
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: timeout, Transport: &http.Transport{Proxy: nil}}
	defer client.CloseIdleConnections()
	res, e := client.Do(req)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return fmt.Errorf("Mihomo API returned %d", res.StatusCode)
	}
	if out != nil {
		return json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(out)
	}
	io.Copy(io.Discard, res.Body)
	return nil
}
func (a *App) API(method, path string, body, out any) error {
	c, e := a.Store.Config()
	if e != nil {
		return e
	}
	return a.APIWith(c, method, path, body, out, 15*time.Second)
}
func (a *App) Update(change func(*Config) error) error {
	unlock, e := a.Store.Lock(".operation.lock")
	if e != nil {
		return e
	}
	defer unlock()
	return a.update(change)
}
func (a *App) update(change func(*Config) error) error { return a.updateConfig(change, true) }
func (a *App) updateConfig(change func(*Config) error, syncProxy bool) error {
	return a.Store.Transaction(func() error {
		old, e := a.Store.loadConfig()
		if e != nil {
			return e
		}
		raw, _ := json.Marshal(old)
		var next Config
		_ = json.Unmarshal(raw, &next)
		if e = change(&next); e != nil {
			return e
		}
		if e = ValidateConfig(next); e != nil {
			return e
		}
		if next.NetworkMode == "tun" {
			if e = a.CheckTun(); e != nil {
				return e
			}
		}
		generated, e := a.Generate(next, nil)
		if e != nil {
			return e
		}
		if a.validate != nil {
			e = a.validate(generated)
		} else {
			e = a.ValidateRuntime(generated)
		}
		if e != nil {
			return e
		}
		previous, readErr := ReadRegular(a.Store.Paths.Generated, 32<<20)
		if readErr != nil && !os.IsNotExist(readErr) {
			return readErr
		}
		active := a.Active()
		restore := func() {
			if readErr == nil {
				_ = a.Store.AtomicWrite(a.Store.Paths.Generated, previous)
			} else {
				_ = os.Remove(a.Store.Paths.Generated)
			}
			if active {
				_ = a.APIWith(old, "PUT", "/configs?force=true", map[string]string{"path": a.Store.Paths.Generated}, nil, 15*time.Second)
			}
		}
		if e = a.Store.AtomicWrite(a.Store.Paths.Generated, generated); e != nil {
			return e
		}
		if active {
			if e = a.APIWith(old, "PUT", "/configs?force=true", map[string]string{"path": a.Store.Paths.Generated}, nil, 15*time.Second); e != nil {
				restore()
				return fmt.Errorf("reload failed; previous configuration restored: %w", e)
			}
		}
		if syncProxy {
			if e = a.SyncProxy(next); e != nil {
				restore()
				_ = a.SyncProxy(old)
				return e
			}
		}
		if e = a.Store.saveConfig(next); e != nil {
			restore()
			if syncProxy {
				_ = a.SyncProxy(old)
			}
			return e
		}
		return nil
	})
}
func (a *App) Download(raw string) ([]byte, error) {
	if e := subscriptionURL(raw); e != nil {
		return nil, e
	}
	req, e := http.NewRequest("GET", raw, nil)
	if e != nil {
		return nil, e
	}
	req.Header.Set("User-Agent", "clash-verge/v2.2.3 mihomo")
	req.Header.Set("Accept", "text/yaml, application/yaml, text/plain, */*")
	client := &http.Client{Timeout: 45 * time.Second}
	res, e := client.Do(req)
	if e != nil {
		return nil, errors.New("subscription download failed (URL hidden)")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("subscription server returned HTTP %d", res.StatusCode)
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, (16<<20)+1))
	if e != nil {
		return nil, e
	}
	if len(b) > 16<<20 {
		return nil, errors.New("subscription exceeds 16 MiB")
	}
	_, e = ParseSubscription(b)
	return b, e
}
func (a *App) SaveSubscription(name, rawURL string) error {
	name = strings.TrimSpace(name)
	rawURL = strings.TrimSpace(rawURL)
	if name == "" {
		return errors.New("subscription name is required")
	}
	b, e := a.Download(rawURL)
	if e != nil {
		return e
	}
	unlock, e := a.Store.Lock(".operation.lock")
	if e != nil {
		return e
	}
	defer unlock()
	c, e := a.Store.Config()
	if e != nil {
		return e
	}
	filename := randomToken(16) + ".yaml"
	for _, sub := range c.Subscriptions {
		if sub.Name == name {
			filename = sub.File
		}
	}
	p, e := a.Store.SubscriptionPath(filename)
	if e != nil {
		return e
	}
	previous, oldErr := ReadRegular(p, 16<<20)
	if oldErr != nil && !os.IsNotExist(oldErr) {
		return oldErr
	}
	if e = a.Store.AtomicWrite(p, b); e != nil {
		return e
	}
	now := time.Now().UTC().Format(time.RFC3339)
	e = a.update(func(c *Config) error {
		for i, sub := range c.Subscriptions {
			if sub.Name == name {
				c.Subscriptions[i] = Subscription{name, rawURL, filename, &now}
				return nil
			}
		}
		c.Subscriptions = append(c.Subscriptions, Subscription{name, rawURL, filename, &now})
		return nil
	})
	if e != nil {
		if oldErr == nil {
			_ = a.Store.AtomicWrite(p, previous)
		} else {
			_ = os.Remove(p)
		}
	}
	return e
}
func (a *App) RefreshSubscription(name string) error {
	c, e := a.Store.Config()
	if e != nil {
		return e
	}
	for _, sub := range c.Subscriptions {
		if sub.Name == name {
			return a.SaveSubscription(name, sub.URL)
		}
	}
	return errors.New("subscription not found")
}
func (a *App) Activate(name string) error {
	return a.Update(func(c *Config) error {
		for _, s := range c.Subscriptions {
			if s.Name == name {
				c.ActiveSubscription = &name
				return nil
			}
		}
		return errors.New("subscription not found")
	})
}
func (a *App) DeleteSubscription(name string) error {
	var file string
	e := a.Update(func(c *Config) error {
		for i, s := range c.Subscriptions {
			if s.Name == name {
				file = s.File
				c.Subscriptions = append(c.Subscriptions[:i], c.Subscriptions[i+1:]...)
				if c.ActiveSubscription != nil && *c.ActiveSubscription == name {
					c.ActiveSubscription = nil
				}
				return nil
			}
		}
		return errors.New("subscription not found")
	})
	if e != nil {
		return e
	}
	p, e := a.Store.SubscriptionPath(file)
	if e != nil {
		return e
	}
	e = os.Remove(p)
	if os.IsNotExist(e) {
		return nil
	}
	return e
}
func (a *App) Subscriptions() ([]map[string]any, error) {
	c, e := a.Store.Config()
	if e != nil {
		return nil, e
	}
	rows := []map[string]any{}
	for _, s := range c.Subscriptions {
		rows = append(rows, map[string]any{"name": s.Name, "url": s.URL, "updated_at": s.UpdatedAt, "active": c.ActiveSubscription != nil && s.Name == *c.ActiveSubscription, "warnings": c.MigrationWarnings})
	}
	return rows, nil
}
func (a *App) RefreshAll() map[string]any {
	c, e := a.Store.Config()
	success := []string{}
	failed := []map[string]string{}
	if e != nil {
		return map[string]any{"error": e.Error()}
	}
	for _, s := range c.Subscriptions {
		if e = a.RefreshSubscription(s.Name); e != nil {
			failed = append(failed, map[string]string{"name": s.Name, "error": e.Error()})
		} else {
			success = append(success, s.Name)
		}
	}
	return map[string]any{"successful": success, "failed": failed, "success_count": len(success), "failure_count": len(failed), "message": "Subscriptions refreshed."}
}
func (a *App) CoreVersion() string {
	a.versionMu.Lock()
	defer a.versionMu.Unlock()
	path := a.CorePath()
	st, e := os.Stat(path)
	if e != nil {
		return ""
	}
	key := fmt.Sprintf("%s:%d:%d:%v", path, st.Size(), st.ModTime().UnixNano(), st.Sys())
	if key == a.versionKey {
		return a.versionText
	}
	b, e := commandOutput(3*time.Second, path, "-v")
	if e != nil {
		return ""
	}
	a.versionKey = key
	a.versionText = strings.Split(strings.TrimSpace(string(b)), "\n")[0]
	return a.versionText
}
func (a *App) Dashboard() map[string]any {
	c, e := a.Store.Config()
	if e != nil {
		return map[string]any{"error": e.Error()}
	}
	node := "No node selected"
	if c.ActiveNodeGroup != nil {
		if x := c.SelectedNodes[*c.ActiveNodeGroup]; x != "" {
			node = *c.ActiveNodeGroup + " -> " + x
		}
	}
	if node == "No node selected" {
		keys := make([]string, 0, len(c.SelectedNodes))
		for k := range c.SelectedNodes {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if len(keys) > 0 {
			node = keys[0] + " -> " + c.SelectedNodes[keys[0]]
		}
	}
	return map[string]any{"active": a.Active(), "installed": fileExists(a.CorePath()), "mode": c.ProxyMode, "network_mode": c.NetworkMode, "proxy_host": c.SystemProxyHost, "proxy_port": c.MixedPort, "subscription": c.ActiveSubscription, "node": node, "core_version": a.CoreVersion(), "language": c.Language}
}
func (a *App) Traffic() map[string]int {
	v := map[string]int{"up": 0, "down": 0}
	_ = a.API("GET", "/traffic", nil, &v)
	return map[string]int{"up": v["up"], "down": v["down"]}
}
func fileExists(p string) bool { _, e := os.Stat(p); return e == nil }
func (a *App) CheckTun() error {
	if e := requireRoot(); e != nil {
		return e
	}
	header := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}
	var caps [2]unix.CapUserData
	if e := unix.Capget(&header, &caps[0]); e != nil {
		return e
	}
	if caps[0].Effective&(1<<unix.CAP_NET_ADMIN) == 0 {
		return errors.New("CAP_NET_ADMIN is unavailable; permit network administration for TUN")
	}
	st, e := os.Stat("/dev/net/tun")
	if e != nil || st.Mode()&os.ModeCharDevice == 0 {
		return errors.New("/dev/net/tun is unavailable; enable the TUN device on this system")
	}
	f, e := os.OpenFile("/dev/net/tun", os.O_RDWR, 0)
	if e != nil {
		return e
	}
	return f.Close()
}
func quoteShell(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
func (a *App) SyncProxy(c Config) error {
	p := filepath.Join(a.Store.Paths.Config, "proxy.env")
	if c.NetworkMode == "tun" || !c.SystemProxyEnabled {
		if e := rejectSymlinks(p); e != nil {
			return e
		}
		if e := os.Remove(p); e != nil && !os.IsNotExist(e) {
			return e
		}
		a.gnome(c, false)
		return nil
	}
	if e := ValidateProxy(c.SystemProxyHost, c.MixedPort, c.SystemProxyNoProxy); e != nil {
		return e
	}
	host := c.SystemProxyHost
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	httpURL := "http://" + net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(c.MixedPort))
	socksURL := "socks5://" + net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(c.MixedPort))
	noProxy := mergeNoProxy(c.SystemProxyNoProxy, a.DirectNoProxyEntries())
	values := map[string]string{"http_proxy": httpURL, "https_proxy": httpURL, "all_proxy": socksURL, "HTTP_PROXY": httpURL, "HTTPS_PROXY": httpURL, "ALL_PROXY": socksURL, "no_proxy": noProxy, "NO_PROXY": noProxy}
	var b strings.Builder
	for _, k := range []string{"http_proxy", "https_proxy", "all_proxy", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "no_proxy", "NO_PROXY"} {
		fmt.Fprintf(&b, "export %s=%s\n", k, quoteShell(values[k]))
	}
	desired := []byte(b.String())
	if existing, err := ReadRegular(p, 1<<20); err == nil && bytes.Equal(existing, desired) {
		return nil
	}
	if e := a.Store.AtomicWrite(p, desired); e != nil {
		return e
	}
	a.gnome(c, true)
	return nil
}
func (a *App) gnome(c Config, enable bool) {
	if _, e := exec.LookPath("gsettings"); e != nil {
		return
	}
	uid := strconv.Itoa(a.Store.Owner.UID)
	if !fileExists("/run/user/" + uid + "/bus") {
		return
	}
	run := func(args ...string) {
		ctx, cancel := timeoutContext(2 * time.Second)
		defer cancel()
		var cmd *exec.Cmd
		if os.Geteuid() == 0 {
			cmd = exec.CommandContext(ctx, "runuser", append([]string{"-u", a.Store.Owner.Name, "--", "env", "XDG_RUNTIME_DIR=/run/user/" + uid, "DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/" + uid + "/bus", "gsettings"}, args...)...)
		} else {
			cmd = exec.CommandContext(ctx, "gsettings", args...)
			cmd.Env = append(os.Environ(), "XDG_RUNTIME_DIR=/run/user/"+uid, "DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/"+uid+"/bus")
		}
		_ = cmd.Run()
	}
	mode := "none"
	if enable {
		mode = "manual"
		for _, kind := range []string{"http", "https", "socks"} {
			run("set", "org.gnome.system.proxy."+kind, "host", c.SystemProxyHost)
			run("set", "org.gnome.system.proxy."+kind, "port", strconv.Itoa(c.MixedPort))
		}
	}
	run("set", "org.gnome.system.proxy", "mode", mode)
}
func (a *App) Network() map[string]any {
	c, e := a.Store.Config()
	if e != nil {
		return map[string]any{"error": e.Error()}
	}
	p := filepath.Join(a.Store.Paths.Config, "proxy.env")
	conn, e := net.DialTimeout("tcp", net.JoinHostPort(c.SystemProxyHost, strconv.Itoa(c.MixedPort)), 300*time.Millisecond)
	listening := e == nil
	if conn != nil {
		conn.Close()
	}
	proxy := map[string]any{"enabled": c.SystemProxyEnabled, "host": c.SystemProxyHost, "port": c.MixedPort, "no_proxy": c.SystemProxyNoProxy, "env_file": p, "env_exists": fileExists(p), "gnome_mode": a.GnomeMode(), "port_listening": listening}
	return map[string]any{"mode": c.NetworkMode, "system_proxy_allowed": c.NetworkMode != "tun", "proxy": proxy, "tun": map[string]any{"enabled": c.TunEnabled, "device_available": fileExists("/dev/net/tun"), "capabilities_ready": os.Geteuid() == 0, "tools_dir": "/dev/net", "ensure_script": "", "stack": "system", "message": "TUN requires root and /dev/net/tun."}}
}
func (a *App) SetNetwork(mode string) error {
	return a.Update(func(c *Config) error {
		if mode != "tun" && mode != "system" {
			return errors.New("network mode must be system or tun")
		}
		c.NetworkMode = mode
		c.TunEnabled = mode == "tun"
		c.SystemProxyEnabled = mode == "system"
		return nil
	})
}
func (a *App) SetProxy(enabled bool) error {
	return a.Update(func(c *Config) error {
		if enabled && c.NetworkMode == "tun" {
			return errors.New("TUN is active; switch to system mode first")
		}
		c.SystemProxyEnabled = enabled
		return nil
	})
}
func (a *App) ApplyProxy(host string, port int, noProxy string) error {
	return a.Update(func(c *Config) error {
		if c.NetworkMode == "tun" {
			return errors.New("TUN is active; switch to system mode first")
		}
		c.SystemProxyHost = host
		c.MixedPort = port
		c.SystemProxyNoProxy = noProxy
		return ValidateProxy(host, port, noProxy)
	})
}
func (a *App) SetMode(mode string) error {
	return a.Update(func(c *Config) error { c.ProxyMode = mode; return nil })
}
func (a *App) SetSort(mode string) error {
	return a.Store.Edit(func(c *Config) error { c.SortMode = mode; return nil })
}
func (a *App) SetGroup(group string) error {
	return a.Store.Edit(func(c *Config) error { c.ActiveNodeGroup = &group; return nil })
}
func (a *App) SetLanguage(lang string) error {
	if lang != "en" && lang != "zh" {
		return errors.New("language must be en or zh")
	}
	return a.Store.Edit(func(c *Config) error { c.Language = lang; return nil })
}
func (a *App) Enabled(kind string) bool {
	if !a.HasSystemd() {
		return false
	}
	_, e := commandOutput(3*time.Second, "systemctl", "is-enabled", "--quiet", a.Unit(kind))
	return e == nil
}
func (a *App) Status() map[string]any {
	return map[string]any{"active": a.Active(), "installed": fileExists(a.CorePath()), "enabled": a.Enabled("core"), "web_enabled": a.Enabled("web"), "home": a.Store.Paths.Home, "log": filepath.Join(a.Store.Paths.Logs, "mihomo.log")}
}

func (a *App) GnomeMode() any {
	uid := strconv.Itoa(a.Store.Owner.UID)
	if !fileExists("/run/user/" + uid + "/bus") {
		return nil
	}
	if _, e := exec.LookPath("gsettings"); e != nil {
		return nil
	}
	var b []byte
	var e error
	if os.Geteuid() == 0 {
		b, e = commandOutput(2*time.Second, "runuser", "-u", a.Store.Owner.Name, "--", "env", "XDG_RUNTIME_DIR=/run/user/"+uid, "DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/"+uid+"/bus", "gsettings", "get", "org.gnome.system.proxy", "mode")
	} else {
		ctx, cancel := timeoutContext(2 * time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "gsettings", "get", "org.gnome.system.proxy", "mode")
		cmd.Env = append(os.Environ(), "XDG_RUNTIME_DIR=/run/user/"+uid, "DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/"+uid+"/bus")
		b, e = cmd.Output()
	}
	if e != nil {
		return nil
	}
	return strings.Trim(strings.TrimSpace(string(b)), "'")
}

func mergeNoProxy(base string, extra []string) string {
	parts := []string{}
	seen := map[string]bool{}
	for _, item := range strings.Split(base, ",") {
		item = strings.TrimSpace(item)
		if item != "" && !seen[item] {
			seen[item] = true
			parts = append(parts, item)
		}
	}
	for _, item := range extra {
		item = strings.TrimSpace(item)
		if item != "" && !seen[item] {
			seen[item] = true
			parts = append(parts, item)
		}
	}
	return strings.Join(parts, ",")
}

type AIProbe struct {
	Name       string `json:"name"`
	URL        string `json:"url"`
	OK         bool   `json:"ok"`
	StatusCode int    `json:"status_code,omitempty"`
	LatencyMs  int64  `json:"latency_ms"`
	Error      string `json:"error,omitempty"`
}

func (a *App) CheckAI() ([]AIProbe, error) {
	c, e := a.Store.Config()
	if e != nil {
		return nil, e
	}
	var proxyFunc func(*http.Request) (*url.URL, error)
	if c.NetworkMode != "tun" {
		u, err := url.Parse("http://" + net.JoinHostPort(c.SystemProxyHost, strconv.Itoa(c.MixedPort)))
		if err != nil {
			return nil, err
		}
		proxyFunc = http.ProxyURL(u)
	}
	targets := []struct {
		name, targetURL string
		okCodes         map[int]bool
	}{
		{"OpenAI API", "https://api.openai.com/v1/models", map[int]bool{200: true, 401: true}},
		{"Codex Backend", "https://chatgpt.com/backend-api/codex/responses", map[int]bool{200: true, 401: true, 405: true}},
		{"Anthropic API", "https://api.anthropic.com/v1/messages", map[int]bool{200: true, 400: true, 401: true, 405: true}},
		{"GitHub", "https://api.github.com", map[int]bool{200: true, 301: true, 302: true, 403: true}},
	}
	results := make([]AIProbe, len(targets))
	var wg sync.WaitGroup
	for i, tgt := range targets {
		wg.Add(1)
		go func(idx int, name, targetURL string, okCodes map[int]bool) {
			defer wg.Done()
			start := time.Now()
			tr := &http.Transport{Proxy: proxyFunc, DialContext: (&net.Dialer{Timeout: 6 * time.Second}).DialContext, TLSHandshakeTimeout: 6 * time.Second}
			client := &http.Client{Transport: tr, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			defer tr.CloseIdleConnections()
			req, err := http.NewRequest("HEAD", targetURL, nil)
			if err != nil {
				results[idx] = AIProbe{Name: name, URL: targetURL, LatencyMs: time.Since(start).Milliseconds(), Error: err.Error()}
				return
			}
			req.Header.Set("User-Agent", "ClashTerminalX/"+Version)
			res, err := client.Do(req)
			ms := time.Since(start).Milliseconds()
			if err != nil {
				results[idx] = AIProbe{Name: name, URL: targetURL, LatencyMs: ms, Error: err.Error()}
				return
			}
			io.Copy(io.Discard, res.Body)
			res.Body.Close()
			ok := okCodes[res.StatusCode]
			errMsg := ""
			if !ok {
				errMsg = fmt.Sprintf("HTTP %d (region blocked or proxy error)", res.StatusCode)
			}
			results[idx] = AIProbe{Name: name, URL: targetURL, OK: ok, StatusCode: res.StatusCode, LatencyMs: ms, Error: errMsg}
		}(i, tgt.name, tgt.targetURL, tgt.okCodes)
	}
	wg.Wait()
	return results, nil
}
