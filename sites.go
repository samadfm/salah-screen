// SPDX-License-Identifier: AGPL-3.0-or-later

package main

// Several sites (masjids) on one server. The main admin (auth.json) manages
// every site and can create extra admins who may edit or only view chosen sites.
// Screens pick their site with /display/?site=<id>; without it they show "main".

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	mainSite  = "main"
	mainAdmin = "admin"
	maxSites  = 200
	maxUsers  = 500
	permEdit  = "edit"
	permView  = "view"
)

var (
	siteIDRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
	userNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,31}$`)
)

type siteData struct {
	cfg  []byte
	etag string
}

type siteInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type userInfo struct {
	Name  string            `json:"name"`
	Salt  string            `json:"salt"`
	Hash  string            `json:"hash"`
	Iter  int               `json:"iter"`
	Sites map[string]string `json:"sites"` // site id to edit or view
}

func (s *server) sitesPath() string { return filepath.Join(s.dataDir, "sites.json") }
func (s *server) usersPath() string { return filepath.Join(s.dataDir, "users.json") }
func (s *server) siteConfigPath(id string) string {
	if id == mainSite {
		return s.configPath()
	}
	return filepath.Join(s.dataDir, "sites", id+".json")
}

func (s *server) setSiteConfig(id string, b []byte) {
	sum := sha256.Sum256(b)
	s.mu.Lock()
	s.sites[id] = &siteData{cfg: b, etag: `"` + hex.EncodeToString(sum[:8]) + `"`}
	s.mu.Unlock()
}

// setConfig sets the main site config (kept for older callers and tests).
func (s *server) setConfig(b []byte) { s.setSiteConfig(mainSite, b) }

func (s *server) allConfigBytes() []byte {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var all bytes.Buffer
	for _, d := range s.sites {
		all.Write(d.cfg)
		all.WriteByte('\n')
	}
	return all.Bytes()
}

func (s *server) loadSitesAndUsers() error {
	list := []siteInfo{{ID: mainSite, Name: "Main"}}
	if b, err := os.ReadFile(s.sitesPath()); err == nil {
		var saved []siteInfo
		if json.Unmarshal(b, &saved) == nil {
			list = list[:0]
			seen := map[string]bool{}
			for _, si := range saved {
				if siteIDRe.MatchString(si.ID) && !seen[si.ID] {
					seen[si.ID] = true
					list = append(list, si)
				}
			}
			if !seen[mainSite] {
				list = append([]siteInfo{{ID: mainSite, Name: "Main"}}, list...)
			}
		}
	}
	for _, si := range list {
		if si.ID == mainSite {
			continue
		}
		b, err := os.ReadFile(s.siteConfigPath(si.ID))
		if err != nil || !json.Valid(b) {
			b = []byte("{}")
		}
		s.setSiteConfig(si.ID, b)
	}
	s.siteList = list
	if b, err := os.ReadFile(s.usersPath()); err == nil {
		var us []*userInfo
		if json.Unmarshal(b, &us) == nil {
			for _, u := range us {
				if u != nil && userNameRe.MatchString(u.Name) && u.Name != mainAdmin {
					if u.Sites == nil {
						u.Sites = map[string]string{}
					}
					s.users[u.Name] = u
				}
			}
		}
	}
	return nil
}

// saveSitesLocked and saveUsersLocked must be called with s.mu held.
func (s *server) saveSitesLocked() error {
	b, _ := json.MarshalIndent(s.siteList, "", "  ")
	return writeFileAtomic(s.sitesPath(), b, 0o640)
}

func (s *server) saveUsersLocked() error {
	us := make([]*userInfo, 0, len(s.users))
	for _, u := range s.users {
		us = append(us, u)
	}
	sort.Slice(us, func(i, j int) bool { return us[i].Name < us[j].Name })
	b, _ := json.MarshalIndent(us, "", "  ")
	return writeFileAtomic(s.usersPath(), b, 0o600)
}

func normalUser(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return mainAdmin
	}
	return name
}

// checkUserPassword checks the main admin or an extra admin. Unknown users
// still cost one hash so the reply time does not reveal which names exist.
func (s *server) checkUserPassword(user, pw string) (bool, error) {
	if user == mainAdmin {
		return s.checkPassword(pw)
	}
	s.mu.RLock()
	u := s.users[user]
	var salt, want []byte
	iter := pbkdfIter
	if u != nil {
		salt, _ = hex.DecodeString(u.Salt)
		want, _ = hex.DecodeString(u.Hash)
		iter = u.Iter
	}
	s.mu.RUnlock()
	if u == nil || len(salt) == 0 || len(want) == 0 || iter < 10000 {
		dummy := make([]byte, 16)
		if _, err := s.hashPassword(pw, dummy, pbkdfIter); err != nil {
			return false, err
		}
		return false, nil
	}
	got, err := s.hashPassword(pw, salt, iter)
	if err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

func (s *server) hashNew(pw string) (string, string, error) {
	salt := make([]byte, 16)
	rand.Read(salt)
	h, err := s.hashPassword(pw, salt, pbkdfIter)
	if err != nil {
		return "", "", err
	}
	return hex.EncodeToString(salt), hex.EncodeToString(h), nil
}

func (s *server) setUserPassword(user, pw string) error {
	salt, hash, err := s.hashNew(pw)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.users[user]
	if u == nil {
		return errors.New("unknown user")
	}
	u.Salt, u.Hash, u.Iter = salt, hash, pbkdfIter
	return s.saveUsersLocked()
}

func (s *server) sessionUser(r *http.Request) string {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return ""
	}
	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	return s.sessUser[c.Value]
}

func (s *server) endSessionsOf(user string) {
	s.sessMu.Lock()
	for tok, u := range s.sessUser {
		if u == user {
			delete(s.sessUser, tok)
			delete(s.sessions, tok)
		}
	}
	s.sessMu.Unlock()
}

// perm returns edit, view or "" for a user on a site.
func (s *server) perm(user, site string) string {
	if user == mainAdmin {
		return permEdit
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if u := s.users[user]; u != nil {
		return u.Sites[site]
	}
	return ""
}

func (s *server) siteExists(id string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.sites[id]
	return ok
}

func siteParam(r *http.Request) string {
	id := r.URL.Query().Get("site")
	if id == "" {
		return mainSite
	}
	return id
}

func (s *server) requireMain(h http.HandlerFunc) http.HandlerFunc {
	return s.requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if s.sessionUser(r) != mainAdmin {
			httpError(w, http.StatusForbidden, "only the main admin can do this")
			return
		}
		h(w, r)
	})
}

func (s *server) requireEditor(h http.HandlerFunc) http.HandlerFunc {
	return s.requireAuth(func(w http.ResponseWriter, r *http.Request) {
		user := s.sessionUser(r)
		if user != mainAdmin {
			s.mu.RLock()
			u, can := s.users[user], false
			if u != nil {
				for _, p := range u.Sites {
					can = can || p == permEdit
				}
			}
			s.mu.RUnlock()
			if !can {
				httpError(w, http.StatusForbidden, "you can only view settings")
				return
			}
		}
		h(w, r)
	})
}

// ---------- settings per site ----------

func (s *server) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	id := siteParam(r)
	s.mu.RLock()
	d := s.sites[id]
	s.mu.RUnlock()
	if d == nil {
		httpError(w, http.StatusNotFound, "unknown site")
		return
	}
	w.Header().Set("ETag", d.etag)
	if r.Header.Get("If-None-Match") == d.etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(d.cfg)
}

func (s *server) handlePutConfig(w http.ResponseWriter, r *http.Request) {
	id := siteParam(r)
	if !s.siteExists(id) {
		httpError(w, http.StatusNotFound, "unknown site")
		return
	}
	if s.perm(s.sessionUser(r), id) != permEdit {
		httpError(w, http.StatusForbidden, "you are not allowed to change this site")
		return
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, maxConfigBytes+1))
	if err != nil || len(b) > maxConfigBytes {
		httpError(w, http.StatusRequestEntityTooLarge, "settings are too large")
		return
	}
	var obj map[string]any
	if err := json.Unmarshal(b, &obj); err != nil || obj == nil {
		httpError(w, http.StatusBadRequest, "settings must be a JSON object")
		return
	}
	if err := validateConfigObject(obj); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, b, "", "  "); err != nil || pretty.Len() > maxConfigBytes {
		httpError(w, http.StatusRequestEntityTooLarge, "settings are too large")
		return
	}
	path := s.siteConfigPath(id)
	os.MkdirAll(filepath.Dir(path), 0o750)
	if err := writeFileAtomic(path, pretty.Bytes(), 0o640); err != nil {
		httpError(w, http.StatusInternalServerError, "could not save settings")
		return
	}
	s.setSiteConfig(id, pretty.Bytes())
	s.pruneOrphanMedia(time.Hour)
	writeJSON(w, map[string]any{"ok": true})
}

// ---------- who am I ----------

type siteAccess struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Perm string `json:"perm"`
}

func (s *server) handleMe(w http.ResponseWriter, r *http.Request) {
	user := s.sessionUser(r)
	s.mu.RLock()
	var out []siteAccess
	for _, si := range s.siteList {
		p := permEdit
		if user != mainAdmin {
			p = ""
			if u := s.users[user]; u != nil {
				p = u.Sites[si.ID]
			}
		}
		if p != "" {
			out = append(out, siteAccess{si.ID, si.Name, p})
		}
	}
	s.mu.RUnlock()
	writeJSON(w, map[string]any{"user": user, "main": user == mainAdmin, "sites": out})
}

// ---------- sites (main admin) ----------

func (s *server) handleListSites(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	writeJSON(w, map[string]any{"sites": s.siteList})
}

func slugify(name string) string {
	var b strings.Builder
	dash := false
	for _, c := range strings.ToLower(name) {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			b.WriteRune(c)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
		if b.Len() >= 30 {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}

func cleanName(n string) string {
	n = strings.TrimSpace(n)
	if len([]rune(n)) > 80 {
		n = string([]rune(n)[:80])
	}
	return n
}

func (s *server) handleCreateSite(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in) != nil || cleanName(in.Name) == "" {
		httpError(w, http.StatusBadRequest, "enter a name for the site")
		return
	}
	name := cleanName(in.Name)
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.siteList) >= maxSites {
		httpError(w, http.StatusBadRequest, "maximum number of sites reached")
		return
	}
	base := slugify(name)
	if base == "" || base == mainSite {
		base = "site"
	}
	id := base
	if s.sites[id] != nil {
		id = ""
		for i := 0; i < 16; i++ {
			candidate := base + "-" + randomHex(4)
			if s.sites[candidate] == nil {
				id = candidate
				break
			}
		}
		if id == "" {
			httpError(w, http.StatusInternalServerError, "could not allocate a site ID")
			return
		}
	}
	// A new site starts in masjid mode with the location and calculation of the main site,
	// since sites in one community are usually in the same city.
	newCfg := map[string]any{"site": map[string]any{"name": name, "mode": "masjid"}, "display": map[string]any{"showStartEnd": false, "showIqamah": true, "showSlides": true}, "night": map[string]any{"enabled": false}, "adhan": map[string]any{"enabled": true}}
	if d := s.sites[mainSite]; d != nil {
		var mainCfg map[string]any
		if json.Unmarshal(d.cfg, &mainCfg) == nil {
			for _, k := range []string{"location", "calc"} {
				if v, ok := mainCfg[k]; ok {
					newCfg[k] = v
				}
			}
		}
	}
	cfg, _ := json.MarshalIndent(newCfg, "", "  ")
	path := s.siteConfigPath(id)
	os.MkdirAll(filepath.Dir(path), 0o750)
	if err := writeFileAtomic(path, cfg, 0o640); err != nil {
		httpError(w, http.StatusInternalServerError, "could not create site")
		return
	}
	s.siteList = append(s.siteList, siteInfo{ID: id, Name: name})
	if err := s.saveSitesLocked(); err != nil {
		httpError(w, http.StatusInternalServerError, "could not save sites")
		return
	}
	sum := sha256.Sum256(cfg)
	s.sites[id] = &siteData{cfg: cfg, etag: `"` + hex.EncodeToString(sum[:8]) + `"`}
	writeJSON(w, map[string]any{"ok": true, "id": id})
}

func (s *server) handleRenameSite(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in struct {
		Name string `json:"name"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in) != nil || cleanName(in.Name) == "" {
		httpError(w, http.StatusBadRequest, "enter a name for the site")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.siteList {
		if s.siteList[i].ID == id {
			s.siteList[i].Name = cleanName(in.Name)
			if err := s.saveSitesLocked(); err != nil {
				httpError(w, http.StatusInternalServerError, "could not save sites")
				return
			}
			writeJSON(w, map[string]any{"ok": true})
			return
		}
	}
	httpError(w, http.StatusNotFound, "unknown site")
}

func (s *server) handleDeleteSite(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == mainSite {
		httpError(w, http.StatusBadRequest, "the main site cannot be deleted")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i, si := range s.siteList {
		if si.ID == id {
			idx = i
		}
	}
	if idx < 0 || !siteIDRe.MatchString(id) {
		httpError(w, http.StatusNotFound, "unknown site")
		return
	}
	s.siteList = append(s.siteList[:idx], s.siteList[idx+1:]...)
	delete(s.sites, id)
	for _, u := range s.users {
		delete(u.Sites, id)
	}
	if err := s.saveSitesLocked(); err != nil {
		httpError(w, http.StatusInternalServerError, "could not save sites")
		return
	}
	s.saveUsersLocked()
	os.Remove(s.siteConfigPath(id))
	writeJSON(w, map[string]any{"ok": true})
}

// ---------- extra admins (main admin) ----------

type userView struct {
	Name  string            `json:"name"`
	Sites map[string]string `json:"sites"`
}

func (s *server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	out := make([]userView, 0, len(s.users))
	for _, u := range s.users {
		sites := make(map[string]string, len(u.Sites)) // copy, so the map is not read after the lock is released
		for k, v := range u.Sites {
			sites[k] = v
		}
		out = append(out, userView{u.Name, sites})
	}
	s.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	writeJSON(w, map[string]any{"users": out})
}

// handleSaveUser creates a user or updates its sites. A password is required
// for a new user and optional for an existing one.
func (s *server) handleSaveUser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string            `json:"name"`
		Password string            `json:"password"`
		Sites    map[string]string `json:"sites"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in) != nil {
		httpError(w, http.StatusBadRequest, "bad request")
		return
	}
	name := normalUser(in.Name)
	if name == mainAdmin || !userNameRe.MatchString(name) {
		httpError(w, http.StatusBadRequest, "user name must be 3 to 32 letters, numbers, dots, dashes or underscores, and not admin")
		return
	}
	s.mu.RLock()
	existing := s.users[name] != nil
	sites := map[string]string{}
	for id, p := range in.Sites {
		if s.sites[id] != nil && (p == permEdit || p == permView) {
			sites[id] = p
		}
	}
	count := len(s.users)
	s.mu.RUnlock()
	if !existing && count >= maxUsers {
		httpError(w, http.StatusBadRequest, "maximum number of users reached")
		return
	}
	var salt, hash string
	if in.Password != "" || !existing {
		if err := validNewPassword(in.Password); err != nil {
			httpError(w, http.StatusBadRequest, err.Error())
			return
		}
		var err error
		if salt, hash, err = s.hashNew(in.Password); err != nil {
			httpError(w, http.StatusServiceUnavailable, "server is busy, please try again")
			return
		}
	}
	s.mu.Lock()
	u := s.users[name]
	if u == nil {
		u = &userInfo{Name: name}
		s.users[name] = u
	}
	u.Sites = sites
	if hash != "" {
		u.Salt, u.Hash, u.Iter = salt, hash, pbkdfIter
	}
	err := s.saveUsersLocked()
	s.mu.Unlock()
	if err != nil {
		httpError(w, http.StatusInternalServerError, "could not save user")
		return
	}
	if hash != "" && existing {
		s.endSessionsOf(name)
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (s *server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	s.mu.Lock()
	if s.users[name] == nil {
		s.mu.Unlock()
		httpError(w, http.StatusNotFound, "unknown user")
		return
	}
	delete(s.users, name)
	err := s.saveUsersLocked()
	s.mu.Unlock()
	if err != nil {
		httpError(w, http.StatusInternalServerError, "could not save users")
		return
	}
	s.endSessionsOf(name)
	writeJSON(w, map[string]any{"ok": true})
}
