// SPDX-License-Identifier: AGPL-3.0-or-later
package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAdminSiteFamilyRoutesPermissionAndMasjidGate(t *testing.T) {
	s, err := newServer(t.TempDir(), nil, false)
	if err != nil {
		t.Fatal(err)
	}
	s.setSiteConfig("home", []byte(`{"site":{"mode":"home"}}`))
	s.setSiteConfig("masjid", []byte(`{"site":{"mode":"masjid"}}`))
	s.users["viewer"] = &userInfo{Name: "viewer", Sites: map[string]string{"home": permView}}
	s.users["editor"] = &userInfo{Name: "editor", Sites: map[string]string{"home": permEdit, "masjid": permEdit}}
	for _, user := range []string{mainAdmin, "viewer", "editor"} {
		tok := user + "-token"
		s.sessions[tok] = time.Now().Add(time.Hour)
		s.sessUser[tok] = user
	}
	h := s.handler()
	request := func(method, path, body, user string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://localhost:8080"+path, strings.NewReader(body))
		req.Header.Set("X-Salah-Screen", "1")
		req.Header.Set("Origin", "http://localhost:8080")
		req.AddCookie(&http.Cookie{Name: cookieName, Value: user + "-token"})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	if got := request("GET", "/api/admin/family?site=home", "", "viewer"); got.Code != http.StatusOK {
		t.Fatalf("view permission could not read: %d %s", got.Code, got.Body.String())
	}
	if got := request("POST", "/api/admin/family/children?site=home", `{"name":"Ari","colour":"blue","pin":"123456"}`, "viewer"); got.Code != http.StatusForbidden {
		t.Fatalf("view permission changed family: %d %s", got.Code, got.Body.String())
	}
	if got := request("POST", "/api/admin/family/children?site=home", `{"name":"Ari","colour":"blue","pin":"123456"}`, "editor"); got.Code != http.StatusOK {
		t.Fatalf("edit permission could not add child: %d %s", got.Code, got.Body.String())
	}
	rows, err := s.familyStore.List()
	if err != nil || len(rows) != 1 || len(rows[0].Children) != 1 {
		t.Fatalf("site family was not created: %d families, err=%v", len(rows), err)
	}
	if got := request("GET", "/api/admin/family/logs?site=home&child="+rows[0].Children[0].ID, "", "viewer"); got.Code != http.StatusOK {
		t.Fatalf("view permission could not read tracker: %d %s", got.Code, got.Body.String())
	}
	if got := request("GET", "/api/admin/family?site=masjid", "", "editor"); got.Code != http.StatusNotFound {
		t.Fatalf("masjid admin family API returned %d", got.Code)
	}
	if got := request("POST", "/api/track/login?site=masjid", `{"code":"x","name":"x","pin":"123456"}`, "editor"); got.Code != http.StatusNotFound {
		t.Fatalf("masjid child API returned %d", got.Code)
	}
	if got := request("PUT", "/api/admin/family/settings?site=home", `{"showScore":true}`, "editor"); got.Code != http.StatusOK {
		t.Fatalf("edit permission could not update settings: %d %s", got.Code, got.Body.String())
	}
}

func TestSeparateFamilyAccountsDisabledByDefault(t *testing.T) {
	s, err := newServer(t.TempDir(), nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if s.separateFamilyAccountsEnabled() {
		t.Fatal("separate family accounts should default off")
	}
	h := s.handler()
	req := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/family/login", strings.NewReader(`{"email":"a@example.org","password":"long-password"}`))
	req.Header.Set("Origin", "http://localhost:8080")
	req.Header.Set("X-Salah-Screen", "1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("legacy family login should be hidden by default, got %d", rec.Code)
	}
}

func TestFamilyAuthenticationFlowHTTP(t *testing.T) {
	s, err := newServer(t.TempDir(), nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(filepath.Join(s.dataDir, "family-accounts.json"), []byte(`{"enabled":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	h := s.handler()
	request := func(method, path, body, cookie string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "http://localhost:8080"+path, bytes.NewBufferString(body))
		r.Header.Set("Origin", "http://localhost:8080")
		r.Header.Set("X-Salah-Screen", "1")
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: "salah_parent", Value: cookie})
		}
		if strings.HasPrefix(path, "/api/track/login") {
			r.RemoteAddr = "192.0.2.2:1234"
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	admin := "admin-flow-token"
	s.sessMu.Lock()
	s.sessions[admin] = time.Now().Add(time.Hour)
	s.sessUser[admin] = mainAdmin
	s.sessMu.Unlock()
	adminReq := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/family", strings.NewReader(`{"email":"flow@example.org","password":"family-password-123"}`))
	adminReq.Header.Set("X-Salah-Screen", "1")
	adminReq.AddCookie(&http.Cookie{Name: "salah_session", Value: admin})
	adminRec := httptest.NewRecorder()
	h.ServeHTTP(adminRec, adminReq)
	created := adminRec
	if created.Code != http.StatusOK {
		t.Fatalf("admin create: %d %s", created.Code, created.Body.String())
	}
	login := request(http.MethodPost, "/api/family/login", `{"email":"flow@example.org","password":"family-password-123"}`, "")
	if login.Code != http.StatusOK {
		t.Fatalf("parent login: %d %s", login.Code, login.Body.String())
	}
	var parentToken string
	for _, c := range login.Result().Cookies() {
		if c.Name == "salah_parent" {
			parentToken = c.Value
		}
	}
	if parentToken == "" {
		t.Fatal("parent login did not set cookie")
	}
	if got := request(http.MethodGet, "/api/family/me", "", parentToken); got.Code != http.StatusOK {
		t.Fatalf("family me: %d %s", got.Code, got.Body.String())
	}
	if got := request(http.MethodPost, "/api/family/children", `{"name":"Ari","colour":"blue","pin":"123456"}`, parentToken); got.Code != http.StatusOK {
		t.Fatalf("add child: %d %s", got.Code, got.Body.String())
	}
	f, err := s.familyByEmail("flow@example.org")
	if err != nil || len(f.Children) != 1 {
		t.Fatalf("child not saved: %+v %v", f, err)
	}
	childLogin := func(pin string) *httptest.ResponseRecorder {
		return request(http.MethodPost, "/api/track/login", `{"code":"`+f.Code+`","name":"Ari","pin":"`+pin+`"}`, "")
	}
	child := childLogin("123456")
	if child.Code != http.StatusOK {
		t.Fatalf("child login: %d %s", child.Code, child.Body.String())
	}
	var childToken string
	for _, c := range child.Result().Cookies() {
		if c.Name == "salah_child" {
			childToken = c.Value
		}
	}
	if childToken == "" {
		t.Fatal("child login did not set cookie")
	}
	now := time.Now()
	date := now.In(s.familySiteLocation(mainSite)).Format("2006-01-02")
	logBody := fmt.Sprintf(`{"date":%q,"prayer":"fajr","value":"on-time","mutationId":"e2e-prayer-log","loggedAt":%q}`, date, now.Format(time.RFC3339))
	logReq := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/track/log", bytes.NewBufferString(logBody))
	logReq.Header.Set("X-Salah-Screen", "1")
	logReq.AddCookie(&http.Cookie{Name: "salah_child", Value: childToken})
	logRec := httptest.NewRecorder()
	h.ServeHTTP(logRec, logReq)
	if logRec.Code != http.StatusOK {
		t.Fatalf("child log prayer: %d %s", logRec.Code, logRec.Body.String())
	}
	if got := request(http.MethodPut, "/api/family/children/"+f.Children[0].ID+"/pin", `{"pin":"654321"}`, parentToken); got.Code != http.StatusOK {
		t.Fatalf("reset PIN: %d %s", got.Code, got.Body.String())
	}
	if got := childLogin("123456"); got.Code != http.StatusUnauthorized {
		t.Fatalf("old PIN: %d", got.Code)
	}
	if got := childLogin("654321"); got.Code != http.StatusOK {
		t.Fatalf("new PIN: %d %s", got.Code, got.Body.String())
	}
	changed := request(http.MethodPut, "/api/family/account/password", `{"currentPassword":"family-password-123","password":"family-password-456"}`, parentToken)
	if changed.Code != http.StatusOK {
		t.Fatalf("change password: %d %s", changed.Code, changed.Body.String())
	}
	if got := request(http.MethodPost, "/api/family/login", `{"email":"flow@example.org","password":"family-password-123"}`, ""); got.Code != http.StatusUnauthorized {
		t.Fatalf("old password: %d", got.Code)
	}
	if got := request(http.MethodPost, "/api/family/login", `{"email":"flow@example.org","password":"family-password-456"}`, ""); got.Code != http.StatusOK {
		t.Fatalf("new password: %d %s", got.Code, got.Body.String())
	}
	if got := request(http.MethodPost, "/api/family/login", `{"email":"unknown@example.org","password":"wrong-password"}`, ""); got.Code != http.StatusUnauthorized {
		t.Fatalf("unknown parent: %d", got.Code)
	}
	for i := 0; i < 5; i++ {
		got := childLogin("999999")
		if got.Code != http.StatusUnauthorized {
			t.Fatalf("wrong PIN attempt %d: %d", i+1, got.Code)
		}
	}
	if got := childLogin("654321"); got.Code != http.StatusTooManyRequests {
		t.Fatalf("child lockout: %d", got.Code)
	}
	// Sign up uses its own supported account creation path and the same salt format.
	enableReq := httptest.NewRequest(http.MethodPut, "http://localhost:8080/api/family/signup", strings.NewReader(`{"enabled":true}`))
	enableReq.Header.Set("X-Salah-Screen", "1")
	enableReq.AddCookie(&http.Cookie{Name: "salah_session", Value: admin})
	enableRec := httptest.NewRecorder()
	h.ServeHTTP(enableRec, enableReq)
	if enableRec.Code != http.StatusOK {
		t.Fatalf("enable family signup: %d %s", enableRec.Code, enableRec.Body.String())
	}
	if got := request(http.MethodPost, "/api/family/signup-account", `{"email":"signup@example.org","password":"signup-password-123","guardian":true}`, ""); got.Code != http.StatusOK {
		t.Fatalf("family signup: %d %s", got.Code, got.Body.String())
	}
	if got := request(http.MethodPost, "/api/family/login", `{"email":"signup@example.org","password":"signup-password-123"}`, ""); got.Code != http.StatusOK {
		t.Fatalf("signup account login: %d %s", got.Code, got.Body.String())
	}
	for i := 0; i < 5; i++ {
		got := request(http.MethodPost, "/api/family/login", `{"email":"flow@example.org","password":"incorrect-password"}`, "")
		if got.Code != http.StatusUnauthorized {
			t.Fatalf("wrong password attempt %d: %d", i+1, got.Code)
		}
	}
	if got := request(http.MethodPost, "/api/family/login", `{"email":"flow@example.org","password":"family-password-456"}`, ""); got.Code != http.StatusTooManyRequests {
		t.Fatalf("parent lockout: %d", got.Code)
	}
}

func TestFamilyScoringAndRange(t *testing.T) {
	w := defaultFamilyWeights()
	logs := map[string]map[string]familyLog{"2026-01-01": {}}
	for _, p := range []string{"fajr", "zuhr", "asr", "maghrib", "isha"} {
		logs["2026-01-01"]["c|"+p] = familyLog{Fard: "on-time"}
	}
	logs["2026-01-01"]["c|asr"] = familyLog{Fard: "qaza"}
	// Asr 4 before is optional and not scored, so it must not change the result.
	logs["2026-01-01"]["c|sunnah-asr"] = familyLog{Sunnah: true}
	for _, key := range familySunnahScored {
		logs["2026-01-01"]["c|"+key] = familyLog{Sunnah: true}
	}
	logs["2026-01-01"]["c|nafl-tahajjud"] = familyLog{Nafl: 3, MutationID: "one"}
	score := scoreFamilyDay(logs, "c", "2026-01-01", w)
	if score.Fard != 63 || score.Sunnah != 20 || score.Nafl != 10 || score.Total != 93 || score.OnTime != 4 || score.Qaza != 1 {
		t.Fatalf("unexpected weighted score: %+v", score)
	}
	custom := scoreFamilyDay(logs, "c", "2026-01-01", familyWeights{FardOnTime: 20, FardQaza: 10, Sunnah: 10, Nafl: 10})
	if custom.Total > 100 || custom.Total != 93.75 {
		t.Fatalf("custom weights should preserve a score out of 100: %+v", custom)
	}
	avg, days, err := familyRangeAverage(logs, "c", "2026-01-01", "2026-01-02", w)
	if err != nil || days != 2 || avg != 46.5 {
		t.Fatalf("range average = %v over %d days, err=%v", avg, days, err)
	}
}

func TestTrackPrayerKeysAgreeAcrossFamilyViews(t *testing.T) {
	s, err := newServer(t.TempDir(), nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(filepath.Join(s.dataDir, "family-accounts.json"), []byte(`{"enabled":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	s.setSiteConfig(mainSite, []byte(`{"site":{"mode":"home"},"location":{"tz":"UTC"}}`))
	now := time.Now().UTC()
	date := now.Format("2006-01-02")
	const childToken = "five-prayer-child-token"
	const parentToken = "five-prayer-parent-token"
	const screenKey = "five-prayer-screen-key"
	f := familyRecord{ID: "fiveprayerfamily", SiteID: mainSite, ShowHome: true, ShowScore: true, ScreenKeyHash: hashSessionToken(screenKey), Children: []familyChild{{ID: "fiveprayerchild", Name: "Ari Example", Colour: "blue"}}, Logs: map[string]map[string]familyLog{}}
	if err := s.familyStore.Create(f); err != nil {
		t.Fatal(err)
	}
	for _, session := range []familySession{{TokenHash: hashSessionToken(childToken), FamilyID: f.ID, ChildID: f.Children[0].ID, Expires: now.Add(time.Hour)}, {TokenHash: hashSessionToken(parentToken), FamilyID: f.ID, Expires: now.Add(time.Hour)}} {
		if err := s.familySessions.SaveSession(session); err != nil {
			t.Fatal(err)
		}
	}
	call := func(method, path, body, cookie, token string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "http://localhost:8080"+path, strings.NewReader(body))
		if cookie != "" {
			req.AddCookie(&http.Cookie{Name: cookie, Value: token})
		}
		req.Header.Set("Origin", "http://localhost:8080")
		req.Header.Set("X-Salah-Screen", "1")
		if method == http.MethodGet && strings.HasPrefix(path, "/api/family/screen") {
			req.RemoteAddr = "192.0.2.50:1234"
		}
		res := httptest.NewRecorder()
		s.handler().ServeHTTP(res, req)
		return res
	}
	for i, prayer := range familyFardPrayers {
		body := `{"date":"` + date + `","prayer":"` + prayer + `","value":"qaza","mutationId":"five-prayer-` + prayer + `","loggedAt":"` + now.Format(time.RFC3339) + `"}`
		if got := call(http.MethodPost, "/api/track/log", body, "salah_child", childToken); got.Code != http.StatusOK {
			t.Fatalf("log %s (index %d): %d %s", prayer, i, got.Code, got.Body.String())
		}
	}
	track := call(http.MethodGet, "/api/track/score?date="+date, "", "salah_child", childToken)
	parent := call(http.MethodGet, "/api/family/score?child="+f.Children[0].ID+"&from="+date+"&to="+date, "", "salah_parent", parentToken)
	screen := call(http.MethodGet, "/api/family/screen?site=main&key="+screenKey, "", "", "")
	for name, response := range map[string]*httptest.ResponseRecorder{"track score": track, "family score": parent, "family screen": screen} {
		if response.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", name, response.Code, response.Body.String())
		}
	}
	var trackData struct {
		Score familyDayScore `json:"score"`
	}
	var parentData struct {
		Daily []struct {
			Score familyDayScore `json:"score"`
		} `json:"daily"`
	}
	var screenData struct {
		Children []struct {
			Today      []string `json:"today"`
			ScoreToday float64  `json:"scoreToday"`
		} `json:"children"`
	}
	if err := json.Unmarshal(track.Body.Bytes(), &trackData); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(parent.Body.Bytes(), &parentData); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(screen.Body.Bytes(), &screenData); err != nil {
		t.Fatal(err)
	}
	if len(parentData.Daily) != 1 || len(screenData.Children) != 1 {
		t.Fatalf("unexpected response shapes: %s %s", parent.Body.String(), screen.Body.String())
	}
	if trackData.Score != parentData.Daily[0].Score {
		t.Fatalf("track and family score differ: %+v vs %+v", trackData.Score, parentData.Daily[0].Score)
	}
	if trackData.Score.Total != screenData.Children[0].ScoreToday {
		t.Fatalf("track and screen scores differ: %.2f vs %.2f", trackData.Score.Total, screenData.Children[0].ScoreToday)
	}
	if trackData.Score.Qaza != 5 || trackData.Score.OnTime != 0 || trackData.Score.Total <= 0 {
		t.Fatalf("qaza entries did not count as prayed: %+v", trackData.Score)
	}
	for i, status := range screenData.Children[0].Today {
		if status != "qaza" {
			t.Errorf("screen prayer %s = %q, want qaza", familyFardPrayers[i], status)
		}
	}
}

func TestFamilyAccountRoutesAndAuthRules(t *testing.T) {
	s, err := newServer(t.TempDir(), nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(filepath.Join(s.dataDir, "family-accounts.json"), []byte(`{"enabled":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	parentToken := "account-parent-token"
	salt := "00112233445566778899aabbccddeeff"
	passwordHash, hashErr := s.familyPasswordHash("current-password", decodeHex(salt), 1)
	if hashErr != nil {
		t.Fatal(hashErr)
	}
	f := familyRecord{ID: "accountfamily", SiteID: mainSite, Email: "parent@example.org", Code: "familycode", Salt: salt, Hash: hex.EncodeToString(passwordHash), Iter: 1, Children: []familyChild{{ID: "accountchild", Name: "Ari", Colour: "blue"}}, Logs: map[string]map[string]familyLog{}}
	if err = s.familyStore.Create(f); err != nil {
		t.Fatal(err)
	}
	if err = s.familySessions.SaveSession(familySession{TokenHash: hashSessionToken(parentToken), FamilyID: f.ID, Expires: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	childToken := "account-child-token"
	if err = s.familySessions.SaveSession(familySession{TokenHash: hashSessionToken(childToken), FamilyID: f.ID, ChildID: "accountchild", Expires: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	const adminToken = "account-admin-token"
	s.sessMu.Lock()
	s.sessions[adminToken] = time.Now().Add(time.Hour)
	s.sessUser[adminToken] = mainAdmin
	s.sessMu.Unlock()
	call := func(method, path, body, cookieName, token string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "http://localhost:8080"+path, strings.NewReader(body))
		if cookieName != "" {
			r.AddCookie(&http.Cookie{Name: cookieName, Value: token})
		}
		r.Header.Set("Origin", "http://localhost:8080")
		r.Header.Set("X-Salah-Screen", "1")
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, r)
		return w
	}
	parent := func(method, path, body string) *httptest.ResponseRecorder {
		return call(method, path, body, "salah_parent", parentToken)
	}
	if got := parent(http.MethodPut, "/api/family/children/accountchild", `{"name":"Ari Noor","colour":"green"}`); got.Code != http.StatusOK {
		t.Fatalf("edit child route: %d %s", got.Code, got.Body.String())
	}
	if got := parent(http.MethodPost, "/api/family/code", `{}`); got.Code != http.StatusOK {
		t.Fatalf("rotate family code route: %d %s", got.Code, got.Body.String())
	}
	if got := parent(http.MethodPut, "/api/family/account/password", `{"currentPassword":"wrong","password":"new-password-123"}`); got.Code != http.StatusUnauthorized {
		t.Fatalf("password route should require current password: %d", got.Code)
	}
	if got := parent(http.MethodPut, "/api/family/account/email", `{"currentPassword":"wrong","email":"new@example.org"}`); got.Code != http.StatusUnauthorized {
		t.Fatalf("email route should require current password: %d", got.Code)
	}
	if got := parent(http.MethodDelete, "/api/family/account", `{"confirm":"wrong","currentPassword":"current-password"}`); got.Code != http.StatusBadRequest {
		t.Fatalf("family delete confirmation route: %d", got.Code)
	}
	if got := parent(http.MethodGet, "/api/family/me", "{}"); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"timezone"`) {
		t.Fatalf("family me route: %d %s", got.Code, got.Body.String())
	}
	if got := parent(http.MethodPost, "/api/family/account/signout", `{}`); got.Code != http.StatusOK {
		t.Fatalf("sign out all family sessions route: %d %s", got.Code, got.Body.String())
	}
	if _, ok := s.familySessions.Session(hashSessionToken(parentToken)); ok {
		t.Fatal("sign out all left a parent session active")
	}
	if _, ok := s.familySessions.Session(hashSessionToken(childToken)); !ok {
		t.Fatal("sign out all parent devices signed out the child")
	}
	if got := call(http.MethodGet, "/api/families", "", "salah_parent", parentToken); got.Code != http.StatusUnauthorized {
		t.Fatalf("families list must reject parent session: %d", got.Code)
	}
	if got := call(http.MethodGet, "/api/families", "", "salah_session", adminToken); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), "childCount") || strings.Contains(got.Body.String(), "logs") {
		t.Fatalf("main admin families list: %d %s", got.Code, got.Body.String())
	}
	parentToken = "second-parent-token"
	if err = s.familySessions.SaveSession(familySession{TokenHash: hashSessionToken(parentToken), FamilyID: f.ID, Expires: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	reset := call(http.MethodPost, "/api/families/"+f.ID+"/reset-password", `{}`, "salah_session", adminToken)
	if reset.Code != http.StatusOK {
		t.Fatalf("admin family password reset: %d %s", reset.Code, reset.Body.String())
	}
	updated, err := s.familyStore.Get(f.ID)
	if err != nil || !updated.MustChangePassword {
		t.Fatalf("reset must require new password: %+v %v", updated, err)
	}
	if _, ok := s.familySessions.Session(hashSessionToken(parentToken)); ok {
		t.Fatal("password reset left parent session active")
	}
	if _, ok := s.familySessions.Session(hashSessionToken(childToken)); !ok {
		t.Fatal("parent password reset signed out a child session")
	}
	if got := call(http.MethodGet, "/api/families", "", "salah_session", parentToken); got.Code != http.StatusUnauthorized {
		t.Fatalf("main admin route must require main admin cookie: %d", got.Code)
	}
}

func TestFamilyStorePersistsYearFilesAndSessions(t *testing.T) {
	dir := t.TempDir()
	store := NewJSONFamilyStore(dir)
	f := familyRecord{ID: "family123", Email: "parent@example.org", Children: []familyChild{{ID: "child123", Name: "Ari"}}, Logs: map[string]map[string]familyLog{"2026-01-02": {"child123|fajr": {Fard: "on-time"}}}}
	if err := store.Create(f); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(f); err != nil {
		t.Fatal(err)
	}
	got, err := NewJSONFamilyStore(dir).Get(f.ID)
	if err != nil || got.Logs["2026-01-02"]["child123|fajr"].Fard != "on-time" {
		t.Fatalf("family data did not persist: %+v, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "families", f.ID, "logs-2026.json")); err != nil {
		t.Fatalf("year log file missing: %v", err)
	}
	sess := familySession{TokenHash: hashSessionToken("secret"), FamilyID: f.ID, ChildID: "child123", Expires: time.Now().Add(time.Hour)}
	sessions := store.(FamilySessionStore)
	if err := sessions.SaveSession(sess); err != nil {
		t.Fatal(err)
	}
	if _, ok := NewJSONFamilyStore(dir).(FamilySessionStore).Session(sess.TokenHash); !ok {
		t.Fatal("session did not survive store restart")
	}
}

func TestFamilyScreenRequiresKeyHomeModeAndOmitsPrivateDataWhenScoresAreOff(t *testing.T) {
	dir := t.TempDir()
	s, err := newServer(dir, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	s.setSiteConfig(mainSite, []byte(`{"site":{"mode":"home"},"location":{"tz":"UTC"}}`))
	key := "0123456789abcdef0123456789abcdef"
	now := time.Now().UTC()
	weekStart := time.Date(now.Year(), now.Month(), now.Day()-((int(now.Weekday())+6)%7), 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	f := familyRecord{ID: "screenfamily", SiteID: mainSite, ShowHome: true, ScreenKeyHash: hashSessionToken(key), Email: "private@example.org", Code: "secretcode", Children: []familyChild{{ID: "child1", Name: "Ari Example", Colour: "blue", Salt: "private-salt-marker", Hash: "private-hash-marker"}}, Logs: map[string]map[string]familyLog{weekStart: {"child1|fajr": {Fard: "on-time", MutationID: "private-raw-log-marker"}, "child1|zuhr": {Fard: "qaza"}, "child1|sunnah-fajr": {Sunnah: true}}}}
	if err := s.familyStore.Create(f); err != nil {
		t.Fatal(err)
	}
	if err := s.familyStore.Save(f); err != nil {
		t.Fatal(err)
	}
	get := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "http://localhost:8080"+path, nil)
		r.RemoteAddr = "192.0.2.44:1234"
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, r)
		return w
	}
	if got := get("/api/family/screen?site=main&key=wrong"); got.Code != http.StatusNotFound {
		t.Fatalf("wrong key status %d", got.Code)
	}
	good := get("/api/family/screen?site=main&key=" + key)
	if good.Code != http.StatusOK {
		t.Fatalf("good key status %d: %s", good.Code, good.Body.String())
	}
	var public map[string]any
	if err := json.Unmarshal(good.Body.Bytes(), &public); err != nil {
		t.Fatal(err)
	}
	body := good.Body.String()
	for _, secret := range []string{"private@example.org", "secretcode", "private-salt-marker", "private-hash-marker", "private-raw-log-marker", "123456", "score", "logs"} {
		if strings.Contains(body, secret) {
			t.Errorf("public summary includes %q: %s", secret, body)
		}
	}
	if good.Header().Get("ETag") == "" {
		t.Fatal("family summary did not include an ETag")
	}
	children := public["children"].([]any)
	row := children[0].(map[string]any)
	if row["name"] != "Ari" || row["colour"] != "blue" || row["total"].(float64) != 2 {
		t.Fatalf("unexpected public child summary: %#v", row)
	}
	if _, ok := row["scoreToday"]; ok {
		t.Fatal("scores were returned while ShowScore is off")
	}
	if _, ok := row["scoreWeek"]; ok {
		t.Fatal("weekly scores were returned while ShowScore is off")
	}
	if today, ok := row["today"].([]any); !ok || len(today) != 5 {
		t.Fatalf("expected only five per-prayer statuses: %#v", row["today"])
	}
	unchangedReq := httptest.NewRequest(http.MethodGet, "http://localhost:8080/api/family/screen?site=main&key="+key, nil)
	unchangedReq.Header.Set("If-None-Match", good.Header().Get("ETag"))
	unchangedReq.RemoteAddr = "192.0.2.44:1234"
	unchanged := httptest.NewRecorder()
	s.handler().ServeHTTP(unchanged, unchangedReq)
	if unchanged.Code != http.StatusNotModified {
		t.Fatalf("unchanged screen summary returned %d, want 304", unchanged.Code)
	}
	f.ShowScore = true
	if err := s.familyStore.Save(f); err != nil {
		t.Fatal(err)
	}
	withScores := get("/api/family/screen?site=main&key=" + key)
	var scored map[string]any
	if err := json.Unmarshal(withScores.Body.Bytes(), &scored); err != nil {
		t.Fatal(err)
	}
	scoredChild := scored["children"].([]any)[0].(map[string]any)
	if _, ok := scoredChild["scoreToday"]; !ok {
		t.Fatal("daily score missing while ShowScore is on")
	}
	if _, ok := scoredChild["scoreWeek"]; !ok {
		t.Fatal("weekly score missing while ShowScore is on")
	}
	s.setSiteConfig(mainSite, []byte(`{"site":{"mode":"masjid"}}`))
	if got := get("/api/family/screen?site=main&key=" + key); got.Code != http.StatusNotFound {
		t.Fatalf("masjid mode status %d", got.Code)
	}
}

func TestFamilySignupOffByDefaultAndCookiesCannotReachAdminAPIs(t *testing.T) {
	dir := t.TempDir()
	s, err := newServer(dir, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	h := s.handler()
	if s.familySignupEnabled() {
		t.Fatal("family sign up must default to off")
	}
	if err := writeFileAtomic(filepath.Join(s.dataDir, "family-accounts.json"), []byte(`{"enabled":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/family/signup-account", strings.NewReader(`{"email":"parent@example.org","password":"long-password","guardian":true}`))
	req.Header.Set("X-Salah-Screen", "1")
	req.Header.Set("Origin", "http://localhost:8080")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("sign up while disabled: got %d", rec.Code)
	}
	f := familyRecord{ID: "family123", SiteID: mainSite, Code: "abcd1234", Email: "parent@example.org", Children: []familyChild{{ID: "child123", Name: "Ari", Salt: "01", Hash: "00", Iter: 1}}, Logs: map[string]map[string]familyLog{}}
	if err := s.familyStore.Create(f); err != nil {
		t.Fatal(err)
	}
	parentToken, childToken := "parent-token", "child-token"
	for _, sess := range []familySession{{TokenHash: hashSessionToken(parentToken), FamilyID: f.ID, Expires: time.Now().Add(time.Hour)}, {TokenHash: hashSessionToken(childToken), FamilyID: f.ID, ChildID: "child123", Expires: time.Now().Add(time.Hour)}} {
		if err := s.familySessions.SaveSession(sess); err != nil {
			t.Fatal(err)
		}
	}
	adminToken := "admin-token"
	s.sessMu.Lock()
	s.sessions[adminToken] = time.Now().Add(time.Hour)
	s.sessUser[adminToken] = mainAdmin
	s.sessMu.Unlock()
	for _, cookieName := range []string{"salah_parent", "salah_child"} {
		token := parentToken
		if cookieName == "salah_child" {
			token = childToken
		}
		for _, tc := range []struct{ method, path, body string }{{"PUT", "/api/config", `{}`}, {"POST", "/api/upload", `{}`}, {"GET", "/api/sites", ""}, {"GET", "/api/users", ""}, {"GET", "/api/media", ""}, {"POST", "/api/password", `{}`}} {
			r := httptest.NewRequest(tc.method, "http://localhost:8080"+tc.path, strings.NewReader(tc.body))
			r.AddCookie(&http.Cookie{Name: cookieName, Value: token})
			r.Header.Set("X-Salah-Screen", "1")
			r.Header.Set("Origin", "http://localhost:8080")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != http.StatusUnauthorized {
				t.Errorf("%s cookie %s %s: got %d, want 401", cookieName, tc.method, tc.path, w.Code)
			}
		}
	}
	adminReq := httptest.NewRequest(http.MethodGet, "http://localhost:8080/api/family/me", nil)
	adminReq.AddCookie(&http.Cookie{Name: "salah_session", Value: adminToken})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, adminReq)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("admin cookie read family endpoint: %d", w.Code)
	}
	del := httptest.NewRequest(http.MethodDelete, "http://localhost:8080/api/family/family123", nil)
	del.AddCookie(&http.Cookie{Name: "salah_session", Value: adminToken})
	del.Header.Set("X-Salah-Screen", "1")
	del.Header.Set("Origin", "http://localhost:8080")
	dw := httptest.NewRecorder()
	h.ServeHTTP(dw, del)
	if dw.Code != http.StatusOK {
		t.Fatalf("main admin family delete: %d %s", dw.Code, dw.Body.String())
	}
}

func TestOfflineTrackMutationIsAcceptedOnceAndPINLocks(t *testing.T) {
	s, err := newServer(t.TempDir(), nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(filepath.Join(s.dataDir, "family-accounts.json"), []byte(`{"enabled":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	f := familyRecord{ID: "family456", SiteID: mainSite, Code: "abcd5678", Children: []familyChild{{ID: "child456", Name: "Mina", Salt: "01", Hash: "00", Iter: 1}, {ID: "sibling456", Name: "Noor", Salt: "01", Hash: "00", Iter: 1}}, Logs: map[string]map[string]familyLog{}}
	if err := s.familyStore.Create(f); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	date := now.In(s.familySiteLocation(mainSite)).Format("2006-01-02")
	other := familyRecord{ID: "family789", SiteID: mainSite, Children: []familyChild{{ID: "other789", Name: "Sam"}}, Logs: map[string]map[string]familyLog{date: {"other789|maghrib": {Fard: "on-time"}}}}
	if err := s.familyStore.Create(other); err != nil {
		t.Fatal(err)
	}
	if err := s.familyStore.Save(other); err != nil {
		t.Fatal(err)
	}
	f.Logs = map[string]map[string]familyLog{date: {"sibling456|isha": {Fard: "on-time"}}}
	if err := s.familyStore.Save(f); err != nil {
		t.Fatal(err)
	}
	h := s.handler()
	token := "track-token"
	if err := s.familySessions.SaveSession(familySession{TokenHash: hashSessionToken(token), FamilyID: f.ID, ChildID: "child456", Expires: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	body := `{"date":"` + date + `","prayer":"fajr","value":"on-time","mutationId":"offline-uuid","loggedAt":"` + now.Format(time.RFC3339) + `","prayerEnd":"` + now.Add(time.Hour).Format(time.RFC3339) + `"}`
	for i := 0; i < 2; i++ {
		r := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/track/log", strings.NewReader(body))
		r.AddCookie(&http.Cookie{Name: "salah_child", Value: token})
		r.Header.Set("X-Salah-Screen", "1")
		r.Header.Set("Origin", "http://localhost:8080")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("queued log attempt %d returned %d: %s", i, w.Code, w.Body.String())
		}
	}
	stored, err := s.familyStore.Get(f.ID)
	if err != nil || stored.Logs[date]["child456|fajr"].Fard != "on-time" || len(stored.Logs[date]["child456|fajr"].MutationIDs) != 1 {
		t.Fatalf("offline log did not persist exactly once: %+v, %v", stored, err)
	}
	logsReq := httptest.NewRequest(http.MethodGet, "http://localhost:8080/api/track/logs?family=family789", nil)
	logsReq.AddCookie(&http.Cookie{Name: "salah_child", Value: token})
	logsRec := httptest.NewRecorder()
	h.ServeHTTP(logsRec, logsReq)
	var visible struct {
		Logs map[string]map[string]familyLog `json:"logs"`
	}
	if err := json.Unmarshal(logsRec.Body.Bytes(), &visible); err != nil {
		t.Fatal(err)
	}
	if _, ok := visible.Logs[date]["isha"]; ok {
		t.Fatal("child can read a sibling's log")
	}
	if _, ok := visible.Logs[date]["maghrib"]; ok {
		t.Fatal("child can read another family's log")
	}
	familyReq := httptest.NewRequest(http.MethodGet, "http://localhost:8080/api/family/me", nil)
	familyReq.AddCookie(&http.Cookie{Name: "salah_child", Value: token})
	familyRec := httptest.NewRecorder()
	h.ServeHTTP(familyRec, familyReq)
	if familyRec.Code != http.StatusUnauthorized {
		t.Fatalf("child can read parent family data: %d", familyRec.Code)
	}
	for i := 0; i < 5; i++ {
		r := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/track/login", strings.NewReader(`{"code":"abcd5678","name":"Mina","pin":"999999"}`))
		r.Header.Set("X-Salah-Screen", "1")
		r.Header.Set("Origin", "http://localhost:8080")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if i < 4 && w.Code != http.StatusUnauthorized {
			t.Fatalf("wrong PIN attempt %d returned %d", i+1, w.Code)
		}
	}
	if !s.childPinLocked("family456:child456") {
		t.Fatal("five wrong PINs did not trigger a child lockout")
	}
}

// ---------- screen access, persistent sessions, prayer state and child privacy ----------

func familyRequest(h http.Handler, method, path, body, remote string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "http://localhost:8080"+path, strings.NewReader(body))
	req.Header.Set("X-Salah-Screen", "1")
	req.Header.Set("Origin", "http://localhost:8080")
	if remote != "" {
		req.RemoteAddr = remote
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestFamilyScreenLoopbackLANAndMasjid(t *testing.T) {
	s, err := newServer(t.TempDir(), nil, false)
	if err != nil {
		t.Fatal(err)
	}
	s.setSiteConfig("masjid", []byte(`{"site":{"mode":"masjid"}}`))
	h := s.handler()
	mk := func(id, site string, every bool) {
		f := familyRecord{ID: id, SiteID: site, ShowHome: true, ShowEveryScreen: every, Children: []familyChild{{ID: id + "c", Name: "Ari Example", Colour: "blue"}}, Logs: map[string]map[string]familyLog{}}
		if err := s.familyStore.Create(f); err != nil {
			t.Fatal(err)
		}
	}
	mk("homefamily", mainSite, false)
	mk("masjidfamily", "masjid", true)
	const loopback, lan = "127.0.0.1:5000", "192.168.1.50:5000"
	if got := familyRequest(h, "GET", "/api/family/screen?site=main", "", loopback); got.Code != http.StatusOK {
		t.Fatalf("loopback was refused the summary: %d", got.Code)
	}
	if got := familyRequest(h, "GET", "/api/family/screen?site=main", "", lan); got.Code != http.StatusNoContent {
		t.Fatalf("LAN address got the summary without a key: %d", got.Code)
	}
	req := httptest.NewRequest("GET", "http://localhost:8080/api/family/screen?site=main", nil)
	req.RemoteAddr = loopback
	req.Header.Set("X-Forwarded-For", "192.168.1.50")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("a proxied request counted as the server machine: %d", rec.Code)
	}
	f, _ := s.familyStore.Get("homefamily")
	f.ShowEveryScreen = true
	if err := s.familyStore.Save(f); err != nil {
		t.Fatal(err)
	}
	if got := familyRequest(h, "GET", "/api/family/screen?site=main", "", lan); got.Code != http.StatusOK {
		t.Fatalf("Show on every screen did not serve a LAN address: %d", got.Code)
	}
	for _, remote := range []string{loopback, lan} {
		if got := familyRequest(h, "GET", "/api/family/screen?site=masjid", "", remote); got.Code != http.StatusNotFound {
			t.Fatalf("masjid mode served children to %s: %d", remote, got.Code)
		}
	}
	f.ShowHome = false
	if err := s.familyStore.Save(f); err != nil {
		t.Fatal(err)
	}
	if got := familyRequest(h, "GET", "/api/family/screen?site=main", "", loopback); got.Code != http.StatusNoContent {
		t.Fatalf("summary served while Show children is off: %d", got.Code)
	}
}

func TestChildCookieIsPersistentAndSliding(t *testing.T) {
	s, err := newServer(t.TempDir(), nil, false)
	if err != nil {
		t.Fatal(err)
	}
	salt := randomHex(16)
	hash, err := s.familyPasswordHash("123456", decodeHex(salt), pbkdfIter)
	if err != nil {
		t.Fatal(err)
	}
	f := familyRecord{ID: "persistfamily", SiteID: mainSite, Code: "persist1", Children: []familyChild{{ID: "persistchild", Name: "Mina", Colour: "teal", Salt: salt, Hash: hex.EncodeToString(hash), Iter: pbkdfIter}}, Logs: map[string]map[string]familyLog{}}
	if err := s.familyStore.Create(f); err != nil {
		t.Fatal(err)
	}
	h := s.handler()
	login := familyRequest(h, "POST", "/api/track/login", `{"code":"persist1","name":"Mina","pin":"123456"}`, "")
	if login.Code != http.StatusOK {
		t.Fatalf("login failed: %d %s", login.Code, login.Body.String())
	}
	var cookie *http.Cookie
	for _, c := range login.Result().Cookies() {
		if c.Name == "salah_child" {
			cookie = c
		}
	}
	if cookie == nil || cookie.MaxAge != int(365*24*time.Hour/time.Second) {
		t.Fatalf("child cookie is not persistent for 365 days: %+v", cookie)
	}
	sess, ok := s.familySessions.Session(hashSessionToken(cookie.Value))
	if !ok || time.Until(sess.Expires) < 364*24*time.Hour {
		t.Fatalf("child session does not last 365 days: %+v", sess)
	}
	sess.Expires = time.Now().Add(48 * time.Hour)
	if err := s.familySessions.SaveSession(sess); err != nil {
		t.Fatal(err)
	}
	me := familyRequest(h, "GET", "/api/track/me", "", "", &http.Cookie{Name: "salah_child", Value: cookie.Value})
	if me.Code != http.StatusOK {
		t.Fatalf("signed in child was refused: %d", me.Code)
	}
	renewed, _ := s.familySessions.Session(hashSessionToken(cookie.Value))
	if time.Until(renewed.Expires) < 364*24*time.Hour {
		t.Fatalf("use did not renew the session: %v", renewed.Expires)
	}
	var again *http.Cookie
	for _, c := range me.Result().Cookies() {
		if c.Name == "salah_child" {
			again = c
		}
	}
	if again == nil || again.MaxAge != int(365*24*time.Hour/time.Second) {
		t.Fatalf("use did not renew the cookie: %+v", again)
	}
	// A parent action ends the session.
	if err := s.familySessions.DeleteSessions(f.ID, "persistchild"); err != nil {
		t.Fatal(err)
	}
	if got := familyRequest(h, "GET", "/api/track/me", "", "", &http.Cookie{Name: "salah_child", Value: cookie.Value}); got.Code != http.StatusUnauthorized {
		t.Fatalf("session survived a parent sign out: %d", got.Code)
	}
}

func TestFamilyPrayerStateBeforeDuringAfter(t *testing.T) {
	start := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	end := start.Add(3 * time.Hour)
	for name, tc := range map[string]struct {
		at   time.Time
		want string
	}{
		"one minute before the start": {start.Add(-time.Minute), prayerNotStarted},
		"at the start":                {start, prayerOpen},
		"during":                      {start.Add(time.Hour), prayerOpen},
		"at the end":                  {end, prayerOpen},
		"after the end":               {end.Add(time.Second), prayerEnded},
	} {
		if got := familyPrayerState(tc.at, start, end); got != tc.want {
			t.Errorf("%s: got %s want %s", name, got, tc.want)
		}
	}
	if got := familyPrayerState(time.Now(), time.Time{}, time.Time{}); got != prayerOpen {
		t.Errorf("unknown times must not block logging: %s", got)
	}
	if s, e := parsePrayerWindow("2026-12-20T15:00:00Z", "2026-12-20T12:00:00Z"); !s.IsZero() || !e.IsZero() {
		t.Errorf("an end before the start must be ignored")
	}
}

func TestChildLogsLateOnTimeAndRefusesFuturePrayer(t *testing.T) {
	s, err := newServer(t.TempDir(), nil, false)
	if err != nil {
		t.Fatal(err)
	}
	f := familyRecord{ID: "lateFamily1", SiteID: mainSite, Code: "late1234", Children: []familyChild{{ID: "latechild", Name: "Noor", Colour: "pink"}}, Logs: map[string]map[string]familyLog{}}
	if err := s.familyStore.Create(f); err != nil {
		t.Fatal(err)
	}
	token := "late-token"
	if err := s.familySessions.SaveSession(familySession{TokenHash: hashSessionToken(token), FamilyID: f.ID, ChildID: "latechild", Expires: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	h := s.handler()
	cookie := &http.Cookie{Name: "salah_child", Value: token}
	now := time.Now()
	date := now.In(s.familySiteLocation(mainSite)).Format("2006-01-02")
	send := func(prayer, value, id string, start, end time.Time) *httptest.ResponseRecorder {
		body := fmt.Sprintf(`{"date":%q,"prayer":%q,"value":%q,"mutationId":%q,"loggedAt":%q,"prayerStart":%q,"prayerEnd":%q}`, date, prayer, value, id, now.Format(time.RFC3339), start.Format(time.RFC3339), end.Format(time.RFC3339))
		return familyRequest(h, "POST", "/api/track/log", body, "", cookie)
	}
	if got := send("isha", "on-time", "future", now.Add(time.Hour), now.Add(3*time.Hour)); got.Code != http.StatusBadRequest {
		t.Fatalf("a prayer that has not started was accepted: %d", got.Code)
	}
	if got := send("fajr", "on-time", "during", now.Add(-time.Hour), now.Add(time.Hour)); got.Code != http.StatusOK {
		t.Fatalf("on time during the prayer was refused: %d %s", got.Code, got.Body.String())
	}
	if got := send("zuhr", "on-time", "late", now.Add(-4*time.Hour), now.Add(-time.Hour)); got.Code != http.StatusOK {
		t.Fatalf("late on time was refused: %d %s", got.Code, got.Body.String())
	}
	if got := send("asr", "qaza", "qaza", now.Add(-4*time.Hour), now.Add(-time.Hour)); got.Code != http.StatusOK {
		t.Fatalf("qaza was refused: %d", got.Code)
	}
	stored, _ := s.familyStore.Get(f.ID)
	day := stored.Logs[date]
	if l := day["latechild|fajr"]; l.Fard != "on-time" || l.LoggedLate {
		t.Errorf("on time during the prayer was changed: %+v", l)
	}
	if l := day["latechild|zuhr"]; l.Fard != "on-time" || !l.LoggedLate {
		t.Errorf("late on time must stay on time and be marked logged later: %+v", l)
	}
	if l := day["latechild|asr"]; l.Fard != "qaza" || l.LoggedLate {
		t.Errorf("qaza entry wrong: %+v", l)
	}
	// Witr and the new Nafl counters are accepted; unknown ones are not.
	for _, c := range []struct{ prayer, value string }{{"sunnah-witr", "done"}, {"sunnah-zuhr-after", "done"}, {"nafl-awwabin", "2"}, {"nafl-ishraq", "1"}} {
		body := fmt.Sprintf(`{"date":%q,"prayer":%q,"value":%q,"mutationId":"m-%s","loggedAt":%q}`, date, c.prayer, c.value, c.prayer, now.Format(time.RFC3339))
		if got := familyRequest(h, "POST", "/api/track/log", body, "", cookie); got.Code != http.StatusOK {
			t.Errorf("%s was refused: %d", c.prayer, got.Code)
		}
	}
	if got := familyRequest(h, "POST", "/api/track/log", fmt.Sprintf(`{"date":%q,"prayer":"nafl-bogus","value":"1","mutationId":"x","loggedAt":%q}`, date, now.Format(time.RFC3339)), "", cookie); got.Code != http.StatusBadRequest {
		t.Errorf("unknown nafl key accepted: %d", got.Code)
	}
}

func avatarUpload(t *testing.T, h http.Handler, cookie *http.Cookie, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, _ := mw.CreateFormFile("file", "me.png")
	part.Write(data)
	mw.Close()
	req := httptest.NewRequest("POST", "http://localhost:8080/api/track/avatar", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-Salah-Screen", "1")
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestChildCannotReachAnotherChildsDataOrPicture(t *testing.T) {
	s, err := newServer(t.TempDir(), nil, false)
	if err != nil {
		t.Fatal(err)
	}
	date := time.Now().In(s.familySiteLocation(mainSite)).Format("2006-01-02")
	f := familyRecord{ID: "privfamily1", SiteID: mainSite, Code: "priv1234", ShowHome: true, ShowPhotos: true,
		Children: []familyChild{{ID: "childa", Name: "Aya", Colour: "blue"}, {ID: "childb", Name: "Bilal", Colour: "green"}},
		Logs:     map[string]map[string]familyLog{date: {"childa|fajr": {Fard: "on-time"}, "childb|zuhr": {Fard: "qaza"}}}}
	other := familyRecord{ID: "privfamily2", SiteID: mainSite, Code: "priv5678", Children: []familyChild{{ID: "childc", Name: "Cara", Colour: "red"}}, Logs: map[string]map[string]familyLog{}}
	for _, rec := range []familyRecord{f, other} {
		if err := s.familyStore.Create(rec); err != nil {
			t.Fatal(err)
		}
		if err := s.familyStore.Save(rec); err != nil {
			t.Fatal(err)
		}
	}
	cookies := map[string]*http.Cookie{}
	for _, c := range []struct{ fam, child, token string }{{"privfamily1", "childa", "tok-a"}, {"privfamily1", "childb", "tok-b"}, {"privfamily2", "childc", "tok-c"}} {
		if err := s.familySessions.SaveSession(familySession{TokenHash: hashSessionToken(c.token), FamilyID: c.fam, ChildID: c.child, Expires: time.Now().Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
		cookies[c.child] = &http.Cookie{Name: "salah_child", Value: c.token}
	}
	h := s.handler()
	if got := avatarUpload(t, h, cookies["childa"], makePNG(t, 64, 64)); got.Code != http.StatusOK {
		t.Fatalf("picture upload failed: %d %s", got.Code, got.Body.String())
	}
	if got := avatarUpload(t, h, cookies["childa"], []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)); got.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("an SVG picture was accepted: %d", got.Code)
	}
	if got := avatarUpload(t, h, cookies["childa"], makeFakePNGHeader(10000, 10000)); got.Code != http.StatusBadRequest {
		t.Fatalf("an oversized picture was accepted: %d", got.Code)
	}
	own := familyRequest(h, "GET", "/api/track/avatar", "", "", cookies["childa"])
	if own.Code != http.StatusOK || own.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("child could not read own picture: %d %s", own.Code, own.Header().Get("Content-Type"))
	}
	// There is no way to name another child: the id in the query is ignored.
	for _, name := range []string{"childb", "childc"} {
		if got := familyRequest(h, "GET", "/api/track/avatar?child=childa&family=privfamily1", "", "", cookies[name]); got.Code != http.StatusNotFound {
			t.Fatalf("%s reached another child's picture: %d", name, got.Code)
		}
	}
	if got := familyRequest(h, "GET", "/api/track/avatar", "", ""); got.Code != http.StatusUnauthorized {
		t.Fatalf("picture served without signing in: %d", got.Code)
	}
	if got := familyRequest(h, "GET", "/api/admin/family/children/childa/avatar?site=main", "", "", cookies["childa"]); got.Code != http.StatusUnauthorized {
		t.Fatalf("child cookie reached the parent picture route: %d", got.Code)
	}
	logs := familyRequest(h, "GET", "/api/track/logs?child=childa", "", "", cookies["childb"])
	var seen struct {
		Logs map[string]map[string]familyLog `json:"logs"`
	}
	if err := json.Unmarshal(logs.Body.Bytes(), &seen); err != nil {
		t.Fatal(err)
	}
	if _, ok := seen.Logs[date]["fajr"]; ok {
		t.Fatal("child B can read child A's log")
	}
	if _, ok := seen.Logs[date]["zuhr"]; !ok {
		t.Fatal("child B cannot read their own log")
	}
	prof := familyRequest(h, "PUT", "/api/track/profile", `{"displayName":"Bilal B","age":9,"birthdate":"2017-03-04"}`, "", cookies["childb"])
	if prof.Code != http.StatusOK {
		t.Fatalf("profile save failed: %d %s", prof.Code, prof.Body.String())
	}
	stored, _ := s.familyStore.Get("privfamily1")
	if stored.Children[0].DisplayName != "" || stored.Children[1].DisplayName != "Bilal B" || stored.Children[1].Age != 9 {
		t.Fatalf("profile went to the wrong child: %+v", stored.Children)
	}
	if got := familyRequest(h, "PUT", "/api/track/profile", `{"age":500}`, "", cookies["childb"]); got.Code != http.StatusBadRequest {
		t.Fatalf("bad age accepted: %d", got.Code)
	}
	// The home screen only gets the picture when the parent allows it.
	screen := familyRequest(h, "GET", "/api/family/screen?site=main", "", "127.0.0.1:1")
	if screen.Code != http.StatusOK || !strings.Contains(screen.Body.String(), `"photo"`) {
		t.Fatalf("screen summary missing the allowed photo: %d %s", screen.Code, screen.Body.String())
	}
	if got := familyRequest(h, "GET", "/api/family/screen/photo?site=main&i=0", "", "127.0.0.1:1"); got.Code != http.StatusOK {
		t.Fatalf("screen photo refused: %d", got.Code)
	}
	if got := familyRequest(h, "GET", "/api/family/screen/photo?site=main&i=0", "", "192.168.1.9:1"); got.Code != http.StatusNoContent {
		t.Fatalf("screen photo served to a LAN address: %d", got.Code)
	}
	stored.ShowPhotos = false
	if err := s.familyStore.Save(stored); err != nil {
		t.Fatal(err)
	}
	if got := familyRequest(h, "GET", "/api/family/screen/photo?site=main&i=0", "", "127.0.0.1:1"); got.Code != http.StatusNotFound {
		t.Fatalf("screen photo served while pictures are off: %d", got.Code)
	}
}

func TestFamilySecondaryHomeSiteAndCrossCookieMasjidIsolation(t *testing.T) {
	s, err := newServer(t.TempDir(), nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(filepath.Join(s.dataDir, "family-accounts.json"), []byte(`{"enabled":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	// Main site is a masjid; secondary site home2 is a home site.
	s.setSiteConfig(mainSite, []byte(`{"site":{"mode":"masjid"}}`))
	s.setSiteConfig("home2", []byte(`{"site":{"mode":"home"},"location":{"tz":"Pacific/Auckland"}}`))
	s.setSiteConfig("site3", []byte(`{"site":{"mode":"home"}}`))

	salt := randomHex(16)
	pinHash, err := s.familyPasswordHash("123456", decodeHex(salt), pbkdfIter)
	if err != nil {
		t.Fatal(err)
	}
	famHome := familyRecord{
		ID:       "famhome2",
		SiteID:   "home2",
		Code:     "home2cod",
		Children: []familyChild{{ID: "kidhome2", Name: "Aisha", Colour: "purple", Salt: salt, Hash: hex.EncodeToString(pinHash), Iter: pbkdfIter}},
		Logs:     map[string]map[string]familyLog{},
	}
	famSite3 := familyRecord{
		ID:       "famsite3",
		SiteID:   "site3",
		Code:     "site3cod",
		Children: []familyChild{{ID: "kidsite3", Name: "Yusuf", Colour: "teal", Salt: salt, Hash: hex.EncodeToString(pinHash), Iter: pbkdfIter}},
		Logs:     map[string]map[string]familyLog{},
	}
	for _, rec := range []familyRecord{famHome, famSite3} {
		if err := s.familyStore.Create(rec); err != nil {
			t.Fatal(err)
		}
	}

	h := s.handler()
	// Child login to home2 without ?site= query parameter must succeed even when main is masjid.
	login := familyRequest(h, "POST", "/api/track/login", `{"code":"home2cod","name":"Aisha","pin":"123456","site":"home2"}`, "")
	if login.Code != http.StatusOK {
		t.Fatalf("child login on secondary home site failed when main is masjid: %d %s", login.Code, login.Body.String())
	}
	var homeChildCookie *http.Cookie
	for _, c := range login.Result().Cookies() {
		if c.Name == "salah_child" {
			homeChildCookie = c
		}
	}
	if homeChildCookie == nil {
		t.Fatal("expected salah_child cookie")
	}
	if me := familyRequest(h, "GET", "/api/track/me", "", "", homeChildCookie); me.Code != http.StatusOK {
		t.Fatalf("child session on home2 failed: %d %s", me.Code, me.Body.String())
	}

	// Issue parent session on home2 and child/parent sessions on site3, then switch site3 to masjid mode.
	parentHomeTok, childMasjidTok, parentMasjidTok := "parent-home2-tok", "child-site3-tok", "parent-site3-tok"
	for _, sess := range []familySession{
		{TokenHash: hashSessionToken(parentHomeTok), FamilyID: famHome.ID, Expires: time.Now().Add(time.Hour)},
		{TokenHash: hashSessionToken(childMasjidTok), FamilyID: famSite3.ID, ChildID: "kidsite3", Expires: time.Now().Add(time.Hour)},
		{TokenHash: hashSessionToken(parentMasjidTok), FamilyID: famSite3.ID, Expires: time.Now().Add(time.Hour)},
	} {
		if err := s.familySessions.SaveSession(sess); err != nil {
			t.Fatal(err)
		}
	}
	s.setSiteConfig("site3", []byte(`{"site":{"mode":"masjid"}}`))

	parentHomeCookie := &http.Cookie{Name: "salah_parent", Value: parentHomeTok}
	childMasjidCookie := &http.Cookie{Name: "salah_child", Value: childMasjidTok}
	parentMasjidCookie := &http.Cookie{Name: "salah_parent", Value: parentMasjidTok}

	// Holding a valid parent cookie for home2 must NOT allow a child cookie for masjid site3 to read or write data.
	for _, path := range []string{"/api/track/me", "/api/track/logs"} {
		if got := familyRequest(h, "GET", path, "", "", parentHomeCookie, childMasjidCookie); got.Code != http.StatusNotFound {
			t.Fatalf("cross-cookie masjid child leak on %s: got %d, want 404", path, got.Code)
		}
	}
	// Holding a valid child cookie for home2 must NOT allow a parent cookie for masjid site3 to read data.
	if got := familyRequest(h, "GET", "/api/family/me", "", "", homeChildCookie, parentMasjidCookie); got.Code != http.StatusNotFound {
		t.Fatalf("cross-cookie masjid parent leak on /api/family/me: got %d, want 404", got.Code)
	}
	// Conversely, a stale masjid parent cookie must not block a valid child session on home2.
	if got := familyRequest(h, "GET", "/api/track/me", "", "", parentMasjidCookie, homeChildCookie); got.Code != http.StatusOK {
		t.Fatalf("stale masjid parent cookie blocked valid home2 child session: %d", got.Code)
	}
}

func TestFamilyStreakIgnoresUnfinishedDay(t *testing.T) {
	logs := map[string]map[string]familyLog{}
	full := func(date string) {
		logs[date] = map[string]familyLog{}
		for _, p := range familyFardPrayers {
			logs[date]["c1|"+p] = familyLog{Fard: "on-time"}
		}
	}
	full("2026-12-22")
	full("2026-12-23")
	logs["2026-12-24"] = map[string]familyLog{"c1|fajr": {Fard: "on-time"}}
	if got := familyStreak(logs, "c1", "2026-12-24"); got != 2 {
		t.Fatalf("streak during an unfinished day = %d, want 2", got)
	}
	full("2026-12-24")
	if got := familyStreak(logs, "c1", "2026-12-24"); got != 3 {
		t.Fatalf("streak after a full day = %d, want 3", got)
	}
	logs["2026-12-23"]["c1|asr"] = familyLog{Fard: "qaza"}
	if got := familyStreak(logs, "c1", "2026-12-24"); got != 1 {
		t.Fatalf("streak after a qaza yesterday = %d, want 1", got)
	}
}
