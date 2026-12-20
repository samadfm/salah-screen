// SPDX-License-Identifier: AGPL-3.0-or-later
package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

func validChildColour(value string) bool {
	switch value {
	case "blue", "green", "pink", "purple", "orange", "teal", "yellow", "red":
		return true
	}
	return false
}

const globalFamilyLoginKey = "__family_login_global__"

type familyFailureStore struct {
	sync.Mutex
	items map[string]familyPinFailure
}

func (s *server) familyScreenRateLimited(ip string) bool {
	s.familyScreenFailures.Lock()
	defer s.familyScreenFailures.Unlock()
	f := s.familyScreenFailures.items[ip]
	if f.until.IsZero() {
		return false
	}
	if time.Now().After(f.until) {
		delete(s.familyScreenFailures.items, ip)
		return false
	}
	return true
}
func (s *server) recordFamilyScreenFailure(ip string) {
	s.familyScreenFailures.Lock()
	defer s.familyScreenFailures.Unlock()
	if s.familyScreenFailures.items == nil {
		s.familyScreenFailures.items = map[string]familyPinFailure{}
	}
	if len(s.familyScreenFailures.items) >= 4096 {
		for address, failure := range s.familyScreenFailures.items {
			if !failure.until.IsZero() && time.Now().After(failure.until) {
				delete(s.familyScreenFailures.items, address)
			}
		}
		if len(s.familyScreenFailures.items) >= 4096 {
			s.familyScreenFailures.items = map[string]familyPinFailure{}
		}
	}
	f := s.familyScreenFailures.items[ip]
	f.count++
	if f.count >= 5 {
		f.until = time.Now().Add(15 * time.Minute)
	}
	s.familyScreenFailures.items[ip] = f
}
func (s *server) clearFamilyScreenFailures(ip string) {
	s.familyScreenFailures.Lock()
	delete(s.familyScreenFailures.items, ip)
	s.familyScreenFailures.Unlock()
}

type familyPinFailure struct {
	count int
	until time.Time
}

func (s *server) familySignupEnabled() bool { return s.familyStore.SignupEnabled() }
func (s *server) familySiteLocation(site string) *time.Location {
	s.mu.RLock()
	var data []byte
	if d := s.sites[site]; d != nil {
		data = append([]byte(nil), d.cfg...)
	}
	s.mu.RUnlock()
	var cfg struct {
		Location struct {
			TZ string `json:"tz"`
		} `json:"location"`
	}
	if json.Unmarshal(data, &cfg) == nil && cfg.Location.TZ != "" {
		if loc, e := time.LoadLocation(cfg.Location.TZ); e == nil {
			return loc
		}
	}
	return time.UTC
}
func (s *server) registerFamilyRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/security/family-accounts", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]bool{"enabled": s.separateFamilyAccountsEnabled()})
	})
	mux.HandleFunc("PUT /api/security/family-accounts", s.requireMain(func(w http.ResponseWriter, r *http.Request) {
		if !sameOrigin(r) {
			httpError(w, 403, "request blocked")
			return
		}
		var v struct {
			Enabled bool `json:"enabled"`
		}
		if !decodeFamily(r, w, &v) {
			httpError(w, 400, "bad request")
			return
		}
		b, _ := json.Marshal(v)
		if err := writeFileAtomic(filepath.Join(s.dataDir, "family-accounts.json"), b, 0600); err != nil {
			httpError(w, 500, "could not save setting")
			return
		}
		writeJSON(w, v)
	}))
	// Site-owned family routes use the normal admin session and site permission.
	adminFamily := func(edit bool, h http.HandlerFunc) http.HandlerFunc {
		return s.requireAuth(func(w http.ResponseWriter, r *http.Request) {
			id := siteParam(r)
			if !s.siteExists(id) {
				http.NotFound(w, r)
				return
			}
			if s.siteMode(id) != "home" {
				http.NotFound(w, r)
				return
			}
			p := s.perm(s.sessionUser(r), id)
			if p == "" {
				httpError(w, http.StatusForbidden, "you do not have access to this site")
				return
			}
			if edit && p != permEdit {
				httpError(w, http.StatusForbidden, "you can only view this site")
				return
			}
			if r.Method != http.MethodGet && !sameOrigin(r) {
				httpError(w, http.StatusForbidden, "request blocked")
				return
			}
			f, err := s.siteFamily(id)
			if err != nil {
				httpError(w, http.StatusInternalServerError, "could not load family")
				return
			}
			x := familySession{FamilyID: f.ID}
			h(w, r.WithContext(withFamilySession(r, x)))
		})
	}
	mux.HandleFunc("GET /api/admin/family", adminFamily(false, s.handleFamilyMe))
	mux.HandleFunc("PUT /api/admin/family/settings", adminFamily(true, s.handleFamilySettings))
	mux.HandleFunc("GET /api/admin/family/logs", adminFamily(false, s.handleFamilyLogs))
	mux.HandleFunc("PUT /api/admin/family/log", adminFamily(true, s.handleFamilyLog))
	mux.HandleFunc("POST /api/admin/family/children", adminFamily(true, s.handleFamilyChild))
	mux.HandleFunc("PUT /api/admin/family/children/{id}", adminFamily(true, s.handleFamilyEditChild))
	mux.HandleFunc("PUT /api/admin/family/children/{id}/pin", adminFamily(true, s.handleFamilyResetPIN))
	mux.HandleFunc("POST /api/admin/family/children/{id}/signout", adminFamily(true, s.handleFamilySignoutChildren))
	mux.HandleFunc("DELETE /api/admin/family/children/{id}", adminFamily(true, s.handleFamilyRemoveChild))
	mux.HandleFunc("POST /api/admin/family/code", adminFamily(true, s.handleFamilyRotateCode))
	// The legacy account API is hidden behind an explicit main-admin switch.
	mux.HandleFunc("GET /api/family/signup", func(w http.ResponseWriter, r *http.Request) {
		if !s.separateFamilyAccountsEnabled() {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, map[string]bool{"enabled": s.familySignupEnabled()})
	})
	mux.HandleFunc("PUT /api/family/signup", s.requireMain(s.requireSeparateFamilyAccounts(s.handleFamilySignup)))
	mux.HandleFunc("DELETE /api/family/{id}", s.requireMain(s.requireSeparateFamilyAccounts(s.handleDeleteFamily)))
	mux.HandleFunc("POST /api/family", s.requireMain(s.requireSeparateFamilyAccounts(s.handleFamilyAdminCreate)))
	mux.HandleFunc("POST /api/family/signup-account", s.requireSeparateFamilyAccounts(s.handleFamilySignupAccount))
	mux.HandleFunc("POST /api/family/login", s.requireSeparateFamilyAccounts(s.handleFamilyLogin))
	mux.HandleFunc("POST /api/family/logout", s.requireSeparateFamilyAccounts(s.requireParent(s.handleFamilyLogout)))
	mux.HandleFunc("GET /api/family/me", s.requireSeparateFamilyAccounts(s.requireParent(s.handleFamilyMe)))
	mux.HandleFunc("PUT /api/family/settings", s.requireSeparateFamilyAccounts(s.requireParent(s.handleFamilySettings)))
	mux.HandleFunc("GET /api/family/score", s.requireSeparateFamilyAccounts(s.requireParent(s.handleFamilyScore)))
	mux.HandleFunc("GET /api/family/logs", s.requireSeparateFamilyAccounts(s.requireParent(s.handleFamilyLogs)))
	mux.HandleFunc("PUT /api/family/log", s.requireSeparateFamilyAccounts(s.requireParent(s.handleFamilyLog)))
	mux.HandleFunc("POST /api/family/children", s.requireSeparateFamilyAccounts(s.requireParent(s.handleFamilyChild)))
	mux.HandleFunc("DELETE /api/family/children/{id}", s.requireSeparateFamilyAccounts(s.requireParent(s.handleFamilyRemoveChild)))
	mux.HandleFunc("PUT /api/family/children/{id}/pin", s.requireSeparateFamilyAccounts(s.requireParent(s.handleFamilyResetPIN)))
	mux.HandleFunc("POST /api/family/children/{id}/signout", s.requireSeparateFamilyAccounts(s.requireParent(s.handleFamilySignoutChildren)))
	mux.HandleFunc("GET /api/family/export", s.requireSeparateFamilyAccounts(s.requireParent(s.handleFamilyExport)))
	mux.HandleFunc("PUT /api/family/children/{id}", s.requireSeparateFamilyAccounts(s.requireParent(s.handleFamilyEditChild)))
	mux.HandleFunc("POST /api/family/code", s.requireSeparateFamilyAccounts(s.requireParent(s.handleFamilyRotateCode)))
	mux.HandleFunc("PUT /api/family/account/password", s.requireSeparateFamilyAccounts(s.requireParent(s.handleFamilyChangePassword)))
	mux.HandleFunc("PUT /api/family/account/email", s.requireSeparateFamilyAccounts(s.requireParent(s.handleFamilyChangeEmail)))
	mux.HandleFunc("POST /api/family/account/signout", s.requireSeparateFamilyAccounts(s.requireParent(s.handleFamilySignoutAll)))
	mux.HandleFunc("DELETE /api/family/account", s.requireSeparateFamilyAccounts(s.requireParent(s.handleFamilyDeleteSelf)))
	mux.HandleFunc("GET /api/families", s.requireMain(s.requireSeparateFamilyAccounts(s.handleAdminFamilies)))
	mux.HandleFunc("POST /api/families/{id}/reset-password", s.requireMain(s.requireSeparateFamilyAccounts(s.handleAdminFamilyResetPassword)))
	mux.HandleFunc("POST /api/track/login", s.handleChildLogin)
	mux.HandleFunc("POST /api/track/logout", s.requireChild(s.handleChildLogout))
	mux.HandleFunc("GET /api/track/me", s.requireChild(s.handleChildMe))
	mux.HandleFunc("GET /api/track/logs", s.requireChild(s.handleTrackLogs))
	mux.HandleFunc("GET /api/track/score", s.requireChild(s.handleTrackScore))
	mux.HandleFunc("POST /api/track/log", s.requireChild(s.handleTrackLog))
	mux.HandleFunc("GET /api/family/screen", s.handleFamilyScreen)
}

func (s *server) requireSeparateFamilyAccounts(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.separateFamilyAccountsEnabled() {
			http.NotFound(w, r)
			return
		}
		h(w, r)
	}
}

func (s *server) familySiteGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/family/") && !strings.HasPrefix(r.URL.Path, "/api/track/") && !strings.HasPrefix(r.URL.Path, "/api/families") && r.URL.Path != "/api/family" {
			next.ServeHTTP(w, r)
			return
		}
		requested := r.URL.Query().Get("site")
		if requested != "" && (!s.siteExists(requested) || s.siteMode(requested) != "home") {
			http.NotFound(w, r)
			return
		}
		id := ""
		for _, name := range []string{"salah_parent", "salah_child"} {
			if c, err := r.Cookie(name); err == nil {
				if x, ok := s.familySessions.Session(hashSessionToken(c.Value)); ok {
					if f, err := s.familyStore.Get(x.FamilyID); err == nil {
						id = f.SiteID
						break
					}
				}
			}
		}
		if id == "" {
			id = requested
		}
		if id == "" {
			id = mainSite
		}
		if !s.siteExists(id) || s.siteMode(id) != "home" {
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) siteMode(id string) string {
	s.mu.RLock()
	d := s.sites[id]
	var raw []byte
	if d != nil {
		raw = append(raw, d.cfg...)
	}
	s.mu.RUnlock()
	var v struct {
		Site struct {
			Mode string `json:"mode"`
		} `json:"site"`
	}
	if json.Unmarshal(raw, &v) != nil || v.Site.Mode == "" {
		return "home"
	}
	return v.Site.Mode
}

func (s *server) separateFamilyAccountsEnabled() bool {
	b, err := os.ReadFile(filepath.Join(s.dataDir, "family-accounts.json"))
	if err != nil {
		return false
	}
	var v struct {
		Enabled bool `json:"enabled"`
	}
	return json.Unmarshal(b, &v) == nil && v.Enabled
}

func (s *server) siteFamily(site string) (familyRecord, error) {
	s.familyCreateMu.Lock()
	defer s.familyCreateMu.Unlock()
	rows, err := s.familyStore.List()
	if err != nil {
		return familyRecord{}, err
	}
	for _, f := range rows {
		if f.SiteID == site && f.Email == "" {
			return f, nil
		}
	}
	id, code := randomFamilyID(16), randomFamilyID(8)
	salt := randomHex(16)
	hash, err := s.familyPasswordHash(randomHex(32), decodeHex(salt), pbkdfIter)
	if err != nil {
		return familyRecord{}, err
	}
	f := familyRecord{ID: id, SiteID: site, Code: code, Salt: salt, Hash: hex.EncodeToString(hash), Iter: pbkdfIter, Weights: defaultFamilyWeights(), Children: []familyChild{}, Logs: map[string]map[string]familyLog{}}
	if err := s.familyStore.Create(f); err != nil {
		return familyRecord{}, err
	}
	return f, nil
}
func (s *server) requestFamilySession(w http.ResponseWriter, r *http.Request, cookie string, child bool) (familySession, bool) {
	c, e := r.Cookie(cookie)
	if e != nil {
		return familySession{}, false
	}
	x, ok := s.familySessions.Session(hashSessionToken(c.Value))
	if !ok || ((x.ChildID != "") != child) {
		return familySession{}, false
	}
	if child {
		x.Expires = time.Now().Add(30 * 24 * time.Hour)
		if s.familySessions.SaveSession(x) == nil {
			http.SetCookie(w, &http.Cookie{Name: cookie, Value: c.Value, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: s.isSecureRequest(r), MaxAge: int((30 * 24 * time.Hour).Seconds())})
		}
	}
	return x, true
}
func (s *server) requireParent(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		x, ok := s.requestFamilySession(w, r, "salah_parent", false)
		if !ok {
			httpError(w, 401, "please log in")
			return
		}
		if r.Method != "GET" && !sameOrigin(r) {
			httpError(w, 403, "request blocked")
			return
		}
		if f, err := s.familyStore.Get(x.FamilyID); err == nil && f.MustChangePassword && !(r.Method == "GET" && r.URL.Path == "/api/family/me") && r.URL.Path != "/api/family/account/password" && r.URL.Path != "/api/family/logout" {
			httpError(w, 403, "change your temporary password before continuing")
			return
		}
		ctx := r.WithContext(withFamilySession(r, x))
		h(w, ctx)
	}
}
func (s *server) requireChild(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		x, ok := s.requestFamilySession(w, r, "salah_child", true)
		if !ok {
			httpError(w, 401, "please log in")
			return
		}
		if r.Method != "GET" && !sameOrigin(r) {
			httpError(w, 403, "request blocked")
			return
		}
		ctx := r.WithContext(withFamilySession(r, x))
		h(w, ctx)
	}
}

type familyContextKey struct{}

func withFamilySession(r *http.Request, x familySession) context.Context {
	return context.WithValue(r.Context(), familyContextKey{}, x)
}
func (s *server) familyPasswordHash(password string, salt []byte, iter int) ([]byte, error) {
	if iter < 1 {
		iter = pbkdfIter
	}
	return s.hashPassword(password, salt, iter)
}
func familyFrom(r *http.Request) familySession {
	x, _ := r.Context().Value(familyContextKey{}).(familySession)
	return x
}
func (s *server) handleFamilySignup(w http.ResponseWriter, r *http.Request) {
	var v struct {
		Enabled bool `json:"enabled"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&v) != nil {
		httpError(w, 400, "bad request")
		return
	}
	if e := s.familyStore.SetSignupEnabled(v.Enabled); e != nil {
		httpError(w, 500, "could not save setting")
		return
	}
	writeJSON(w, map[string]bool{"enabled": v.Enabled})
}
func decodeFamily(r *http.Request, w http.ResponseWriter, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	return json.NewDecoder(r.Body).Decode(v) == nil
}
func (s *server) handleFamilySignupAccount(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		httpError(w, 403, "request blocked")
		return
	}
	var q struct {
		Email, Password string
		Guardian        bool
		Site            string `json:"site"`
	}
	if !decodeFamily(r, w, &q) {
		httpError(w, 400, "bad request")
		return
	}
	q.Email = strings.ToLower(strings.TrimSpace(q.Email))
	if !s.familySignupEnabled() {
		httpError(w, 403, "family sign up is disabled")
		return
	}
	if !q.Guardian || !s.familyEmailRE.MatchString(q.Email) || len(q.Password) < 10 || len(q.Password) > 1024 {
		httpError(w, 400, "check the email, password and parent confirmation")
		return
	}
	if q.Site == "" {
		q.Site = mainSite
	}
	if !s.siteExists(q.Site) || s.siteMode(q.Site) != "home" {
		http.NotFound(w, r)
		return
	}
	if !s.siteExists(q.Site) {
		httpError(w, 400, "unknown site")
		return
	}
	f, e := s.newFamily(q.Email, q.Password, q.Site)
	if e != nil {
		if errors.Is(e, errHashBusy) {
			httpError(w, 503, "password hashing is busy")
			return
		}
		httpError(w, 409, "could not create family")
		return
	}
	if e := s.setFamilyCookie(w, r, f, ""); e != nil {
		httpError(w, 429, "family session limit reached")
		return
	}
	writeJSON(w, map[string]any{"ok": true, "code": f.Code})
}
func (s *server) newFamily(email, password, site string) (familyRecord, error) {
	s.familyCreateMu.Lock()
	defer s.familyCreateMu.Unlock()
	if _, err := s.familyByEmail(email); err == nil {
		return familyRecord{}, errors.New("family email already exists")
	} else if !errors.Is(err, errFamilyNotFound) && !errors.Is(err, os.ErrNotExist) {
		return familyRecord{}, err
	}
	id, code := randomFamilyID(16), randomFamilyID(8)
	salt := randomHex(16)
	hash, err := s.familyPasswordHash(password, decodeHex(salt), pbkdfIter)
	if err != nil {
		return familyRecord{}, err
	}
	f := familyRecord{ID: id, SiteID: site, Code: code, Email: email, Salt: salt, Hash: hex.EncodeToString(hash), Iter: pbkdfIter, Weights: defaultFamilyWeights(), Children: []familyChild{}, Logs: map[string]map[string]familyLog{}}
	return f, s.familyStore.Create(f)
}
func (s *server) handleFamilyAdminCreate(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decodeFamily(r, w, &q) {
		httpError(w, 400, "bad request")
		return
	}
	q.Email = strings.ToLower(strings.TrimSpace(q.Email))
	if !s.familyEmailRE.MatchString(q.Email) || len(q.Password) < 10 || len(q.Password) > 1024 {
		httpError(w, 400, "check the email and password")
		return
	}
	f, e := s.newFamily(q.Email, q.Password, mainSite)
	if e != nil {
		if errors.Is(e, errHashBusy) {
			httpError(w, 503, "password hashing is busy")
			return
		}
		httpError(w, 409, "could not create family")
		return
	}
	writeJSON(w, map[string]any{"ok": true, "id": f.ID, "code": f.Code})
}
func (s *server) handleFamilyLogin(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		httpError(w, 403, "request blocked")
		return
	}
	var q struct {
		Email, Password string
		Site            string `json:"site"`
	}
	if !decodeFamily(r, w, &q) {
		httpError(w, 400, "bad request")
		return
	}
	q.Email = strings.ToLower(strings.TrimSpace(q.Email))
	if q.Site == "" {
		q.Site = mainSite
	}
	if !s.siteExists(q.Site) || s.siteMode(q.Site) != "home" {
		http.NotFound(w, r)
		return
	}
	if s.lockedOut(clientIP(r)) {
		httpError(w, 429, "too many attempts")
		return
	}
	f, e := s.familyByEmail(q.Email)
	valid := false
	if e == nil {
		hash, hashErr := s.familyPasswordHash(q.Password, decodeHex(f.Salt), f.Iter)
		if hashErr != nil {
			httpError(w, 503, "password hashing is busy")
			return
		}
		valid = f.SiteID == q.Site && subtle.ConstantTimeCompare(hash, decodeHex(f.Hash)) == 1
	} else {
		if _, hashErr := s.familyPasswordHash(q.Password, make([]byte, 16), pbkdfIter); hashErr != nil {
			httpError(w, 503, "password hashing is busy")
			return
		}
	}
	if !valid {
		s.recordFail(clientIP(r))
		httpError(w, 401, "email or password is incorrect")
		return
	}
	s.clearFails(clientIP(r))
	if e := s.setFamilyCookie(w, r, f, ""); e != nil {
		httpError(w, 429, "family session limit reached")
		return
	}
	f.LastActivity = time.Now().UTC()
	_ = s.familyStore.Save(f)
	writeJSON(w, map[string]any{"ok": true, "mustChangePassword": f.MustChangePassword})
}
func (s *server) familyByEmail(email string) (familyRecord, error) {
	return s.familyStore.FindByEmail(email)
}
func decodeHex(s string) []byte { b, _ := hex.DecodeString(s); return b }
func (s *server) setFamilyCookie(w http.ResponseWriter, r *http.Request, f familyRecord, child string) error {
	var b [32]byte
	if _, e := rand.Read(b[:]); e != nil {
		return e
	}
	token := hex.EncodeToString(b[:])
	sess := familySession{TokenHash: hashSessionToken(token), FamilyID: f.ID, ChildID: child, Expires: time.Now().Add(30 * 24 * time.Hour)}
	if e := s.familySessions.SaveSession(sess); e != nil {
		return e
	}
	name := "salah_parent"
	if child != "" {
		name = "salah_child"
	}
	http.SetCookie(w, &http.Cookie{Name: name, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: s.isSecureRequest(r), MaxAge: int((30 * 24 * time.Hour).Seconds())})
	return nil
}
func (s *server) handleFamilyLogout(w http.ResponseWriter, r *http.Request) {
	if c, e := r.Cookie("salah_parent"); e == nil {
		_ = s.familySessions.DeleteSession(hashSessionToken(c.Value))
	}
	s.clearFamilyCookie(w, "salah_parent")
	writeJSON(w, map[string]bool{"ok": true})
}
func (s *server) clearFamilyCookie(w http.ResponseWriter, name string) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: "", Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: -1})
}
func publicFamily(f familyRecord) any {
	weights := f.Weights
	if weights.FardOnTime == 0 && weights.FardQaza == 0 && weights.Sunnah == 0 && weights.Nafl == 0 {
		weights = defaultFamilyWeights()
	}
	children := make([]map[string]string, 0, len(f.Children))
	for _, c := range f.Children {
		children = append(children, map[string]string{"id": c.ID, "name": c.Name, "colour": c.Colour})
	}
	return map[string]any{"code": f.Code, "email": f.Email, "showScore": f.ShowScore, "showHome": f.ShowHome, "weights": weights, "children": children, "mustChangePassword": f.MustChangePassword}
}
func (s *server) handleFamilyMe(w http.ResponseWriter, r *http.Request) {
	f, e := s.familyStore.Get(familyFrom(r).FamilyID)
	if e != nil {
		httpError(w, 404, "family not found")
		return
	}
	v := publicFamily(f).(map[string]any)
	v["timezone"] = s.familySiteLocation(f.SiteID).String()
	writeJSON(w, v)
}
func (s *server) handleFamilySettings(w http.ResponseWriter, r *http.Request) {
	var q struct {
		ShowScore    bool           `json:"showScore"`
		ShowHome     bool           `json:"showHome"`
		NewScreenKey bool           `json:"newScreenKey"`
		Weights      *familyWeights `json:"weights"`
	}
	if !decodeFamily(r, w, &q) {
		httpError(w, 400, "bad request")
		return
	}
	if q.Weights != nil {
		if q.Weights.FardOnTime < 0 || q.Weights.FardQaza < 0 || q.Weights.Sunnah < 0 || q.Weights.Nafl < 0 || q.Weights.FardOnTime > 100 || q.Weights.FardQaza > 100 || q.Weights.Sunnah > 100 || q.Weights.Nafl > 100 || (q.Weights.FardOnTime == 0 && q.Weights.FardQaza == 0 && q.Weights.Sunnah == 0 && q.Weights.Nafl == 0) {
			httpError(w, 400, "invalid weights")
			return
		}
	}
	f, e := s.familyStore.Get(familyFrom(r).FamilyID)
	if e != nil {
		httpError(w, 404, "family not found")
		return
	}
	f.ShowScore = q.ShowScore
	if f.ShowHome != q.ShowHome {
		f.ShowHome = q.ShowHome
		if !q.ShowHome {
			f.ScreenKeyHash = ""
		}
		if q.ShowHome && f.ScreenKeyHash == "" {
			q.NewScreenKey = true
		}
	}
	var response = map[string]any{"ok": true}
	if q.NewScreenKey && q.ShowHome {
		key := randomHex(16)
		f.ScreenKeyHash = hashSessionToken(key)
		response["screenKey"] = key
	}
	if q.Weights != nil {
		f.Weights = *q.Weights
	}
	if s.familyStore.Save(f) != nil {
		httpError(w, 500, "could not save family settings")
		return
	}
	writeJSON(w, response)
}
func (s *server) handleFamilyLogs(w http.ResponseWriter, r *http.Request) {
	f, e := s.familyStore.Get(familyFrom(r).FamilyID)
	if e != nil {
		httpError(w, 404, "family not found")
		return
	}
	child := r.URL.Query().Get("child")
	if !familyHasChild(f, child) {
		httpError(w, 404, "child not found")
		return
	}
	logs := map[string]map[string]familyLog{}
	for date, rows := range f.Logs {
		logs[date] = map[string]familyLog{}
		for key, v := range rows {
			if strings.HasPrefix(key, child+"|") {
				logs[date][strings.TrimPrefix(key, child+"|")] = v
			}
		}
	}
	writeJSON(w, map[string]any{"logs": logs})
}
func (s *server) handleFamilyLog(w http.ResponseWriter, r *http.Request) {
	var q struct {
		ChildID     string `json:"child"`
		Date        string `json:"date"`
		Prayer      string `json:"prayer"`
		Value       string `json:"value"`
		MutationID  string `json:"mutationId"`
		LoggedAt    string `json:"loggedAt"`
		PrayerStart string `json:"prayerStart"`
		PrayerEnd   string `json:"prayerEnd"`
	}
	if !decodeFamily(r, w, &q) {
		httpError(w, 400, "bad request")
		return
	}
	f, e := s.familyStore.Get(familyFrom(r).FamilyID)
	if e != nil || !familyHasChild(f, q.ChildID) {
		httpError(w, 404, "child not found")
		return
	}
	if _, e = time.Parse("2006-01-02", q.Date); e != nil {
		httpError(w, 400, "bad date")
		return
	}
	if !validFamilyPrayer(q.Prayer, q.Value) {
		httpError(w, 400, "bad prayer or value")
		return
	}
	at := time.Now()
	if q.LoggedAt != "" {
		parsed, e := time.Parse(time.RFC3339, q.LoggedAt)
		if e != nil {
			httpError(w, 400, "bad log time")
			return
		}
		at = parsed
	}
	saveFamilyLog(&f, q.ChildID, q.Date, q.Prayer, q.Value, q.MutationID, at, q.PrayerStart, q.PrayerEnd)
	f.LastActivity = time.Now().UTC()
	if s.familyStore.Save(f) != nil {
		httpError(w, 500, "could not save log")
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}
func validFamilyPrayer(prayer, value string) bool {
	if strings.HasPrefix(prayer, "nafl-") {
		n, e := strconv.Atoi(value)
		return e == nil && n >= 0 && n <= 99 && (prayer == "nafl-tahajjud" || prayer == "nafl-duha" || prayer == "nafl-other")
	}
	if strings.HasPrefix(prayer, "sunnah-") {
		return map[string]bool{"sunnah-fajr": true, "sunnah-zuhr": true, "sunnah-asr": true, "sunnah-maghrib": true, "sunnah-isha": true}[prayer] && (value == "done" || value == "not-done")
	}
	return map[string]bool{"fajr": true, "zuhr": true, "asr": true, "maghrib": true, "isha": true}[prayer] && (value == "on-time" || value == "qaza" || value == "missed")
}
func saveFamilyLog(f *familyRecord, childID, date, prayer, value, mutationID string, at time.Time, prayerStart, prayerEnd string) {
	if f.Logs == nil {
		f.Logs = map[string]map[string]familyLog{}
	}
	if f.Logs[date] == nil {
		f.Logs[date] = map[string]familyLog{}
	}
	key := childID + "|" + prayer
	previous := f.Logs[date][key]
	entry := familyLog{MutationID: mutationID, LoggedAt: at, MutationIDs: append([]string{}, previous.MutationIDs...)}
	if previous.MutationID != "" {
		entry.MutationIDs = append(entry.MutationIDs, previous.MutationID)
	}
	if mutationID != "" {
		entry.MutationIDs = append(entry.MutationIDs, mutationID)
	}
	if value == "on-time" {
		end, e := time.Parse(time.RFC3339, prayerEnd)
		start, se := time.Parse(time.RFC3339, prayerStart)
		if e != nil || at.After(end.Add(15*time.Minute)) || (se == nil && at.Before(start)) {
			value = "qaza"
		}
	}
	switch {
	case strings.HasPrefix(prayer, "sunnah-"):
		entry.Sunnah = value == "done"
	case strings.HasPrefix(prayer, "nafl-"):
		entry.Nafl, _ = strconv.Atoi(value)
	default:
		entry.Fard = value
	}
	f.Logs[date][key] = entry
}
func (s *server) handleFamilyScore(w http.ResponseWriter, r *http.Request) {
	f, e := s.familyStore.Get(familyFrom(r).FamilyID)
	if e != nil {
		httpError(w, 404, "family not found")
		return
	}
	child := r.URL.Query().Get("child")
	if !familyHasChild(f, child) {
		httpError(w, 404, "child not found")
		return
	}
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	average, days, e := familyRangeAverage(f.Logs, child, from, to, f.Weights)
	if e != nil {
		httpError(w, 400, "invalid date range")
		return
	}
	daily := []map[string]any{}
	for d, e := time.Parse("2006-01-02", from); e == nil; d = d.AddDate(0, 0, 1) {
		if d.Format("2006-01-02") > to {
			break
		}
		daily = append(daily, map[string]any{"date": d.Format("2006-01-02"), "score": scoreFamilyDay(f.Logs, child, d.Format("2006-01-02"), f.Weights)})
	}
	streak := familyStreak(f.Logs, child, time.Now().In(s.familySiteLocation(f.SiteID)).Format("2006-01-02"))
	writeJSON(w, map[string]any{"average": average, "days": days, "daily": daily, "streak": streak})
}
func familyHasChild(f familyRecord, id string) bool {
	for _, c := range f.Children {
		if c.ID == id {
			return true
		}
	}
	return false
}
func (s *server) handleFamilyChild(w http.ResponseWriter, r *http.Request) {
	var q struct{ Name, Colour, PIN string }
	if !decodeFamily(r, w, &q) || !s.familyNameRE.MatchString(strings.TrimSpace(q.Name)) || !validChildColour(q.Colour) || !s.childPINRE.MatchString(q.PIN) {
		httpError(w, 400, "check the child name, colour and six digit PIN")
		return
	}
	f, e := s.familyStore.Get(familyFrom(r).FamilyID)
	if e != nil {
		httpError(w, 404, "family not found")
		return
	}
	if len(f.Children) >= 20 {
		httpError(w, 400, "family has reached the child limit")
		return
	}
	salt := randomHex(16)
	hash, err := s.familyPasswordHash(q.PIN, decodeHex(salt), pbkdfIter)
	if err != nil {
		httpError(w, 503, "password hashing is busy")
		return
	}
	f.Children = append(f.Children, familyChild{ID: randomFamilyID(12), Name: strings.TrimSpace(q.Name), Colour: q.Colour, Salt: salt, Hash: hex.EncodeToString(hash), Iter: pbkdfIter})
	if s.familyStore.Save(f) != nil {
		httpError(w, 500, "could not save child")
		return
	}
	writeJSON(w, publicFamily(f))
}
func (s *server) handleFamilyRemoveChild(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	f, e := s.familyStore.Get(familyFrom(r).FamilyID)
	if e != nil {
		httpError(w, 404, "family not found")
		return
	}
	out := f.Children[:0]
	found := false
	for _, c := range f.Children {
		if c.ID != id {
			out = append(out, c)
		} else {
			found = true
		}
	}
	if !found {
		httpError(w, 404, "child not found")
		return
	}
	f.Children = out
	for d, logs := range f.Logs {
		for k := range logs {
			if strings.HasPrefix(k, id+"|") {
				delete(logs, k)
			}
		}
		f.Logs[d] = logs
	}
	_ = s.familySessions.DeleteSessions(f.ID, id)
	if s.familyStore.Save(f) != nil {
		httpError(w, 500, "could not save family")
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}
func (s *server) handleFamilyResetPIN(w http.ResponseWriter, r *http.Request) {
	var q struct{ PIN string }
	if !decodeFamily(r, w, &q) || !s.childPINRE.MatchString(q.PIN) {
		httpError(w, 400, "PIN must contain six digits")
		return
	}
	f, e := s.familyStore.Get(familyFrom(r).FamilyID)
	if e != nil {
		httpError(w, 404, "family not found")
		return
	}
	for i := range f.Children {
		if f.Children[i].ID == r.PathValue("id") {
			f.Children[i].Salt = randomHex(16)
			hash, err := s.familyPasswordHash(q.PIN, decodeHex(f.Children[i].Salt), pbkdfIter)
			if err != nil {
				httpError(w, 503, "password hashing is busy")
				return
			}
			f.Children[i].Hash = hex.EncodeToString(hash)
			_ = s.familySessions.DeleteSessions(f.ID, f.Children[i].ID)
			if s.familyStore.Save(f) != nil {
				httpError(w, 500, "could not save PIN")
				return
			}
			writeJSON(w, map[string]bool{"ok": true})
			return
		}
	}
	httpError(w, 404, "child not found")
}
func (s *server) handleFamilySignoutChildren(w http.ResponseWriter, r *http.Request) {
	if e := s.familySessions.DeleteSessions(familyFrom(r).FamilyID, r.PathValue("id")); e != nil {
		httpError(w, 500, "could not sign out devices")
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}
func (s *server) handleFamilyExport(w http.ResponseWriter, r *http.Request) {
	f, e := s.familyStore.Get(familyFrom(r).FamilyID)
	if e != nil {
		httpError(w, 404, "family not found")
		return
	}
	w.Header().Set("Content-Disposition", "attachment; filename=family-data.json")
	children := make([]map[string]any, 0, len(f.Children))
	for _, child := range f.Children {
		logs := map[string]map[string]familyLog{}
		for date, rows := range f.Logs {
			for key, value := range rows {
				if strings.HasPrefix(key, child.ID+"|") {
					if logs[date] == nil {
						logs[date] = map[string]familyLog{}
					}
					logs[date][strings.TrimPrefix(key, child.ID+"|")] = value
				}
			}
		}
		children = append(children, map[string]any{"name": child.Name, "colour": child.Colour, "logs": logs})
	}
	writeJSON(w, map[string]any{"email": f.Email, "site": f.SiteID, "familyCode": f.Code, "settings": map[string]any{"showScore": f.ShowScore, "showHome": f.ShowHome, "weights": f.Weights}, "children": children})
}

func (s *server) handleFamilyEditChild(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Name   string `json:"name"`
		Colour string `json:"colour"`
	}
	if !decodeFamily(r, w, &q) || !s.familyNameRE.MatchString(strings.TrimSpace(q.Name)) || !validChildColour(q.Colour) {
		httpError(w, 400, "check the child name and colour")
		return
	}
	f, err := s.familyStore.Get(familyFrom(r).FamilyID)
	if err != nil {
		httpError(w, 404, "family not found")
		return
	}
	for i := range f.Children {
		if f.Children[i].ID == r.PathValue("id") {
			f.Children[i].Name = strings.TrimSpace(q.Name)
			f.Children[i].Colour = q.Colour
			if s.familyStore.Save(f) != nil {
				httpError(w, 500, "could not save child")
				return
			}
			writeJSON(w, publicFamily(f))
			return
		}
	}
	httpError(w, 404, "child not found")
}
func (s *server) handleFamilyRotateCode(w http.ResponseWriter, r *http.Request) {
	f, err := s.familyStore.Get(familyFrom(r).FamilyID)
	if err != nil {
		httpError(w, 404, "family not found")
		return
	}
	f.Code = randomFamilyID(8)
	if s.familyStore.Save(f) != nil {
		httpError(w, 500, "could not save family code")
		return
	}
	writeJSON(w, map[string]string{"code": f.Code})
}
func (s *server) parentPasswordMatches(f familyRecord, password string) (bool, error) {
	h, err := s.familyPasswordHash(password, decodeHex(f.Salt), f.Iter)
	if err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare(h, decodeHex(f.Hash)) == 1, nil
}
func (s *server) handleFamilyChangePassword(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Current  string `json:"currentPassword"`
		Password string `json:"password"`
	}
	if !decodeFamily(r, w, &q) {
		httpError(w, 400, "bad request")
		return
	}
	ip := clientIP(r)
	if s.lockedOut(ip) {
		httpError(w, 429, "too many attempts")
		return
	}
	f, e := s.familyStore.Get(familyFrom(r).FamilyID)
	if e != nil {
		httpError(w, 404, "family not found")
		return
	}
	matches, hashErr := s.parentPasswordMatches(f, q.Current)
	if hashErr != nil {
		httpError(w, 503, "password hashing is busy")
		return
	}
	if !matches {
		s.recordFail(ip)
		httpError(w, 401, "current password is incorrect")
		return
	}
	if len(q.Password) < 10 || len(q.Password) > 1024 {
		httpError(w, 400, "password must contain at least 10 characters")
		return
	}
	f.Salt = randomHex(16)
	hash, err := s.familyPasswordHash(q.Password, decodeHex(f.Salt), pbkdfIter)
	if err != nil {
		httpError(w, 503, "password hashing is busy")
		return
	}
	f.Hash = hex.EncodeToString(hash)
	f.Iter = pbkdfIter
	f.MustChangePassword = false
	if s.familyStore.Save(f) != nil {
		httpError(w, 500, "could not save password")
		return
	}
	s.clearFails(ip)
	writeJSON(w, map[string]bool{"ok": true})
}
func (s *server) handleFamilyChangeEmail(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Current string `json:"currentPassword"`
		Email   string `json:"email"`
	}
	if !decodeFamily(r, w, &q) {
		httpError(w, 400, "bad request")
		return
	}
	f, e := s.familyStore.Get(familyFrom(r).FamilyID)
	if e != nil {
		httpError(w, 404, "family not found")
		return
	}
	ip := clientIP(r)
	if s.lockedOut(ip) {
		httpError(w, 429, "too many attempts")
		return
	}
	matches, hashErr := s.parentPasswordMatches(f, q.Current)
	if hashErr != nil {
		httpError(w, 503, "password hashing is busy")
		return
	}
	if !matches {
		s.recordFail(ip)
		httpError(w, 401, "current password is incorrect")
		return
	}
	q.Email = strings.ToLower(strings.TrimSpace(q.Email))
	if !s.familyEmailRE.MatchString(q.Email) {
		httpError(w, 400, "invalid email address")
		return
	}
	if other, e := s.familyStore.FindByEmail(q.Email); e == nil && other.ID != f.ID {
		httpError(w, 409, "email address is already in use")
		return
	}
	f.Email = q.Email
	if s.familyStore.Save(f) != nil {
		httpError(w, 500, "could not save email")
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}
func (s *server) handleFamilySignoutAll(w http.ResponseWriter, r *http.Request) {
	f := familyFrom(r)
	if s.familySessions.DeleteParentSessions(f.FamilyID) != nil {
		httpError(w, 500, "could not sign out devices")
		return
	}
	s.clearFamilyCookie(w, "salah_parent")
	writeJSON(w, map[string]bool{"ok": true})
}
func (s *server) handleFamilyDeleteSelf(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Current string `json:"currentPassword"`
		Confirm string `json:"confirm"`
	}
	if !decodeFamily(r, w, &q) {
		httpError(w, 400, "bad request")
		return
	}
	f, e := s.familyStore.Get(familyFrom(r).FamilyID)
	if e != nil {
		httpError(w, 404, "family not found")
		return
	}
	if q.Confirm != "DELETE FAMILY" {
		httpError(w, 400, "type DELETE FAMILY to confirm")
		return
	}
	ip := clientIP(r)
	if s.lockedOut(ip) {
		httpError(w, 429, "too many attempts")
		return
	}
	matches, hashErr := s.parentPasswordMatches(f, q.Current)
	if hashErr != nil {
		httpError(w, 503, "password hashing is busy")
		return
	}
	if !matches {
		s.recordFail(ip)
		httpError(w, 401, "current password is incorrect")
		return
	}
	if s.familyStore.Delete(f.ID) != nil {
		httpError(w, 500, "could not delete family")
		return
	}
	_ = s.familySessions.DeleteSessions(f.ID, "")
	s.clearFamilyCookie(w, "salah_parent")
	writeJSON(w, map[string]bool{"ok": true})
}
func (s *server) handleAdminFamilies(w http.ResponseWriter, r *http.Request) {
	rows, err := s.familyStore.List()
	if err != nil {
		httpError(w, 500, "could not list families")
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, f := range rows {
		out = append(out, map[string]any{"id": f.ID, "email": f.Email, "childCount": len(f.Children), "lastActivity": f.LastActivity})
	}
	writeJSON(w, map[string]any{"families": out, "signupEnabled": s.familyStore.SignupEnabled()})
}
func (s *server) handleAdminFamilyResetPassword(w http.ResponseWriter, r *http.Request) {
	f, err := s.familyStore.Get(r.PathValue("id"))
	if err != nil {
		httpError(w, 404, "family not found")
		return
	}
	temporary := randomHex(12)
	f.Salt = randomHex(16)
	hash, err := s.familyPasswordHash(temporary, decodeHex(f.Salt), pbkdfIter)
	if err != nil {
		httpError(w, 503, "password hashing is busy")
		return
	}
	f.Hash = hex.EncodeToString(hash)
	f.Iter = pbkdfIter
	f.MustChangePassword = true
	if s.familyStore.Save(f) != nil {
		httpError(w, 500, "could not reset password")
		return
	}
	_ = s.familySessions.DeleteParentSessions(f.ID)
	writeJSON(w, map[string]string{"temporaryPassword": temporary})
}

func (s *server) handleDeleteFamily(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !siteIDRe.MatchString(id) {
		httpError(w, 400, "bad family id")
		return
	}
	if e := s.familyStore.Delete(id); e != nil {
		httpError(w, 500, "could not delete family")
		return
	}
	_ = s.familySessions.DeleteSessions(id, "")
	writeJSON(w, map[string]bool{"ok": true})
}
func (s *server) handleChildLogin(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		httpError(w, 403, "request blocked")
		return
	}
	var q struct {
		Code, Name, PIN string
		Site            string `json:"site"`
	}
	if !decodeFamily(r, w, &q) {
		httpError(w, 400, "bad request")
		return
	}
	if q.Site == "" {
		q.Site = mainSite
	}
	if !s.siteExists(q.Site) || s.siteMode(q.Site) != "home" {
		http.NotFound(w, r)
		return
	}
	ip := clientIP(r)
	if s.lockedOut(ip) || s.lockedOut(globalFamilyLoginKey) {
		httpError(w, 429, "too many attempts")
		return
	}
	f, child, ok := s.findChild(strings.ToLower(q.Code), strings.TrimSpace(q.Name))
	if ok && s.siteMode(f.SiteID) != "home" {
		http.NotFound(w, r)
		return
	}
	if ok && f.SiteID != q.Site {
		ok = false
	}
	pinKey := f.ID + ":" + child.ID
	if ok && s.childPinLocked(pinKey) {
		httpError(w, 429, "too many attempts")
		return
	}
	validPIN := false
	if ok && s.childPINRE.MatchString(q.PIN) {
		hash, hashErr := s.familyPasswordHash(q.PIN, decodeHex(child.Salt), child.Iter)
		if hashErr != nil {
			httpError(w, 503, "password hashing is busy")
			return
		}
		validPIN = subtle.ConstantTimeCompare(hash, decodeHex(child.Hash)) == 1
	} else {
		if _, hashErr := s.familyPasswordHash(q.PIN, make([]byte, 16), pbkdfIter); hashErr != nil {
			httpError(w, 503, "password hashing is busy")
			return
		}
	}
	if !validPIN {
		s.recordFail(ip)
		if ok {
			s.failChildPIN(pinKey)
		} else {
			s.recordFail(globalFamilyLoginKey)
		}
		httpError(w, 401, "family code, name or PIN is incorrect")
		return
	}
	s.clearFails(ip)
	s.clearFails(globalFamilyLoginKey)
	s.clearChildPIN(pinKey)
	if e := s.setFamilyCookie(w, r, f, child.ID); e != nil {
		httpError(w, 429, "family session limit reached")
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}
func (s *server) childPinLocked(key string) bool {
	s.familyPinFailures.Lock()
	defer s.familyPinFailures.Unlock()
	f := s.familyPinFailures.items[key]
	if f.until.IsZero() {
		return false
	}
	if time.Now().After(f.until) {
		delete(s.familyPinFailures.items, key)
		return false
	}
	return true
}
func (s *server) failChildPIN(key string) {
	s.familyPinFailures.Lock()
	defer s.familyPinFailures.Unlock()
	if s.familyPinFailures.items == nil {
		s.familyPinFailures.items = map[string]familyPinFailure{}
	}
	f := s.familyPinFailures.items[key]
	f.count++
	if f.count >= 5 {
		f.until = time.Now().Add(15 * time.Minute)
	}
	s.familyPinFailures.items[key] = f
}
func (s *server) clearChildPIN(key string) {
	s.familyPinFailures.Lock()
	delete(s.familyPinFailures.items, key)
	s.familyPinFailures.Unlock()
}
func (s *server) findChild(code, name string) (familyRecord, familyChild, bool) {
	return s.familyStore.FindChild(code, name)
}
func (s *server) handleChildLogout(w http.ResponseWriter, r *http.Request) {
	if c, e := r.Cookie("salah_child"); e == nil {
		_ = s.familySessions.DeleteSession(hashSessionToken(c.Value))
	}
	s.clearFamilyCookie(w, "salah_child")
	writeJSON(w, map[string]bool{"ok": true})
}
func (s *server) childFamily(r *http.Request) (familyRecord, familyChild, error) {
	x := familyFrom(r)
	f, e := s.familyStore.Get(x.FamilyID)
	if e != nil {
		return f, familyChild{}, e
	}
	for _, c := range f.Children {
		if c.ID == x.ChildID {
			return f, c, nil
		}
	}
	return f, familyChild{}, errFamilyNotFound
}
func (s *server) handleChildMe(w http.ResponseWriter, r *http.Request) {
	f, c, e := s.childFamily(r)
	if e != nil {
		httpError(w, 404, "child not found")
		return
	}
	date := time.Now().In(s.familySiteLocation(f.SiteID)).Format("2006-01-02")
	daily := scoreFamilyDay(f.Logs, c.ID, date, f.Weights)
	out := map[string]any{"id": c.ID, "name": c.Name, "colour": c.Colour, "showScore": f.ShowScore, "prayersToday": daily.OnTime + daily.Qaza, "streak": familyStreak(f.Logs, c.ID, date)}
	if f.ShowScore {
		out["score"] = daily.Total
	}
	writeJSON(w, out)
}
func familyStreak(logs map[string]map[string]familyLog, child, date string) int {
	day, e := time.Parse("2006-01-02", date)
	if e != nil {
		return 0
	}
	n := 0
	for i := 0; i < 366; i++ {
		score := scoreFamilyDay(logs, child, day.Format("2006-01-02"), defaultFamilyWeights())
		if score.OnTime != 5 {
			break
		}
		n++
		day = day.AddDate(0, 0, -1)
	}
	return n
}
func (s *server) handleTrackScore(w http.ResponseWriter, r *http.Request) {
	f, c, e := s.childFamily(r)
	if e != nil {
		httpError(w, 404, "child not found")
		return
	}
	date := r.URL.Query().Get("date")
	if date == "" {
		date = time.Now().In(s.familySiteLocation(f.SiteID)).Format("2006-01-02")
	}
	loc := s.familySiteLocation(f.SiteID)
	d, e := time.ParseInLocation("2006-01-02", date, loc)
	if e != nil {
		httpError(w, 400, "bad date")
		return
	}
	today := time.Now().In(loc)
	start := time.Date(today.Year(), today.Month(), today.Day()-1, 0, 0, 0, 0, loc)
	end := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, loc)
	if d.Before(start) || d.After(end) {
		httpError(w, 403, "children can view today and yesterday")
		return
	}
	v := map[string]any{"score": scoreFamilyDay(f.Logs, c.ID, date, f.Weights), "showScore": f.ShowScore, "streak": familyStreak(f.Logs, c.ID, time.Now().In(loc).Format("2006-01-02"))}
	writeJSON(w, v)
}
func (s *server) handleTrackLogs(w http.ResponseWriter, r *http.Request) {
	f, child, e := s.childFamily(r)
	if e != nil {
		httpError(w, 404, "child not found")
		return
	}
	logs := map[string]map[string]familyLog{}
	for date, rows := range f.Logs {
		logs[date] = map[string]familyLog{}
		for key, v := range rows {
			if strings.HasPrefix(key, child.ID+"|") {
				logs[date][strings.TrimPrefix(key, child.ID+"|")] = v
			}
		}
	}
	writeJSON(w, map[string]any{"logs": logs})
}
func (s *server) handleTrackLog(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Date, Prayer, Value, MutationID, LoggedAt string
		PrayerEnd                                 string `json:"prayerEnd"`
		PrayerStart                               string `json:"prayerStart"`
		Site                                      string `json:"site"`
	}
	if !decodeFamily(r, w, &q) {
		httpError(w, 400, "bad request")
		return
	}
	f, c, e := s.childFamily(r)
	if e != nil {
		httpError(w, 404, "child not found")
		return
	}
	now := time.Now()
	if q.Site == "" {
		q.Site = f.SiteID
	}
	if q.Site != f.SiteID {
		httpError(w, 403, "site does not match this family")
		return
	}
	loc := s.familySiteLocation(q.Site)
	localNow := now.In(loc)
	d, e := time.ParseInLocation("2006-01-02", q.Date, loc)
	if e != nil {
		httpError(w, 400, "bad date")
		return
	}
	if d.Before(time.Date(localNow.Year(), localNow.Month(), localNow.Day()-1, 0, 0, 0, 0, loc)) || d.After(time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, loc)) {
		httpError(w, 403, "children can edit today and yesterday")
		return
	}
	if q.MutationID == "" || len(q.MutationID) > 100 {
		httpError(w, 400, "mutation id is required")
		return
	}
	if !validFamilyPrayer(q.Prayer, q.Value) {
		httpError(w, 400, "bad prayer or value")
		return
	}
	at, e := time.Parse(time.RFC3339, q.LoggedAt)
	if e != nil || at.After(now.Add(5*time.Minute)) || at.Before(now.Add(-36*time.Hour)) {
		httpError(w, 400, "bad log time")
		return
	}
	for _, day := range f.Logs {
		for _, l := range day {
			if l.MutationID == q.MutationID {
				writeJSON(w, map[string]bool{"ok": true, "duplicate": true})
				return
			}
			for _, id := range l.MutationIDs {
				if id == q.MutationID {
					writeJSON(w, map[string]bool{"ok": true, "duplicate": true})
					return
				}
			}
		}
	}
	saveFamilyLog(&f, c.ID, q.Date, q.Prayer, q.Value, q.MutationID, at, q.PrayerStart, q.PrayerEnd)
	f.LastActivity = time.Now().UTC()
	if s.familyStore.Save(f) != nil {
		httpError(w, 500, "could not save log")
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}
func (s *server) handleFamilyScreen(w http.ResponseWriter, r *http.Request) {
	site, key := r.URL.Query().Get("site"), r.URL.Query().Get("key")
	w.Header().Set("Cache-Control", "no-store")
	notFound := func() {
		if key != "" {
			s.recordFamilyScreenFailure(clientIP(r))
		}
		http.NotFound(w, r)
	}
	ip := clientIP(r)
	if s.familyScreenRateLimited(ip) {
		notFound()
		return
	}
	if site == "" {
		site = mainSite
	}
	s.mu.RLock()
	var raw []byte
	if d := s.sites[site]; d != nil {
		raw = append([]byte(nil), d.cfg...)
	}
	s.mu.RUnlock()
	var cfg struct {
		Site struct {
			Mode string `json:"mode"`
		} `json:"site"`
	}
	if json.Unmarshal(raw, &cfg) != nil || (cfg.Site.Mode != "" && cfg.Site.Mode != "home") || key == "" {
		notFound()
		return
	}
	families, err := s.familyStore.List()
	if err != nil {
		notFound()
		return
	}
	var found *familyRecord
	provided := hashSessionToken(key)
	for i := range families {
		match := subtle.ConstantTimeCompare([]byte(families[i].ScreenKeyHash), []byte(provided))
		if match == 1 && families[i].ShowHome && families[i].SiteID == site {
			found = &families[i]
		}
	}
	if found == nil {
		notFound()
		return
	}
	s.clearFamilyScreenFailures(ip)
	loc := s.familySiteLocation(site)
	now := time.Now().In(loc)
	wday := (int(now.Weekday()) + 6) % 7
	monday := time.Date(now.Year(), now.Month(), now.Day()-wday, 0, 0, 0, 0, loc)
	type screenChild struct {
		Name       string   `json:"name"`
		Colour     string   `json:"colour"`
		Stars      []int    `json:"stars"`
		Extra      []bool   `json:"extra"`
		Total      int      `json:"total"`
		Today      []string `json:"today"`
		TodayStars int      `json:"todayStars"`
		ScoreToday *float64 `json:"scoreToday,omitempty"`
		ScoreWeek  *float64 `json:"scoreWeek,omitempty"`
	}
	children := make([]screenChild, 0, len(found.Children))
	for _, child := range found.Children {
		name := strings.TrimSpace(child.Name)
		if fields := strings.Fields(name); len(fields) > 0 {
			name = fields[0]
		}
		today := now.Format("2006-01-02")
		row := screenChild{Name: name, Colour: child.Colour, Stars: make([]int, 7), Extra: make([]bool, 7), Today: make([]string, 5)}
		for i, prayer := range familyFardPrayers {
			status := found.Logs[today][child.ID+"|"+prayer].Fard
			if status != "on-time" && status != "qaza" {
				status = "pending"
			}
			row.Today[i] = status
		}
		if found.ShowScore {
			daily := scoreFamilyDay(found.Logs, child.ID, today, found.Weights).Total
			weekly, _, _ := familyRangeAverage(found.Logs, child.ID, monday.Format("2006-01-02"), today, found.Weights)
			row.ScoreToday, row.ScoreWeek = &daily, &weekly
		}
		for i := 0; i < 7; i++ {
			date := monday.AddDate(0, 0, i).Format("2006-01-02")
			for _, prayer := range familyFardPrayers {
				v := found.Logs[date][child.ID+"|"+prayer].Fard
				if v == "on-time" || v == "qaza" {
					row.Stars[i]++
					row.Total++
				}
			}
			for k, log := range found.Logs[date] {
				if strings.HasPrefix(k, child.ID+"|") && (log.Sunnah || log.Nafl > 0) {
					row.Extra[i] = true
					break
				}
			}
		}
		for k, log := range found.Logs[today] {
			if strings.HasPrefix(k, child.ID+"|") {
				if log.Sunnah {
					row.TodayStars++
				}
				row.TodayStars += log.Nafl
			}
		}
		children = append(children, row)
	}
	body, _ := json.Marshal(map[string]any{"children": children, "weekStart": monday.Format("2006-01-02")})
	digest := sha256.Sum256(body)
	etag := `"` + hex.EncodeToString(digest[:]) + `"`
	w.Header().Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(body)
}
