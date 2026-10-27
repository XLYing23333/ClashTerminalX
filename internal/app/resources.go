package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"golang.org/x/sys/unix"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
)

// Open nonblocking before checking the type: a FIFO must never hang the manager.
func ReadRegular(path string, limit int64) ([]byte, error) {
	if e := rejectSymlinks(path); e != nil {
		return nil, e
	}
	fd, e := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if e != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: e}
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	st, e := f.Stat()
	if e != nil {
		return nil, e
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s must be a regular file", path)
	}
	if st.Size() > limit {
		return nil, fmt.Errorf("%s exceeds %d bytes", path, limit)
	}
	b, e := io.ReadAll(io.LimitReader(f, limit+1))
	if e == nil && int64(len(b)) > limit {
		e = errors.New("file exceeds size limit")
	}
	return b, e
}

type limitedOutput struct {
	mu    sync.Mutex
	b     bytes.Buffer
	limit int
}

func (w *limitedOutput) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := len(p)
	remaining := w.limit - w.b.Len()
	if remaining > 0 {
		if remaining < len(p) {
			p = p[:remaining]
		}
		w.b.Write(p)
	}
	return n, nil
}
func commandOutput(timeout time.Duration, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = time.Second
	w := &limitedOutput{limit: 64 << 10}
	cmd.Stdout = w
	cmd.Stderr = w
	e := cmd.Run()
	if ctx.Err() != nil {
		return w.b.Bytes(), ctx.Err()
	}
	return w.b.Bytes(), e
}
