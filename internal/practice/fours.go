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

	"github.com/pblumer/yapuno/internal/chess"
	"github.com/pblumer/yapuno/internal/contacts"
	"github.com/pblumer/yapuno/internal/fours"
	"github.com/pblumer/yapuno/internal/games"
	"github.com/pblumer/yapuno/internal/play"
)

// foursOptions are the computer's strengths at four in a row. Easy sees
// only its own next disc, so it misses the child's threats; medium looks
// four discs ahead; hard eight, bounded by a node limit.
func (l Level) foursOptions(rand func(int) int) (fours.Options, bool) {
	switch l {
	case Easy:
		return fours.Options{Depth: 1, Margin: 4, Rand: rand}, true
	case Medium:
		return fours.Options{Depth: 4, Margin: 2, Rand: rand}, true
	case Hard:
		return fours.Options{Depth: 8, NodeLimit: 200000}, true
	}
	return fours.Options{}, false
}

// FoursView is the practice game of four in a row as the child sees it.
type FoursView struct {
	games.View
	Level       Level
	CanTakeback bool
}

type foursRecord struct {
	TenantID string    `json:"tenant_id"`
	ChildID  string    `json:"child_id"`
	Level    Level     `json:"level"`
	Color    string    `json:"color"`
	Moves    []string  `json:"moves"`
	Resigned bool      `json:"resigned,omitempty"`
	Started  time.Time `json:"started"`
}

type foursFile struct {
	Games []foursRecord `json:"games"`
}

type foursGame struct {
	rec   foursRecord
	pos   fours.Position
	drops []int
}

// child is the side of the child: White drops the first disc.
func (g *foursGame) child() fours.Side {
	if g.rec.Color == "black" {
		return fours.Second
	}
	return fours.First
}

func replayFours(rec foursRecord) (*foursGame, error) {
	if rec.TenantID == "" || rec.ChildID == "" || (rec.Color != "white" && rec.Color != "black") || rec.Started.IsZero() {
		return nil, games.ErrInvalid
	}
	if _, ok := rec.Level.foursOptions(nil); !ok {
		return nil, games.ErrInvalid
	}
	g := &foursGame{rec: rec, pos: fours.NewPosition()}
	for _, m := range rec.Moves {
		col, err := fours.ParseMove(m)
		if err != nil {
			return nil, games.ErrInvalid
		}
		if g.pos, err = g.pos.Play(col); err != nil {
			return nil, games.ErrInvalid
		}
		g.drops = append(g.drops, col)
	}
	return g, nil
}

// FoursStore keeps one game of four in a row per child against the
// computer. Like Store it needs no contact; it is allowed while the
// guardians allow four in a row. It is single-writer per file.
type FoursStore struct {
	mu      sync.Mutex
	path    string
	devices Devices
	kids    Children
	enabled Enablement
	now     func() time.Time
	games   map[contacts.Party]*foursGame
	recent  map[contacts.Party][]time.Time

	rand  func(n int) int
	write func(path string, data []byte) error
}

// OpenFours loads the file or prepares a new one. It fails closed on
// insecure permissions, unknown fields and any game that does not replay.
func OpenFours(path string, d Devices, ch Children, en Enablement, now func() time.Time) (*FoursStore, error) {
	if path == "" || d == nil || ch == nil || en == nil || now == nil {
		return nil, games.ErrInvalid
	}
	s := &FoursStore{path: path, devices: d, kids: ch, enabled: en, now: now, games: map[contacts.Party]*foursGame{},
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
	var f foursFile
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("%w: decode practice file", games.ErrInvalid)
	}
	for _, rec := range f.Games {
		g, err := replayFours(rec)
		party := contacts.Party{TenantID: rec.TenantID, ChildID: rec.ChildID}
		if err != nil || s.games[party] != nil {
			return nil, fmt.Errorf("%w: practice game", games.ErrInvalid)
		}
		s.games[party] = g
	}
	return s, nil
}

func (s *FoursStore) authorized(p Principal) bool {
	return authorized(s.devices, s.kids, s.enabled, play.GameFours, p)
}

func colorOf(side fours.Side) chess.Color {
	if side == fours.Second {
		return chess.Black
	}
	return chess.White
}

func (s *FoursStore) view(g *foursGame) FoursView {
	v := FoursView{Level: g.rec.Level}
	v.Game, v.Mode, v.Phase, v.YourColor = play.GameFours, games.Correspondence, games.Running, colorOf(g.child())
	v.Turn, v.Fours, v.Drops = colorOf(g.pos.Turn()), g.pos, append([]int(nil), g.drops...)
	v.Version, v.At = uint64(len(g.drops)), s.now()
	switch {
	case g.rec.Resigned:
		v.Phase, v.End, v.Winner = games.Finished, games.EndResigned, colorOf(g.child().Other())
	case g.pos.Status() == fours.Won:
		w, _, _ := g.pos.Winner()
		v.Phase, v.End, v.Winner = games.Finished, games.EndFour, colorOf(w)
	case g.pos.Status() == fours.Drawn:
		v.Phase, v.End = games.Finished, games.EndFull
	}
	v.CanTakeback = !g.rec.Resigned && g.own() > 0
	return v
}

// own counts the child's discs.
func (g *foursGame) own() int {
	n := len(g.drops)
	if g.child() == fours.First {
		return (n + 1) / 2
	}
	return n / 2
}

// Current returns the child's game, if there is one.
func (s *FoursStore) Current(p Principal) (FoursView, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.authorized(p) {
		return FoursView{}, false, games.ErrForbidden
	}
	g, ok := s.games[p.Party]
	if !ok {
		return FoursView{}, false, nil
	}
	return s.view(g), true, nil
}

// reply lets the computer drop a disc if it is its turn and the game goes on.
func (s *FoursStore) reply(g *foursGame) {
	if g.pos.Status() != fours.Ongoing || g.pos.Turn() == g.child() {
		return
	}
	opts, _ := g.rec.Level.foursOptions(s.rand)
	if col, ok := fours.Search(g.pos, opts); ok {
		if next, err := g.pos.Play(col); err == nil {
			g.pos, g.drops = next, append(g.drops, col)
			g.rec.Moves = append(g.rec.Moves, fours.FormatMove(col))
		}
	}
}

func (s *FoursStore) commit(p contacts.Party, next *foursGame) error {
	all := map[contacts.Party]*foursGame{}
	for k, v := range s.games {
		all[k] = v
	}
	if next == nil {
		delete(all, p)
	} else {
		all[p] = next
	}
	f := foursFile{Games: make([]foursRecord, 0, len(all))}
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

// Start replaces the child's game with a new one. color is "white" (the
// child drops first), "black" or "random".
func (s *FoursStore) Start(p Principal, level Level, color string) (FoursView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.authorized(p) {
		return FoursView{}, games.ErrForbidden
	}
	if _, ok := level.foursOptions(nil); !ok {
		return FoursView{}, games.ErrInvalid
	}
	switch color {
	case "white", "black":
	case "random":
		color = []string{"white", "black"}[s.rand(2)]
	default:
		return FoursView{}, games.ErrInvalid
	}
	if !spend(s.recent, p.Party, s.now()) {
		return FoursView{}, games.ErrRateLimited
	}
	g := &foursGame{rec: foursRecord{TenantID: p.Party.TenantID, ChildID: p.Party.ChildID, Level: level, Color: color,
		Moves: []string{}, Started: s.now().UTC()}, pos: fours.NewPosition()}
	s.reply(g)
	if err := s.commit(p.Party, g); err != nil {
		return FoursView{}, games.ErrUnavailable
	}
	return s.view(g), nil
}

// Act drops a disc (followed by the computer's reply), takes back the
// child's last disc with the reply, or resigns.
func (s *FoursStore) Act(p Principal, a games.Action) (FoursView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.authorized(p) {
		return FoursView{}, games.ErrForbidden
	}
	g, ok := s.games[p.Party]
	if !ok {
		return FoursView{}, games.ErrNotNow
	}
	switch a.Kind {
	case games.Move, Takeback, games.Resign:
	default:
		return FoursView{}, games.ErrInvalid
	}
	if a.Kind != games.Move && a.Move != "" || a.Level != 0 || a.Kind == games.Resign && a.Ply != 0 {
		return FoursView{}, games.ErrInvalid
	}
	if !spend(s.recent, p.Party, s.now()) {
		return FoursView{}, games.ErrRateLimited
	}
	n := len(g.drops)
	over := g.rec.Resigned || g.pos.Status() != fours.Ongoing
	rec := g.rec
	rec.Moves = append([]string(nil), g.rec.Moves...)
	switch a.Kind {
	case games.Resign:
		if g.rec.Resigned {
			return s.view(g), nil
		}
		if over {
			return FoursView{}, games.ErrNotNow
		}
		rec.Resigned = true
	case games.Move:
		col, err := fours.ParseMove(a.Move)
		if err != nil {
			return FoursView{}, games.ErrInvalid
		}
		// A retry of a move that was already played changes nothing.
		if a.Ply < n && a.Ply >= n-2 && g.drops[a.Ply] == col && g.parity() == a.Ply%2 {
			return s.view(g), nil
		}
		if over {
			return FoursView{}, games.ErrNotNow
		}
		if a.Ply != n {
			return FoursView{}, games.ErrStale
		}
		if !g.pos.Legal(col) {
			return FoursView{}, games.ErrIllegal
		}
		rec.Moves = append(rec.Moves, a.Move)
	case Takeback:
		if g.rec.Resigned || g.own() == 0 {
			return FoursView{}, games.ErrNotNow
		}
		if a.Ply != n {
			return FoursView{}, games.ErrStale
		}
		keep := n - 1
		if keep%2 != g.parity() {
			keep--
		}
		rec.Moves = rec.Moves[:keep]
	}
	next, err := replayFours(rec)
	if err != nil {
		return FoursView{}, games.ErrUnavailable
	}
	if a.Kind == games.Move {
		s.reply(next)
	}
	if err := s.commit(p.Party, next); err != nil {
		return FoursView{}, games.ErrUnavailable
	}
	return s.view(next), nil
}

// parity is the parity of the plies at which the child drops.
func (g *foursGame) parity() int {
	if g.child() == fours.First {
		return 0
	}
	return 1
}

// PurgeChild removes the game of one child, for the deletion of a profile.
func (s *FoursStore) PurgeChild(tenantID, childID string) error {
	if tenantID == "" || childID == "" {
		return games.ErrInvalid
	}
	return s.purge(func(p contacts.Party) bool { return p.TenantID == tenantID && p.ChildID == childID })
}

// PurgeTenant removes the games of every child of one family.
func (s *FoursStore) PurgeTenant(tenantID string) error {
	if tenantID == "" {
		return games.ErrInvalid
	}
	return s.purge(func(p contacts.Party) bool { return p.TenantID == tenantID })
}

func (s *FoursStore) purge(match func(contacts.Party) bool) error {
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
