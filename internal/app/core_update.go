package app

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const coreDownloadLimit int64 = 64 << 20
const coreExtractLimit int64 = 160 << 20

var stableVersion = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)$`)
var versionInOutput = regexp.MustCompile(`\bv?\d+\.\d+\.\d+\b`)

type CoreRelease struct {
	Current    string `json:"current"`
	Latest     string `json:"latest"`
	Available  bool   `json:"available"`
	Asset      string `json:"asset"`
	URL        string `json:"-"`
	Digest     string `json:"-"`
	CustomPath bool   `json:"custom_path"`
}
type CoreUpdateStatus struct {
	Running bool         `json:"running"`
	Phase   string       `json:"phase"`
	Error   string       `json:"error,omitempty"`
	Release *CoreRelease `json:"release,omitempty"`
}

func newerVersion(current, latest string) (bool, error) {
	c, l := stableVersion.FindStringSubmatch(current), stableVersion.FindStringSubmatch(latest)
	if c == nil || l == nil {
		return false, errors.New("cannot compare non-stable core versions")
	}
	for i := 1; i <= 3; i++ {
		x, e := strconv.ParseUint(c[i], 10, 32)
		if e != nil {
			return false, e
		}
		y, e := strconv.ParseUint(l[i], 10, 32)
		if e != nil {
			return false, e
		}
		if y != x {
			return y > x, nil
		}
	}
	return false, nil
}
func coreAsset(arch, version string) (string, error) {
	switch arch {
	case "amd64":
		return "mihomo-linux-amd64-compatible-" + version + ".gz", nil
	case "arm64":
		return "mihomo-linux-arm64-" + version + ".gz", nil
	}
	return "", errors.New("core updates support Linux AMD64 and ARM64")
}
func (a *App) managedCoreDir() string {
	if a.managedDir != "" {
		return a.managedDir
	}
	if os.Geteuid() != 0 {
		return filepath.Join(a.Store.Paths.Data, "cores")
	}
	hash := sha256.Sum256([]byte(strings.Join([]string{a.Store.Paths.Home, a.Store.Paths.Config, a.Store.Paths.Data, a.Store.Paths.Cache}, "\x00")))
	return filepath.Join("/var/lib/clashtx/cores", strconv.Itoa(a.Store.Owner.UID), fmt.Sprintf("%x", hash))
}
func trustedCore(path string) bool {
	euid := uint32(os.Geteuid())
	clean := filepath.Clean(path)
	for p := clean; p != "/" && p != "."; p = filepath.Dir(p) {
		st, e := os.Lstat(p)
		if e != nil || st.Mode()&os.ModeSymlink != 0 {
			return false
		}
		info, ok := st.Sys().(*syscall.Stat_t)
		if !ok {
			return false
		}
		if euid == 0 {
			if st.Mode().Perm()&0022 != 0 || info.Uid != 0 {
				return false
			}
		} else {
			if p == clean || p == filepath.Dir(clean) {
				if info.Uid != euid || st.Mode().Perm()&0022 != 0 {
					return false
				}
			} else if info.Uid != 0 && info.Uid != euid {
				return false
			}
		}
	}
	st, e := os.Stat(path)
	return e == nil && st.Mode().IsRegular() && st.Mode().Perm()&0100 != 0
}
func (a *App) ensureCoreDir() error {
	dir := a.managedCoreDir()
	if e := rejectSymlinks(dir); e != nil {
		return e
	}
	euid := uint32(os.Geteuid())
	base := "/var/lib/clashtx"
	if a.managedDir != "" || euid != 0 {
		base = dir
	}
	if e := os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	if e := os.Chmod(dir, 0700); e != nil {
		return e
	}
	for p := dir; ; p = filepath.Dir(p) {
		st, e := os.Lstat(p)
		if e != nil {
			return e
		}
		if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 || st.Sys().(*syscall.Stat_t).Uid != euid || st.Mode().Perm()&0022 != 0 {
			if euid == 0 {
				return errors.New("core update directory must be root-owned and private")
			}
			return errors.New("core update directory must be user-owned and private")
		}
		if p == base || p == "/" {
			break
		}
	}
	entries, e := os.ReadDir(dir)
	if e != nil {
		return e
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".candidate-") {
			st, e := entry.Info()
			if e != nil {
				return e
			}
			if st.Mode().IsRegular() {
				if e = os.Remove(filepath.Join(dir, entry.Name())); e != nil {
					return e
				}
			}
		}
	}
	return nil
}
func (a *App) fetchCoreURL(raw string, limit int64) ([]byte, error) {
	proxies := []func(*http.Request) (*url.URL, error){nil}
	if c, e := a.Store.Config(); e == nil && a.AssertOwner(c) == nil && a.verifiedProxy(c) {
		proxy, _ := url.Parse("http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(c.MixedPort)))
		proxies = append(proxies, http.ProxyURL(proxy))
	}
	for _, proxy := range proxies {
		timeout := 90 * time.Second
		if limit <= 2<<20 {
			timeout = 40 * time.Second
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		tr := &http.Transport{Proxy: proxy, DialContext: (&net.Dialer{Timeout: 10 * time.Second}).DialContext, TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 15 * time.Second}
		client := &http.Client{Transport: tr, Timeout: timeout}
		req, e := http.NewRequestWithContext(ctx, "GET", raw, nil)
		if e != nil {
			cancel()
			return nil, e
		}
		req.Header.Set("User-Agent", "ClashTerminalX/"+Version)
		req.Header.Set("Accept", "application/vnd.github+json")
		res, e := client.Do(req)
		if e == nil {
			if res.StatusCode != 200 {
				e = fmt.Errorf("HTTP %d", res.StatusCode)
			} else if res.ContentLength > limit {
				e = errors.New("download exceeds size limit")
			}
			var b []byte
			if e == nil {
				b, e = io.ReadAll(io.LimitReader(res.Body, limit+1))
				if int64(len(b)) > limit {
					e = errors.New("download exceeds size limit")
				}
			}
			res.Body.Close()
			tr.CloseIdleConnections()
			cancel()
			if e == nil {
				return b, nil
			}
		} else {
			tr.CloseIdleConnections()
			cancel()
		}
	}
	return nil, errors.New("official core download failed or exceeded its size limit")
}
func (a *App) CheckCoreUpdate() (*CoreRelease, error) {
	endpoint := a.releaseURL
	if endpoint == "" {
		endpoint = "https://api.github.com/repos/MetaCubeX/mihomo/releases/latest"
	}
	b, e := a.fetchCoreURL(endpoint, 2<<20)
	if e != nil {
		return nil, e
	}
	var release struct {
		Tag        string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
		Assets     []struct {
			Name   string `json:"name"`
			URL    string `json:"browser_download_url"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	if e = json.Unmarshal(b, &release); e != nil {
		return nil, errors.New("invalid official release metadata")
	}
	if release.Draft || release.Prerelease || !stableVersion.MatchString(release.Tag) {
		return nil, errors.New("release is not a stable version")
	}
	asset, e := coreAsset(runtime.GOARCH, release.Tag)
	if e != nil {
		return nil, e
	}
	current := versionInOutput.FindString(a.CoreVersion())
	info := &CoreRelease{Current: current, Latest: release.Tag, Asset: asset, CustomPath: os.Getenv("CLASHTX_CORE_PATH") != ""}
	if current == "" {
		return nil, errors.New("cannot detect the installed core version")
	}
	info.Available, e = newerVersion(current, release.Tag)
	if e != nil {
		return nil, e
	}
	for _, entry := range release.Assets {
		if entry.Name != asset {
			continue
		}
		digest := strings.TrimPrefix(entry.Digest, "sha256:")
		if !strings.HasPrefix(entry.Digest, "sha256:") || len(digest) != 64 {
			return nil, errors.New("official asset has no SHA256 digest")
		}
		if _, e = hex.DecodeString(digest); e != nil {
			return nil, errors.New("invalid asset SHA256 digest")
		}
		if a.releaseURL == "" {
			u, e := url.Parse(entry.URL)
			if e != nil || u.Scheme != "https" || u.Host != "github.com" || !strings.HasPrefix(u.Path, "/MetaCubeX/mihomo/releases/download/"+release.Tag+"/") {
				return nil, errors.New("asset is not an official Mihomo download")
			}
		}
		info.URL = entry.URL
		info.Digest = digest
		return info, nil
	}
	return nil, errors.New("release has no compatible core asset")
}
func (a *App) CoreUpdateStatus() CoreUpdateStatus {
	a.coreMu.Lock()
	defer a.coreMu.Unlock()
	return a.coreJob
}
func (a *App) corePhase(phase string, release *CoreRelease) {
	a.coreMu.Lock()
	defer a.coreMu.Unlock()
	a.coreJob.Phase = phase
	if release != nil {
		a.coreJob.Release = release
	}
}
func (a *App) reserveCoreUpdate() (func(), error) {
	if os.Getenv("CLASHTX_CORE_PATH") != "" {
		return nil, errors.New("CLASHTX_CORE_PATH is set; update the custom core separately")
	}
	unlock, e := a.Store.TryLock(".core-update.lock")
	if e != nil {
		return nil, errors.New("a core update is already running")
	}
	a.coreMu.Lock()
	a.coreJob = CoreUpdateStatus{Running: true, Phase: "checking"}
	a.coreMu.Unlock()
	return unlock, nil
}
func (a *App) finishCoreUpdate(e error) {
	a.coreMu.Lock()
	defer a.coreMu.Unlock()
	a.coreJob.Running = false
	if e != nil {
		a.coreJob.Error = e.Error()
		a.coreJob.Phase = "failed"
	} else {
		a.coreJob.Phase = "complete"
		if a.coreJob.Release != nil {
			completed := *a.coreJob.Release
			completed.Current = completed.Latest
			completed.Available = false
			a.coreJob.Release = &completed
		}
	}
}
func (a *App) StartCoreUpdate() error {
	unlock, e := a.reserveCoreUpdate()
	if e != nil {
		return e
	}
	go func() { defer unlock(); a.finishCoreUpdate(a.performCoreUpdate()) }()
	return nil
}
func (a *App) UpdateCore() error {
	unlock, e := a.reserveCoreUpdate()
	if e != nil {
		return e
	}
	defer unlock()
	e = a.performCoreUpdate()
	a.finishCoreUpdate(e)
	return e
}
func unpackCore(b []byte, digest string) ([]byte, error) {
	return unpackCoreLimited(b, digest, coreExtractLimit)
}
func unpackCoreLimited(b []byte, digest string, limit int64) ([]byte, error) {
	sum := sha256.Sum256(b)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), digest) {
		return nil, errors.New("core SHA256 mismatch")
	}
	reader, e := gzip.NewReader(bytes.NewReader(b))
	if e != nil {
		return nil, e
	}
	defer reader.Close()
	raw, e := io.ReadAll(io.LimitReader(reader, limit+1))
	if e != nil {
		return nil, e
	}
	if int64(len(raw)) > limit {
		return nil, errors.New("decompressed core exceeds size limit")
	}
	return raw, nil
}
func (a *App) performCoreUpdate() error {
	info, e := a.CheckCoreUpdate()
	if e != nil {
		return e
	}
	a.corePhase("downloading", info)
	if !info.Available {
		return nil
	}
	b, e := a.fetchCoreURL(info.URL, coreDownloadLimit)
	if e != nil {
		return e
	}
	raw, e := unpackCore(b, info.Digest)
	if e != nil {
		return e
	}
	if e = a.ensureCoreDir(); e != nil {
		return e
	}
	f, e := os.CreateTemp(a.managedCoreDir(), ".candidate-*")
	if e != nil {
		return e
	}
	candidate := f.Name()
	defer os.Remove(candidate)
	if _, e = f.Write(raw); e == nil {
		e = f.Chmod(0700)
	}
	if e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e == nil {
		e = closeErr
	}
	if e != nil {
		return e
	}
	out, e := commandOutput(3*time.Second, candidate, "-v")
	if e != nil {
		return errors.New("candidate core cannot execute")
	}
	if strings.TrimPrefix(versionInOutput.FindString(string(out)), "v") != strings.TrimPrefix(info.Latest, "v") {
		return errors.New("candidate core version does not match the release")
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
	c, e := a.Store.Config()
	if e != nil {
		return e
	}
	generated, e := a.Generate(c, nil)
	if e != nil {
		return e
	}
	a.corePhase("validating", nil)
	if e = a.validateWithCore(candidate, generated); e != nil {
		return e
	}
	active := a.Active()
	// Never replace a core when its recorded live process cannot be verified.
	record, e := a.record()
	if e != nil {
		return e
	}
	if record.Version != 0 && !active {
		if _, e = os.Stat(fmt.Sprintf("/proc/%d", record.Core.PID)); e == nil {
			return errors.New("recorded core is live but unverified")
		}
	}
	a.corePhase("switching", nil)
	return a.switchCore(candidate, active, a.stop, a.start)
}
func (a *App) switchCore(candidate string, active bool, stop, start func() error) error {
	path := filepath.Join(a.managedCoreDir(), "mihomo")
	backup := path + ".previous"
	if active {
		if e := stop(); e != nil && !os.IsNotExist(e) {
			return e
		}
	}
	hadPrevious := fileExists(path)
	if hadPrevious {
		if e := os.Remove(backup); e != nil && !os.IsNotExist(e) {
			if active {
				_ = start()
			}
			return e
		}
		if e := os.Rename(path, backup); e != nil {
			if active {
				_ = start()
			}
			return e
		}
	}
	if e := os.Rename(candidate, path); e != nil {
		if hadPrevious {
			_ = os.Rename(backup, path)
		}
		if active {
			_ = start()
		}
		return e
	}
	if d, e := os.Open(filepath.Dir(path)); e == nil {
		_ = d.Sync()
		d.Close()
	}
	if active {
		if e := start(); e != nil {
			stopErr := stop()
			if stopErr != nil && !os.IsNotExist(stopErr) {
				return fmt.Errorf("new core failed: %v; cannot safely stop it for rollback: %w", e, stopErr)
			}
			_ = os.Remove(path)
			if hadPrevious {
				if restoreErr := os.Rename(backup, path); restoreErr != nil {
					return fmt.Errorf("new core failed: %v; rollback failed: %w", e, restoreErr)
				}
			}
			if restoreErr := start(); restoreErr != nil {
				return fmt.Errorf("new core failed: %v; previous core restart failed: %w", e, restoreErr)
			}
			return fmt.Errorf("new core failed; previous core restored: %w", e)
		}
	}
	return nil
}

func (a *App) SetCoreCheck(info *CoreRelease) {
	a.coreMu.Lock()
	defer a.coreMu.Unlock()
	if !a.coreJob.Running {
		a.coreJob = CoreUpdateStatus{Phase: "checked", Release: info}
	}
}

// Keep the owner process alive until an update has finished switching or rolling back.
func (a *App) WaitCoreUpdate() {
	for a.CoreUpdateStatus().Running {
		time.Sleep(100 * time.Millisecond)
	}
}
