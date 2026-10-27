package app

import (
	"errors"
	"fmt"
	"golang.org/x/sys/unix"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

const LogLimit int64 = 20 * 1024 * 1024
const LogBackups = 3

type BoundedLog struct {
	Store   *Store
	Limit   int64
	Backups int
	mu      sync.Mutex
}

func logFile(path string, flags int) (*os.File, error) {
	if e := rejectSymlinks(path); e != nil {
		return nil, e
	}
	fd, e := unix.Open(path, flags|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0600)
	if e != nil {
		return nil, e
	}
	f := os.NewFile(uintptr(fd), path)
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() {
		f.Close()
		return nil, errors.New("log must be a regular file")
	}
	return f, nil
}
func (l *BoundedLog) limits() (int64, int) {
	limit, count := l.Limit, l.Backups
	if limit <= 0 {
		limit = LogLimit
	}
	if count <= 0 {
		count = LogBackups
	}
	return limit, count
}
func ownedLog(name string) (int, bool) {
	if name == "mihomo.log" {
		return 0, true
	}
	for _, prefix := range []string{"mihomo.log.", "daemon.log."} {
		if strings.HasPrefix(name, prefix) {
			n, e := strconv.Atoi(strings.TrimPrefix(name, prefix))
			if e == nil && n > 0 {
				return n, true
			}
		}
	}
	return 0, name == "daemon.log"
}
func (l *BoundedLog) prune() error {
	limit, count := l.limits()
	entries, e := os.ReadDir(l.Store.Paths.Logs)
	if e != nil {
		return e
	}
	for _, entry := range entries {
		n, ok := ownedLog(entry.Name())
		if !ok {
			continue
		}
		p := filepath.Join(l.Store.Paths.Logs, entry.Name())
		f, e := logFile(p, unix.O_WRONLY)
		if e != nil {
			return e
		}
		if strings.HasPrefix(entry.Name(), "daemon.log") || n > count {
			f.Close()
			if e = os.Remove(p); e != nil {
				return e
			}
			continue
		}
		st, e := f.Stat()
		if e == nil && st.Size() > limit {
			e = f.Truncate(limit)
		}
		f.Close()
		if e != nil {
			return e
		}
	}
	return nil
}
func (l *BoundedLog) Prune() error {
	unlock, e := l.Store.Lock(".logs.lock")
	if e != nil {
		return e
	}
	defer unlock()
	return l.prune()
}
func (l *BoundedLog) Write(p []byte) (int, error) {
	total := len(p)
	l.mu.Lock()
	defer l.mu.Unlock()
	// A broken or locked logging sink must not back up Mihomo's output pipes.
	unlock, e := l.Store.TryLock(".logs.lock")
	if e != nil {
		return total, nil
	}
	defer unlock()
	if e = l.prune(); e != nil {
		return total, nil
	}
	limit, count := l.limits()
	path := filepath.Join(l.Store.Paths.Logs, "mihomo.log")
	for len(p) > 0 {
		f, e := logFile(path, unix.O_WRONLY|unix.O_CREAT|unix.O_APPEND)
		if e != nil {
			return total, nil
		}
		if os.Geteuid() == 0 {
			_ = f.Chown(l.Store.Owner.UID, l.Store.Owner.GID)
		}
		st, e := f.Stat()
		if e != nil {
			f.Close()
			return total, nil
		}
		size := st.Size()
		if size >= limit {
			f.Close()
			if e = os.Remove(fmt.Sprintf("%s.%d", path, count)); e != nil && !os.IsNotExist(e) {
				return total, nil
			}
			for i := count - 1; i >= 1; i-- {
				if e = os.Rename(fmt.Sprintf("%s.%d", path, i), fmt.Sprintf("%s.%d", path, i+1)); e != nil && !os.IsNotExist(e) {
					return total, nil
				}
			}
			if e = os.Rename(path, path+".1"); e != nil {
				return total, nil
			}
			continue
		}
		n := len(p)
		if int64(n) > limit-size {
			n = int(limit - size)
		}
		written, e := f.Write(p[:n])
		f.Close()
		if e != nil || written != n {
			return total, nil
		}
		p = p[n:]
	}
	return total, nil
}
func (a *App) CleanLogs() (int64, int, error) {
	unlock, e := a.Store.Lock(".logs.lock")
	if e != nil {
		return 0, 0, e
	}
	defer unlock()
	entries, e := os.ReadDir(a.Store.Paths.Logs)
	if e != nil {
		return 0, 0, e
	}
	var size int64
	count := 0
	for _, entry := range entries {
		_, ok := ownedLog(entry.Name())
		if !ok {
			continue
		}
		p := filepath.Join(a.Store.Paths.Logs, entry.Name())
		f, e := logFile(p, unix.O_WRONLY)
		if e != nil {
			return size, count, e
		}
		st, e := f.Stat()
		if e != nil {
			f.Close()
			return size, count, e
		}
		size += st.Size()
		if entry.Name() == "mihomo.log" {
			e = f.Truncate(0)
			f.Close()
		} else {
			f.Close()
			e = os.Remove(p)
			if e == nil {
				count++
			}
		}
		if e != nil {
			return size, count, e
		}
	}
	return size, count, nil
}
