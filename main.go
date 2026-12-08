// Salah Screen: a self hosted prayer time display for homes and masjids.
// One small program serves the display page, the admin console and a JSON API.
// It uses only the Go standard library, so it builds into a single file for
// Raspberry Pi, Linux, Windows, macOS and Android (Termux).
//
// SPDX-License-Identifier: AGPL-3.0-or-later
package main

import (
	"bytes"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const appName = "Salah Screen"

var version = "dev" // set at build time with -ldflags "-X main.version=v1.2.3"

//go:embed web
var webFS embed.FS

const (
	maxConfigBytes = 1 << 20 // 1 MiB
	maxUploadBytes = 8 << 20 // 8 MiB
	sessionTTL     = 12 * time.Hour
	pbkdfIter      = 600000
	cookieName     = "salah_session"
)

type server struct {
	dataDir   string
	mu        sync.RWMutex
	cfg       []byte // current config JSON
	etag      string
	sessMu    sync.Mutex
	sessions  map[string]time.Time
	failMu    sync.Mutex
	fails     map[string]*failInfo
	setupMu   sync.Mutex
	setupCode string
}

type failInfo struct {
	count int
	until time.Time
}

type authFile struct {
	Salt string `json:"salt"`
	Hash string `json:"hash"`
	Iter int    `json:"iter"`
}

func main() {
	listen := flag.String("listen", ":8080", "address to listen on, for example :8080 or 127.0.0.1:8080")
	dataDir := flag.String("data", "./data", "folder for settings and uploaded images")
	showVersion := flag.Bool("version", false, "print the version and exit")
	resetPw := flag.Bool("reset-password", false, "remove the admin password so a new one can be set in the console")
	flag.Parse()
	if *showVersion {
		fmt.Println(appName, version)
		return
	}
	if err := os.MkdirAll(filepath.Join(*dataDir, "media"), 0o750); err != nil {
		log.Fatal(err)
	}
	s := &server{dataDir: *dataDir, sessions: map[string]time.Time{}, fails: map[string]*failInfo{}}
	if *resetPw {
		os.Remove(s.authPath())
		fmt.Println("Admin password removed. Start the server and open /admin to set a new one.")
		return
	}
	if err := s.loadConfig(); err != nil {
		log.Fatal(err)
	}
	if !s.hasPassword() {
		s.setupCode = randomDigits(6)
		_ = os.WriteFile(filepath.Join(*dataDir, "setup-code.txt"), []byte(s.setupCode+"\n"), 0o600)
	}

	mux := http.NewServeMux()
	sub, _ := fs.Sub(webFS, "web")
	files := http.FileServer(http.FS(sub))
	// serve files only, never folder listings
	static := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if strings.HasSuffix(p, "/") && p != "/display/" && p != "/admin/" {
			http.NotFound(w, r)
			return
		}
		files.ServeHTTP(w, r)
	})
	mux.Handle("GET /", http.RedirectHandler("/display/", http.StatusFound))
	mux.Handle("GET /display/", static)
	mux.Handle("GET /admin/", static)
	mux.Handle("GET /vendor/", static)
	mux.Handle("GET /shared/", static)
	mux.Handle("GET /media/", http.StripPrefix("/media/", http.HandlerFunc(s.serveMedia)))
	mux.HandleFunc("GET /api/status", s.handleStatus)
	mux.HandleFunc("GET /api/config", s.handleGetConfig)
	mux.HandleFunc("PUT /api/config", s.requireAuth(s.handlePutConfig))
	mux.HandleFunc("POST /api/setup", s.handleSetup)
	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.HandleFunc("POST /api/logout", s.handleLogout)
	mux.HandleFunc("POST /api/password", s.requireAuth(s.handlePassword))
	mux.HandleFunc("POST /api/upload", s.requireAuth(s.handleUpload))
	mux.HandleFunc("GET /api/media", s.requireAuth(s.handleListMedia))
	mux.HandleFunc("DELETE /api/media/{name}", s.requireAuth(s.handleDeleteMedia))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })

	srv := &http.Server{
		Addr:              *listen,
		Handler:           securityHeaders(mux),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	log.Printf("%s %s listening on %s, data in %s", appName, version, *listen, *dataDir)
	log.Printf("Display: http://<this-device-ip>%s/display/   Admin: http://<this-device-ip>%s/admin/", portOf(*listen), portOf(*listen))
	if s.setupCode != "" {
		log.Printf("FIRST RUN: open /admin/ and enter setup code %s to create the admin password (also saved in %s)",
			s.setupCode, filepath.Join(*dataDir, "setup-code.txt"))
	}
	go s.janitor()
	log.Fatal(srv.ListenAndServe())
}

func portOf(listen string) string {
	if i := strings.LastIndex(listen, ":"); i >= 0 {
		return listen[i:]
	}
	return ""
}

// securityHeaders adds browser protections to every response.
func securityHeaders(next http.Handler) http.Handler {
	csp := strings.Join([]string{
		"default-src 'self'",
		"script-src 'self'",
		"style-src 'self' 'unsafe-inline'",
		"img-src 'self' data:",
		"connect-src 'self' https://api.open-meteo.com https://geocoding-api.open-meteo.com https://api.github.com",
		"frame-ancestors 'none'",
		"base-uri 'none'",
		"form-action 'self'",
	}, "; ")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

// ---------- config ----------

func (s *server) configPath() string { return filepath.Join(s.dataDir, "config.json") }
func (s *server) authPath() string   { return filepath.Join(s.dataDir, "auth.json") }

func (s *server) loadConfig() error {
	b, err := os.ReadFile(s.configPath())
	if errors.Is(err, os.ErrNotExist) {
		b = []byte("{}") // the display fills in defaults
	} else if err != nil {
		return err
	}
	if !json.Valid(b) {
		return fmt.Errorf("%s is not valid JSON", s.configPath())
	}
	s.setConfig(b)
	return nil
}

func (s *server) setConfig(b []byte) {
	sum := sha256.Sum256(b)
	s.mu.Lock()
	s.cfg = b
	s.etag = `"` + hex.EncodeToString(sum[:8]) + `"`
	s.mu.Unlock()
}

func (s *server) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	b, etag := s.cfg, s.etag
	s.mu.RUnlock()
	w.Header().Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(b)
}

func (s *server) handlePutConfig(w http.ResponseWriter, r *http.Request) {
	b, err := io.ReadAll(io.LimitReader(r.Body, maxConfigBytes+1))
	if err != nil || len(b) > maxConfigBytes {
		httpError(w, http.StatusRequestEntityTooLarge, "settings are too large")
		return
	}
	var obj map[string]any
	if err := json.Unmarshal(b, &obj); err != nil {
		httpError(w, http.StatusBadRequest, "settings must be a JSON object")
		return
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, b, "", "  "); err != nil {
		httpError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := writeFileAtomic(s.configPath(), pretty.Bytes(), 0o640); err != nil {
		httpError(w, http.StatusInternalServerError, "could not save settings")
		return
	}
	s.setConfig(pretty.Bytes())
	writeJSON(w, map[string]any{"ok": true})
}

func (s *server) handleStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"app":       appName,
		"version":   version,
		"server":    true,
		"needSetup": !s.hasPassword(),
		"loggedIn":  s.validSession(r),
	})
}

// ---------- auth ----------

func (s *server) hasPassword() bool {
	_, err := os.Stat(s.authPath())
	return err == nil
}

var hashSlots = make(chan struct{}, 2)

func hashPassword(pw string, salt []byte, iter int) ([]byte, error) {
	hashSlots <- struct{}{}
	defer func() { <-hashSlots }()
	return pbkdf2.Key(sha256.New, pw, salt, iter, 32)
}

func (s *server) savePassword(pw string) error {
	salt := make([]byte, 16)
	rand.Read(salt)
	h, err := hashPassword(pw, salt, pbkdfIter)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(authFile{Salt: hex.EncodeToString(salt), Hash: hex.EncodeToString(h), Iter: pbkdfIter})
	return writeFileAtomic(s.authPath(), b, 0o600)
}

func (s *server) checkPassword(pw string) bool {
	b, err := os.ReadFile(s.authPath())
	if err != nil {
		return false
	}
	var a authFile
	if json.Unmarshal(b, &a) != nil {
		return false
	}
	salt, err1 := hex.DecodeString(a.Salt)
	want, err2 := hex.DecodeString(a.Hash)
	if err1 != nil || err2 != nil || a.Iter < 10000 {
		return false
	}
	got, err := hashPassword(pw, salt, a.Iter)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}

func validNewPassword(pw string) error {
	if len(pw) < 10 {
		return errors.New("use at least 10 characters")
	}
	if len(pw) > 200 {
		return errors.New("password is too long")
	}
	return nil
}

type credentials struct {
	Password    string `json:"password"`
	NewPassword string `json:"newPassword"`
	SetupCode   string `json:"setupCode"`
}

func readCreds(r *http.Request) (credentials, error) {
	var c credentials
	err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&c)
	return c, err
}

func (s *server) handleSetup(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		httpError(w, http.StatusForbidden, "request blocked")
		return
	}
	if s.hasPassword() {
		httpError(w, http.StatusConflict, "already set up, please log in")
		return
	}
	ip := clientIP(r)
	if s.lockedOut(ip) {
		httpError(w, http.StatusTooManyRequests, "too many attempts, wait a minute")
		return
	}
	c, err := readCreds(r)
	if err != nil {
		httpError(w, http.StatusBadRequest, "bad request")
		return
	}
	// The setup code is shown in the server log, so only the person who installed it can claim the admin.
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	if s.hasPassword() {
		httpError(w, http.StatusConflict, "already set up, please log in")
		return
	}
	if s.setupCode == "" || subtle.ConstantTimeCompare([]byte(strings.TrimSpace(c.SetupCode)), []byte(s.setupCode)) != 1 {
		s.recordFail(ip)
		httpError(w, http.StatusForbidden, "wrong setup code, check the server log or data/setup-code.txt")
		return
	}
	if err := validNewPassword(c.NewPassword); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.savePassword(c.NewPassword); err != nil {
		httpError(w, http.StatusInternalServerError, "could not save password")
		return
	}
	os.Remove(filepath.Join(s.dataDir, "setup-code.txt"))
	s.setupCode = ""
	s.startSession(w, r)
	writeJSON(w, map[string]any{"ok": true})
}

func (s *server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		httpError(w, http.StatusForbidden, "request blocked")
		return
	}
	ip := clientIP(r)
	if s.lockedOut(ip) {
		httpError(w, http.StatusTooManyRequests, "too many attempts, wait a minute")
		return
	}
	c, err := readCreds(r)
	if err != nil || len(c.Password) > 200 || !s.checkPassword(c.Password) {
		s.recordFail(ip)
		httpError(w, http.StatusUnauthorized, "wrong password")
		return
	}
	s.clearFails(ip)
	s.startSession(w, r)
	writeJSON(w, map[string]any{"ok": true})
}

func (s *server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		httpError(w, http.StatusForbidden, "request blocked")
		return
	}
	if c, err := r.Cookie(cookieName); err == nil {
		s.sessMu.Lock()
		delete(s.sessions, c.Value)
		s.sessMu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	writeJSON(w, map[string]any{"ok": true})
}

func (s *server) handlePassword(w http.ResponseWriter, r *http.Request) {
	c, err := readCreds(r)
	if err != nil || !s.checkPassword(c.Password) {
		httpError(w, http.StatusUnauthorized, "current password is wrong")
		return
	}
	if err := validNewPassword(c.NewPassword); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.savePassword(c.NewPassword); err != nil {
		httpError(w, http.StatusInternalServerError, "could not save password")
		return
	}
	s.sessMu.Lock()
	s.sessions = map[string]time.Time{} // sign out everywhere
	s.sessMu.Unlock()
	s.startSession(w, r)
	writeJSON(w, map[string]any{"ok": true})
}

func (s *server) startSession(w http.ResponseWriter, r *http.Request) {
	tok := randomHex(32)
	s.sessMu.Lock()
	s.sessions[tok] = time.Now().Add(sessionTTL)
	s.sessMu.Unlock()
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: tok, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
		MaxAge: int(sessionTTL.Seconds()),
	})
}

func (s *server) validSession(r *http.Request) bool {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return false
	}
	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	exp, ok := s.sessions[c.Value]
	if !ok || time.Now().After(exp) {
		delete(s.sessions, c.Value)
		return false
	}
	return true
}

// requireAuth checks the session and blocks cross site requests.
func (s *server) requireAuth(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.validSession(r) {
			httpError(w, http.StatusUnauthorized, "please log in")
			return
		}
		if r.Method != http.MethodGet && !sameOrigin(r) {
			httpError(w, http.StatusForbidden, "request blocked")
			return
		}
		h(w, r)
	}
}

// sameOrigin requires the custom header our admin page sends and, when the
// browser sends Origin, that it matches the host. Together with SameSite=Strict
// cookies this stops other websites from changing settings.
func sameOrigin(r *http.Request) bool {
	if r.Header.Get("X-Salah-Screen") != "1" {
		return false
	}
	if o := r.Header.Get("Origin"); o != "" {
		o = strings.TrimPrefix(strings.TrimPrefix(o, "http://"), "https://")
		return o == r.Host
	}
	return true
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *server) lockedOut(ip string) bool {
	s.failMu.Lock()
	defer s.failMu.Unlock()
	f := s.fails[ip]
	return f != nil && time.Now().Before(f.until)
}

func (s *server) recordFail(ip string) {
	s.failMu.Lock()
	defer s.failMu.Unlock()
	f := s.fails[ip]
	if f == nil {
		f = &failInfo{}
		s.fails[ip] = f
	}
	f.count++
	if f.count >= 5 {
		wait := time.Minute << min(f.count-5, 6) // 1 minute, doubling, up to about an hour
		f.until = time.Now().Add(wait)
	}
}

func (s *server) clearFails(ip string) {
	s.failMu.Lock()
	delete(s.fails, ip)
	s.failMu.Unlock()
}

func (s *server) janitor() {
	for range time.Tick(10 * time.Minute) {
		now := time.Now()
		s.sessMu.Lock()
		for k, exp := range s.sessions {
			if now.After(exp) {
				delete(s.sessions, k)
			}
		}
		s.sessMu.Unlock()
		s.failMu.Lock()
		for k, f := range s.fails {
			if now.After(f.until.Add(time.Hour)) {
				delete(s.fails, k)
			}
		}
		s.failMu.Unlock()
	}
}

// ---------- media ----------

var mediaName = regexp.MustCompile(`^[a-f0-9]{24}\.(png|jpg|webp|gif)$`)

var allowedTypes = map[string]string{
	"image/png":  "png",
	"image/jpeg": "jpg",
	"image/webp": "webp",
	"image/gif":  "gif",
}

func (s *server) mediaDir() string { return filepath.Join(s.dataDir, "media") }

func (s *server) handleUpload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes+4096)
	f, _, err := r.FormFile("file")
	if err != nil {
		httpError(w, http.StatusBadRequest, "choose an image up to 8 MB")
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxUploadBytes+1))
	if err != nil || len(data) > maxUploadBytes {
		httpError(w, http.StatusRequestEntityTooLarge, "image is larger than 8 MB")
		return
	}
	ext, ok := allowedTypes[http.DetectContentType(data)]
	if !ok {
		httpError(w, http.StatusUnsupportedMediaType, "only PNG, JPG, WEBP and GIF images are allowed")
		return
	}
	name := randomHex(12) + "." + ext
	if err := os.WriteFile(filepath.Join(s.mediaDir(), name), data, 0o640); err != nil {
		httpError(w, http.StatusInternalServerError, "could not save image")
		return
	}
	writeJSON(w, map[string]any{"ok": true, "url": "/media/" + name})
}

func (s *server) handleListMedia(w http.ResponseWriter, r *http.Request) {
	entries, _ := os.ReadDir(s.mediaDir())
	list := []string{}
	for _, e := range entries {
		if mediaName.MatchString(e.Name()) {
			list = append(list, "/media/"+e.Name())
		}
	}
	writeJSON(w, map[string]any{"files": list})
}

func (s *server) handleDeleteMedia(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !mediaName.MatchString(name) {
		httpError(w, http.StatusBadRequest, "bad file name")
		return
	}
	os.Remove(filepath.Join(s.mediaDir(), name))
	writeJSON(w, map[string]any{"ok": true})
}

func (s *server) serveMedia(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Path
	if !mediaName.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeFile(w, r, filepath.Join(s.mediaDir(), name))
}

// ---------- helpers ----------

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func httpError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": msg})
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	tmp.Close()
	os.Chmod(tmp.Name(), perm)
	return os.Rename(tmp.Name(), path)
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func randomDigits(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	for i := range b {
		b[i] = '0' + b[i]%10
	}
	return string(b)
}
