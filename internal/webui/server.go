package webui

import (
	"context"
	"crypto/hmac"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/XLYing23333/ClashTerminalX/internal/app"
)

//go:embed static/*
var assets embed.FS

type Server struct {
	App  *app.App
	Auth *Auth
	Host string
}

func New(a *app.App, host, password string) (http.Handler, error) {
	auth, e := NewAuth(a.Store, password)
	if e != nil {
		return nil, e
	}
	s := &Server{a, auth, host}
	mux := http.NewServeMux()
	static, _ := fs.Sub(assets, "static")
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		b, _ := assets.ReadFile("static/index.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(b)
	})
	mux.HandleFunc("/api/", s.api)
	mux.HandleFunc("GET /openapi.json", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, OpenAPI()) })
	return s.middleware(mux), nil
}
func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
func failure(w http.ResponseWriter, code int, e error) {
	writeJSON(w, code, map[string]string{"detail": e.Error()})
}
func decode(r *http.Request, v any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if e := dec.Decode(v); e != nil {
		return errors.New("invalid JSON request")
	}
	var extra any
	if dec.Decode(&extra) != io.EOF {
		return errors.New("request must contain one JSON value")
	}
	return nil
}
func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self'; frame-ancestors 'none'; base-uri 'self'")
		loopback := s.Host == "localhost"
		if ip := net.ParseIP(s.Host); ip != nil && ip.IsLoopback() {
			loopback = true
		}
		if loopback {
			host := r.Host
			if h, _, e := net.SplitHostPort(host); e == nil {
				host = h
			}
			if host != "localhost" && host != "127.0.0.1" && host != "::1" && host != s.Host {
				failure(w, 400, errors.New("invalid Host header"))
				return
			}
		}
		protected := strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/openapi.json"
		if protected {
			w.Header().Set("Cache-Control", "no-store")
		}
		if protected && r.URL.Path != "/api/auth/login" {
			csrf, e := s.Auth.Session(r)
			if e != nil {
				failure(w, 401, e)
				return
			}
			if r.Method != "GET" && r.Method != "HEAD" && r.Method != "OPTIONS" && !hmac.Equal([]byte(csrf), []byte(r.Header.Get("X-CSRF-Token"))) {
				failure(w, 403, errors.New("invalid CSRF token"))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
func (s *Server) api(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	method := r.Method
	message := func(e error) {
		if e != nil {
			failure(w, 400, e)
		} else {
			writeJSON(w, 200, map[string]string{"message": "Operation completed."})
		}
	}
	badBody := func(v any) bool {
		if e := decode(r, v); e != nil {
			failure(w, 422, e)
			return true
		}
		return false
	}
	switch {
	case path == "/api/auth/login" && method == "POST":
		var v struct {
			Password string `json:"password"`
		}
		if badBody(&v) {
			return
		}
		if len([]rune(v.Password)) < 1 || len([]rune(v.Password)) > 256 {
			failure(w, 422, errors.New("password must contain 1–256 characters"))
			return
		}
		key, csrf, code, e := s.Auth.Login(r.RemoteAddr, v.Password)
		if e != nil {
			if code == 429 {
				w.Header().Set("Retry-After", "60")
			}
			failure(w, code, e)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: Cookie, Value: key, Path: "/", MaxAge: sessionSeconds, HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil})
		writeJSON(w, 200, map[string]string{"csrf_token": csrf})
	case path == "/api/auth/session" && method == "GET":
		csrf, _ := s.Auth.Session(r)
		writeJSON(w, 200, map[string]string{"csrf_token": csrf})
	case path == "/api/auth/logout" && method == "POST":
		s.Auth.Logout(r)
		http.SetCookie(w, &http.Cookie{Name: Cookie, Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
		message(nil)
	case path == "/api/core/check-update" && method == "GET":
		info, e := s.App.CheckCoreUpdate()
		if e != nil {
			failure(w, 400, e)
		} else {
			writeJSON(w, 200, info)
		}
	case path == "/api/core/update" && method == "POST":
		if e := s.App.StartCoreUpdate(); e != nil {
			failure(w, 409, e)
		} else {
			writeJSON(w, 202, s.App.CoreUpdateStatus())
		}
	case path == "/api/core/update/status" && method == "GET":
		writeJSON(w, 200, s.App.CoreUpdateStatus())
	case path == "/api/dashboard" && method == "GET":
		writeJSON(w, 200, s.App.Dashboard())
	case path == "/api/traffic" && method == "GET":
		writeJSON(w, 200, s.App.Traffic())
	case strings.HasPrefix(path, "/api/service/") && method == "POST":
		message(s.App.Service(strings.TrimPrefix(path, "/api/service/")))
	case path == "/api/subscriptions" && method == "GET":
		v, e := s.App.Subscriptions()
		if e != nil {
			failure(w, 500, e)
		} else {
			writeJSON(w, 200, v)
		}
	case path == "/api/subscriptions" && method == "POST":
		var v struct {
			Name string `json:"name"`
			URL  string `json:"url"`
		}
		if badBody(&v) {
			return
		}
		e := s.App.SaveSubscription(v.Name, v.URL)
		if e != nil {
			failure(w, 400, e)
		} else {
			writeJSON(w, 200, map[string]string{"name": v.Name, "message": "Subscription saved."})
		}
	case path == "/api/subscriptions/refresh-all" && method == "POST":
		writeJSON(w, 200, s.App.RefreshAll())
	case strings.HasPrefix(path, "/api/subscriptions/"):
		name := strings.TrimPrefix(path, "/api/subscriptions/")
		switch {
		case method == "POST" && strings.HasSuffix(name, "/activate"):
			name = strings.TrimSuffix(name, "/activate")
			e := s.App.Activate(name)
			if e != nil {
				failure(w, 400, e)
			} else {
				writeJSON(w, 200, map[string]string{"name": name, "message": "Subscription activated."})
			}
		case method == "POST" && strings.HasSuffix(name, "/refresh"):
			name = strings.TrimSuffix(name, "/refresh")
			e := s.App.RefreshSubscription(name)
			if e != nil {
				failure(w, 400, e)
			} else {
				writeJSON(w, 200, map[string]string{"name": name, "message": "Subscription refreshed."})
			}
		case method == "DELETE":
			message(s.App.DeleteSubscription(name))
		default:
			failure(w, 405, errors.New("method not allowed"))
		}
	case path == "/api/nodes" && method == "GET":
		v, e := s.App.Nodes()
		if e != nil {
			failure(w, 400, e)
		} else {
			writeJSON(w, 200, v)
		}
	case path == "/api/mode" && method == "POST":
		var v struct {
			Mode string `json:"mode"`
		}
		if badBody(&v) {
			return
		}
		message(s.App.SetMode(v.Mode))
	case path == "/api/network/mode" && method == "POST":
		var v struct {
			Mode string `json:"mode"`
		}
		if badBody(&v) {
			return
		}
		message(s.App.SetNetwork(v.Mode))
	case path == "/api/sort" && method == "POST":
		var v struct {
			Mode string `json:"sort_mode"`
		}
		if badBody(&v) {
			return
		}
		message(s.App.SetSort(v.Mode))
	case path == "/api/nodes/group" && method == "POST":
		var v struct {
			Group string `json:"group"`
		}
		if badBody(&v) {
			return
		}
		message(s.App.SetGroup(v.Group))
	case path == "/api/nodes/select" && method == "POST":
		var v struct {
			Group string `json:"group"`
			Node  string `json:"node"`
		}
		if badBody(&v) {
			return
		}
		groups, e := s.App.SelectNode(v.Group, v.Node)
		if e != nil {
			failure(w, 400, e)
		} else {
			writeJSON(w, 200, map[string]string{"message": "Node selected.", "groups": strings.Join(groups, ",")})
		}
	case path == "/api/nodes/test" && method == "POST":
		var v struct {
			Node string `json:"node"`
		}
		if badBody(&v) {
			return
		}
		n, e := s.App.Delay(v.Node, true)
		if e != nil {
			failure(w, 400, e)
		} else {
			writeJSON(w, 200, map[string]any{"node": v.Node, "delay": n})
		}
	case path == "/api/nodes/test-all/start" && method == "POST":
		if e := s.App.StartTestAll(); e != nil {
			failure(w, 409, e)
		} else {
			message(nil)
		}
	case path == "/api/nodes/test-all/status" && method == "GET":
		writeJSON(w, 200, s.App.TestProgress())
	case path == "/api/nodes/test-all" && method == "POST":
		v, e := s.App.TestAll()
		if e != nil {
			failure(w, 400, e)
		} else {
			writeJSON(w, 200, v)
		}
	case path == "/api/network" && method == "GET":
		writeJSON(w, 200, s.App.Network())
	case path == "/api/proxy" && method == "GET":
		writeJSON(w, 200, s.App.Network()["proxy"])
	case path == "/api/proxy/apply" && method == "POST":
		var v struct {
			Host    string `json:"host"`
			Port    int    `json:"port"`
			NoProxy string `json:"no_proxy"`
		}
		if badBody(&v) {
			return
		}
		message(s.App.ApplyProxy(v.Host, v.Port, v.NoProxy))
	case path == "/api/proxy/enable" && method == "POST":
		message(s.App.SetProxy(true))
	case path == "/api/proxy/disable" && method == "POST":
		message(s.App.SetProxy(false))
	case path == "/api/docs" && method == "GET":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, "<!doctype html><html><head><meta charset='utf-8'><title>ClashTerminalX API</title></head><body><h1>ClashTerminalX API</h1><p>Management requests require a session cookie and X-CSRF-Token.</p><a href='/openapi.json'>OpenAPI specification</a></body></html>")
	default:
		failure(w, 404, errors.New("endpoint not found"))
	}
}
func OpenAPI() map[string]any {
	paths := map[string]any{}
	for _, entry := range []struct{ Path, Method string }{{"/api/core/check-update", "get"}, {"/api/core/update", "post"}, {"/api/core/update/status", "get"}, {"/api/auth/login", "post"}, {"/api/auth/session", "get"}, {"/api/auth/logout", "post"}, {"/api/dashboard", "get"}, {"/api/traffic", "get"}, {"/api/service/{action}", "post"}, {"/api/subscriptions", "get"}, {"/api/subscriptions", "post"}, {"/api/subscriptions/{name}", "delete"}, {"/api/subscriptions/{name}/activate", "post"}, {"/api/subscriptions/{name}/refresh", "post"}, {"/api/subscriptions/refresh-all", "post"}, {"/api/nodes", "get"}, {"/api/mode", "post"}, {"/api/network/mode", "post"}, {"/api/sort", "post"}, {"/api/nodes/group", "post"}, {"/api/nodes/select", "post"}, {"/api/nodes/test", "post"}, {"/api/nodes/test-all/start", "post"}, {"/api/nodes/test-all/status", "get"}, {"/api/nodes/test-all", "post"}, {"/api/network", "get"}, {"/api/proxy", "get"}, {"/api/proxy/apply", "post"}, {"/api/proxy/enable", "post"}, {"/api/proxy/disable", "post"}} {
		x, _ := paths[entry.Path].(map[string]any)
		if x == nil {
			x = map[string]any{}
		}
		x[entry.Method] = map[string]any{"responses": map[string]any{"200": map[string]string{"description": "Success"}}}
		paths[entry.Path] = x
	}
	return map[string]any{"openapi": "3.0.3", "info": map[string]string{"title": "ClashTerminalX Web UI", "version": app.Version}, "paths": paths}
}
func Run(a *app.App, host string, port int, password string) error {
	if os.Geteuid() != 0 {
		return errors.New("run Web management with sudo clashtx ui")
	}
	if port < 1 || port > 65535 {
		return errors.New("invalid Web port")
	}
	handler, e := New(a, host, password)
	if e != nil {
		return e
	}
	server := &http.Server{Addr: net.JoinHostPort(host, fmt.Sprint(port)), Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 120 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	fmt.Printf("ClashTerminalX Web UI: http://%s\n", server.Addr)
	e = server.ListenAndServe()
	a.WaitCoreUpdate()
	if errors.Is(e, http.ErrServerClosed) {
		return nil
	}
	return e
}
