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
	existing := []string{}
	switch r := v["rules"].(type) {
	case nil:
	case []string:
		existing = r
	case []any:
		for _, x := range r {
			s, ok := x.(string)
			if !ok {
				return errors.New("rules must contain strings")
			}
			existing = append(existing, s)
		}
	default:
		return errors.New("rules must be a list")
	}
	seen := map[string]bool{}
	merged := []string{}
	for _, r := range append(rules, existing...) {
		if !seen[r] {
			seen[r] = true
			merged = append(merged, r)
		}
	}
	v["rules"] = merged
	return nil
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
