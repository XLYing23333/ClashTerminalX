package app

import (
	"context"
	"errors"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

func timeoutContext(t time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), t)
}

type Group struct {
	Name string
	Type string   `json:"type"`
	Now  string   `json:"now"`
	All  []string `json:"all"`
}

func selectable(g Group) bool {
	return g.Type == "Selector" && g.Name != "自动选择" && g.Name != "故障转移"
}
func realNode(node string) bool {
	if node == "DIRECT" || node == "REJECT" || node == "自动选择" || node == "故障转移" {
		return false
	}
	for _, prefix := range []string{"剩余流量", "距离下次", "套餐到期", "请立即", "更新于", "邀请"} {
		if strings.HasPrefix(node, prefix) {
			return false
		}
	}
	return true
}
func (a *App) Groups() ([]Group, error) {
	var v struct {
		Proxies map[string]Group `json:"proxies"`
	}
	if e := a.API("GET", "/proxies", nil, &v); e != nil {
		return nil, e
	}
	groups := []Group{}
	for name, g := range v.Proxies {
		if g.All != nil {
			g.Name = name
			groups = append(groups, g)
		}
	}
	priority := func(g Group) int {
		if g.Name == "GLOBAL" {
			return 0
		}
		if selectable(g) {
			return 2
		}
		return 3
	}
	sort.Slice(groups, func(i, j int) bool {
		pi, pj := priority(groups[i]), priority(groups[j])
		if pi != pj {
			return pi < pj
		}
		return strings.ToLower(groups[i].Name) < strings.ToLower(groups[j].Name)
	})
	return groups, nil
}
func (a *App) Nodes() (map[string]any, error) {
	c, e := a.Store.Config()
	if e != nil {
		return nil, e
	}
	s, e := a.Store.State()
	if e != nil {
		return nil, e
	}
	groups, e := a.Groups()
	if e != nil {
		return nil, e
	}
	valid := map[string]bool{}
	for _, g := range groups {
		for _, node := range g.All {
			valid[node] = true
		}
	}
	if e = a.Store.PruneLatency(valid); e != nil {
		return nil, e
	}
	entries := []map[string]any{}
	rows := []map[string]any{}
	active := ""
	for _, g := range groups {
		nodes := append([]string(nil), g.All...)
		sort.SliceStable(nodes, func(i, j int) bool {
			if c.SortMode == "latency" {
				li, oki := s.LastLatency[nodes[i]]
				lj, okj := s.LastLatency[nodes[j]]
				if !oki || li < 0 {
					li = 1 << 30
				}
				if !okj || lj < 0 {
					lj = 1 << 30
				}
				if li != lj {
					return li < lj
				}
			}
			if c.SortMode == "z-a" {
				return strings.ToLower(nodes[i]) > strings.ToLower(nodes[j])
			}
			return strings.ToLower(nodes[i]) < strings.ToLower(nodes[j])
		})
		nodeRows := []map[string]any{}
		for _, node := range nodes {
			if !realNode(node) {
				continue
			}
			var delay any
			if n, ok := s.LastLatency[node]; ok {
				delay = n
			}
			row := map[string]any{"node": node, "delay": delay, "selected": g.Now == node, "selectable": selectable(g)}
			nodeRows = append(nodeRows, row)
			rows = append(rows, map[string]any{"group": g.Name, "type": g.Type, "node": node, "delay": delay, "selected": g.Now == node, "selectable": selectable(g)})
		}
		if len(nodeRows) > 0 && (active == "" || c.ActiveNodeGroup != nil && g.Name == *c.ActiveNodeGroup) {
			active = g.Name
		}
		entries = append(entries, map[string]any{"name": g.Name, "type": g.Type, "now": g.Now, "selectable": selectable(g), "nodes": nodeRows})
	}
	return map[string]any{"mode": c.ProxyMode, "sort_mode": c.SortMode, "active_group": active, "groups": entries, "rows": rows}, nil
}
func contains(v []string, x string) bool {
	for _, s := range v {
		if s == x {
			return true
		}
	}
	return false
}
func (a *App) SelectNode(group, node string) ([]string, error) {
	if e := requireRoot(); e != nil {
		return nil, e
	}
	unlock, e := a.Store.Lock(".operation.lock")
	if e != nil {
		return nil, e
	}
	defer unlock()
	groups, e := a.Groups()
	if e != nil {
		return nil, e
	}
	valid := false
	for _, g := range groups {
		if g.Name == group && selectable(g) && contains(g.All, node) && realNode(node) {
			valid = true
		}
	}
	if !valid {
		return nil, errors.New("node must belong to a manually selectable proxy group")
	}
	updated := []string{}
	selected := map[string]string{}
	for _, g := range groups {
		if selectable(g) && contains(g.All, node) {
			if e = a.API("PUT", "/proxies/"+url.PathEscape(g.Name), map[string]string{"name": node}, nil); e != nil {
				if len(selected) > 0 {
					_ = a.Store.Edit(func(c *Config) error {
						for k, v := range selected {
							c.SelectedNodes[k] = v
						}
						return nil
					})
				}
				return updated, e
			}
			updated = append(updated, g.Name)
			selected[g.Name] = node
		}
	}
	e = a.Store.Edit(func(c *Config) error {
		for k, v := range selected {
			c.SelectedNodes[k] = v
		}
		return nil
	})
	return updated, e
}
func (a *App) Delay(node string, persist bool) (int, error) {
	var v struct {
		Delay int `json:"delay"`
	}
	e := a.API("GET", "/proxies/"+url.PathEscape(node)+"/delay?timeout=3000&url="+url.QueryEscape("https://www.gstatic.com/generate_204"), nil, &v)
	if e != nil {
		return -1, e
	}
	if persist {
		e = a.Store.SaveLatency(map[string]int{node: v.Delay})
	}
	return v.Delay, e
}
func (a *App) testAll() (map[string]any, error) {
	groups, e := a.Groups()
	if e != nil {
		return nil, e
	}
	seen := map[string]bool{}
	nodes := []string{}
	for _, g := range groups {
		for _, n := range g.All {
			if realNode(n) && !seen[n] {
				seen[n] = true
				nodes = append(nodes, n)
			}
		}
	}
	a.progressMu.Lock()
	a.progress.Total = len(nodes)
	a.progressMu.Unlock()
	jobs := make(chan string)
	latency := map[string]int{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for node := range jobs {
				n, e := a.Delay(node, false)
				if e == nil && n >= 0 {
					mu.Lock()
					latency[node] = n
					mu.Unlock()
				}
				a.progressMu.Lock()
				a.progress.Done++
				current := node
				a.progress.Current = &current
				a.progressMu.Unlock()
			}
		}()
	}
	for _, n := range nodes {
		jobs <- n
	}
	close(jobs)
	wg.Wait()
	if e = a.Store.SaveLatency(latency); e != nil {
		return nil, e
	}
	var fastest any
	var fastestDelay any
	best := int(^uint(0) >> 1)
	for n, d := range latency {
		if d < best {
			best = d
			fastest = n
			fastestDelay = d
		}
	}
	return map[string]any{"tested": len(latency), "failed": len(nodes) - len(latency), "total": len(nodes), "fastest": fastest, "fastest_delay": fastestDelay}, nil
}
func (a *App) StartTestAll() error {
	a.progressMu.Lock()
	if a.progress.Running {
		a.progressMu.Unlock()
		return errors.New("latency test already in progress")
	}
	a.progress = Progress{Running: true}
	a.progressMu.Unlock()
	go func() {
		result, e := a.testAll()
		a.progressMu.Lock()
		defer a.progressMu.Unlock()
		a.progress.Result = result
		if e != nil {
			x := e.Error()
			a.progress.Error = &x
		}
		a.progress.Running = false
	}()
	return nil
}
func (a *App) TestProgress() Progress {
	a.progressMu.Lock()
	defer a.progressMu.Unlock()
	return a.progress
}

// TestAll reserves the same job slot as the asynchronous Web/TUI entry point.
func (a *App) TestAll() (result map[string]any, err error) {
	a.progressMu.Lock()
	if a.progress.Running {
		a.progressMu.Unlock()
		return nil, errors.New("latency test already in progress")
	}
	a.progress = Progress{Running: true}
	a.progressMu.Unlock()
	defer func() {
		a.progressMu.Lock()
		defer a.progressMu.Unlock()
		a.progress.Running = false
		a.progress.Result = result
		if err != nil {
			x := err.Error()
			a.progress.Error = &x
		}
	}()
	return a.testAll()
}
