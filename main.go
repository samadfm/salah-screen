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
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"log"
	"math"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
	// Embed the time zone database. The Docker image and Windows have none, and without it
	// every site fell back to UTC, so a home in New Zealand saw yesterday until the UTC day changed.
	_ "time/tzdata"
)

const appName = "Salah Screen"

var version = "dev" // set at build time with -ldflags "-X main.version=v1.2.3"

//go:embed web
var webFS embed.FS

const (
	maxConfigBytes   = 1 << 20 // 1 MiB
	maxUploadBytes   = 8 << 20 // 8 MiB
	maxImageDim      = 4096
	maxMediaFiles    = 200
	maxSlides        = 200
	maxActiveSession = 256
	maxFailEntries   = 4096
	setupCodeDigits  = 12
	globalSetupKey   = "__setup_global__"
	sessionTTL       = 12 * time.Hour
	pbkdfIter        = 600000
	cookieName       = "salah_session"
)

var errHashBusy = errors.New("authentication busy")

type server struct {
	dataDir              string
	allowedHosts         map[string]bool
	trustProxy           bool
	hashTimeout          time.Duration
	hashSlots            chan struct{}
	mu                   sync.RWMutex
	sites                map[string]*siteData // config JSON per site, "main" is the default site
	siteList             []siteInfo
	users                map[string]*userInfo // extra admins, the main admin lives in auth.json
	familyStore          FamilyStore
	familySessions       FamilySessionStore
	familyEmailRE        *regexp.Regexp
	familyNameRE         *regexp.Regexp
	childPINRE           *regexp.Regexp
	familyCreateMu       sync.Mutex
	familyPinFailures    familyFailureStore
	familyScreenFailures familyFailureStore
	passwordResetSender  PasswordResetSender
	sessMu               sync.Mutex
	sessions             map[string]time.Time
	sessUser             map[string]string // session token to user name, mainAdmin for the main admin
	failMu               sync.Mutex
	fails                map[string]*failInfo
	setupMu              sync.Mutex
	setupCode            string
}

type failInfo struct {
	count int
	last  time.Time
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
	allowHost := flag.String("allow-host", "", "optional comma separated domain names allowed in the Host header")
	trustProxy := flag.Bool("trust-proxy", false, "trust X-Forwarded-Proto from a reverse proxy")
	showVersion := flag.Bool("version", false, "print the version and exit")
	resetPw := flag.Bool("reset-password", false, "remove the admin password so a new one can be set in the console")
	flag.Parse()
	if *showVersion {
		fmt.Println(appName, version)
		return
	}
	if *resetPw {
		if err := resetPassword(*dataDir); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("Admin password removed. Restart the server and open /admin/ to set a new one.")
		return
	}
	s, err := newServer(*dataDir, parseHostList(*allowHost), *trustProxy)
	if err != nil {
		log.Fatal(err)
	}
	srv := &http.Server{
		Addr:              *listen,
		Handler:           s.handler(),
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

func resetPassword(dataDir string) error {
	authPath := filepath.Join(dataDir, "auth.json")
	err := os.Remove(authPath)
	if err == nil {
		return nil
	}
	if errors.Is(err, os.ErrNotExist) {
		if runtime.GOOS == "linux" && dataDir == "./data" {
			return fmt.Errorf("no admin password found at %s (for systemd installs run: sudo /opt/salah-screen/salah-screen -data /var/lib/salah-screen -reset-password && sudo systemctl restart salah-screen)", authPath)
		}
		return fmt.Errorf("no admin password found at %s (pass -data <folder> if your data folder is elsewhere)", authPath)
	}
	return fmt.Errorf("could not remove %s: %w", authPath, err)
}

func parseHostList(csv string) map[string]bool {
	m := map[string]bool{}
	for _, part := range strings.Split(csv, ",") {
		if h := parseHostOnly(part); h != "" {
			m[h] = true
		}
	}
	return m
}

func newServer(dataDir string, allowedHosts map[string]bool, trustProxy bool) (*server, error) {
	if err := os.MkdirAll(filepath.Join(dataDir, "media"), 0o750); err != nil {
		return nil, err
	}
	if allowedHosts == nil {
		allowedHosts = map[string]bool{}
	}
	s := &server{
		dataDir:             dataDir,
		allowedHosts:        allowedHosts,
		trustProxy:          trustProxy,
		hashTimeout:         2 * time.Second,
		hashSlots:           make(chan struct{}, 2),
		sessions:            map[string]time.Time{},
		sessUser:            map[string]string{},
		sites:               map[string]*siteData{},
		users:               map[string]*userInfo{},
		fails:               map[string]*failInfo{},
		familyStore:         NewJSONFamilyStore(dataDir),
		familyEmailRE:       regexp.MustCompile("^[a-z0-9.!#$%&'*+/=?^_`{|}~-]+@[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$"),
		familyNameRE:        regexp.MustCompile("^[^<>\\x00-\\x1f]{1,40}$"),
		childPINRE:          regexp.MustCompile("^\\d{6}$"),
		passwordResetSender: NoopPasswordResetSender{},
	}
	s.familySessions = s.familyStore.(FamilySessionStore)
	if err := s.loadConfig(); err != nil {
		return nil, err
	}
	if err := s.loadSitesAndUsers(); err != nil {
		return nil, err
	}
	if !s.hasPassword() {
		s.setupCode = randomDigits(setupCodeDigits)
		if err := os.WriteFile(filepath.Join(dataDir, "setup-code.txt"), []byte(s.setupCode+"\n"), 0o600); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *server) handler() http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(webFS, "web")
	files := http.FileServer(http.FS(sub))
	// serve files only, never folder listings
	static := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if strings.HasSuffix(p, "/") && p != "/display/" && p != "/admin/" && p != "/family/" && p != "/track/" {
			http.NotFound(w, r)
			return
		}
		files.ServeHTTP(w, r)
	})
	mux.Handle("GET /{$}", http.RedirectHandler("/display/", http.StatusFound))
	mux.Handle("GET /display/", static)
	mux.Handle("GET /admin/", static)
	mux.Handle("GET /family/", static)
	mux.Handle("GET /track/", static)
	mux.Handle("GET /track/sw.js", static)
	mux.Handle("GET /vendor/", static)
	mux.Handle("GET /shared/", static)
	mux.Handle("GET /media/", http.StripPrefix("/media/", http.HandlerFunc(s.serveMedia)))
	mux.HandleFunc("GET /api/status", s.handleStatus)
	s.registerFamilyRoutes(mux)
	mux.HandleFunc("GET /api/config", s.handleGetConfig)
	mux.HandleFunc("PUT /api/config", s.requireAuth(s.handlePutConfig))
	mux.HandleFunc("POST /api/setup", s.handleSetup)
	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.HandleFunc("POST /api/logout", s.handleLogout)
	mux.HandleFunc("POST /api/password", s.requireAuth(s.handlePassword))
	mux.HandleFunc("POST /api/upload", s.requireEditor(s.handleUpload))
	mux.HandleFunc("GET /api/media", s.requireMain(s.handleListMedia))
	mux.HandleFunc("DELETE /api/media/{name}", s.requireMain(s.handleDeleteMedia))
	mux.HandleFunc("GET /api/me", s.requireAuth(s.handleMe))
	mux.HandleFunc("GET /api/sites", s.requireMain(s.handleListSites))
	mux.HandleFunc("POST /api/sites", s.requireMain(s.handleCreateSite))
	mux.HandleFunc("PUT /api/sites/{id}", s.requireMain(s.handleRenameSite))
	mux.HandleFunc("DELETE /api/sites/{id}", s.requireMain(s.handleDeleteSite))
	mux.HandleFunc("GET /api/users", s.requireMain(s.handleListUsers))
	mux.HandleFunc("POST /api/users", s.requireMain(s.handleSaveUser))
	mux.HandleFunc("DELETE /api/users/{name}", s.requireMain(s.handleDeleteUser))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	return s.hostGuard(securityHeaders(s.familySiteGate(mux)))
}

func portOf(listen string) string {
	if i := strings.LastIndex(listen, ":"); i >= 0 {
		return listen[i:]
	}
	return ""
}

// hostGuard blocks DNS rebinding attacks by rejecting unexpected public Host headers.
func (s *server) hostGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowedHost(r.Host, s.allowedHosts) {
			httpError(w, http.StatusForbidden, "host not allowed")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func parseHostOnly(h string) string {
	h = strings.TrimSpace(h)
	if h == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	} else if strings.HasPrefix(h, "[") && strings.HasSuffix(h, "]") {
		h = h[1 : len(h)-1]
	}
	return strings.ToLower(h)
}

func allowedHost(hostHeader string, extra map[string]bool) bool {
	h := parseHostOnly(hostHeader)
	if h == "" || strings.HasSuffix(h, ".") {
		return false
	}
	if _, err := netip.ParseAddr(h); err == nil {
		return true
	}
	if extra[h] {
		return true
	}
	if h == "localhost" || !strings.Contains(h, ".") {
		return true
	}
	for _, suffix := range []string{".localhost", ".local", ".lan", ".home.arpa", ".internal", ".localdomain"} {
		if strings.HasSuffix(h, suffix) {
			return true
		}
	}
	return false
}

// securityHeaders adds browser protections to every response.
func securityHeaders(next http.Handler) http.Handler {
	csp := strings.Join([]string{
		"default-src 'self'",
		"script-src 'self'",
		"style-src 'self'",
		"img-src 'self' data:",
		"media-src 'self' data:",
		"connect-src 'self' https://api.open-meteo.com https://geocoding-api.open-meteo.com https://api.github.com",
		"frame-ancestors 'self'",
		"base-uri 'none'",
		"form-action 'self'",
	}, "; ")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		if strings.HasPrefix(r.URL.Path, "/family/") || strings.HasPrefix(r.URL.Path, "/track/") {
			h.Set("Content-Security-Policy", strings.ReplaceAll(csp, "connect-src 'self' https://api.open-meteo.com https://geocoding-api.open-meteo.com https://api.github.com", "connect-src 'self'")+"; worker-src 'self'; manifest-src 'self'")
		} else {
			h.Set("Content-Security-Policy", csp)
		}
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "SAMEORIGIN")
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
	s.setSiteConfig(mainSite, b)
	return nil
}

func validateConfigObject(obj map[string]any) error {
	if loc, ok := obj["location"]; ok && loc != nil {
		lm, ok := loc.(map[string]any)
		if !ok {
			return errors.New("location must be an object")
		}
		if lat, ok := lm["lat"]; ok && lat != nil {
			v, ok := lat.(float64)
			if !ok || math.IsNaN(v) || v < -90 || v > 90 {
				return errors.New("latitude must be between -90 and 90")
			}
		}
		if lon, ok := lm["lon"]; ok && lon != nil {
			v, ok := lon.(float64)
			if !ok || math.IsNaN(v) || v < -180 || v > 180 {
				return errors.New("longitude must be between -180 and 180")
			}
		}
	}
	if slides, ok := obj["slides"]; ok && slides != nil {
		sl, ok := slides.([]any)
		if !ok {
			return errors.New("slides must be an array")
		}
		if len(sl) > maxSlides {
			return fmt.Errorf("at most %d slides are supported", maxSlides)
		}
		for _, item := range sl {
			if _, ok := item.(map[string]any); !ok {
				return errors.New("each slide must be an object")
			}
		}
	}
	if iq, ok := obj["iqamah"]; ok && iq != nil {
		im, ok := iq.(map[string]any)
		if !ok {
			return errors.New("iqamah must be an object")
		}
		if jum, ok := im["jumuah"]; ok && jum != nil {
			jl, ok := jum.([]any)
			if !ok || len(jl) > 10 {
				return errors.New("iqamah.jumuah must be an array of up to 10 times")
			}
			for _, t := range jl {
				if _, ok := t.(string); !ok {
					return errors.New("iqamah.jumuah entries must be strings")
				}
			}
		}
	}
	return nil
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

func (s *server) hashPassword(pw string, salt []byte, iter int) ([]byte, error) {
	timeout := s.hashTimeout
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	select {
	case s.hashSlots <- struct{}{}:
	case <-time.After(timeout):
		return nil, errHashBusy
	}
	defer func() { <-s.hashSlots }()
	return pbkdf2.Key(sha256.New, pw, salt, iter, 32)
}

func (s *server) savePassword(pw string) error {
	salt := make([]byte, 16)
	rand.Read(salt)
	h, err := s.hashPassword(pw, salt, pbkdfIter)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(authFile{Salt: hex.EncodeToString(salt), Hash: hex.EncodeToString(h), Iter: pbkdfIter})
	return writeFileAtomic(s.authPath(), b, 0o600)
}

func (s *server) checkPassword(pw string) (bool, error) {
	b, err := os.ReadFile(s.authPath())
	if err != nil {
		return false, nil
	}
	var a authFile
	if json.Unmarshal(b, &a) != nil {
		return false, nil
	}
	salt, err1 := hex.DecodeString(a.Salt)
	want, err2 := hex.DecodeString(a.Hash)
	if err1 != nil || err2 != nil || a.Iter < 10000 {
		return false, nil
	}
	got, err := s.hashPassword(pw, salt, a.Iter)
	if err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare(got, want) == 1, nil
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
	Username    string `json:"username"`
	Password    string `json:"password"`
	NewPassword string `json:"newPassword"`
	SetupCode   string `json:"setupCode"`
}

func readCreds(r *http.Request) (credentials, error) {
	var c credentials
	err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&c)
	return c, err
}

func cleanSetupCode(code string) string {
	var out strings.Builder
	for _, r := range code {
		if r != ' ' && r != '-' && r != '\t' && r != '\r' && r != '\n' {
			out.WriteRune(r)
		}
	}
	return out.String()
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
	if s.lockedOut(ip) || s.lockedOut(globalSetupKey) {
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
	if s.lockedOut(ip) || s.lockedOut(globalSetupKey) {
		httpError(w, http.StatusTooManyRequests, "too many attempts, wait a minute")
		return
	}
	given := cleanSetupCode(c.SetupCode)
	if s.setupCode == "" || subtle.ConstantTimeCompare([]byte(given), []byte(s.setupCode)) != 1 {
		s.recordFail(ip)
		s.recordFail(globalSetupKey)
		httpError(w, http.StatusForbidden, "wrong setup code, check the server log or data/setup-code.txt")
		return
	}
	if err := validNewPassword(c.NewPassword); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.savePassword(c.NewPassword); err != nil {
		if errors.Is(err, errHashBusy) {
			httpError(w, http.StatusServiceUnavailable, "server is busy, please try again")
			return
		}
		httpError(w, http.StatusInternalServerError, "could not save password")
		return
	}
	os.Remove(filepath.Join(s.dataDir, "setup-code.txt"))
	s.setupCode = ""
	s.clearFails(ip)
	s.clearFails(globalSetupKey)
	s.startSession(w, r, mainAdmin)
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
	if err != nil {
		httpError(w, http.StatusBadRequest, "bad request")
		return
	}
	if len(c.Password) > 200 {
		s.recordFail(ip)
		httpError(w, http.StatusUnauthorized, "wrong password")
		return
	}
	user := normalUser(c.Username)
	ok, err := s.checkUserPassword(user, c.Password)
	if errors.Is(err, errHashBusy) {
		httpError(w, http.StatusServiceUnavailable, "server is busy, please try again")
		return
	}
	if !ok {
		s.recordFail(ip)
		httpError(w, http.StatusUnauthorized, "wrong user name or password")
		return
	}
	s.clearFails(ip)
	s.startSession(w, r, user)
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
		delete(s.sessUser, c.Value)
		s.sessMu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true,
		SameSite: http.SameSiteStrictMode, Secure: s.isSecureRequest(r),
	})
	writeJSON(w, map[string]any{"ok": true})
}

func (s *server) handlePassword(w http.ResponseWriter, r *http.Request) {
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
	if len(c.Password) > 200 {
		s.recordFail(ip)
		httpError(w, http.StatusUnauthorized, "current password is wrong")
		return
	}
	user := s.sessionUser(r)
	ok, err := s.checkUserPassword(user, c.Password)
	if errors.Is(err, errHashBusy) {
		httpError(w, http.StatusServiceUnavailable, "server is busy, please try again")
		return
	}
	if !ok {
		s.recordFail(ip)
		httpError(w, http.StatusUnauthorized, "current password is wrong")
		return
	}
	if err := validNewPassword(c.NewPassword); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	if user != mainAdmin {
		if err := s.setUserPassword(user, c.NewPassword); err != nil {
			httpError(w, http.StatusInternalServerError, "could not save password")
			return
		}
		s.clearFails(ip)
		s.endSessionsOf(user)
		s.startSession(w, r, user)
		writeJSON(w, map[string]any{"ok": true})
		return
	}
	if err := s.savePassword(c.NewPassword); err != nil {
		if errors.Is(err, errHashBusy) {
			httpError(w, http.StatusServiceUnavailable, "server is busy, please try again")
			return
		}
		httpError(w, http.StatusInternalServerError, "could not save password")
		return
	}
	s.clearFails(ip)
	s.sessMu.Lock()
	s.sessions = map[string]time.Time{} // sign out everywhere
	s.sessUser = map[string]string{}
	s.sessMu.Unlock()
	s.startSession(w, r, mainAdmin)
	writeJSON(w, map[string]any{"ok": true})
}

func (s *server) isSecureRequest(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	if !s.trustProxy {
		return false
	}
	proto, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Proto"), ",")
	return strings.EqualFold(strings.TrimSpace(proto), "https")
}

func isLoopbackRemote(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.IsLoopback()
}

func (s *server) startSession(w http.ResponseWriter, r *http.Request, user string) {
	tok := randomHex(32)
	exp := time.Now().Add(sessionTTL)
	s.sessMu.Lock()
	if old, err := r.Cookie(cookieName); err == nil {
		delete(s.sessions, old.Value)
		delete(s.sessUser, old.Value)
	}
	if len(s.sessions) >= maxActiveSession {
		var oldestKey string
		var oldestExp time.Time
		for k, t := range s.sessions {
			if oldestKey == "" || t.Before(oldestExp) {
				oldestKey, oldestExp = k, t
			}
		}
		if oldestKey != "" {
			delete(s.sessions, oldestKey)
			delete(s.sessUser, oldestKey)
		}
	}
	s.sessions[tok] = exp
	s.sessUser[tok] = user
	s.sessMu.Unlock()
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: tok, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, Secure: s.isSecureRequest(r),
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
		delete(s.sessUser, c.Value)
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
// browser sends Origin, that it matches the host. Together with hostGuard and
// SameSite=Strict cookies this stops other websites from changing settings.
func sameOrigin(r *http.Request) bool {
	if r.Header.Get("X-Salah-Screen") != "1" {
		return false
	}
	if o := r.Header.Get("Origin"); o != "" {
		return strings.EqualFold(o, "http://"+r.Host) || strings.EqualFold(o, "https://"+r.Host)
	}
	return true
}

// clientIP extracts the remote address and groups IPv6 addresses by /64 prefix
// so rotating privacy addresses on the same network share 1 lockout counter.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		addr = addr.Unmap()
		if addr.Is6() {
			if p, err := addr.Prefix(64); err == nil {
				return p.String()
			}
		}
		return addr.String()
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
	now := time.Now()
	s.failMu.Lock()
	defer s.failMu.Unlock()
	f := s.fails[ip]
	if f == nil {
		if len(s.fails) >= maxFailEntries {
			var oldestKey string
			var oldestAt time.Time
			for k, v := range s.fails {
				if now.After(v.until) && now.Sub(v.last) > time.Hour {
					delete(s.fails, k)
					continue
				}
				if oldestKey == "" || v.last.Before(oldestAt) {
					oldestKey, oldestAt = k, v.last
				}
			}
			if len(s.fails) >= maxFailEntries && oldestKey != "" {
				delete(s.fails, oldestKey)
			}
		}
		f = &failInfo{}
		s.fails[ip] = f
	}
	f.count++
	f.last = now
	if f.count >= 5 {
		wait := time.Minute << min(f.count-5, 6) // 1 minute, doubling, up to about an hour
		f.until = now.Add(wait)
	}
}

func (s *server) clearFails(ip string) {
	s.failMu.Lock()
	delete(s.fails, ip)
	s.failMu.Unlock()
}

func (s *server) sweep(now time.Time) {
	s.sessMu.Lock()
	for k, exp := range s.sessions {
		if now.After(exp) {
			delete(s.sessions, k)
			delete(s.sessUser, k)
		}
	}
	s.sessMu.Unlock()

	s.failMu.Lock()
	for k, f := range s.fails {
		if now.After(f.until) && now.Sub(f.last) > time.Hour {
			delete(s.fails, k)
		}
	}
	s.failMu.Unlock()

	s.pruneOrphanMedia(time.Hour)
}

func (s *server) janitor() {
	for now := range time.Tick(10 * time.Minute) {
		s.sweep(now)
	}
}

// ---------- media ----------

var mediaName = regexp.MustCompile(`^[a-f0-9]{24}\.(png|jpg|webp|gif|mp3|ogg)$`)

var allowedTypes = map[string]string{
	"image/png":       "png",
	"image/jpeg":      "jpg",
	"image/webp":      "webp",
	"image/gif":       "gif",
	"audio/mpeg":      "mp3",
	"application/ogg": "ogg",
}

// sniffMedia detects the upload type. Go does not detect MP3 files that start
// with a raw frame header (no ID3 tag), so that case is checked by hand.
func sniffMedia(data []byte) string {
	mime := http.DetectContentType(data)
	if mime == "application/octet-stream" && len(data) > 2 && data[0] == 0xFF && data[1]&0xE0 == 0xE0 {
		return "audio/mpeg"
	}
	return mime
}

func (s *server) mediaDir() string { return filepath.Join(s.dataDir, "media") }

func webpDimensions(data []byte) (int, int, error) {
	if len(data) < 25 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return 0, 0, errors.New("invalid WEBP header")
	}
	switch string(data[12:16]) {
	case "VP8 ":
		if len(data) < 30 || data[23] != 0x9d || data[24] != 0x01 || data[25] != 0x2a {
			return 0, 0, errors.New("invalid VP8 frame header")
		}
		w := int(binary.LittleEndian.Uint16(data[26:28]) & 0x3fff)
		h := int(binary.LittleEndian.Uint16(data[28:30]) & 0x3fff)
		return w, h, nil
	case "VP8L":
		if data[20] != 0x2f {
			return 0, 0, errors.New("invalid VP8L header")
		}
		bits := binary.LittleEndian.Uint32(data[21:25])
		w := int(bits&0x3fff) + 1
		h := int((bits>>14)&0x3fff) + 1
		return w, h, nil
	case "VP8X":
		if len(data) < 30 {
			return 0, 0, errors.New("invalid VP8X header")
		}
		w := (int(data[24]) | int(data[25])<<8 | int(data[26])<<16) + 1
		h := (int(data[27]) | int(data[28])<<8 | int(data[29])<<16) + 1
		return w, h, nil
	default:
		return 0, 0, errors.New("unsupported WEBP chunk")
	}
}

func imageDimensions(mime string, data []byte) (int, int, error) {
	if mime == "image/webp" {
		return webpDimensions(data)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0, err
	}
	return cfg.Width, cfg.Height, nil
}

// pruneOrphanMedia removes uploaded images older than minAge that are not referenced in config.json.
func (s *server) pruneOrphanMedia(minAge time.Duration) {
	cfg := s.allConfigBytes()
	entries, err := os.ReadDir(s.mediaDir())
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-minAge)
	for _, e := range entries {
		name := e.Name()
		if !mediaName.MatchString(name) || bytes.Contains(cfg, []byte(name)) {
			continue
		}
		if info, err := e.Info(); err == nil && info.ModTime().Before(cutoff) {
			os.Remove(filepath.Join(s.mediaDir(), name))
		}
	}
}

func (s *server) countMediaFiles() int {
	entries, _ := os.ReadDir(s.mediaDir())
	n := 0
	for _, e := range entries {
		if mediaName.MatchString(e.Name()) {
			n++
		}
	}
	return n
}

func (s *server) handleUpload(w http.ResponseWriter, r *http.Request) {
	if s.countMediaFiles() >= maxMediaFiles {
		s.pruneOrphanMedia(time.Hour)
		if s.countMediaFiles() >= maxMediaFiles {
			httpError(w, http.StatusBadRequest, "maximum number of uploaded images reached")
			return
		}
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes+4096)
	f, _, err := r.FormFile("file")
	if err != nil {
		httpError(w, http.StatusBadRequest, "choose an image up to 8 MB")
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxUploadBytes+1))
	if err != nil || len(data) > maxUploadBytes {
		httpError(w, http.StatusRequestEntityTooLarge, "file is larger than 8 MB")
		return
	}
	mime := sniffMedia(data)
	ext, ok := allowedTypes[mime]
	if !ok {
		httpError(w, http.StatusUnsupportedMediaType, "only PNG, JPG, WEBP and GIF images or MP3 and OGG audio are allowed")
		return
	}
	if strings.HasPrefix(mime, "image/") {
		width, height, err := imageDimensions(mime, data)
		if err != nil || width <= 0 || height <= 0 || width > maxImageDim || height > maxImageDim {
			httpError(w, http.StatusBadRequest, "image must be a valid picture up to 4096 x 4096 pixels")
			return
		}
	}
	if s.countMediaFiles() >= maxMediaFiles {
		s.pruneOrphanMedia(time.Hour)
		if s.countMediaFiles() >= maxMediaFiles {
			httpError(w, http.StatusBadRequest, "maximum number of uploaded images reached")
			return
		}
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
	if r.URL.Query().Get("force") != "1" && bytes.Contains(s.allConfigBytes(), []byte(name)) {
		httpError(w, http.StatusConflict, "media file is still referenced by a site")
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
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), perm); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func randomDigits(n int) string {
	out := make([]byte, 0, n)
	var buf [32]byte
	for len(out) < n {
		rand.Read(buf[:])
		for _, v := range buf {
			if v < 250 { // largest multiple of 10 <= 255, avoids modulo bias
				out = append(out, '0'+v%10)
				if len(out) == n {
					break
				}
			}
		}
	}
	return string(out)
}
