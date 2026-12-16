package app

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dop251/goja"
	"gopkg.in/yaml.v3"
)

func ControllerAddress(value string) (string, error) {
	host, port, e := net.SplitHostPort(value)
	if e != nil {
		return "", errors.New("invalid controller address")
	}
	if host == "localhost" {
		host = "127.0.0.1"
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return "", errors.New("controller must bind a loopback IP or localhost")
	}
	var n int
	if _, e = fmt.Sscanf(port, "%d", &n); e != nil || fmt.Sprint(n) != port || n < 1 || n > 65535 {
		return "", errors.New("invalid controller port")
	}
	return net.JoinHostPort(host, port), nil
}
func ValidateConfig(c Config) error {
	if c.ProxyMode != "rule" && c.ProxyMode != "global" && c.ProxyMode != "direct" {
		return errors.New("mode must be rule, global or direct")
	}
	if c.SortMode != "latency" && c.SortMode != "a-z" && c.SortMode != "z-a" {
		return errors.New("invalid sort mode")
	}
	if c.NetworkMode != "system" && c.NetworkMode != "tun" {
		return errors.New("network mode must be system or tun")
	}
	if _, e := ControllerAddress(c.ExternalController); e != nil {
		return e
	}
	return ValidateProxy(c.SystemProxyHost, c.MixedPort, c.SystemProxyNoProxy)
}
func ValidateProxy(host string, port int, noProxy string) error {
	if port < 1 || port > 65535 {
		return errors.New("proxy port must be between 1 and 65535")
	}
	for _, r := range host + noProxy {
		if r < 32 || r == 127 {
			return errors.New("proxy settings contain control characters")
		}
	}
	if net.ParseIP(host) == nil {
		if len(host) > 253 || host == "" {
			return errors.New("invalid proxy host")
		}
		for _, label := range strings.Split(strings.TrimSuffix(host, "."), ".") {
			if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
				return errors.New("invalid proxy host")
			}
			for _, r := range label {
				if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-') {
					return errors.New("invalid proxy host")
				}
			}
		}
	}
	return nil
}
func ParseSubscription(b []byte) (map[string]any, error) {
	var v map[string]any
	if len(b) == 0 {
		return nil, errors.New("subscription is empty")
	}
	if e := yaml.Unmarshal(b, &v); e != nil {
		return nil, fmt.Errorf("invalid subscription YAML: %w", e)
	}
	if v == nil {
		return nil, errors.New("subscription must be a YAML mapping")
	}
	for _, k := range []string{"proxies", "proxy-providers", "proxy-groups"} {
		if _, ok := v[k]; ok {
			return v, nil
		}
	}
	return nil, errors.New("subscription lacks proxies, proxy-providers or proxy-groups")
}
func ApplyScript(config map[string]any, script []byte, timeout time.Duration) (map[string]any, error) {
	vm := goja.New()
	timer := time.AfterFunc(timeout, func() { vm.Interrupt("configuration script timed out") })
	defer timer.Stop()
	if _, e := vm.RunString(string(script)); e != nil {
		return nil, e
	}
	main, ok := goja.AssertFunction(vm.Get("main"))
	if !ok {
		return nil, errors.New("global_script.js must define main(config)")
	}
	obj := vm.ToValue(config)
	v, e := main(goja.Undefined(), obj)
	if e != nil {
		return nil, e
	}
	if goja.IsUndefined(v) || goja.IsNull(v) {
		v = obj
	}
	result, ok := v.Export().(map[string]any)
	if !ok {
		return nil, errors.New("main(config) must return an object or undefined")
	}
	return result, nil
}
func (a *App) CorePath() string {
	if p := os.Getenv("CLASHTX_CORE_PATH"); p != "" {
		return p
	}
	if p := filepath.Join(a.managedCoreDir(), "mihomo"); trustedCore(p) {
		return p
	}
	if p := filepath.Join(a.Root, "lib/mihomo"); fileExists(p) {
		return p
	}
	if _, e := os.Stat("/usr/lib/clashtx/mihomo"); e == nil {
		return "/usr/lib/clashtx/mihomo"
	}
	return filepath.Join(a.Root, "vendor/mihomo/verge-mihomo")
}
func (a *App) EnsureGeodata() error {
	dir := filepath.Join(a.Root, "geodata")
	if !fileExists(dir) {
		dir = "/usr/share/clashtx/geodata"
	}
	if _, e := os.Stat(dir); e != nil {
		dir = filepath.Join(a.Root, "vendor/geodata")
	}
	for _, name := range []string{"geoip.metadb", "geosite.dat"} {
		p := filepath.Join(a.Store.Paths.Config, name)
		if _, e := os.Stat(p); e == nil {
			continue
		}
		b, e := ReadRegular(filepath.Join(dir, name), 128<<20)
		if e != nil {
			return fmt.Errorf("bundled geodata missing: %w", e)
		}
		if e = a.Store.AtomicWrite(p, b); e != nil {
			return e
		}
	}
	return nil
}
func (a *App) Generate(c Config, override map[string]any) ([]byte, error) {
	v := override
	if v == nil && c.ActiveSubscription != nil {
		for _, sub := range c.Subscriptions {
			if sub.Name == *c.ActiveSubscription {
				p, e := a.Store.SubscriptionPath(sub.File)
				if e != nil {
					return nil, e
				}
				b, e := ReadRegular(p, 16<<20)
				if e != nil {
					return nil, e
				}
				v, e = ParseSubscription(b)
				if e != nil {
					return nil, e
				}
				break
			}
		}
		if v == nil {
			return nil, errors.New("active subscription does not exist")
		}
	}
	if v == nil {
		v = map[string]any{"proxies": []any{}, "rules": []any{"MATCH,DIRECT"}}
	}
	scriptPath := filepath.Join(a.Store.Paths.Config, "global_script.js")
	if e := rejectSymlinks(scriptPath); e != nil {
		return nil, e
	}
	if script, e := ReadRegular(scriptPath, 1<<20); e == nil {
		v, e = ApplyScript(v, script, 2*time.Second)
		if e != nil {
			return nil, e
		}
	} else if !os.IsNotExist(e) {
		return nil, e
	}
	if e := a.applyDirect(v); e != nil {
		return nil, e
	}
	filterInfoNodes(v)
	tun, _ := v["tun"].(map[string]any)
	if tun == nil {
		tun = map[string]any{}
	}
	for k, x := range map[string]any{"stack": "system", "auto-route": true, "auto-detect-interface": true} {
		if _, ok := tun[k]; !ok {
			tun[k] = x
		}
	}
	tun["enable"] = c.NetworkMode == "tun"
	v["tun"] = tun
	for k, x := range map[string]any{"mixed-port": c.MixedPort, "mode": c.ProxyMode, "external-controller": c.ExternalController, "secret": c.Secret, "log-level": "warning", "geo-auto-update": false} {
		v[k] = x
	}
	return yaml.Marshal(v)
}
func (a *App) ValidateRuntime(b []byte) error { return a.validateWithCore(a.CorePath(), b) }
func (a *App) validateWithCore(core string, b []byte) error {
	if e := a.EnsureGeodata(); e != nil {
		return e
	}
	f, e := os.CreateTemp(a.Store.Paths.Config, ".candidate-*.yaml")
	if e != nil {
		return e
	}
	p := f.Name()
	defer os.Remove(p)
	if _, e = f.Write(b); e != nil {
		f.Close()
		return e
	}
	f.Close()
	out, e := commandOutput(20*time.Second, core, "-t", "-d", a.Store.Paths.Config, "-f", p)
	if e != nil {
		return fmt.Errorf("Mihomo configuration validation failed: %s", strings.TrimSpace(string(out))+": "+e.Error())
	}
	return nil
}
func filterInfoNodes(v map[string]any) {
	groups, _ := v["proxy-groups"].([]any)
	for _, item := range groups {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		typ, _ := m["type"].(string)
		switch strings.ToLower(typ) {
		case "url-test", "fallback", "load-balance":
		default:
			continue
		}
		raw, ok := m["proxies"].([]any)
		if !ok || len(raw) == 0 {
			continue
		}
		kept := make([]any, 0, len(raw))
		for _, entry := range raw {
			name, ok := entry.(string)
			if !ok || isInfoNode(name) {
				continue
			}
			kept = append(kept, entry)
		}
		if len(kept) > 0 {
			m["proxies"] = kept
		}
	}
}

func isInfoNode(node string) bool {
	for _, marker := range []string{"剩余流量", "距离下次", "套餐到期", "请立即", "更新于", "邀请", "官网", "过期", "重置"} {
		if strings.Contains(node, marker) {
			return true
		}
	}
	return false
}

func subscriptionURL(raw string) error {
	u, e := url.Parse(raw)
	if e != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("subscription URL must use HTTP or HTTPS")
	}
	return nil
}
