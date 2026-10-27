package webui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/XLYing23333/ClashTerminalX/internal/app"
)

func handler(t *testing.T) (http.Handler, *app.Store) {
	t.Helper()
	for _, k := range []string{"CLASHTX_HOME", "CLASHTX_CONFIG_DIR", "CLASHTX_DATA_DIR", "CLASHTX_CACHE_DIR"} {
		t.Setenv(k, "")
	}
	u, _ := user.Current()
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)
	s, e := app.NewStore(app.Owner{UID: uid, GID: gid, Name: u.Username, Home: u.HomeDir}, filepath.Join(t.TempDir(), ".clashtx"))
	if e != nil {
		t.Fatal(e)
	}
	h, e := New(app.New(s), "127.0.0.1", "")
	if e != nil {
		t.Fatal(e)
	}
	return h, s
}
func request(h http.Handler, method, path, body string, cookie *http.Cookie, csrf string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1"+path, bytes.NewBufferString(body))
	r.RemoteAddr = "127.0.0.1:12345"
	if cookie != nil {
		r.AddCookie(cookie)
	}
	if csrf != "" {
		r.Header.Set("X-CSRF-Token", csrf)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func TestAuthCSRFAndHost(t *testing.T) {
	h, _ := handler(t)
	for _, path := range []string{"/api/dashboard", "/api/docs", "/openapi.json", "/api/core/check-update", "/api/core/update/status"} {
		if w := request(h, "GET", path, "", nil, ""); w.Code != 401 {
			t.Fatalf("unprotected %s: %d", path, w.Code)
		}
	}
	w := request(h, "POST", "/api/auth/login", `{"password":"7897"}`, nil, "")
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatal("unsafe cookie")
	}
	var v map[string]string
	json.Unmarshal(w.Body.Bytes(), &v)
	csrf := v["csrf_token"]
	cookie := cookies[0]
	if w = request(h, "GET", "/api/auth/session", "", cookie, ""); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if update := request(h, "POST", "/api/core/update", "", cookie, ""); update.Code != 403 {
		t.Fatal("core update accepted without CSRF")
	}
	if status := request(h, "GET", "/api/core/update/status", "", cookie, ""); status.Code != 200 {
		t.Fatal(status.Body.String())
	}
	if w = request(h, "POST", "/api/auth/logout", "", cookie, ""); w.Code != 403 {
		t.Fatal("CSRF missing accepted")
	}
	if w = request(h, "POST", "/api/auth/logout", "", cookie, csrf); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if w = request(h, "GET", "/api/auth/session", "", cookie, ""); w.Code != 401 {
		t.Fatal("logout retained session")
	}
	r := httptest.NewRequest("GET", "http://attacker.example/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if rec.Code != 400 {
		t.Fatal("DNS rebinding host accepted")
	}
	w = request(h, "GET", "/", "", nil, "")
	if w.Code != 200 || w.Header().Get("Content-Security-Policy") == "" {
		t.Fatal("missing UI or security headers")
	}
}
func TestLimitAndPasswordPersistence(t *testing.T) {
	h, s := handler(t)
	for i := 0; i < 5; i++ {
		if w := request(h, "POST", "/api/auth/login", `{"password":"wrong"}`, nil, ""); w.Code != 401 {
			t.Fatal(w.Code)
		}
	}
	if w := request(h, "POST", "/api/auth/login", `{"password":"7897"}`, nil, ""); w.Code != 429 {
		t.Fatal("rate limit failed")
	}
	auth, e := NewAuth(s, "new中文password")
	if e != nil {
		t.Fatal(e)
	}
	h, e = New(app.New(s), "127.0.0.1", "")
	if e != nil {
		t.Fatal(e)
	}
	if w := request(h, "POST", "/api/auth/login", `{"password":"new中文password"}`, nil, ""); w.Code != 200 {
		t.Fatal("password not persisted")
	}
	b, _ := os.ReadFile(filepath.Join(s.Paths.Config, "web-auth.json"))
	if bytes.Contains(b, []byte("new中文password")) {
		t.Fatal("plaintext saved")
	}
	key, _, _, e := auth.Login("127.0.0.2:1", "new中文password")
	if e != nil {
		t.Fatal(e)
	}
	auth.SetPassword("changed")
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(&http.Cookie{Name: Cookie, Value: key})
	if _, e = auth.Session(r); e == nil {
		t.Fatal("password change retained session")
	}
}
func TestNoLoginSecretEcho(t *testing.T) {
	h, _ := handler(t)
	secret := `{"password":{"secret":"hide-me"}}`
	w := request(h, "POST", "/api/auth/login", secret, nil, "")
	if w.Code != 422 || bytes.Contains(w.Body.Bytes(), []byte("hide-me")) {
		t.Fatal("validation leaked password")
	}
}
