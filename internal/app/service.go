package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func requireRoot() error {
	if os.Geteuid() != 0 {
		return errors.New("this operation requires root (run with sudo clashtx)")
	}
	return nil
}
func requireTunRoot(c Config) error {
	if c.NetworkMode == "tun" && os.Geteuid() != 0 {
		return errors.New("TUN mode requires root (run with sudo ./clashtx) or switch to system mode: ./clashtx mode system")
	}
	return nil
}
func (a *App) Unit(kind string) string {
	return fmt.Sprintf("clashtx-%s@%d.service", kind, a.Store.Owner.UID)
}
func (a *App) HasSystemd() bool {
	if os.Geteuid() != 0 {
		return false
	}
	if fileExists(filepath.Join(a.Root, "lib/mihomo")) {
		return false
	}
	if os.Getenv("CLASHTX_NO_SYSTEMD") == "1" {
		return false
	}
	_, e := os.Stat("/run/systemd/system")
	if e != nil {
		return false
	}
	_, e = os.Stat("/usr/lib/systemd/system/clashtx-core@.service")
	return e == nil
}
func systemctl(args ...string) error {
	b, e := commandOutput(45*time.Second, "systemctl", args...)
	if e != nil {
		return fmt.Errorf("systemctl %s: %s", strings.Join(args, " "), strings.TrimSpace(string(b)))
	}
	return nil
}
func (a *App) prepareUnit(kind string) error {
	if e := a.assertUnitPaths(kind); e != nil {
		return e
	}
	if e := requireRoot(); e != nil {
		return e
	}
	dir := filepath.Join("/etc/systemd/system", a.Unit(kind)+".d")
	if e := os.MkdirAll(dir, 0755); e != nil {
		return e
	}
	cmd := "daemon"
	if kind == "web" {
		cmd = "ui"
	}
	escape := func(v string) string { return strconv.Quote(strings.ReplaceAll(v, "%", "%%")) }
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	data := "[Service]\nExecStart=\nExecStart=" + escape(exe) + " --owner-uid " + strconv.Itoa(a.Store.Owner.UID) + " --home " + escape(a.Store.Paths.Home) + " " + cmd + "\n"
	for key, v := range map[string]string{"CLASHTX_CONFIG_DIR": a.Store.Paths.Config, "CLASHTX_DATA_DIR": a.Store.Paths.Data, "CLASHTX_CACHE_DIR": a.Store.Paths.Cache} {
		data += "Environment=" + escape(key+"="+v) + "\n"
	}
	if override := os.Getenv("CLASHTX_CORE_PATH"); override != "" {
		data += "Environment=" + escape("CLASHTX_CORE_PATH="+override) + "\n"
	}
	p := filepath.Join(dir, "runtime.conf")
	if e := rejectSymlinks(p); e != nil {
		return e
	}
	if e := os.WriteFile(p, []byte(data), 0600); e != nil {
		return e
	}
	return systemctl("daemon-reload")
}
func (a *App) WaitReady(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		c, e := a.Store.Config()
		if e == nil {
			var v map[string]any
			if e = a.APIWith(c, "GET", "/version", nil, &v, time.Second); e == nil && v["version"] != nil && a.verifiedProxy(c) {
				return nil
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("core did not become ready; inspect %s", filepath.Join(a.Store.Paths.Logs, "mihomo.log"))
}
func (a *App) prepareStart() error {
	return a.Store.Transaction(func() error {
		c, e := a.Store.loadConfig()
		if e != nil {
			return e
		}
		if c.NetworkMode == "tun" {
			if e = a.CheckTun(); e != nil {
				return e
			}
		}
		b, e := a.Generate(c, nil)
		if e != nil {
			return e
		}
		if e = a.ValidateRuntime(b); e != nil {
			return e
		}
		return a.Store.AtomicWrite(a.Store.Paths.Generated, b)
	})
}

func (a *App) start() error {
	if a.Active() {
		return nil
	}
	r, e := a.record()
	if e != nil {
		return e
	}
	if r.Version != 0 {
		if _, e = os.Stat(fmt.Sprintf("/proc/%d", r.Core.PID)); e == nil {
			return errors.New("recorded PID is live but unverified; refusing another core")
		}
		if identityMatches(r.Runner) {
			return errors.New("a runner is already active")
		}
	}
	if e = a.prepareStart(); e != nil {
		return e
	}
	if a.HasSystemd() {
		if e = a.prepareUnit("core"); e != nil {
			return e
		}
		if e = systemctl("start", a.Unit("core")); e != nil {
			return e
		}
	} else {
		exe, e := os.Executable()
		if e != nil {
			return e
		}
		var daemonArgs []string
		if os.Geteuid() == 0 {
			daemonArgs = []string{"--owner-uid", strconv.Itoa(a.Store.Owner.UID), "--home", a.Store.Paths.Home, "daemon"}
		} else {
			daemonArgs = []string{"--home", a.Store.Paths.Home, "daemon"}
		}
		cmd := exec.Command(exe, daemonArgs...)
		cmd.Env = append(os.Environ(), "CLASHTX_CONFIG_DIR="+a.Store.Paths.Config, "CLASHTX_DATA_DIR="+a.Store.Paths.Data, "CLASHTX_CACHE_DIR="+a.Store.Paths.Cache)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		f, e := os.OpenFile(os.DevNull, os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		cmd.Stdout = f
		cmd.Stderr = f
		e = cmd.Start()
		f.Close()
		if e != nil {
			return e
		}
		go cmd.Wait()
	}
	if e = a.WaitReady(15 * time.Second); e != nil {
		_ = a.stop()
		return e
	}
	if c, e := a.Store.Config(); e == nil {
		_ = a.SyncProxy(c)
	}
	return nil
}
func (a *App) stop() error {
	if e := a.assertUnitPaths("core"); e != nil {
		return e
	}
	r, e := a.record()
	if e != nil {
		return e
	}
	if r.Version == 0 {
		if a.HasSystemd() {
			return systemctl("stop", a.Unit("core"))
		}
		return nil
	}
	_, liveErr := os.Stat(fmt.Sprintf("/proc/%d", r.Core.PID))
	if liveErr == nil && !a.Verified(r) {
		return errors.New("core identity changed; refusing to terminate process")
	}
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	ownerArg := argument(r.Runner.Args, "--owner-uid")
	ownerMatch := ownerArg == strconv.Itoa(a.Store.Owner.UID) || (os.Geteuid() != 0 && ownerArg == "")
	runnerOK := identityMatches(r.Runner) && r.Runner.UID == os.Geteuid() && samePath(r.Runner.Exe, exe) && ownerMatch && (argument(r.Runner.Args, "--home") == a.Store.Paths.Home || argument(r.Runner.Args, "--home") == "" && a.Store.Paths.Home == filepath.Join(a.Store.Owner.Home, ".clashtx"))
	hasDaemon := false
	for _, arg := range r.Runner.Args {
		if arg == "daemon" {
			hasDaemon = true
		}
	}
	runnerOK = runnerOK && hasDaemon
	if identityMatches(r.Runner) && !runnerOK {
		return errors.New("runner identity changed; refusing to terminate process")
	}
	if a.HasSystemd() {
		if e = systemctl("stop", a.Unit("core")); e != nil {
			return e
		}
	} else {
		if runnerOK {
			if e = terminateIdentity(r.Runner); e != nil {
				return e
			}
		}
		if a.Verified(r) {
			if e = terminateIdentity(r.Core); e != nil {
				return e
			}
		}
	}
	return os.Remove(a.Store.Paths.PID)
}
func (a *App) Service(action string) error {
	if c, e := a.Store.Config(); e == nil {
		if action != "stop" {
			if e := requireTunRoot(c); e != nil {
				return e
			}
		}
	}
	unlock, e := a.Store.Lock(".operation.lock")
	if e != nil {
		return e
	}
	defer unlock()
	unitUnlock, e := a.unitLock()
	if e != nil {
		return e
	}
	defer unitUnlock()
	if e = a.assertUnitPaths("core"); e != nil {
		return e
	}
	switch action {
	case "start":
		return a.start()
	case "stop":
		e = a.stop()
		if os.IsNotExist(e) {
			return nil
		}
		return e
	case "restart":
		if e = a.prepareStart(); e != nil {
			return e
		}
		if e = a.stop(); e != nil && !os.IsNotExist(e) {
			return e
		}
		return a.start()
	default:
		return errors.New("unknown service action")
	}
}
func (a *App) Daemon() (err error) {
	// Linux parent-death signals follow the creating thread. Keep it alive with the runner.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if c, e := a.Store.Config(); e == nil {
		if e := requireTunRoot(c); e != nil {
			return e
		}
	}
	log := &BoundedLog{Store: a.Store}
	if e := log.Prune(); e != nil {
		return e
	}
	defer func() {
		if err != nil {
			fmt.Fprintf(log, "Daemon failed: %v\n", err)
		}
	}()
	unlock, e := a.Store.Lock(".daemon.lock")
	if e != nil {
		return e
	}
	defer unlock()
	if a.Active() {
		return errors.New("core already running")
	}
	if e = a.prepareStart(); e != nil {
		return e
	}
	c, e := a.Store.Config()
	if e != nil {
		return e
	}
	addr, e := ControllerAddress(c.ExternalController)
	if e != nil {
		return e
	}
	for _, endpoint := range []string{addr, net.JoinHostPort("127.0.0.1", strconv.Itoa(c.MixedPort))} {
		l, e := net.Listen("tcp", endpoint)
		if e != nil {
			return fmt.Errorf("port occupied: %s: %w", endpoint, e)
		}
		l.Close()
	}
	cmd := exec.Command(a.CorePath(), "-d", a.Store.Paths.Config, "-f", a.Store.Paths.Generated, "-ext-ctl", c.ExternalController)
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
	cmd.Stdout = log
	cmd.Stderr = log
	cmd.WaitDelay = 2 * time.Second
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if e = cmd.Start(); e != nil {
		return e
	}
	core, e := ProcessIdentity(cmd.Process.Pid)
	if e != nil {
		cmd.Process.Kill()
		cmd.Wait()
		return e
	}
	runner, e := ProcessIdentity(os.Getpid())
	if e != nil {
		cmd.Process.Kill()
		cmd.Wait()
		return e
	}
	r := Record{1, core, runner, c.ExternalController}
	if e = a.Store.WriteJSON(a.Store.Paths.PID, r); e != nil {
		cmd.Process.Kill()
		cmd.Wait()
		return e
	}
	defer func() {
		current, e := a.record()
		if e == nil && current.Runner.PID == os.Getpid() {
			_ = os.Remove(a.Store.Paths.PID)
		}
	}()
	go func() {
		if a.WaitReady(15*time.Second) == nil {
			for group, node := range c.SelectedNodes {
				_ = a.APIWith(c, "PUT", "/proxies/"+url.PathEscape(group), map[string]string{"name": node}, nil, 3*time.Second)
			}
		}
	}()
	go a.watchDirect(ctx, log)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case e := <-done:
		return e
	case <-ctx.Done():
		_ = terminateIdentity(core)
		<-done
		return nil
	}
}
func (a *App) Autostart(action string, web bool) error {
	if e := requireRoot(); e != nil {
		return e
	}
	if !a.HasSystemd() {
		return errors.New("systemd is required for autostart")
	}
	unitUnlock, e := a.unitLock()
	if e != nil {
		return e
	}
	defer unitUnlock()
	if e = a.assertUnitPaths("core"); e != nil {
		return e
	}
	if e = a.assertUnitPaths("web"); e != nil {
		return e
	}
	switch action {
	case "enable":
		if e := a.prepareStart(); e != nil {
			return e
		}
		if e := a.prepareUnit("core"); e != nil {
			return e
		}
		if e := systemctl("enable", a.Unit("core")); e != nil {
			return e
		}
		if web {
			if e := a.prepareUnit("web"); e != nil {
				return e
			}
			return systemctl("enable", a.Unit("web"))
		}
		return nil
	case "disable":
		return systemctl("disable", a.Unit("core"), a.Unit("web"))
	default:
		return errors.New("autostart action must be enable or disable")
	}
}
