// SPDX-License-Identifier: AGPL-3.0-or-later
package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

var errFamilyNotFound = errors.New("family not found")

type FamilyStore interface {
	Get(string) (familyRecord, error)
	Create(familyRecord) error
	Save(familyRecord) error
	Delete(string) error
	FindByEmail(string) (familyRecord, error)
	FindChild(string, string) (familyRecord, familyChild, bool)
	List() ([]familyRecord, error)
	SignupEnabled() bool
	SetSignupEnabled(bool) error
	SaveAvatar(familyID, childID string, data []byte) error
	LoadAvatar(familyID, childID string) ([]byte, error)
	DeleteAvatar(familyID, childID string) error
}

// FamilySessionStore isolates family authentication sessions for a hosted store.
type FamilySessionStore interface {
	Session(string) (familySession, bool)
	SaveSession(familySession) error
	DeleteSessions(string, string) error
	DeleteParentSessions(string) error
	DeleteSession(string) error
}

// PasswordResetSender emails a single-use reset URL in a hosted deployment.
type PasswordResetSender interface {
	SendPasswordReset(email, resetURL string) error
}
type NoopPasswordResetSender struct{}

func (NoopPasswordResetSender) SendPasswordReset(string, string) error { return nil }

type familyRecord struct {
	ID                 string                          `json:"id"`
	SiteID             string                          `json:"siteId"`
	Code               string                          `json:"code"`
	Email              string                          `json:"email"`
	Salt               string                          `json:"salt"`
	Hash               string                          `json:"hash"`
	Iter               int                             `json:"iter"`
	LastActivity       time.Time                       `json:"lastActivity,omitempty"`
	MustChangePassword bool                            `json:"mustChangePassword,omitempty"`
	ShowScore          bool                            `json:"showScore"`
	ShowHome           bool                            `json:"showHome"`
	ShowEveryScreen    bool                            `json:"showEveryScreen,omitempty"`
	ShowPhotos         bool                            `json:"showPhotos,omitempty"`
	ScreenKeyHash      string                          `json:"screenKeyHash,omitempty"`
	Weights            familyWeights                   `json:"weights"`
	Children           []familyChild                   `json:"children"`
	Logs               map[string]map[string]familyLog `json:"logs,omitempty"`
}
type familyChild struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Colour string `json:"colour"`
	Salt   string `json:"salt"`
	Hash   string `json:"hash"`
	Iter   int    `json:"iter"`
	// Optional profile. DisplayName, Age and Birthdate are only shown to the family.
	DisplayName string `json:"displayName,omitempty"`
	Age         int    `json:"age,omitempty"`
	Birthdate   string `json:"birthdate,omitempty"`
	// Avatar is a version tag for the stored picture, empty when there is none.
	Avatar string `json:"avatar,omitempty"`
}
type familyLog struct {
	Fard        string    `json:"fard,omitempty"`
	Sunnah      bool      `json:"sunnah,omitempty"`
	Nafl        int       `json:"nafl,omitempty"`
	MutationID  string    `json:"mutationId,omitempty"`
	MutationIDs []string  `json:"mutationIds,omitempty"`
	LoggedAt    time.Time `json:"loggedAt,omitempty"`
	// LoggedLate marks an On time entry that was recorded after the prayer time ended.
	LoggedLate bool `json:"loggedLate,omitempty"`
}
type familySession struct {
	TokenHash string    `json:"tokenHash"`
	FamilyID  string    `json:"familyId"`
	ChildID   string    `json:"childId,omitempty"`
	Expires   time.Time `json:"expires"`
}
type jsonFamilyStore struct {
	root    string
	dataDir string
	mu      sync.Mutex
	locks   map[string]*sync.Mutex
}

func NewJSONFamilyStore(dataDir string) FamilyStore {
	return &jsonFamilyStore{root: filepath.Join(dataDir, "families"), dataDir: dataDir, locks: map[string]*sync.Mutex{}}
}
func (s *jsonFamilyStore) SignupEnabled() bool {
	b, e := os.ReadFile(filepath.Join(s.dataDir, "family-signup.json"))
	if e != nil {
		return false
	}
	var v struct {
		Enabled bool `json:"enabled"`
	}
	return json.Unmarshal(b, &v) == nil && v.Enabled
}
func (s *jsonFamilyStore) SetSignupEnabled(enabled bool) error {
	b, e := json.Marshal(struct {
		Enabled bool `json:"enabled"`
	}{enabled})
	if e != nil {
		return e
	}
	return writeFileAtomic(filepath.Join(s.dataDir, "family-signup.json"), b, 0600)
}
func (s *jsonFamilyStore) List() ([]familyRecord, error) {
	entries, e := os.ReadDir(s.root)
	if errors.Is(e, os.ErrNotExist) {
		return []familyRecord{}, nil
	}
	if e != nil {
		return nil, e
	}
	out := []familyRecord{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		f, e := s.Get(entry.Name())
		if e == nil {
			out = append(out, f)
		}
	}
	return out, nil
}
func (s *jsonFamilyStore) FindByEmail(email string) (familyRecord, error) {
	families, e := s.List()
	if e != nil {
		return familyRecord{}, e
	}
	for _, f := range families {
		if f.Email == email {
			return f, nil
		}
	}
	return familyRecord{}, errFamilyNotFound
}
func (s *jsonFamilyStore) FindChild(code, name string) (familyRecord, familyChild, bool) {
	families, e := s.List()
	if e == nil {
		for _, f := range families {
			if f.Code == code {
				for _, c := range f.Children {
					if strings.EqualFold(c.Name, name) {
						return f, c, true
					}
				}
			}
		}
	}
	return familyRecord{}, familyChild{}, false
}
func (s *jsonFamilyStore) lock(id string) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locks[id] == nil {
		s.locks[id] = &sync.Mutex{}
	}
	return s.locks[id]
}
func (s *jsonFamilyStore) path(id string) string { return filepath.Join(s.root, id, "family.json") }
func (s *jsonFamilyStore) Get(id string) (familyRecord, error) {
	m := s.lock(id)
	m.Lock()
	defer m.Unlock()
	b, e := os.ReadFile(s.path(id))
	if errors.Is(e, os.ErrNotExist) {
		return familyRecord{}, errFamilyNotFound
	}
	if e != nil {
		return familyRecord{}, e
	}
	var f familyRecord
	e = json.Unmarshal(b, &f)
	if e != nil {
		return f, e
	}
	f.Logs = map[string]map[string]familyLog{}
	files, e := os.ReadDir(filepath.Dir(s.path(id)))
	if e != nil {
		return f, e
	}
	for _, file := range files {
		if !strings.HasPrefix(file.Name(), "logs-") || !strings.HasSuffix(file.Name(), ".json") {
			continue
		}
		data, readErr := os.ReadFile(filepath.Join(filepath.Dir(s.path(id)), file.Name()))
		if readErr != nil {
			return f, readErr
		}
		var yearLogs map[string]map[string]familyLog
		if readErr = json.Unmarshal(data, &yearLogs); readErr != nil {
			return f, readErr
		}
		for date, logs := range yearLogs {
			f.Logs[date] = logs
		}
	}
	return f, e
}
func (s *jsonFamilyStore) Create(f familyRecord) error {
	m := s.lock(f.ID)
	m.Lock()
	defer m.Unlock()
	if e := os.MkdirAll(filepath.Dir(s.path(f.ID)), 0700); e != nil {
		return e
	}
	if _, e := os.Stat(s.path(f.ID)); e == nil {
		return errors.New("family exists")
	}
	b, e := json.MarshalIndent(familyWithoutLogs(f), "", "  ")
	if e != nil {
		return e
	}
	return writeFileAtomic(s.path(f.ID), b, 0600)
}
func (s *jsonFamilyStore) Save(f familyRecord) error {
	m := s.lock(f.ID)
	m.Lock()
	defer m.Unlock()
	if e := os.MkdirAll(filepath.Dir(s.path(f.ID)), 0700); e != nil {
		return e
	}
	b, e := json.MarshalIndent(familyWithoutLogs(f), "", "  ")
	if e != nil {
		return e
	}
	if e = writeFileAtomic(s.path(f.ID), b, 0600); e != nil {
		return e
	}
	byYear := map[string]map[string]map[string]familyLog{}
	for date, logs := range f.Logs {
		if len(date) < 4 {
			continue
		}
		year := date[:4]
		if byYear[year] == nil {
			byYear[year] = map[string]map[string]familyLog{}
		}
		byYear[year][date] = logs
	}
	dir := filepath.Dir(s.path(f.ID))
	entries, _ := os.ReadDir(dir)
	cutoff := time.Now().Year() - 1
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "logs-") || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		name := strings.TrimSuffix(strings.TrimPrefix(entry.Name(), "logs-"), ".json")
		var year int
		if _, err := fmt.Sscanf(name, "%d", &year); err == nil && year < cutoff {
			_ = os.Remove(filepath.Join(dir, entry.Name()))
		}
	}
	for year, logs := range byYear {
		data, err := json.MarshalIndent(logs, "", "  ")
		if err != nil {
			return err
		}
		path := filepath.Join(dir, "logs-"+year+".json")
		if old, readErr := os.ReadFile(path); readErr == nil && string(old) == string(data) {
			continue
		}
		if err = writeFileAtomic(path, data, 0600); err != nil {
			return err
		}
	}
	return nil
}

func familyWithoutLogs(f familyRecord) familyRecord { f.Logs = nil; return f }
func (s *jsonFamilyStore) Delete(id string) error {
	m := s.lock(id)
	m.Lock()
	defer m.Unlock()
	return os.RemoveAll(filepath.Join(s.root, id))
}

var safeStoreID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func (s *jsonFamilyStore) avatarPath(familyID, childID string) (string, error) {
	if !safeStoreID.MatchString(familyID) || !safeStoreID.MatchString(childID) {
		return "", errors.New("bad id")
	}
	return filepath.Join(s.root, familyID, "avatar-"+childID+".img"), nil
}
func (s *jsonFamilyStore) SaveAvatar(familyID, childID string, data []byte) error {
	p, e := s.avatarPath(familyID, childID)
	if e != nil {
		return e
	}
	m := s.lock(familyID)
	m.Lock()
	defer m.Unlock()
	if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
		return e
	}
	return writeFileAtomic(p, data, 0600)
}
func (s *jsonFamilyStore) LoadAvatar(familyID, childID string) ([]byte, error) {
	p, e := s.avatarPath(familyID, childID)
	if e != nil {
		return nil, e
	}
	m := s.lock(familyID)
	m.Lock()
	defer m.Unlock()
	b, e := os.ReadFile(p)
	if errors.Is(e, os.ErrNotExist) {
		return nil, errFamilyNotFound
	}
	return b, e
}
func (s *jsonFamilyStore) DeleteAvatar(familyID, childID string) error {
	p, e := s.avatarPath(familyID, childID)
	if e != nil {
		return e
	}
	m := s.lock(familyID)
	m.Lock()
	defer m.Unlock()
	if e := os.Remove(p); e != nil && !errors.Is(e, os.ErrNotExist) {
		return e
	}
	return nil
}
func (s *jsonFamilyStore) sessionPath() string {
	return filepath.Join(s.dataDir, "family-sessions.json")
}
func (s *jsonFamilyStore) allSessions() ([]familySession, error) {
	b, e := os.ReadFile(s.sessionPath())
	if errors.Is(e, os.ErrNotExist) {
		return []familySession{}, nil
	}
	if e != nil {
		return nil, e
	}
	var v []familySession
	e = json.Unmarshal(b, &v)
	return v, e
}
func (s *jsonFamilyStore) Session(hash string) (familySession, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, e := s.allSessions()
	if e != nil {
		return familySession{}, false
	}
	now := time.Now()
	for _, x := range v {
		if x.TokenHash == hash && now.Before(x.Expires) {
			return x, true
		}
	}
	return familySession{}, false
}
func (s *jsonFamilyStore) SaveSession(x familySession) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, e := s.allSessions()
	if e != nil {
		return e
	}
	now := time.Now()
	out := v[:0]
	count := 0
	for _, a := range v {
		if now.Before(a.Expires) {
			if a.FamilyID == x.FamilyID && a.TokenHash != x.TokenHash {
				count++
			}
			if a.TokenHash != x.TokenHash {
				out = append(out, a)
			}
		}
	}
	if count >= 20 {
		return errors.New("session limit reached")
	}
	out = append(out, x)
	b, e := json.Marshal(out)
	if e != nil {
		return e
	}
	if e = os.MkdirAll(s.root, 0700); e != nil {
		return e
	}
	return writeFileAtomic(s.sessionPath(), b, 0600)
}
func (s *jsonFamilyStore) DeleteSessions(familyID, childID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, e := s.allSessions()
	if e != nil {
		return e
	}
	out := v[:0]
	for _, x := range v {
		if x.FamilyID != familyID || (childID != "" && x.ChildID != childID) {
			out = append(out, x)
		}
	}
	b, e := json.Marshal(out)
	if e != nil {
		return e
	}
	return writeFileAtomic(s.sessionPath(), b, 0600)
}
func (s *jsonFamilyStore) DeleteParentSessions(familyID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, e := s.allSessions()
	if e != nil {
		return e
	}
	out := v[:0]
	for _, x := range v {
		if x.FamilyID != familyID || x.ChildID != "" {
			out = append(out, x)
		}
	}
	b, e := json.Marshal(out)
	if e != nil {
		return e
	}
	return writeFileAtomic(s.sessionPath(), b, 0600)
}
func (s *jsonFamilyStore) DeleteSession(hash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, e := s.allSessions()
	if e != nil {
		return e
	}
	out := v[:0]
	for _, x := range v {
		if x.TokenHash != hash {
			out = append(out, x)
		}
	}
	b, e := json.Marshal(out)
	if e != nil {
		return e
	}
	return writeFileAtomic(s.sessionPath(), b, 0600)
}

func randomFamilyID(n int) string {
	const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, n)
	if _, e := rand.Read(b); e != nil {
		return ""
	}
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b)
}
func hashSessionToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}
