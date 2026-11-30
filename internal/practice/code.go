package practice

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/pblumer/yapuno/internal/codebreaker"
	"github.com/pblumer/yapuno/internal/contacts"
	"github.com/pblumer/yapuno/internal/games"
	"github.com/pblumer/yapuno/internal/play"
)

// CodeView is the child's code-breaking game against the computer.
type CodeView struct {
	Level   codebreaker.Level
	Guesses []codebreaker.Feedback
	Left    int
	Cracked bool
	GaveUp  bool
	// Over is true once the code is cracked, the guesses are used up or the
	// child gave up; Secret is shown only then.
	Over   bool
	Secret codebreaker.Code
}

type codeRecord struct {
	TenantID string    `json:"tenant_id"`
	ChildID  string    `json:"child_id"`
	Level    string    `json:"level"`
	Secret   string    `json:"secret"`
	Guesses  []string  `json:"guesses"`
	GaveUp   bool      `json:"gave_up,omitempty"`
	Started  time.Time `json:"started"`
}

type codeGame struct {
	rec   codeRecord
	level codebreaker.Level
	game  *codebreaker.Game
}

func replayCode(rec codeRecord) (*codeGame, error) {
	level, ok := codebreaker.LevelByName(rec.Level)
	if !ok || rec.TenantID == "" || rec.ChildID == "" || rec.Started.IsZero() {
		return nil, games.ErrInvalid
	}
	secret, err := level.Parse(rec.Secret)
	if err != nil {
		return nil, games.ErrInvalid
	}
	g := &codeGame{rec: rec, level: level, game: codebreaker.NewGame(level, secret)}
	for _, s := range rec.Guesses {
		c, err := level.Parse(s)
		if err != nil {
			return nil, games.ErrInvalid
		}
		if _, err := g.game.Guess(c); err != nil {
			return nil, games.ErrInvalid
		}
	}
	return g, nil
}

// CodeStore keeps one code-breaking game per child against a code the
// computer chose. Like Store it needs no contact; it is allowed while the
// guardians allow the code-breaking game. It is single-writer per file.
type CodeStore struct {
	mu      sync.Mutex
	path    string
	devices Devices
	kids    Children
	enabled Enablement
	now     func() time.Time
	games   map[contacts.Party]*codeGame
	recent  map[contacts.Party][]time.Time

	rand  func(n int) int
	write func(path string, data []byte) error
}

// OpenCode loads the file or prepares a new one. It fails closed on
// insecure permissions, unknown fields and any game that does not replay.
func OpenCode(path string, d Devices, ch Children, en Enablement, now func() time.Time) (*CodeStore, error) {
	if path == "" || d == nil || ch == nil || en == nil || now == nil {
		return nil, games.ErrInvalid
	}
	s := &CodeStore{path: path, devices: d, kids: ch, enabled: en, now: now, games: map[contacts.Party]*codeGame{},
		recent: map[contacts.Party][]time.Time{}, rand: rand.IntN, write: writeFile}
	stat, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if !stat.Mode().IsRegular() || stat.Mode().Perm()&0077 != 0 || stat.Size() > maxFile {
		return nil, fmt.Errorf("%w: practice file must be a private regular file", games.ErrInvalid)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var f struct {
		Games []codeRecord `json:"games"`
	}
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("%w: decode practice file", games.ErrInvalid)
	}
	for _, rec := range f.Games {
		g, err := replayCode(rec)
		party := contacts.Party{TenantID: rec.TenantID, ChildID: rec.ChildID}
		if err != nil || s.games[party] != nil {
			return nil, fmt.Errorf("%w: practice game", games.ErrInvalid)
		}
		s.games[party] = g
	}
	return s, nil
}

func (s *CodeStore) authorized(p Principal) bool {
	return authorized(s.devices, s.kids, s.enabled, play.GameCode, p)
}

func (s *CodeStore) view(g *codeGame) CodeView {
	v := CodeView{Level: g.level, Guesses: g.game.Guesses(), Left: g.game.Left(), Cracked: g.game.Cracked(), GaveUp: g.rec.GaveUp}
	v.Over = v.Cracked || v.GaveUp || g.game.Over()
	if v.Over {
		v.Secret, _ = g.level.Parse(g.rec.Secret)
	}
	return v
}

func (s *CodeStore) commit(p contacts.Party, next *codeGame) error {
	all := map[contacts.Party]*codeGame{}
	for k, v := range s.games {
		all[k] = v
	}
	if next == nil {
		delete(all, p)
	} else {
		all[p] = next
	}
	f := struct {
		Games []codeRecord `json:"games"`
	}{Games: make([]codeRecord, 0, len(all))}
	for _, g := range all {
		f.Games = append(f.Games, g.rec)
	}
	sort.Slice(f.Games, func(i, j int) bool {
		return f.Games[i].TenantID+"\x00"+f.Games[i].ChildID < f.Games[j].TenantID+"\x00"+f.Games[j].ChildID
	})
	data, err := json.Marshal(f)
	if err != nil {
		return err
	}
	if err := s.write(s.path, data); err != nil {
		return err
	}
	s.games = all
	return nil
}

// Current returns the child's game, if there is one.
func (s *CodeStore) Current(p Principal) (CodeView, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.authorized(p) {
		return CodeView{}, false, games.ErrForbidden
	}
	g, ok := s.games[p.Party]
	if !ok {
		return CodeView{}, false, nil
	}
	return s.view(g), true, nil
}

// Start replaces the child's game with a new code of the level.
func (s *CodeStore) Start(p Principal, levelName string) (CodeView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.authorized(p) {
		return CodeView{}, games.ErrForbidden
	}
	level, ok := codebreaker.LevelByName(levelName)
	if !ok {
		return CodeView{}, games.ErrInvalid
	}
	if !spend(s.recent, p.Party, s.now()) {
		return CodeView{}, games.ErrRateLimited
	}
	g, err := replayCode(codeRecord{TenantID: p.Party.TenantID, ChildID: p.Party.ChildID, Level: level.Name,
		Secret: level.Random(s.rand).String(), Guesses: []string{}, Started: s.now().UTC()})
	if err != nil {
		return CodeView{}, games.ErrUnavailable
	}
	if err := s.commit(p.Party, g); err != nil {
		return CodeView{}, games.ErrUnavailable
	}
	return s.view(g), nil
}

// Guess scores a guess. count is the number of guesses the client saw; a
// retry of the last guess changes nothing.
func (s *CodeStore) Guess(p Principal, code string, count int) (CodeView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.authorized(p) {
		return CodeView{}, games.ErrForbidden
	}
	g, ok := s.games[p.Party]
	if !ok {
		return CodeView{}, games.ErrNotNow
	}
	if !spend(s.recent, p.Party, s.now()) {
		return CodeView{}, games.ErrRateLimited
	}
	n := len(g.rec.Guesses)
	if count == n-1 && n > 0 && g.rec.Guesses[n-1] == code {
		return s.view(g), nil
	}
	if _, err := g.level.Parse(code); err != nil {
		return CodeView{}, games.ErrInvalid
	}
	if g.rec.GaveUp || g.game.Over() {
		return CodeView{}, games.ErrNotNow
	}
	if count != n {
		return CodeView{}, games.ErrStale
	}
	rec := g.rec
	rec.Guesses = append(append([]string{}, g.rec.Guesses...), code)
	next, err := replayCode(rec)
	if err != nil {
		return CodeView{}, games.ErrUnavailable
	}
	if err := s.commit(p.Party, next); err != nil {
		return CodeView{}, games.ErrUnavailable
	}
	return s.view(next), nil
}

// GiveUp ends the game and shows the code.
func (s *CodeStore) GiveUp(p Principal) (CodeView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.authorized(p) {
		return CodeView{}, games.ErrForbidden
	}
	g, ok := s.games[p.Party]
	if !ok {
		return CodeView{}, games.ErrNotNow
	}
	if g.rec.GaveUp || g.game.Over() {
		return s.view(g), nil
	}
	if !spend(s.recent, p.Party, s.now()) {
		return CodeView{}, games.ErrRateLimited
	}
	rec := g.rec
	rec.Guesses = append([]string{}, g.rec.Guesses...)
	rec.GaveUp = true
	next, err := replayCode(rec)
	if err != nil {
		return CodeView{}, games.ErrUnavailable
	}
	if err := s.commit(p.Party, next); err != nil {
		return CodeView{}, games.ErrUnavailable
	}
	return s.view(next), nil
}

// PurgeChild removes the game of one child, for the deletion of a profile.
func (s *CodeStore) PurgeChild(tenantID, childID string) error {
	if tenantID == "" || childID == "" {
		return games.ErrInvalid
	}
	return s.purge(func(p contacts.Party) bool { return p.TenantID == tenantID && p.ChildID == childID })
}

// PurgeTenant removes the games of every child of one family.
func (s *CodeStore) PurgeTenant(tenantID string) error {
	if tenantID == "" {
		return games.ErrInvalid
	}
	return s.purge(func(p contacts.Party) bool { return p.TenantID == tenantID })
}

func (s *CodeStore) purge(match func(contacts.Party) bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for p := range s.games {
		if match(p) {
			if err := s.commit(p, nil); err != nil {
				return err
			}
		}
	}
	return nil
}
