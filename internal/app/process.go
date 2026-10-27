package app

import (
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

type Identity struct {
	PID    int      `json:"pid"`
	Start  string   `json:"start_time"`
	Exe    string   `json:"exe"`
	UID    int      `json:"uid"`
	Args   []string `json:"args"`
	Boot   string   `json:"boot_id"`
	Device uint64   `json:"exe_device"`
	Inode  uint64   `json:"exe_inode"`
}
type Record struct {
	Version    int      `json:"version"`
	Core       Identity `json:"core"`
	Runner     Identity `json:"runner"`
	Controller string   `json:"controller"`
}

func ProcessIdentity(pid int) (Identity, error) {
	if pid <= 1 {
		return Identity{}, errors.New("invalid process PID")
	}
	p := fmt.Sprintf("/proc/%d", pid)
	b, e := os.ReadFile(p + "/stat")
	if e != nil {
		return Identity{}, e
	}
	tail := strings.LastIndexByte(string(b), ')')
	if tail < 0 {
		return Identity{}, errors.New("invalid process stat")
	}
	fields := strings.Fields(string(b)[tail+1:])
	if len(fields) < 20 || fields[0] == "Z" {
		return Identity{}, errors.New("process has exited")
	}
	exe, e := os.Readlink(p + "/exe")
	if e != nil {
		return Identity{}, e
	}
	args, e := os.ReadFile(p + "/cmdline")
	for retry := 0; e == nil && len(args) == 0 && retry < 50; retry++ {
		time.Sleep(time.Millisecond)
		args, e = os.ReadFile(p + "/cmdline")
	}
	if e != nil {
		return Identity{}, e
	}
	if len(args) == 0 {
		return Identity{}, errors.New("process arguments are not ready")
	}
	exe, e = os.Readlink(p + "/exe")
	if e != nil {
		return Identity{}, e
	}
	st, e := os.Stat(p)
	if e != nil {
		return Identity{}, e
	}
	boot, e := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if e != nil {
		return Identity{}, e
	}
	exeStat, e := os.Stat(p + "/exe")
	if e != nil {
		return Identity{}, e
	}
	info := exeStat.Sys().(*syscall.Stat_t)
	return Identity{PID: pid, Start: fields[19], Exe: strings.TrimSuffix(exe, " (deleted)"), UID: int(st.Sys().(*syscall.Stat_t).Uid), Args: strings.Split(strings.TrimSuffix(string(args), "\x00"), "\x00"), Boot: strings.TrimSpace(string(boot)), Device: uint64(info.Dev), Inode: info.Ino}, nil
}
func identityMatches(id Identity) bool {
	now, e := ProcessIdentity(id.PID)
	return e == nil && reflect.DeepEqual(now, id)
}
func argument(args []string, key string) string {
	v := ""
	n := 0
	for i, x := range args {
		if x == key && i+1 < len(args) {
			n++
			v = args[i+1]
		}
	}
	if n != 1 {
		return ""
	}
	return v
}
func samePath(a, b string) bool {
	x, e := filepath.EvalSymlinks(a)
	if e != nil {
		return false
	}
	y, e := filepath.EvalSymlinks(b)
	return e == nil && x == y
}
func (a *App) Verified(r Record) bool {
	return r.Version == 1 && identityMatches(r.Core) && r.Core.UID == os.Geteuid() && samePath(r.Core.Exe, a.CorePath()) && argument(r.Core.Args, "-f") == a.Store.Paths.Generated && argument(r.Core.Args, "-d") == a.Store.Paths.Config && argument(r.Core.Args, "-ext-ctl") == r.Controller
}
func (a *App) record() (Record, error) {
	var r Record
	if e := readJSON(a.Store.Paths.PID, &r); e != nil {
		return r, e
	}
	if r.Version == 0 {
		return r, nil
	}
	boot, e := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if e != nil {
		return r, e
	}
	if r.Version == 1 && r.Core.Boot != "" && r.Core.Boot != strings.TrimSpace(string(boot)) {
		return Record{}, nil
	}
	if r.Version != 1 || r.Core.PID <= 1 || r.Runner.PID <= 1 {
		return r, errors.New("invalid core identity record; refusing process control")
	}
	return r, nil
}
func (a *App) Active() bool { r, e := a.record(); return e == nil && a.Verified(r) }
func listenerOwned(pid int, address string) bool {
	host, port, e := net.SplitHostPort(address)
	if e != nil {
		return false
	}
	n, e := strconv.Atoi(port)
	if e != nil {
		return false
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	entries, e := os.ReadDir(fmt.Sprintf("/proc/%d/fd", pid))
	if e != nil {
		return false
	}
	inodes := map[string]bool{}
	for _, entry := range entries {
		v, e := os.Readlink(fmt.Sprintf("/proc/%d/fd/%s", pid, entry.Name()))
		if e == nil && strings.HasPrefix(v, "socket:[") {
			inodes[strings.TrimSuffix(strings.TrimPrefix(v, "socket:["), "]")] = true
		}
	}
	for _, table := range []string{"tcp", "tcp6"} {
		b, e := os.ReadFile("/proc/net/" + table)
		if e != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			f := strings.Fields(line)
			if len(f) < 10 || f[3] != "0A" || !inodes[f[9]] {
				continue
			}
			parts := strings.Split(f[1], ":")
			if len(parts) != 2 {
				continue
			}
			p, e := strconv.ParseInt(parts[1], 16, 32)
			if e != nil || int(p) != n {
				continue
			}
			raw, e := hex.DecodeString(parts[0])
			if e != nil {
				continue
			}
			for i := 0; i+3 < len(raw); i += 4 {
				raw[i], raw[i+3] = raw[i+3], raw[i]
				raw[i+1], raw[i+2] = raw[i+2], raw[i+1]
			}
			bound := net.IP(raw)
			if bound.Equal(ip) || bound.IsUnspecified() && ((len(raw) == 4) == (ip.To4() != nil)) {
				return true
			}
		}
	}
	return false
}
func (a *App) AssertOwner(c Config) error {
	r, e := a.record()
	if e != nil {
		return e
	}
	addr, e := ControllerAddress(c.ExternalController)
	if e != nil {
		return e
	}
	if !a.Verified(r) || r.Controller != c.ExternalController || !listenerOwned(r.Core.PID, addr) || !a.Verified(r) {
		return errors.New("no verified ClashTX core owns the controller; refusing access")
	}
	return nil
}

func (a *App) verifiedProxy(c Config) bool {
	r, e := a.record()
	if e != nil || !a.Verified(r) {
		return false
	}
	port := strconv.Itoa(c.MixedPort)
	ipv4 := net.JoinHostPort("127.0.0.1", port)
	// A dual-stack listener may appear only in the IPv6 socket table.
	if !listenerOwned(r.Core.PID, ipv4) && !listenerOwned(r.Core.PID, net.JoinHostPort("::1", port)) {
		return false
	}
	conn, e := net.DialTimeout("tcp", ipv4, 200*time.Millisecond)
	if e != nil {
		return false
	}
	defer conn.Close()
	local, ok := conn.LocalAddr().(*net.TCPAddr)
	if !ok {
		return false
	}
	// An IPv6-only listener can coexist with an unrelated IPv4 listener.
	// Verify that this connection was accepted by the recorded core itself.
	for deadline := time.Now().Add(500 * time.Millisecond); time.Now().Before(deadline); {
		if acceptedSocketOwned(r.Core.PID, c.MixedPort, local.Port) {
			return a.Verified(r)
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func acceptedSocketOwned(pid, serverPort, clientPort int) bool {
	entries, e := os.ReadDir(fmt.Sprintf("/proc/%d/fd", pid))
	if e != nil {
		return false
	}
	inodes := map[string]bool{}
	for _, entry := range entries {
		v, e := os.Readlink(fmt.Sprintf("/proc/%d/fd/%s", pid, entry.Name()))
		if e == nil && strings.HasPrefix(v, "socket:[") {
			inodes[strings.TrimSuffix(strings.TrimPrefix(v, "socket:["), "]")] = true
		}
	}
	for _, table := range []string{"tcp", "tcp6"} {
		b, e := os.ReadFile("/proc/net/" + table)
		if e != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			f := strings.Fields(line)
			if len(f) < 10 || f[3] != "01" || !inodes[f[9]] {
				continue
			}
			local := strings.Split(f[1], ":")
			remote := strings.Split(f[2], ":")
			if len(local) != 2 || len(remote) != 2 {
				continue
			}
			lp, le := strconv.ParseInt(local[1], 16, 32)
			rp, re := strconv.ParseInt(remote[1], 16, 32)
			if le == nil && re == nil && int(lp) == serverPort && int(rp) == clientPort {
				return true
			}
		}
	}
	return false
}
func terminateIdentity(id Identity) error {
	if !identityMatches(id) {
		return errors.New("process identity changed; refusing signal")
	}
	fd, e := unix.PidfdOpen(id.PID, 0)
	if e != nil {
		return fmt.Errorf("cannot obtain safe process handle: %w", e)
	}
	defer unix.Close(fd)
	if !identityMatches(id) {
		return errors.New("process identity changed")
	}
	if e = unix.PidfdSendSignal(fd, unix.SIGTERM, nil, 0); e != nil && e != unix.ESRCH {
		return e
	}
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if !identityMatches(id) {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return unix.PidfdSendSignal(fd, unix.SIGKILL, nil, 0)
}
