package app

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

const DirectLimit int64 = 1 << 20

func (a *App) DirectPath() string    { return filepath.Join(a.Store.Paths.Config, "direct.txt") }
func (a *App) ProxyListPath() string { return filepath.Join(a.Store.Paths.Config, "proxy.txt") }

func (s *Store) ensureRuleFile(name string) error {
	f, e := os.OpenFile(filepath.Join(s.Paths.Config, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if os.IsExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	if os.Geteuid() == 0 {
		e = f.Chown(s.Owner.UID, s.Owner.GID)
	}
	if e == nil {
		e = f.Sync()
	}
	return errors.Join(e, f.Close())
}

func (s *Store) ensureDirectFile() error {
	return s.ensureRuleFile("direct.txt")
}

func (a *App) InitDirect() error {
	return a.Store.Transaction(func() error {
		if e := a.Store.ensureDirectFile(); e != nil {
			return e
		}
		_, e := a.directContent()
		return e
	})
}

func (a *App) InitProxyList() error {
	return a.Store.Transaction(func() error {
		if e := a.Store.ensureRuleFile("proxy.txt"); e != nil {
			return e
		}
		_, e := a.proxyListContent()
		return e
	})
}

func validateDomainName(domain string) bool {
	if len(domain) == 0 || len(domain) > 253 {
		return false
	}
	numeric := true
	for _, r := range domain {
		if r != '.' && (r < '0' || r > '9') {
			numeric = false
		}
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	if numeric {
		return false
	}
	for _, label := range strings.Split(domain, ".") {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}

func validateGeoTag(tag string, allowBang bool) bool {
	if len(tag) == 0 || len(tag) > 64 {
		return false
	}
	for _, r := range tag {
		ok := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_'
		if allowBang && (r == '!' || r == '@') {
			ok = true
		}
		if !ok {
			return false
		}
	}
	return true
}

func validateKeyword(kw string) bool {
	if len(kw) == 0 || len(kw) > 128 {
		return false
	}
	for _, r := range kw {
		if r <= 32 || r >= 127 || r == ',' {
			return false
		}
	}
	return true
}

func ParseDirect(b []byte) ([]string, error) {
	return parseRuleList(b, "DIRECT", "direct.txt")
}

func ParseProxyList(b []byte, target string) ([]string, error) {
	if target == "" {
		target = "PROXY"
	}
	return parseRuleList(b, target, "proxy.txt")
}

func parseRuleList(b []byte, target, fileLabel string) ([]string, error) {
	if int64(len(b)) > DirectLimit {
		return nil, fmt.Errorf("%s exceeds 1 MiB", fileLabel)
	}
	rules := []string{}
	seen := map[string]bool{}
	for i, line := range strings.Split(strings.TrimPrefix(string(b), "\ufeff"), "\n") {
		value := strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
		if value == "" {
			continue
		}
		var rule string
		switch {
		case strings.HasPrefix(strings.ToLower(value), "@geosite:"):
			tag := strings.ToLower(strings.TrimSpace(value[len("@geosite:"):]))
			if !validateGeoTag(tag, true) {
				return nil, fmt.Errorf("%s line %d: invalid @geosite tag", fileLabel, i+1)
			}
			rule = fmt.Sprintf("GEOSITE,%s,%s", tag, target)
		case strings.HasPrefix(strings.ToLower(value), "@geoip:"):
			tag := strings.ToLower(strings.TrimSpace(value[len("@geoip:"):]))
			if !validateGeoTag(tag, false) {
				return nil, fmt.Errorf("%s line %d: invalid @geoip tag", fileLabel, i+1)
			}
			rule = fmt.Sprintf("GEOIP,%s,%s,no-resolve", tag, target)
		case strings.HasPrefix(value, "="):
			domain := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(value[1:]), "."))
			if !validateDomainName(domain) {
				return nil, fmt.Errorf("%s line %d: expected an exact domain after '='", fileLabel, i+1)
			}
			rule = fmt.Sprintf("DOMAIN,%s,%s", domain, target)
		case strings.HasPrefix(value, "~"):
			kw := strings.ToLower(strings.TrimSpace(value[1:]))
			if !validateKeyword(kw) {
				return nil, fmt.Errorf("%s line %d: expected a valid domain keyword after '~'", fileLabel, i+1)
			}
			rule = fmt.Sprintf("DOMAIN-KEYWORD,%s,%s", kw, target)
		default:
			if ip, e := netip.ParseAddr(value); e == nil && ip.Zone() == "" {
				ip = ip.Unmap()
				kind := "IP-CIDR"
				if ip.Is6() {
					kind = "IP-CIDR6"
				}
				rule = fmt.Sprintf("%s,%s/%d,%s,no-resolve", kind, ip, ip.BitLen(), target)
			} else if prefix, e := netip.ParsePrefix(value); e == nil {
				kind := "IP-CIDR"
				if prefix.Addr().Is6() {
					kind = "IP-CIDR6"
				}
				rule = fmt.Sprintf("%s,%s,%s,no-resolve", kind, prefix.Masked(), target)
			} else {
				domain := strings.ToLower(strings.TrimSuffix(value, "."))
				if !validateDomainName(domain) {
					return nil, fmt.Errorf("%s line %d: expected a domain, IP address or CIDR", fileLabel, i+1)
				}
				rule = fmt.Sprintf("DOMAIN-SUFFIX,%s,%s", domain, target)
			}
		}
		if !seen[rule] {
			seen[rule] = true
			rules = append(rules, rule)
		}
	}
	return rules, nil
}

func (a *App) directContent() ([]byte, error) {
	b, e := ReadRegular(a.DirectPath(), DirectLimit)
	if os.IsNotExist(e) {
		return nil, nil
	}
	return b, e
}

func (a *App) proxyListContent() ([]byte, error) {
	b, e := ReadRegular(a.ProxyListPath(), DirectLimit)
	if os.IsNotExist(e) {
		return nil, nil
	}
	return b, e
}

func (a *App) CheckDirect() ([]string, error) {
	b, e := a.directContent()
	if e != nil {
		return nil, e
	}
	return ParseDirect(b)
}

func (a *App) CheckProxyList() ([]string, error) {
	b, e := a.proxyListContent()
	if e != nil {
		return nil, e
	}
	return ParseProxyList(b, "PROXY")
}

// DirectEntries returns normalized non-comment entries from direct.txt for CLI/TUI display.
func (a *App) DirectEntries() ([]string, error) {
	return a.readRuleEntries(a.DirectPath())
}

// ProxyEntries returns normalized non-comment entries from proxy.txt for CLI/TUI display.
func (a *App) ProxyEntries() ([]string, error) {
	return a.readRuleEntries(a.ProxyListPath())
}

func (a *App) readRuleEntries(path string) ([]string, error) {
	b, e := ReadRegular(path, DirectLimit)
	if os.IsNotExist(e) {
		return []string{}, nil
	}
	if e != nil {
		return nil, e
	}
	entries := []string{}
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.TrimPrefix(string(b), "\ufeff"), "\n") {
		value := strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
		if value != "" && !seen[value] {
			seen[value] = true
			entries = append(entries, value)
		}
	}
	return entries, nil
}

// DirectNoProxyEntries returns domains, IPs, and CIDRs from direct.txt suitable for NO_PROXY.
func (a *App) DirectNoProxyEntries() []string {
	rules, e := a.CheckDirect()
	if e != nil || len(rules) == 0 {
		return nil
	}
	out := []string{}
	seen := map[string]bool{}
	add := func(s string) {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, rule := range rules {
		parts := strings.Split(rule, ",")
		if len(parts) < 2 {
			continue
		}
		switch parts[0] {
		case "DOMAIN-SUFFIX":
			add("." + parts[1])
			add(parts[1])
		case "DOMAIN":
			add(parts[1])
		case "IP-CIDR":
			if strings.HasSuffix(parts[1], "/32") {
				add(strings.TrimSuffix(parts[1], "/32"))
			} else {
				add(parts[1])
			}
		case "IP-CIDR6":
			if strings.HasSuffix(parts[1], "/128") {
				add(strings.TrimSuffix(parts[1], "/128"))
			} else {
				add(parts[1])
			}
		}
	}
	return out
}

func (a *App) AddDirectEntry(entry string) error {
	return a.modifyRuleFile(a.DirectPath(), "direct.txt", "DIRECT", entry, true)
}

func (a *App) RemoveDirectEntry(entry string) error {
	return a.modifyRuleFile(a.DirectPath(), "direct.txt", "DIRECT", entry, false)
}

func (a *App) AddProxyEntry(entry string) error {
	return a.modifyRuleFile(a.ProxyListPath(), "proxy.txt", "PROXY", entry, true)
}

func (a *App) RemoveProxyEntry(entry string) error {
	return a.modifyRuleFile(a.ProxyListPath(), "proxy.txt", "PROXY", entry, false)
}

func (a *App) ApplyDirectPreset(preset string) ([]string, error) {
	var items []string
	switch strings.ToLower(strings.TrimSpace(preset)) {
	case "lan":
		items = []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "@geoip:private"}
	case "cn":
		items = []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "@geoip:private", "@geosite:cn", "@geoip:cn"}
	default:
		return nil, errors.New("preset must be 'lan' or 'cn'")
	}
	return items, a.addRuleEntries(a.DirectPath(), "direct.txt", "DIRECT", items)
}

func (a *App) ApplyProxyPreset(preset string) ([]string, error) {
	var items []string
	switch strings.ToLower(strings.TrimSpace(preset)) {
	case "ai":
		items = []string{
			"openai.com", "chatgpt.com", "oaistatic.com", "oaiusercontent.com",
			"anthropic.com", "claude.ai", "generativelanguage.googleapis.com",
			"github.com", "githubusercontent.com", "huggingface.co",
		}
	default:
		return nil, errors.New("preset must be 'ai'")
	}
	return items, a.addRuleEntries(a.ProxyListPath(), "proxy.txt", "PROXY", items)
}

func (a *App) addRuleEntries(path, label, target string, items []string) error {
	unlock, e := a.Store.Lock(".operation.lock")
	if e != nil {
		return e
	}
	defer unlock()
	b, e := ReadRegular(path, DirectLimit)
	if e != nil && !os.IsNotExist(e) {
		return e
	}
	existing := map[string]bool{}
	for _, line := range strings.Split(strings.TrimPrefix(string(b), "\ufeff"), "\n") {
		val := strings.ToLower(strings.TrimSpace(strings.SplitN(line, "#", 2)[0]))
		if val != "" {
			existing[val] = true
		}
	}
	var out strings.Builder
	trimmed := strings.TrimRight(string(b), "\r\n")
	if trimmed != "" {
		out.WriteString(trimmed)
		out.WriteByte('\n')
	}
	for _, item := range items {
		v := strings.TrimSpace(item)
		if v == "" || existing[strings.ToLower(v)] {
			continue
		}
		existing[strings.ToLower(v)] = true
		out.WriteString(v)
		out.WriteByte('\n')
	}
	candidate := []byte(out.String())
	if _, e := parseRuleList(candidate, target, label); e != nil {
		return e
	}
	if e := a.Store.AtomicWrite(path, candidate); e != nil {
		return e
	}
	return a.updateConfig(func(*Config) error { return nil }, true)
}

func (a *App) modifyRuleFile(path, label, target, entry string, add bool) error {
	entry = strings.TrimSpace(entry)
	if entry == "" {
		return errors.New("rule entry is required")
	}
	if add {
		if _, e := parseRuleList([]byte(entry+"\n"), target, label); e != nil {
			return e
		}
		return a.addRuleEntries(path, label, target, []string{entry})
	}
	unlock, e := a.Store.Lock(".operation.lock")
	if e != nil {
		return e
	}
	defer unlock()
	b, e := ReadRegular(path, DirectLimit)
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	needle := strings.ToLower(entry)
	lines := []string{}
	removed := false
	for _, line := range strings.Split(strings.TrimPrefix(string(b), "\ufeff"), "\n") {
		val := strings.ToLower(strings.TrimSpace(strings.SplitN(line, "#", 2)[0]))
		if val == needle {
			removed = true
			continue
		}
		lines = append(lines, line)
	}
	if !removed {
		return fmt.Errorf("entry %q not found in %s", entry, label)
	}
	content := strings.TrimRight(strings.Join(lines, "\n"), "\n")
	if content != "" {
		content += "\n"
	}
	if e := a.Store.AtomicWrite(path, []byte(content)); e != nil {
		return e
	}
	return a.updateConfig(func(*Config) error { return nil }, true)
}

func pickPrimaryProxyGroup(v map[string]any, preferred *string) string {
	groups, _ := v["proxy-groups"].([]any)
	if len(groups) == 0 {
		return ""
	}
	firstSelector := ""
	firstAny := ""
	for _, item := range groups {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m["name"].(string)
		typ, _ := m["type"].(string)
		if name == "" {
			continue
		}
		if firstAny == "" {
			firstAny = name
		}
		if preferred != nil && *preferred != "" && name == *preferred && name != "GLOBAL" {
			return name
		}
		if strings.EqualFold(typ, "select") && name != "GLOBAL" && name != "自动选择" && name != "故障转移" && firstSelector == "" {
			firstSelector = name
		}
	}
	if firstSelector != "" {
		return firstSelector
	}
	return firstAny
}

func (a *App) applyDirect(v map[string]any) error {
	rules, e := a.CheckDirect()
	if e != nil {
		return e
	}
	existing, e := stringList(v["rules"], "rules")
	if e != nil {
		return e
	}
	if e = applyDirectDNS(v, rules); e != nil {
		return e
	}
	proxyBytes, e := a.proxyListContent()
	if e != nil {
		return e
	}
	var proxyRules []string
	if len(proxyBytes) > 0 {
		var preferred *string
		if c, err := a.Store.loadConfig(); err == nil {
			preferred = c.ActiveNodeGroup
		}
		target := pickPrimaryProxyGroup(v, preferred)
		if target != "" {
			proxyRules, e = ParseProxyList(proxyBytes, target)
			if e != nil {
				return e
			}
		}
	}
	v["rules"] = mergeStrings(rules, proxyRules, existing)
	return nil
}

func stringList(value any, field string) ([]string, error) {
	switch list := value.(type) {
	case nil:
		return nil, nil
	case []string:
		return list, nil
	case []any:
		result := make([]string, 0, len(list))
		for _, x := range list {
			s, ok := x.(string)
			if !ok {
				return nil, fmt.Errorf("%s must contain strings", field)
			}
			result = append(result, s)
		}
		return result, nil
	default:
		return nil, fmt.Errorf("%s must be a list", field)
	}
}

func mergeStrings(lists ...[]string) []string {
	seen := map[string]bool{}
	merged := []string{}
	for _, list := range lists {
		for _, item := range list {
			if !seen[item] {
				seen[item] = true
				merged = append(merged, item)
			}
		}
	}
	return merged
}

func applyDirectDNS(v map[string]any, rules []string) error {
	dns, _ := v["dns"].(map[string]any)
	enhancedMode, _ := dns["enhanced-mode"].(string)
	if !strings.EqualFold(enhancedMode, "fake-ip") || dns["enable"] == false {
		return nil
	}
	var patterns, bypass []string
	for _, rule := range rules {
		if domain, ok := strings.CutPrefix(rule, "DOMAIN-SUFFIX,"); ok {
			domain = strings.TrimSuffix(domain, ",DIRECT")
			patterns = append(patterns, "+."+domain)
			bypass = append(bypass, "DOMAIN-SUFFIX,"+domain+",real-ip")
		} else if domain, ok := strings.CutPrefix(rule, "DOMAIN,"); ok {
			domain = strings.TrimSuffix(domain, ",DIRECT")
			patterns = append(patterns, domain)
			bypass = append(bypass, "DOMAIN,"+domain+",real-ip")
		} else if tag, ok := strings.CutPrefix(rule, "GEOSITE,"); ok {
			tag = strings.TrimSuffix(tag, ",DIRECT")
			patterns = append(patterns, "geosite:"+tag)
			bypass = append(bypass, "GEOSITE,"+tag+",real-ip")
		}
	}
	if len(patterns) == 0 {
		return nil
	}
	filters, e := stringList(dns["fake-ip-filter"], "dns.fake-ip-filter")
	if e != nil {
		return e
	}
	mode, _ := dns["fake-ip-filter-mode"].(string)
	mode = strings.ToLower(mode)
	if dns["fake-ip-filter"] == nil && mode != "rule" {
		// Supplying a list overrides the built-in exclusions of the bundled Mihomo.
		filters = []string{"dns.msftnsci.com", "www.msftnsci.com", "www.msftconnecttest.com"}
	}
	switch mode {
	case "", "blacklist":
		dns["fake-ip-filter"] = mergeStrings(filters, patterns)
	case "rule":
		// Rules are evaluated in order, including any existing MATCH.
		dns["fake-ip-filter"] = mergeStrings(bypass, filters)
	case "whitelist":
		allow, e := fakeIPAllowRules(v, filters)
		if e != nil {
			return e
		}
		dns["fake-ip-filter-mode"] = "rule"
		dns["fake-ip-filter"] = mergeStrings(bypass, allow, []string{"MATCH,real-ip"})
	default:
		return fmt.Errorf("unsupported dns.fake-ip-filter-mode: %v", mode)
	}
	return nil
}

func fakeIPAllowRules(v map[string]any, filters []string) ([]string, error) {
	// A domain provider keeps whitelist wildcard semantics when switching to ordered rules.
	var allow, patterns []string
	for _, filter := range filters {
		kind, names, _ := strings.Cut(filter, ":")
		if names != "" && (strings.EqualFold(kind, "geosite") || strings.EqualFold(kind, "rule-set")) {
			for _, name := range strings.Split(names, ",") {
				allow = append(allow, strings.ToUpper(kind)+","+name+",fake-ip")
			}
		} else {
			patterns = append(patterns, filter)
		}
	}
	if len(patterns) == 0 {
		return allow, nil
	}
	providers, _ := v["rule-providers"].(map[string]any)
	if providers == nil {
		if v["rule-providers"] != nil {
			return nil, errors.New("rule-providers must be a mapping")
		}
		providers = map[string]any{}
		v["rule-providers"] = providers
	}
	const base = "clashtx-fake-ip-whitelist"
	name := base
	for i := 1; ; i++ {
		if _, exists := providers[name]; !exists {
			break
		}
		name = fmt.Sprintf("%s-%d", base, i)
	}
	providers[name] = map[string]any{"type": "inline", "behavior": "domain", "payload": patterns}
	return append(allow, "RULE-SET,"+name+",fake-ip"), nil
}

func (a *App) ReloadDirect() error {
	unlock, e := a.Store.Lock(".operation.lock")
	if e != nil {
		return e
	}
	defer unlock()
	return a.updateConfig(func(*Config) error { return nil }, true)
}

// Poll bounded content for direct.txt and proxy.txt so atomic replacements are detected.
func (a *App) watchDirect(ctx context.Context, log *BoundedLog) {
	signature := func() string {
		b1, e1 := a.directContent()
		if e1 != nil {
			return "error:direct:" + e1.Error()
		}
		b2, e2 := a.proxyListContent()
		if e2 != nil {
			return "error:proxy:" + e2.Error()
		}
		h := sha256.New()
		h.Write(b1)
		h.Write([]byte{0})
		h.Write(b2)
		return fmt.Sprintf("%x", h.Sum(nil))
	}
	previous := signature()
	applied := ""
	changed := time.Now()
	timer := time.NewTicker(time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			next := signature()
			if next != previous {
				previous = next
				changed = time.Now()
				continue
			}
			if next == applied || time.Since(changed) < time.Second {
				continue
			}
			// Daemon shutdown must not wait behind a lifecycle operation holding this lock.
			unlock, e := a.Store.TryLock(".operation.lock")
			if e != nil {
				continue
			}
			e = a.updateConfig(func(*Config) error { return nil }, true)
			unlock()
			applied = next
			if e != nil {
				fmt.Fprintf(log, "Rules reload failed: %v\n", e)
			} else {
				fmt.Fprintln(log, "DIRECT/PROXY rules reloaded.")
			}
		}
	}
}
