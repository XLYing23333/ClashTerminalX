package app

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"testing"
	"time"
)

func TestReadyRequiresProxyListener(t *testing.T) {
	if home := os.Getenv("CLASHTX_READY_TEST_HOME"); home != "" {
		u, _ := user.Current()
		uid, _ := strconv.Atoi(u.Uid)
		gid, _ := strconv.Atoi(u.Gid)
		s, e := NewStore(Owner{uid, gid, u.Username, u.HomeDir}, home)
		if e != nil {
			t.Fatal(e)
		}
		a := New(s)
		c, _ := s.Config()
		controller, e := net.Listen("tcp", c.ExternalController)
		if e != nil {
			t.Fatal(e)
		}
		server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"version":"1.0.0"}`) })}
		go server.Serve(controller)
		defer server.Close()
		id, e := ProcessIdentity(os.Getpid())
		if e != nil {
			t.Fatal(e)
		}
		if e = s.WriteJSON(s.Paths.PID, Record{1, id, id, c.ExternalController}); e != nil {
			t.Fatal(e)
		}
		// A core-owned IPv6-only listener must not validate a foreign IPv4 proxy.
		ipv6, listenErr := net.Listen("tcp6", net.JoinHostPort("::1", strconv.Itoa(c.MixedPort)))
		if listenErr == nil {
			defer ipv6.Close()
		}
		if e = a.WaitReady(300 * time.Millisecond); e == nil {
			t.Fatal("a foreign proxy listener was reported ready")
		}
		if a.verifiedProxy(c) {
			t.Fatal("a foreign proxy was accepted for fallback")
		}
		fmt.Println("release foreign proxy")
		var proxy net.Listener
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
			proxy, e = net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(c.MixedPort)))
			if e == nil {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if proxy == nil {
			t.Fatal("could not open the proxy listener", e)
		}
		defer proxy.Close()
		go func() {
			for {
				conn, e := proxy.Accept()
				if e != nil {
					return
				}
				go func() { _, _ = io.Copy(io.Discard, conn); _ = conn.Close() }()
			}
		}()
		if e = a.WaitReady(2 * time.Second); e != nil {
			t.Fatal(e)
		}
		return
	}
	a := testApp(t)
	controller, _ := net.Listen("tcp", "127.0.0.1:0")
	proxy, _ := net.Listen("tcp", "127.0.0.1:0")
	defer controller.Close()
	defer proxy.Close()
	c, _ := a.Store.Config()
	c.ExternalController = controller.Addr().String()
	c.MixedPort = proxy.Addr().(*net.TCPAddr).Port
	if e := a.Store.saveConfig(c); e != nil {
		t.Fatal(e)
	}
	controller.Close()
	exe, _ := os.Executable()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestReadyRequiresProxyListener$", "--", "-f", a.Store.Paths.Generated, "-d", a.Store.Paths.Config, "-ext-ctl", c.ExternalController)
	cmd.Env = append(os.Environ(), "CLASHTX_READY_TEST_HOME="+a.Store.Paths.Home, "CLASHTX_CORE_PATH="+exe)
	stdout, e := cmd.StdoutPipe()
	if e != nil {
		t.Fatal(e)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if e = cmd.Start(); e != nil {
		t.Fatal(e)
	}
	reader := bufio.NewReader(stdout)
	line, readErr := reader.ReadString('\n')
	proxy.Close()
	rest, _ := io.ReadAll(reader)
	if e = cmd.Wait(); e != nil || readErr != nil || line != "release foreign proxy\n" {
		t.Fatalf("readiness child: %v %v: %s%s%s", e, readErr, line, rest, stderr.String())
	}
}
