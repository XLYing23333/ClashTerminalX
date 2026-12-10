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

func (a *App) DirectPath() string { return filepath.Join(a.Store.Paths.Config, "direct.txt") }

func (s *Store) ensureDirectFile() error {
	f, e := os.OpenFile(filepath.Join(s.Paths.Config, "direct.txt"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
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

func (a *App) InitDirect() error {
	return a.Store.Transaction(func() error {
		if e := a.Store.ensureDirectFile(); e != nil {
			return e
		}
		_, e := a.directContent()
		return e
	})
}

func ParseDirect(b []byte) ([]string, error) {
	if int64(len(b)) > DirectLimit {
		return nil, errors.New("direct.txt exceeds 1 MiB")
	}
	rules := []string{}
	seen := map[string]bool{}
	for i, line := range strings.Split(strings.TrimPrefix(string(b), "\ufeff"), "\n") {
		value := strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
		if value == "" {
			continue
		}
		var rule string
		if ip, e := netip.ParseAddr(value); e == nil && ip.Zone() == "" {
			ip = ip.Unmap()
			kind := "IP-CIDR"
			if ip.Is6() {
				kind = "IP-CIDR6"
			}
			rule = fmt.Sprintf("%s,%s/%d,DIRECT,no-resolve", kind, ip, ip.BitLen())
		} else if prefix, e := netip.ParsePrefix(value); e == nil {
			kind := "IP-CIDR"
			if prefix.Addr().Is6() {
				kind = "IP-CIDR6"
			}
			rule = fmt.Sprintf("%s,%s,DIRECT,no-resolve", kind, prefix.Masked())
		} else {
			domain := strings.ToLower(strings.TrimSuffix(value, "."))
			valid := len(domain) > 0 && len(domain) <= 253
			numeric := true
			for _, r := range domain {
				if r != '.' && (r < '0' || r > '9') {
					numeric = false
				}
				if unicode.IsSpace(r) || unicode.IsControl(r) {
					valid = false
				}
			}
			if numeric {
				valid = false
			}
			for _, label := range strings.Split(domain, ".") {
				if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
					valid = false
				}
				for _, r := range label {
					if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
						valid = false
					}
				}
			}
			if !valid {
				return nil, fmt.Errorf("direct.txt line %d: expected a domain, IP address or CIDR", i+1)
			}
			rule = "DOMAIN-SUFFIX," + domain + ",DIRECT"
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
func (a *App) CheckDirect() ([]string, error) {
	b, e := a.directContent()
	if e != nil {
		return nil, e
	}
	return ParseDirect(b)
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
	v["rules"] = mergeStrings(rules, existing)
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
	if e := requireRoot(); e != nil {
		return e
	}
	unlock, e := a.Store.Lock(".operation.lock")
	if e != nil {
		return e
	}
	defer unlock()
	return a.updateConfig(func(*Config) error { return nil }, false)
}

// Poll bounded content, so atomic replacement and same-size edits are detected.
func (a *App) watchDirect(ctx context.Context, log *BoundedLog) {
	signature := func() string {
		b, e := a.directContent()
		if e != nil {
			return "error:" + e.Error()
		}
		return fmt.Sprintf("%x", sha256.Sum256(b))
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
			e = a.updateConfig(func(*Config) error { return nil }, false)
			unlock()
			applied = next
			if e != nil {
				fmt.Fprintf(log, "DIRECT reload failed: %v\n", e)
			} else {
				fmt.Fprintln(log, "DIRECT rules reloaded.")
			}
		}
	}
}
