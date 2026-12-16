package app

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/sys/unix"
)

type Owner struct {
	UID, GID   int
	Name, Home string
}
type Paths struct{ Home, Config, Data, Cache, Subscriptions, Generated, ConfigFile, State, PID, Logs string }
type Subscription struct {
	Name      string  `json:"name"`
	URL       string  `json:"url"`
	File      string  `json:"file"`
	UpdatedAt *string `json:"updated_at"`
}
type Config struct {
	Subscriptions      []Subscription    `json:"subscriptions"`
	ActiveSubscription *string           `json:"active_subscription"`
	ProxyMode          string            `json:"proxy_mode"`
	SortMode           string            `json:"sort_mode"`
	SelectedNodes      map[string]string `json:"selected_nodes"`
	ActiveNodeGroup    *string           `json:"active_node_group"`
	SystemProxyEnabled bool              `json:"system_proxy_enabled"`
	SystemProxyHost    string            `json:"system_proxy_host"`
	SystemProxyNoProxy string            `json:"system_proxy_no_proxy"`
	NetworkMode        string            `json:"network_mode"`
	TunEnabled         bool              `json:"tun_enabled"`
	MixedPort          int               `json:"mixed_port"`
	ExternalController string            `json:"external_controller"`
	Secret             string            `json:"secret"`
	Language           string            `json:"language,omitempty"`
	MigrationWarnings  []string          `json:"migration_warnings"`
}
type State struct {
	LastLatency map[string]int `json:"last_latency_ms"`
}
type Store struct {
	Paths Paths
	Owner Owner
	mu    sync.Mutex
}

func ResolveOwner(explicit string) (Owner, error) {
	uid := strconv.Itoa(os.Getuid())
	if explicit != "" {
		if os.Geteuid() != 0 {
			return Owner{}, errors.New("--owner-uid requires root")
		}
		uid = explicit
	} else if os.Geteuid() == 0 && os.Getenv("SUDO_UID") != "" {
		uid = os.Getenv("SUDO_UID")
	}
	id, err := strconv.Atoi(uid)
	if err != nil || id < 0 {
		return Owner{}, errors.New("invalid owner UID")
	}
	u, err := user.LookupId(strconv.Itoa(id))
	if err != nil {
		return Owner{}, err
	}
	gid, err := strconv.Atoi(u.Gid)
	if err != nil {
		return Owner{}, err
	}
	if !filepath.IsAbs(u.HomeDir) {
		return Owner{}, errors.New("account home must be absolute")
	}
	return Owner{id, gid, u.Username, u.HomeDir}, nil
}
func NewStore(owner Owner, home string) (*Store, error) {
	if home == "" {
		home = os.Getenv("CLASHTX_HOME")
	}
	if home == "" {
		home = filepath.Join(owner.Home, ".clashtx")
	}
	home, err := filepath.Abs(home)
	if err != nil {
		return nil, err
	}
	resolve := func(key, part string) string {
		if v := os.Getenv(key); v != "" {
			return v
		}
		return filepath.Join(home, part)
	}
	p := Paths{Home: home, Config: resolve("CLASHTX_CONFIG_DIR", "config"), Data: resolve("CLASHTX_DATA_DIR", "data"), Cache: resolve("CLASHTX_CACHE_DIR", "cache")}
	for _, v := range []*string{&p.Config, &p.Data, &p.Cache} {
		*v, err = filepath.Abs(*v)
		if err != nil {
			return nil, err
		}
	}
	p.Subscriptions = filepath.Join(p.Config, "subscriptions")
	p.Generated = filepath.Join(p.Config, "mihomo.yaml")
	p.ConfigFile = filepath.Join(p.Config, "config.json")
	p.State = filepath.Join(p.Config, "state.json")
	p.PID = filepath.Join(p.Cache, "mihomo.pid")
	p.Logs = filepath.Join(p.Cache, "logs")
	s := &Store{Paths: p, Owner: owner}
	for _, d := range []string{p.Home, p.Config, p.Data, p.Cache, p.Subscriptions, p.Logs} {
		if err = s.ensureDir(d); err != nil {
			return nil, err
		}
	}
	err = s.Transaction(func() error {
		isNew := !fileExists(p.ConfigFile)
		c, e := s.loadConfig()
		if e != nil {
			return e
		}
		if isNew {
			if e = s.ensureDirectFile(); e != nil {
				return e
			}
			c.MixedPort = pickFreeLoopbackPort(c.MixedPort, c.MixedPort+100)
			ctrlPort := pickFreeLoopbackPort(19090, 19190)
			c.ExternalController = net.JoinHostPort("127.0.0.1", strconv.Itoa(ctrlPort))
		}
		if c.Secret == "" {
			c.Secret = randomToken(32)
		}
		return s.saveConfig(c)
	})
	return s, err
}
func (s *Store) ensureDir(path string) error {
	if err := rejectSymlinks(path); err != nil {
		return err
	}
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	if err := os.Chmod(path, 0700); err != nil {
		return err
	}
	if os.Geteuid() == 0 {
		return os.Chown(path, s.Owner.UID, s.Owner.GID)
	}
	return nil
}
func rejectSymlinks(path string) error {
	path = filepath.Clean(path)
	for path != "/" && path != "." {
		st, err := os.Lstat(path)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil && st.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("symbolic links are not allowed: %s", path)
		}
		path = filepath.Dir(path)
	}
	return nil
}
func randomToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
func pickFreeLoopbackPort(start, limit int) int {
	for port := start; port <= limit; port++ {
		l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err == nil {
			_ = l.Close()
			return port
		}
	}
	return start
}

func Defaults() Config {
	return Config{Subscriptions: []Subscription{}, ProxyMode: "rule", SortMode: "latency", SelectedNodes: map[string]string{}, SystemProxyEnabled: true, SystemProxyHost: "127.0.0.1", SystemProxyNoProxy: "localhost,127.0.0.1,::1,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16", NetworkMode: "system", MixedPort: 7897, ExternalController: "127.0.0.1:19090", MigrationWarnings: []string{}}
}
func (s *Store) Transaction(fn func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.Lock(".config.lock")
	if err != nil {
		return err
	}
	defer unlock()
	return fn()
}
func (s *Store) Lock(name string) (func(), error)    { return s.lock(name, false) }
func (s *Store) TryLock(name string) (func(), error) { return s.lock(name, true) }
func (s *Store) lock(name string, nonblocking bool) (func(), error) {
	dir := s.Paths.Config
	if name != ".config.lock" {
		dir = s.Paths.Cache
	}
	path := filepath.Join(dir, name)
	if err := rejectSymlinks(path); err != nil {
		return nil, err
	}
	fd, err := unix.Open(path, unix.O_CREAT|unix.O_RDWR|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0600)
	if err != nil {
		return nil, err
	}
	var st unix.Stat_t
	if e := unix.Fstat(fd, &st); e != nil || st.Mode&unix.S_IFMT != unix.S_IFREG {
		unix.Close(fd)
		return nil, errors.New("invalid lock file")
	}
	if os.Geteuid() == 0 {
		_ = unix.Fchown(fd, s.Owner.UID, s.Owner.GID)
	}
	flags := unix.LOCK_EX
	if nonblocking {
		flags |= unix.LOCK_NB
	}
	if err = unix.Flock(fd, flags); err != nil {
		unix.Close(fd)
		return nil, err
	}
	return func() { _ = unix.Flock(fd, unix.LOCK_UN); _ = unix.Close(fd) }, nil
}
func readJSON(path string, v any) error {
	if err := rejectSymlinks(path); err != nil {
		return err
	}
	b, err := ReadRegular(path, 16<<20)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(b))) == 0 {
		return fmt.Errorf("empty JSON file: %s", path)
	}
	if err = json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("invalid JSON in %s (file preserved): %w", path, err)
	}
	return nil
}
func (s *Store) loadConfig() (Config, error) {
	c := Defaults()
	err := readJSON(s.Paths.ConfigFile, &c)
	if err != nil {
		return c, err
	}
	if c.Subscriptions == nil {
		c.Subscriptions = []Subscription{}
	}
	if c.SelectedNodes == nil {
		c.SelectedNodes = map[string]string{}
	}
	if c.MigrationWarnings == nil {
		c.MigrationWarnings = []string{}
	}
	if c.NetworkMode != "system" && c.NetworkMode != "tun" {
		if c.TunEnabled {
			c.NetworkMode = "tun"
		} else {
			c.NetworkMode = "system"
		}
	}
	c.TunEnabled = c.NetworkMode == "tun"
	if c.TunEnabled {
		c.SystemProxyEnabled = false
	}
	normalized, e := ControllerAddress(c.ExternalController)
	if e != nil {
		return c, e
	}
	c.ExternalController = normalized
	if err = ValidateConfig(c); err != nil {
		return c, err
	}
	return c, nil
}
func (s *Store) Config() (Config, error) {
	var c Config
	err := s.Transaction(func() error { var e error; c, e = s.loadConfig(); return e })
	return c, err
}
func (s *Store) saveConfig(c Config) error { return s.WriteJSON(s.Paths.ConfigFile, c) }
func (s *Store) Edit(fn func(*Config) error) error {
	return s.Transaction(func() error {
		c, e := s.loadConfig()
		if e != nil {
			return e
		}
		if e = fn(&c); e != nil {
			return e
		}
		if e = ValidateConfig(c); e != nil {
			return e
		}
		return s.saveConfig(c)
	})
}
func (s *Store) State() (State, error) {
	v := State{LastLatency: map[string]int{}}
	e := s.Transaction(func() error { return readJSON(s.Paths.State, &v) })
	if v.LastLatency == nil {
		v.LastLatency = map[string]int{}
	}
	return v, e
}
func (s *Store) SaveLatency(values map[string]int) error {
	return s.Transaction(func() error {
		v := State{LastLatency: map[string]int{}}
		if e := readJSON(s.Paths.State, &v); e != nil {
			return e
		}
		if v.LastLatency == nil {
			v.LastLatency = map[string]int{}
		}
		for k, n := range values {
			v.LastLatency[k] = n
		}
		return s.WriteJSON(s.Paths.State, v)
	})
}
func (s *Store) WriteJSON(path string, v any) error {
	b, e := json.MarshalIndent(v, "", "  ")
	if e != nil {
		return e
	}
	return s.AtomicWrite(path, append(b, '\n'))
}
func (s *Store) AtomicWrite(path string, b []byte) error {
	if err := rejectSymlinks(path); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".clashtx-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if err = f.Chmod(0600); err == nil && os.Geteuid() == 0 {
		err = f.Chown(s.Owner.UID, s.Owner.GID)
	}
	if err == nil {
		_, err = f.Write(b)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = os.Rename(name, path); err != nil {
		return err
	}
	d, e := os.Open(filepath.Dir(path))
	if e != nil {
		return e
	}
	defer d.Close()
	return d.Sync()
}
func (s *Store) SubscriptionPath(name string) (string, error) {
	if name == "" || filepath.Base(name) != name || !strings.HasSuffix(name, ".yaml") {
		return "", errors.New("invalid subscription file")
	}
	p := filepath.Join(s.Paths.Subscriptions, name)
	return p, rejectSymlinks(p)
}

func (s *Store) PruneLatency(valid map[string]bool) error {
	return s.Transaction(func() error {
		v := State{LastLatency: map[string]int{}}
		if e := readJSON(s.Paths.State, &v); e != nil {
			return e
		}
		changed := false
		for node := range v.LastLatency {
			if !valid[node] {
				delete(v.LastLatency, node)
				changed = true
			}
		}
		if changed {
			return s.WriteJSON(s.Paths.State, v)
		}
		return nil
	})
}
