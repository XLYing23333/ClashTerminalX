package webui

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/XLYing23333/ClashTerminalX/internal/app"
)

const Cookie = "clashtx_session"
const iterations = 600000
const sessionSeconds = 12 * 3600

type Credentials struct {
	Salt       string `json:"salt"`
	Hash       string `json:"hash"`
	Iterations int    `json:"iterations"`
}
type session struct {
	Expires time.Time
	CSRF    string
}
type Auth struct {
	store       *app.Store
	mu          sync.Mutex
	sessions    map[string]session
	attempts    map[string][]time.Time
	fingerprint string
}

func token() string {
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b)
}
func digest(s string) string { b := sha256.Sum256([]byte(s)); return hex.EncodeToString(b[:]) }
func NewAuth(s *app.Store, password string) (*Auth, error) {
	a := &Auth{store: s, sessions: map[string]session{}, attempts: map[string][]time.Time{}}
	path := filepath.Join(s.Paths.Config, "web-auth.json")
	if password != "" {
		if e := a.SetPassword(password); e != nil {
			return nil, e
		}
	} else if _, e := os.Stat(path); os.IsNotExist(e) {
		if e = a.SetPassword("7897"); e != nil {
			return nil, e
		}
	}
	c, e := a.credentials()
	if e != nil {
		return nil, e
	}
	a.fingerprint = c.Hash
	return a, nil
}
func (a *Auth) credentials() (Credentials, error) {
	var c Credentials
	e := a.store.Transaction(func() error {
		p := filepath.Join(a.store.Paths.Config, "web-auth.json")
		st, e := os.Lstat(p)
		if e != nil {
			return e
		}
		if st.Mode()&os.ModeSymlink != 0 {
			return errors.New("authentication file must not be a symbolic link")
		}
		b, e := app.ReadRegular(p, 64<<10)
		if e != nil {
			return e
		}
		return json.Unmarshal(b, &c)
	})
	if e != nil {
		return c, e
	}
	salt, se := hex.DecodeString(c.Salt)
	hash, he := hex.DecodeString(c.Hash)
	if c.Iterations != iterations || se != nil || he != nil || len(salt) != 16 || len(hash) != 32 {
		return c, errors.New("invalid authentication file; reset with ui --password")
	}
	return c, nil
}
func (a *Auth) SetPassword(password string) error {
	if len([]rune(password)) < 1 || len([]rune(password)) > 256 {
		return errors.New("password must contain 1–256 characters")
	}
	salt := make([]byte, 16)
	if _, e := rand.Read(salt); e != nil {
		return e
	}
	hash, e := pbkdf2.Key(sha256.New, password, salt, iterations, 32)
	if e != nil {
		return e
	}
	return a.store.Transaction(func() error {
		return a.store.WriteJSON(filepath.Join(a.store.Paths.Config, "web-auth.json"), Credentials{hex.EncodeToString(salt), hex.EncodeToString(hash), iterations})
	})
}
func (a *Auth) refresh() (Credentials, error) {
	c, e := a.credentials()
	if e != nil {
		return c, e
	}
	if c.Hash != a.fingerprint {
		a.sessions = map[string]session{}
		a.fingerprint = c.Hash
	}
	now := time.Now()
	for k, v := range a.sessions {
		if !v.Expires.After(now) {
			delete(a.sessions, k)
		}
	}
	for k, v := range a.attempts {
		alive := v[:0]
		for _, t := range v {
			if t.After(now.Add(-time.Minute)) {
				alive = append(alive, t)
			}
		}
		if len(alive) == 0 {
			delete(a.attempts, k)
		} else {
			a.attempts[k] = alive
		}
	}
	return c, nil
}
func (a *Auth) Login(address, password string) (string, string, int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	c, e := a.refresh()
	if e != nil {
		return "", "", 500, e
	}
	host, _, e := net.SplitHostPort(address)
	if e != nil {
		host = address
	}
	if len(a.attempts[host]) >= 5 {
		return "", "", 429, errors.New("too many failed logins; try again in one minute")
	}
	salt, _ := hex.DecodeString(c.Salt)
	hash, e := pbkdf2.Key(sha256.New, password, salt, iterations, 32)
	if e != nil {
		return "", "", 500, e
	}
	if !hmac.Equal([]byte(hex.EncodeToString(hash)), []byte(c.Hash)) {
		a.attempts[host] = append(a.attempts[host], time.Now())
		return "", "", 401, errors.New("incorrect password")
	}
	delete(a.attempts, host)
	key, csrf := token(), token()
	if len(a.sessions) >= 4096 {
		for k := range a.sessions {
			delete(a.sessions, k)
			break
		}
	}
	a.sessions[digest(key)] = session{time.Now().Add(sessionSeconds * time.Second), csrf}
	return key, csrf, 200, nil
}
func (a *Auth) Session(r *http.Request) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, e := a.refresh(); e != nil {
		return "", e
	}
	c, e := r.Cookie(Cookie)
	if e != nil {
		return "", errors.New("login required")
	}
	v, ok := a.sessions[digest(c.Value)]
	if !ok {
		return "", errors.New("login required")
	}
	return v.CSRF, nil
}
func (a *Auth) Logout(r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if c, e := r.Cookie(Cookie); e == nil {
		delete(a.sessions, digest(c.Value))
	}
}
