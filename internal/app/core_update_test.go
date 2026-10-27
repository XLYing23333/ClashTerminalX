package app

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func compressed(t *testing.T, raw []byte) ([]byte, string) {
	t.Helper()
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	w.Write(raw)
	w.Close()
	sum := sha256.Sum256(b.Bytes())
	return b.Bytes(), fmt.Sprintf("%x", sum)
}
func TestStableCoreVersions(t *testing.T) {
	for _, v := range []struct {
		old, next string
		want      bool
	}{{"1.9.9", "v1.10.0", true}, {"v1.19.33", "v1.19.33", false}, {"2.0.0", "1.99.0", false}} {
		got, e := newerVersion(v.old, v.next)
		if e != nil || got != v.want {
			t.Fatal(v, got, e)
		}
	}
	if _, e := newerVersion("alpha", "v1.2.3"); e == nil {
		t.Fatal("accepted unstable version")
	}
	if x, e := coreAsset("amd64", "v1.2.3"); e != nil || !strings.Contains(x, "compatible") {
		t.Fatal(x, e)
	}
	if _, e := coreAsset("386", "v1.2.3"); e == nil {
		t.Fatal("accepted unsupported architecture")
	}
}
func TestCoreDigestAndUnpackBounds(t *testing.T) {
	b, digest := compressed(t, []byte("candidate"))
	raw, e := unpackCore(b, digest)
	if e != nil || string(raw) != "candidate" {
		t.Fatal(e)
	}
	if _, e = unpackCore(b, strings.Repeat("0", 64)); e == nil {
		t.Fatal("accepted corrupt digest")
	}
	bomb, digest := compressed(t, bytes.Repeat([]byte("x"), 4096))
	if _, e = unpackCoreLimited(bomb, digest, 1024); e == nil {
		t.Fatal("accepted decompressed output over the limit")
	}
}
func TestCoreReleaseMetadataAndStoppedUpdate(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("root update")
	}
	a := testApp(t)
	a.managedDir = filepath.Join(t.TempDir(), "cores")
	old := filepath.Join(t.TempDir(), "old-core")
	os.WriteFile(old, []byte("#!/bin/sh\necho Mihomo v1.0.0\n"), 0700)
	t.Setenv("CLASHTX_CORE_PATH", old)
	raw := []byte("#!/bin/sh\nif [ \"$1\" = -v ]; then echo Mihomo v1.2.3; fi\n")
	b, digest := compressed(t, raw)
	tag := "v1.2.3"
	var badDigest, badCandidate atomic.Bool
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/asset" {
			if badCandidate.Load() {
				w.Write([]byte("broken"))
			} else {
				w.Write(b)
			}
			return
		}
		name, _ := coreAsset(runtime.GOARCH, tag)
		d := "sha256:" + digest
		if badDigest.Load() {
			d = ""
		}
		json.NewEncoder(w).Encode(map[string]any{"tag_name": tag, "assets": []map[string]string{{"name": name, "digest": d, "browser_download_url": server.URL + "/asset"}}})
	}))
	defer server.Close()
	a.releaseURL = server.URL
	info, e := a.CheckCoreUpdate()
	if e != nil || !info.Available || !info.CustomPath {
		t.Fatal(info, e)
	}
	if e = a.UpdateCore(); e == nil {
		t.Fatal("overwrote custom core")
	}
	badDigest.Store(true)
	if _, e = a.CheckCoreUpdate(); e == nil {
		t.Fatal("accepted missing digest")
	}
	badDigest.Store(false)
	// Resolve the old core as a portable bundle, leaving the override unset.
	t.Setenv("CLASHTX_CORE_PATH", "")
	a.Root = t.TempDir()
	os.MkdirAll(filepath.Join(a.Root, "lib"), 0700)
	oldBytes, _ := os.ReadFile(old)
	os.WriteFile(filepath.Join(a.Root, "lib/mihomo"), oldBytes, 0700)
	os.MkdirAll(filepath.Join(a.Root, "geodata"), 0700)
	for _, n := range []string{"geoip.metadb", "geosite.dat"} {
		os.WriteFile(filepath.Join(a.Root, "geodata", n), nil, 0600)
	}
	badCandidate.Store(true)
	if e = a.UpdateCore(); e == nil {
		t.Fatal("accepted bad archive")
	}
	badCandidate.Store(false)
	os.MkdirAll(a.managedDir, 0700)
	stale := filepath.Join(a.managedDir, ".candidate-stale")
	os.WriteFile(stale, []byte("incomplete"), 0700)
	if e = a.UpdateCore(); e != nil {
		t.Fatal(e)
	}
	if fileExists(stale) {
		t.Fatal("stale update temporary file retained")
	}
	installed, e := os.ReadFile(filepath.Join(a.managedDir, "mihomo"))
	if e != nil || !bytes.Equal(installed, raw) {
		t.Fatal("candidate not installed", e)
	}
	completed := a.CoreUpdateStatus()
	if completed.Running || completed.Release.Available || completed.Release.Current != completed.Release.Latest {
		t.Fatal("incorrect completed update state", completed)
	}
	// Repeat the same release with a detected current version: no replacement.
	os.WriteFile(filepath.Join(a.Root, "lib/mihomo"), raw, 0700)
	if e = a.UpdateCore(); e != nil {
		t.Fatal(e)
	}
	unlock, e := a.Store.TryLock(".core-update.lock")
	if e != nil {
		t.Fatal(e)
	}
	defer unlock()
	if e = a.StartCoreUpdate(); e == nil {
		t.Fatal("duplicate update accepted")
	}
}
func TestCoreSwitchRollbackAndStoppedState(t *testing.T) {
	a := testApp(t)
	a.managedDir = t.TempDir()
	path := filepath.Join(a.managedDir, "mihomo")
	os.WriteFile(path, []byte("old"), 0700)
	candidate := filepath.Join(a.managedDir, "candidate")
	os.WriteFile(candidate, []byte("new"), 0700)
	starts, stops := 0, 0
	e := a.switchCore(candidate, true, func() error { stops++; return nil }, func() error {
		starts++
		if starts == 1 {
			return errors.New("not ready")
		}
		return nil
	})
	b, _ := os.ReadFile(path)
	if e == nil || string(b) != "old" || starts != 2 || stops != 2 {
		t.Fatal(e, string(b), starts, stops)
	}
	os.WriteFile(candidate, []byte("new"), 0700)
	if e = a.switchCore(candidate, false, func() error { t.Fatal("stopped instance stopped"); return nil }, func() error { t.Fatal("stopped instance started"); return nil }); e != nil {
		t.Fatal(e)
	}
	old, _ := os.ReadFile(path + ".previous")
	if string(old) != "old" {
		t.Fatal("missing rollback copy")
	}
}
func TestCommandTimeoutAndOutputLimit(t *testing.T) {
	b, e := commandOutput(50*time.Millisecond, "sh", "-c", "while :; do printf xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx; done")
	if e == nil || len(b) > 64<<10 {
		t.Fatal("unbounded command", len(b), e)
	}
}

func TestCoreDownloadRejectsHTTPFailuresAndSize(t *testing.T) {
	a := testApp(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/large" {
			w.Header().Set("Content-Length", "2048")
			w.WriteHeader(200)
			return
		}
		w.WriteHeader(503)
	}))
	defer server.Close()
	for _, path := range []string{"/large", "/failed"} {
		if _, e := a.fetchCoreURL(server.URL+path, 1024); e == nil {
			t.Fatal("accepted download", path)
		}
	}
	endpoint := server.URL
	server.Close()
	if _, e := a.fetchCoreURL(endpoint, 1024); e == nil {
		t.Fatal("network failure accepted")
	}
}
