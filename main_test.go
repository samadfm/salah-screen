package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestHostGuardDNSRebinding(t *testing.T) {
	s, err := newServer(t.TempDir(), parseHostList("prayer.masjid.org"), false)
	if err != nil {
		t.Fatal(err)
	}
	h := s.handler()

	allowed := []string{
		"localhost:8080",
		"127.0.0.1:8080",
		"192.168.1.60:8080",
		"[::1]:8080",
		"[fe80::1]:8080",
		"raspberrypi:8080",
		"salah.local:8080",
		"salah.lan:8080",
		"salah.home.arpa:8080",
		"prayer.masjid.org:8080",
	}
	for _, host := range allowed {
		req := httptest.NewRequest(http.MethodGet, "http://"+host+"/api/config", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected host %s to be allowed (200), got %d", host, rec.Code)
		}
	}

	blocked := []string{
		"evil.attacker.example:8080",
		"rebind.network:8080",
		"evil.com.:8080",
		"attacker.:8080",
	}
	for _, host := range blocked {
		req := httptest.NewRequest(http.MethodPost, "http://"+host+"/api/login", strings.NewReader(`{"password":"testpassword"}`))
		req.Host = host
		req.Header.Set("Origin", "http://"+host)
		req.Header.Set("X-Salah-Screen", "1")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected DNS rebinding host %s to be blocked (403), got %d", host, rec.Code)
		}
	}
}

func TestSetupGlobalLockoutAndJanitorPersistence(t *testing.T) {
	s, err := newServer(t.TempDir(), nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.setupCode) != 12 {
		t.Fatalf("expected 12 digit setup code, got %q", s.setupCode)
	}
	h := s.handler()

	// 4 failed attempts across 4 distinct IPv4 addresses, followed by a 10 minute janitor sweep
	ips := []string{"192.168.1.10:1111", "192.168.1.11:1111", "192.168.1.12:1111", "192.168.1.13:1111", "192.168.1.14:1111"}
	for i, addr := range ips {
		if i == 4 {
			s.sweep(time.Now().Add(10 * time.Minute))
		}
		req := httptest.NewRequest(http.MethodPost, "http://192.168.1.1:8080/api/setup",
			strings.NewReader(`{"setupCode":"000000000000","newPassword":"correcthorsebatterystaple"}`))
		req.RemoteAddr = addr
		req.Header.Set("X-Salah-Screen", "1")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("attempt %d: expected 403, got %d", i+1, rec.Code)
		}
	}

	// 6th attempt from a brand new IP must be blocked by global setup lockout (429)
	req := httptest.NewRequest(http.MethodPost, "http://192.168.1.1:8080/api/setup",
		strings.NewReader(`{"setupCode":"`+s.setupCode+`","newPassword":"correcthorsebatterystaple"}`))
	req.RemoteAddr = "192.168.1.99:2222"
	req.Header.Set("X-Salah-Screen", "1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected global setup lockout 429, got %d", rec.Code)
	}

	// Verify IPv6 /64 normalization shares 1 bucket
	r1 := httptest.NewRequest(http.MethodGet, "/", nil)
	r1.RemoteAddr = "[2001:db8:abcd:1234::1]:54321"
	r2 := httptest.NewRequest(http.MethodGet, "/", nil)
	r2.RemoteAddr = "[2001:db8:abcd:1234:ffff:1111:2222:3333]:12345"
	if clientIP(r1) != clientIP(r2) {
		t.Fatalf("expected matching /64 bucket, got %s vs %s", clientIP(r1), clientIP(r2))
	}
}

func TestAuthConfigPasswordLockoutAndRoutes(t *testing.T) {
	dir := t.TempDir()
	s, err := newServer(dir, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	h := s.handler()

	// Exact root redirects, unknown paths 404
	rRoot := httptest.NewRequest(http.MethodGet, "http://localhost:8080/", nil)
	wRoot := httptest.NewRecorder()
	h.ServeHTTP(wRoot, rRoot)
	if wRoot.Code != http.StatusFound {
		t.Fatalf("expected 302 on /, got %d", wRoot.Code)
	}
	rMissing := httptest.NewRequest(http.MethodGet, "http://localhost:8080/does-not-exist", nil)
	wMissing := httptest.NewRecorder()
	h.ServeHTTP(wMissing, rMissing)
	if wMissing.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on unknown route, got %d", wMissing.Code)
	}

	// Setup with spaces in code and spoofed X-Forwarded-Proto from non-loopback LAN client
	spacedCode := s.setupCode[:4] + " " + s.setupCode[4:8] + " " + s.setupCode[8:]
	reqSetup := httptest.NewRequest(http.MethodPost, "http://192.168.1.50:8080/api/setup",
		strings.NewReader(`{"setupCode":"`+spacedCode+`","newPassword":"initialPassword123"}`))
	reqSetup.RemoteAddr = "192.168.1.77:51000"
	reqSetup.Header.Set("X-Salah-Screen", "1")
	reqSetup.Header.Set("Origin", "http://192.168.1.50:8080")
	reqSetup.Header.Set("X-Forwarded-Proto", "https")
	recSetup := httptest.NewRecorder()
	h.ServeHTTP(recSetup, reqSetup)
	if recSetup.Code != http.StatusOK {
		t.Fatalf("setup failed: %d %s", recSetup.Code, recSetup.Body.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "setup-code.txt")); !os.IsNotExist(err) {
		t.Fatal("expected setup-code.txt to be removed after setup")
	}
	cookies := recSetup.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].Secure {
		t.Fatalf("unexpected cookie attributes: %+v", cookies)
	}
	sessCookie := cookies[0]

	// Config validation rejects invalid types and coordinates
	badConfigs := []string{
		`{"slides":"not-an-array"}`,
		`{"location":{"lat":999,"lon":0}}`,
		`{"iqamah":{"jumuah":"13:15"}}`,
	}
	for _, body := range badConfigs {
		req := httptest.NewRequest(http.MethodPut, "http://192.168.1.50:8080/api/config", strings.NewReader(body))
		req.Header.Set("X-Salah-Screen", "1")
		req.AddCookie(sessCookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for bad config %s, got %d", body, rec.Code)
		}
	}

	// Password change endpoint enforces per-IP lockout after 5 wrong attempts
	for i := 0; i < 5; i++ {
		req := httptest.NewRequest(http.MethodPost, "http://192.168.1.50:8080/api/password",
			strings.NewReader(`{"password":"wrong","newPassword":"updatedPassword456"}`))
		req.RemoteAddr = "192.168.1.88:40000"
		req.Header.Set("X-Salah-Screen", "1")
		req.AddCookie(sessCookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 on wrong current password, got %d", rec.Code)
		}
	}
	reqLocked := httptest.NewRequest(http.MethodPost, "http://192.168.1.50:8080/api/password",
		strings.NewReader(`{"password":"initialPassword123","newPassword":"updatedPassword456"}`))
	reqLocked.RemoteAddr = "192.168.1.88:40000"
	reqLocked.Header.Set("X-Salah-Screen", "1")
	reqLocked.AddCookie(sessCookie)
	recLocked := httptest.NewRecorder()
	h.ServeHTTP(recLocked, reqLocked)
	if recLocked.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 lockout on /api/password, got %d", recLocked.Code)
	}
}

func TestHashBusyTimeout(t *testing.T) {
	dir := t.TempDir()
	s, err := newServer(dir, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.savePassword("validPassword123"); err != nil {
		t.Fatal(err)
	}
	s.hashTimeout = 25 * time.Millisecond

	// Occupy both hash slots to simulate saturated Raspberry Pi CPU
	s.hashSlots <- struct{}{}
	s.hashSlots <- struct{}{}
	defer func() {
		<-s.hashSlots
		<-s.hashSlots
	}()

	req := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/login",
		strings.NewReader(`{"password":"validPassword123"}`))
	req.RemoteAddr = "192.168.1.44:12345"
	req.Header.Set("X-Salah-Screen", "1")
	rec := httptest.NewRecorder()
	s.handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when hashSlots are saturated, got %d", rec.Code)
	}
	if s.fails["192.168.1.44"] != nil {
		t.Fatal("busy timeout should not record a failed password attempt")
	}
}

func makePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.NRGBA{R: 11, G: 122, B: 90, A: 255})
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeFakePNGHeader(w, h uint32) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	buf.Write([]byte{0, 0, 0, 13, 'I', 'H', 'D', 'R'})
	var dims [8]byte
	binary.BigEndian.PutUint32(dims[0:4], w)
	binary.BigEndian.PutUint32(dims[4:8], h)
	buf.Write(dims[:])
	buf.Write([]byte{8, 6, 0, 0, 0, 0, 0, 0, 0})
	return buf.Bytes()
}

func makeWebPVP8X(w, h int) []byte {
	b := make([]byte, 30)
	copy(b[0:4], "RIFF")
	binary.LittleEndian.PutUint32(b[4:8], 22)
	copy(b[8:12], "WEBP")
	copy(b[12:16], "VP8X")
	binary.LittleEndian.PutUint32(b[16:20], 10)
	wm, hm := w-1, h-1
	b[24], b[25], b[26] = byte(wm), byte(wm>>8), byte(wm>>16)
	b[27], b[28], b[29] = byte(hm), byte(hm>>8), byte(hm>>16)
	return b
}

func uploadMultipart(t *testing.T, h http.Handler, cookie *http.Cookie, filename string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	fw.Write(content)
	mw.Close()
	req := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/upload", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-Salah-Screen", "1")
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestUploadsWebPDimensionsAndOrphanPruning(t *testing.T) {
	if w, h, err := webpDimensions(makeWebPVP8X(1920, 1080)); err != nil || w != 1920 || h != 1080 {
		t.Fatalf("webpDimensions 1920x1080 failed: %d x %d, err=%v", w, h, err)
	}

	dir := t.TempDir()
	s, err := newServer(dir, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	h := s.handler()

	// Claim admin session
	reqSetup := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/setup",
		strings.NewReader(`{"setupCode":"`+s.setupCode+`","newPassword":"adminPassword123"}`))
	reqSetup.Header.Set("X-Salah-Screen", "1")
	recSetup := httptest.NewRecorder()
	h.ServeHTTP(recSetup, reqSetup)
	cookie := recSetup.Result().Cookies()[0]

	// Valid PNG succeeds
	recOK := uploadMultipart(t, h, cookie, "logo.png", makePNG(t, 64, 64))
	if recOK.Code != http.StatusOK {
		t.Fatalf("expected valid PNG upload 200, got %d: %s", recOK.Code, recOK.Body.String())
	}
	var upResp struct {
		URL string `json:"url"`
	}
	json.Unmarshal(recOK.Body.Bytes(), &upResp)

	// SVG disguised as PNG rejected (415)
	recSVG := uploadMultipart(t, h, cookie, "xss.png", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`))
	if recSVG.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected SVG upload 415, got %d", recSVG.Code)
	}

	// Oversized PNG header bomb (10000x10000) rejected (400)
	recBomb := uploadMultipart(t, h, cookie, "bomb.png", makeFakePNGHeader(10000, 10000))
	if recBomb.Code != http.StatusBadRequest {
		t.Fatalf("expected pixel bomb PNG 400, got %d", recBomb.Code)
	}

	// Oversized WEBP VP8X bomb (8000x8000) rejected (400)
	recWebPBomb := uploadMultipart(t, h, cookie, "bomb.webp", makeWebPVP8X(8000, 8000))
	if recWebPBomb.Code != http.StatusBadRequest {
		t.Fatalf("expected pixel bomb WEBP 400, got %d", recWebPBomb.Code)
	}

	// Orphan media pruning removes unreferenced old files while preserving referenced ones
	orphan := filepath.Join(s.mediaDir(), "0123456789abcdef01234567.png")
	os.WriteFile(orphan, makePNG(t, 8, 8), 0o640)
	old := time.Now().Add(-2 * time.Hour)
	os.Chtimes(orphan, old, old)
	keepFile := filepath.Join(s.mediaDir(), strings.TrimPrefix(upResp.URL, "/media/"))
	os.Chtimes(keepFile, old, old)
	s.setConfig([]byte(`{"site":{"logo":"` + upResp.URL + `"}}`))
	s.pruneOrphanMedia(time.Hour)
	if _, err := os.Stat(orphan); !os.IsNotExist(err) {
		t.Fatal("expected unreferenced old media file to be pruned")
	}
	if _, err := os.Stat(keepFile); err != nil {
		t.Fatal("expected referenced media file to be kept")
	}
}

func TestResetPasswordCLI(t *testing.T) {
	empty := filepath.Join(t.TempDir(), "nonexistent")
	if err := resetPassword(empty); err == nil {
		t.Fatal("expected error when auth.json does not exist")
	}
	if _, err := os.Stat(empty); !os.IsNotExist(err) {
		t.Fatal("resetPassword must not create data folders on failure")
	}

	dir := t.TempDir()
	auth := filepath.Join(dir, "auth.json")
	os.WriteFile(auth, []byte(`{}`), 0o600)
	if err := resetPassword(dir); err != nil {
		t.Fatalf("expected resetPassword to succeed, got %v", err)
	}
	if _, err := os.Stat(auth); !os.IsNotExist(err) {
		t.Fatal("expected auth.json to be deleted")
	}
}

func TestAudioUploads(t *testing.T) {
	s, err := newServer(t.TempDir(), nil, false)
	if err != nil {
		t.Fatal(err)
	}
	h := s.handler()
	req := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/setup",
		strings.NewReader(`{"setupCode":"`+s.setupCode+`","newPassword":"adminPassword123"}`))
	req.Header.Set("X-Salah-Screen", "1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	cookie := rec.Result().Cookies()[0]

	cases := []struct {
		name string
		data []byte
		want int
		ext  string
	}{
		{"id3.mp3", append([]byte("ID3\x04\x00\x00\x00\x00\x00\x00"), make([]byte, 600)...), http.StatusOK, ".mp3"},
		{"raw.mp3", append([]byte{0xFF, 0xFB, 0x90, 0x64}, make([]byte, 600)...), http.StatusOK, ".mp3"},
		{"a.ogg", append([]byte("OggS\x00\x02"), make([]byte, 600)...), http.StatusOK, ".ogg"},
		{"evil.mp3", []byte("<html><script>alert(1)</script></html>"), http.StatusUnsupportedMediaType, ""},
	}
	for _, c := range cases {
		r := uploadMultipart(t, h, cookie, c.name, c.data)
		if r.Code != c.want {
			t.Fatalf("%s: want %d got %d: %s", c.name, c.want, r.Code, r.Body.String())
		}
		if c.want == http.StatusOK && !strings.Contains(r.Body.String(), c.ext) {
			t.Fatalf("%s: unexpected url %s", c.name, r.Body.String())
		}
	}
}

func TestMultiSitePermissions(t *testing.T) {
	s, err := newServer(t.TempDir(), nil, false)
	if err != nil {
		t.Fatal(err)
	}
	h := s.handler()
	do := func(method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://localhost:8080"+path, strings.NewReader(body))
		req.Header.Set("X-Salah-Screen", "1")
		if c != nil {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	main := do("POST", "/api/setup", `{"setupCode":"`+s.setupCode+`","newPassword":"adminPassword123"}`, nil).Result().Cookies()[0]
	rec := do("POST", "/api/sites", `{"name":"Masjid Al Noor"}`, main)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"masjid-al-noor"`) {
		t.Fatalf("create site: %d %s", rec.Code, rec.Body.String())
	}
	if r := do("POST", "/api/users", `{"name":"noor","password":"noorPassword1","sites":{"masjid-al-noor":"edit","main":"view","ghost":"edit"}}`, main); r.Code != 200 {
		t.Fatalf("create user: %d %s", r.Code, r.Body.String())
	}
	if r := do("POST", "/api/users", `{"name":"admin","password":"noorPassword1"}`, main); r.Code != 400 {
		t.Fatalf("admin name must be reserved, got %d", r.Code)
	}
	if r := do("POST", "/api/login", `{"username":"noor","password":"wrong-password"}`, nil); r.Code != 401 {
		t.Fatalf("wrong password: %d", r.Code)
	}
	lr := do("POST", "/api/login", `{"username":"Noor","password":"noorPassword1"}`, nil)
	if lr.Code != 200 {
		t.Fatalf("user login: %d %s", lr.Code, lr.Body.String())
	}
	user := lr.Result().Cookies()[0]
	me := do("GET", "/api/me", "", user).Body.String()
	if !strings.Contains(me, `"main":false`) || !strings.Contains(me, `"perm":"view"`) || strings.Contains(me, "ghost") {
		t.Fatalf("me: %s", me)
	}
	if r := do("PUT", "/api/config?site=main", `{}`, user); r.Code != 403 {
		t.Fatalf("view only user changed main: %d", r.Code)
	}
	if r := do("PUT", "/api/config?site=masjid-al-noor", `{"site":{"name":"Al Noor"}}`, user); r.Code != 200 {
		t.Fatalf("editor save: %d %s", r.Code, r.Body.String())
	}
	if r := do("GET", "/api/config?site=masjid-al-noor", "", nil); !strings.Contains(r.Body.String(), "Al Noor") {
		t.Fatalf("public site config: %s", r.Body.String())
	}
	if r := do("GET", "/api/config?site=nope", "", nil); r.Code != 404 {
		t.Fatalf("unknown site: %d", r.Code)
	}
	for _, p := range []string{"/api/sites", "/api/users"} {
		if r := do("POST", p, `{"name":"x-site","password":"abcdefghijk"}`, user); r.Code != 403 {
			t.Fatalf("site admin reached %s: %d", p, r.Code)
		}
	}
	if r := do("DELETE", "/api/sites/main", "", main); r.Code != 400 {
		t.Fatalf("main site deleted: %d", r.Code)
	}
	if r := do("DELETE", "/api/users/noor", "", main); r.Code != 200 {
		t.Fatalf("delete user: %d", r.Code)
	}
	if r := do("GET", "/api/me", "", user); r.Code != 401 {
		t.Fatalf("deleted user still logged in: %d", r.Code)
	}
	// reload from disk keeps sites
	s2, err := newServer(s.dataDir, nil, false)
	if err != nil || !s2.siteExists("masjid-al-noor") {
		t.Fatalf("site not persisted: %v", err)
	}
}

func TestIsSecureRequestTrustsProxyOnlyWhenEnabled(t *testing.T) {
	sNoProxy, err := newServer(t.TempDir(), nil, false)
	if err != nil {
		t.Fatal(err)
	}
	sTrustProxy, err := newServer(t.TempDir(), nil, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, remote := range []string{"127.0.0.1:51000", "[::1]:51000", "192.168.1.77:51000"} {
		req := httptest.NewRequest(http.MethodGet, "http://localhost:8080/", nil)
		req.RemoteAddr = remote
		req.Header.Set("X-Forwarded-Proto", "https")
		if sNoProxy.isSecureRequest(req) {
			t.Fatalf("expected isSecureRequest false for %s when trustProxy=false", remote)
		}
		if !sTrustProxy.isSecureRequest(req) {
			t.Fatalf("expected isSecureRequest true for %s when trustProxy=true", remote)
		}
	}
}

func TestListUsersWhileDeletingSites(t *testing.T) {
	s, err := newServer(t.TempDir(), nil, false)
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	for i := 0; i < 50; i++ {
		id := "site-" + strconv.Itoa(i)
		s.sites[id] = &siteData{cfg: []byte("{}")}
		s.siteList = append(s.siteList, siteInfo{ID: id, Name: id})
	}
	sites := map[string]string{}
	for i := 0; i < 50; i++ {
		sites["site-"+strconv.Itoa(i)] = permEdit
	}
	s.users["alnoor"] = &userInfo{Name: "alnoor", Sites: sites}
	s.mu.Unlock()
	done := make(chan struct{})
	go func() {
		for i := 0; i < 50; i++ {
			req := httptest.NewRequest("DELETE", "/api/sites/site-"+strconv.Itoa(i), nil)
			req.SetPathValue("id", "site-"+strconv.Itoa(i))
			s.handleDeleteSite(httptest.NewRecorder(), req)
		}
		close(done)
	}()
	for {
		select {
		case <-done:
			return
		default:
			s.handleListUsers(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/users", nil))
		}
	}
}
