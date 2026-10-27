package app

import (
	"bytes"
	"golang.org/x/sys/unix"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"
)

func TestLogHistoryConcurrentWritesAndSpecialFiles(t *testing.T) {
	a := testApp(t)
	dir := a.Store.Paths.Logs
	for _, name := range []string{"mihomo.log", "mihomo.log.1", "mihomo.log.19", "daemon.log", "daemon.log.2"} {
		os.WriteFile(filepath.Join(dir, name), bytes.Repeat([]byte("x"), 300), 0600)
	}
	l := &BoundedLog{Store: a.Store, Limit: 64, Backups: 3}
	if e := l.Prune(); e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"mihomo.log.19", "daemon.log", "daemon.log.2"} {
		if fileExists(filepath.Join(dir, name)) {
			t.Fatal("legacy log retained", name)
		}
	}
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 30; j++ {
				l.Write(bytes.Repeat([]byte("x"), 100))
			}
		}()
	}
	wg.Wait()
	entries, _ := os.ReadDir(dir)
	var total int64
	for _, entry := range entries {
		st, _ := entry.Info()
		total += st.Size()
	}
	if total > 256 {
		t.Fatal("logs exceed total bound", total)
	}
	a.CleanLogs()
	os.Remove(filepath.Join(dir, "mihomo.log"))
	unix.Mkfifo(filepath.Join(dir, "mihomo.log"), 0600)
	if n, e := l.Write([]byte("discard")); e != nil || n != 7 {
		t.Fatal("FIFO blocked draining")
	}
	os.Remove(filepath.Join(dir, "mihomo.log"))
	l.Write([]byte("recovered"))
	b, _ := os.ReadFile(filepath.Join(dir, "mihomo.log"))
	if string(b) != "recovered" {
		t.Fatal("logging did not recover")
	}
}
func TestLatencyPruning(t *testing.T) {
	s := testStore(t)
	s.SaveLatency(map[string]int{"old": 100, "current": 20})
	if e := s.PruneLatency(map[string]bool{"current": true}); e != nil {
		t.Fatal(e)
	}
	state, _ := s.State()
	if len(state.LastLatency) != 1 || state.LastLatency["current"] != 20 {
		t.Fatal(state)
	}
}

func TestProxyReapplyAndDirectReloadIsolation(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("root mutation interface")
	}
	a := testApp(t)
	path := filepath.Join(a.Store.Paths.Config, "proxy.env")
	if e := a.SetProxy(true); e != nil {
		t.Fatal(e)
	}
	os.Remove(path)
	if e := a.SetProxy(true); e != nil {
		t.Fatal(e)
	}
	if !fileExists(path) {
		t.Fatal("explicit proxy enable did not restore the environment file")
	}
	before, _ := os.ReadFile(path)
	oldTime := time.Unix(10, 0)
	os.Chtimes(path, oldTime, oldTime)
	if e := a.ReloadDirect(); e != nil {
		t.Fatal(e)
	}
	after, _ := os.ReadFile(path)
	st, _ := os.Stat(path)
	if !st.ModTime().Equal(oldTime) {
		t.Fatal("DIRECT reload rewrote the proxy environment")
	}
	if !bytes.Equal(before, after) {
		t.Fatal("DIRECT reload changed proxy settings")
	}
}

// A child-only file-size limit produces a real write error without filling a filesystem.
func TestLogWriteFailureAndRecovery(t *testing.T) {
	if os.Getenv("CLASHTX_LOG_FAILURE_CHILD") == "1" {
		signal.Ignore(syscall.SIGXFSZ)
		s := testStore(t)
		var previous unix.Rlimit
		if e := unix.Getrlimit(unix.RLIMIT_FSIZE, &previous); e != nil {
			t.Fatal(e)
		}
		limited := previous
		limited.Cur = 1024
		if e := unix.Setrlimit(unix.RLIMIT_FSIZE, &limited); e != nil {
			t.Fatal(e)
		}
		defer unix.Setrlimit(unix.RLIMIT_FSIZE, &previous)
		log := &BoundedLog{Store: s, Limit: 4096, Backups: 3}
		data := bytes.Repeat([]byte("x"), 8192)
		if n, e := log.Write(data); e != nil || n != len(data) {
			t.Fatal("write failure blocked output draining", n, e)
		}
		path := filepath.Join(s.Paths.Logs, "mihomo.log")
		st, e := os.Stat(path)
		if e != nil || st.Size() != 1024 {
			t.Fatal("file-size limit was not exercised", e)
		}
		if e = unix.Setrlimit(unix.RLIMIT_FSIZE, &previous); e != nil {
			t.Fatal(e)
		}
		if _, e = log.Write([]byte("recovered")); e != nil {
			t.Fatal(e)
		}
		content, e := os.ReadFile(path)
		if e != nil || !bytes.HasSuffix(content, []byte("recovered")) {
			t.Fatal("logging did not recover from a write error", e)
		}
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestLogWriteFailureAndRecovery$")
	cmd.Env = append(os.Environ(), "CLASHTX_LOG_FAILURE_CHILD=1")
	out, e := cmd.CombinedOutput()
	if e != nil {
		t.Fatalf("write-failure helper: %v %s", e, out)
	}
}
