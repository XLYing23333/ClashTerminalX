package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// Each systemd instance belongs to one UID and one set of runtime paths.
// The lock is systemd coordination metadata; user data remains under ~/.clashtx.
func (a *App) unitLock() (func(), error) {
	if !a.HasSystemd() {
		return func() {}, nil
	}
	path := fmt.Sprintf("/run/lock/clashtx-%d.lock", a.Store.Owner.UID)
	fd, e := unix.Open(path, unix.O_CREAT|unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if e != nil {
		return nil, e
	}
	var st unix.Stat_t
	if e = unix.Fstat(fd, &st); e != nil || st.Uid != 0 || st.Mode&unix.S_IFMT != unix.S_IFREG {
		unix.Close(fd)
		return nil, errors.New("invalid systemd coordination lock")
	}
	if e = unix.Flock(fd, unix.LOCK_EX); e != nil {
		unix.Close(fd)
		return nil, e
	}
	return func() { unix.Flock(fd, unix.LOCK_UN); unix.Close(fd) }, nil
}
func (a *App) assertUnitPaths(kind string) error {
	if !a.HasSystemd() {
		return nil
	}
	b, e := commandOutput(5*time.Second, "systemctl", "show", a.Unit(kind), "--property=MainPID", "--value")
	if e != nil {
		return e
	}
	pid, e := strconv.Atoi(strings.TrimSpace(string(b)))
	if e != nil {
		return e
	}
	if pid <= 1 {
		return nil
	}
	id, e := ProcessIdentity(pid)
	if e != nil {
		return e
	}
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	home := argument(id.Args, "--home")
	if home == "" {
		home = filepath.Join(a.Store.Owner.Home, ".clashtx")
	}
	if !samePath(id.Exe, exe) || id.UID != 0 || argument(id.Args, "--owner-uid") != strconv.Itoa(a.Store.Owner.UID) || filepath.Clean(home) != a.Store.Paths.Home {
		return errors.New("systemd instance belongs to another runtime directory; refusing to change it")
	}
	raw, e := os.ReadFile(fmt.Sprintf("/proc/%d/environ", pid))
	if e != nil {
		return e
	}
	environment := map[string]string{}
	for _, entry := range strings.Split(string(raw), "\x00") {
		key, value, ok := strings.Cut(entry, "=")
		if ok {
			environment[key] = value
		}
	}
	for key, wanted := range map[string]string{"CLASHTX_CONFIG_DIR": a.Store.Paths.Config, "CLASHTX_DATA_DIR": a.Store.Paths.Data, "CLASHTX_CACHE_DIR": a.Store.Paths.Cache} {
		actual := environment[key]
		if actual == "" {
			part := map[string]string{"CLASHTX_CONFIG_DIR": "config", "CLASHTX_DATA_DIR": "data", "CLASHTX_CACHE_DIR": "cache"}[key]
			actual = filepath.Join(home, part)
		}
		if actual != wanted {
			return fmt.Errorf("systemd instance uses a different %s; refusing to change it", key)
		}
	}
	if !identityMatches(id) {
		return errors.New("systemd process identity changed")
	}
	return nil
}
