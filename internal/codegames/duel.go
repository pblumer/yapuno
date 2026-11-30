// Package codegames stores games of the code-breaking game ("Codeknacker"):
// duels of two people who each set a secret code for the other and then
// crack the other's code independently, and practice games of a child
// against a code the computer chose.
//
// A duel is allowed only where games.Access allows the game "code": two
// children of an approved contact, or a guardian with their own child.
// Every call is authorized again from current state. A secret is never
// shown to the other player before the duel has ended. An action is
// acknowledged only after the whole file was written and synced; retries
// with the same client id are idempotent. See
// docs/adr/draft-yapuno-play-code.md.
package codegames

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/pblumer/yapuno/internal/authz"
	"github.com/pblumer/yapuno/internal/codebreaker"
	"github.com/pblumer/yapuno/internal/games"
)

const (
	// MaxInvitesPerDay limits one player's invitations in one scope.
	MaxInvitesPerDay = 5
	maxFile          = 16 << 20
)

var (
	clientIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)
	gameIDPattern   = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

// Action kinds of a duel.
const (
	Accept   = "accept"   // Code is the invitee's secret for the inviter
	Decline  = "decline"  //
	Withdraw = "withdraw" //
	Guess    = "guess"    // Code is the guess; Count the guesses the client saw
	Resign   = "resign"   //
)

// Action is one request of a player.
type Action struct {
	Kind     string
	ClientID string
	Code     string
	Count    int
}

// Result of a finished duel for the viewer.
type Result uint8

const (
	NoResult Result = iota
	Won
	Lost
	Draw
)

// End says how a duel finished; "" while it has not.
const (
	EndCompared  games.End = "compared" // both codes cracked or tried out
	EndResigned            = games.EndResigned
	EndDeclined            = games.EndDeclined
	EndWithdrawn           = games.EndWithdrawn
	EndExpired             = games.EndExpired
	EndAbandoned           = games.EndAbandoned
)

// View is one duel as one of its players sees it.
type View struct {
	ID         string
	Scope      string
	Family     bool
	Level      codebreaker.Level
	Phase      games.Phase
	End        games.End
	Result     Result
	YouInvited bool
	// YourSecret is the code the viewer set for the other; nil until set.
	YourSecret codebreaker.Code
	// YourGuesses are the viewer's guesses at the other's code.
	YourGuesses []codebreaker.Feedback
	YourLeft    int
	YouCracked  bool
	YouDone     bool
	// TheirGuesses are the other's guesses at the viewer's code.
	TheirGuesses []codebreaker.Feedback
	TheyCracked  bool
	TheyDone     bool
	// TheirSecret is shown once the duel has ended, nil before.
	TheirSecret codebreaker.Code
	Version     uint64
	Expires     time.Time
	EndedAt     time.Time
}

// YourTurnToAnswer reports an invitation the viewer may accept.
func (v View) YourTurnToAnswer() bool { return v.Phase == games.Invited && !v.YouInvited }

// YourTurn reports a running duel in which the viewer may still guess.
func (v View) YourTurn() bool { return v.Phase == games.Running && !v.YouDone }

type player struct {
	TenantID   string `json:"tenant_id"`
	ChildID    string `json:"child_id,omitempty"`
	GuardianID string `json:"guardian_id,omitempty"`
}

func (p player) participant() (authz.Participant, bool) {
	switch {
	case p.TenantID == "" || (p.ChildID == "") == (p.GuardianID == ""):
		return authz.Participant{}, false
	case p.GuardianID != "":
		return authz.Participant{TenantID: p.TenantID, ID: p.GuardianID, Kind: authz.ParticipantAdult}, true
	}
	return authz.Participant{TenantID: p.TenantID, ID: p.ChildID, Kind: authz.ParticipantChild}, true
}

func playerOf(p authz.Participant) player {
	if p.Kind == authz.ParticipantAdult {
		return player{TenantID: p.TenantID, GuardianID: p.ID}
	}
	return player{TenantID: p.TenantID, ChildID: p.ID}
}

type stamp struct {
	Side        int    `json:"side"`
	ClientID    string `json:"client_id"`
	Fingerprint string `json:"fingerprint"`
}

// record is one duel on disk. Side 0 is the inviter, side 1 the invitee.
// Secrets[i] is the code side i set; side 1-i cracks it with Guesses[1-i].
type record struct {
	ID       string      `json:"id"`
	Scope    string      `json:"scope"`
	Family   bool        `json:"family,omitempty"`
	Players  [2]player   `json:"players"`
	Level    string      `json:"level"`
	Created  time.Time   `json:"created"`
	Last     time.Time   `json:"last"`
	Secrets  [2]string   `json:"secrets"`
	Guesses  [2][]string `json:"guesses"`
	End      games.End   `json:"end,omitempty"`
	Resigner int         `json:"resigner,omitempty"` // side+1 of who resigned
	EndedAt  time.Time   `json:"ended_at,omitempty"`
	Seq      uint64      `json:"seq"`
	Stamps   []stamp     `json:"stamps"`
}

type duel struct {
	rec     record
	level   codebreaker.Level
	players [2]authz.Participant
	games   [2]*codebreaker.Game // games[i]: side i guessing the other's code
}

func (d *duel) side(p authz.Participant) int {
	switch p {
	case d.players[0]:
		return 0
	case d.players[1]:
		return 1
	}
	return -1
}

// load checks a record and rebuilds the duel.
func load(rec record) (*duel, error) {
	bad := fmt.Errorf("%w: duel record", games.ErrInvalid)
	level, ok := codebreaker.LevelByName(rec.Level)
	if !ok || !gameIDPattern.MatchString(rec.ID) || rec.Scope == "" || len(rec.Scope) > 128 || rec.Created.IsZero() || rec.Last.Before(rec.Created) {
		return nil, bad
	}
	d := &duel{rec: rec, level: level}
	for i, p := range rec.Players {
		var ok bool
		if d.players[i], ok = p.participant(); !ok {
			return nil, bad
		}
	}
	a, b := d.players[0], d.players[1]
	if a == b {
		return nil, bad
	}
	if rec.Family {
		adult, child := a, b
		if adult.Kind != authz.ParticipantAdult {
			adult, child = b, a
		}
		if adult.Kind != authz.ParticipantAdult || child.Kind != authz.ParticipantChild || adult.TenantID != child.TenantID ||
			rec.Scope != games.FamilyScope(adult.TenantID, adult.ID, child.ID) {
			return nil, bad
		}
	} else if a.Kind != authz.ParticipantChild || b.Kind != authz.ParticipantChild {
		return nil, bad
	}
	if rec.Secrets[0] == "" {
		return nil, bad
	}
	var secrets [2]codebreaker.Code
	for i, s := range rec.Secrets {
		if s == "" {
			continue
		}
		c, err := level.Parse(s)
		if err != nil {
			return nil, bad
		}
		secrets[i] = c
	}
	accepted := rec.Secrets[1] != ""
	for i := range d.games {
		if !accepted {
			if len(rec.Guesses[i]) != 0 {
				return nil, bad
			}
			continue
		}
		// Side i cracks the secret the other side set.
		d.games[i] = codebreaker.NewGame(level, secrets[1-i])
		for _, s := range rec.Guesses[i] {
			c, err := level.Parse(s)
			if err != nil {
				return nil, bad
			}
			if _, err := d.games[i].Guess(c); err != nil {
				return nil, bad
			}
		}
	}
	switch rec.End {
	case "":
		if !rec.EndedAt.IsZero() || rec.Resigner != 0 || d.decided() {
			return nil, bad
		}
	case EndCompared:
		if !accepted || !d.decided() || rec.Resigner != 0 {
			return nil, bad
		}
	case EndResigned:
		if !accepted || rec.Resigner < 1 || rec.Resigner > 2 {
			return nil, bad
		}
	case EndDeclined, EndWithdrawn:
		if accepted || rec.Resigner != 0 {
			return nil, bad
		}
	default:
		return nil, bad
	}
	if rec.End != "" && (rec.EndedAt.IsZero() || rec.EndedAt.Before(rec.Created)) {
		return nil, bad
	}
	for _, st := range rec.Stamps {
		if st.Side < 0 || st.Side > 1 || !clientIDPattern.MatchString(st.ClientID) {
			return nil, bad
		}
	}
	return d, nil
}

// done says whether side i can no longer guess.
func (d *duel) done(i int) bool { return d.games[i] != nil && d.games[i].Over() }

func (d *duel) cracked(i int) bool { return d.games[i] != nil && d.games[i].Cracked() }

func (d *duel) used(i int) int {
	if d.games[i] == nil {
		return 0
	}
	return len(d.games[i].Guesses())
}

// decided reports a running duel whose result can no longer change: both
// are done, or one cracked the code in fewer guesses than the other has
// already used without cracking it.
func (d *duel) decided() bool {
	if d.games[0] == nil {
		return false
	}
	if d.done(0) && d.done(1) {
		return true
	}
	for i := 0; i < 2; i++ {
		o := 1 - i
		if d.cracked(i) && !d.cracked(o) && d.used(o) >= d.used(i) {
			return true
		}
	}
	return false
}

// winner returns the winning side of a finished duel, -1 for a draw or no
// result.
func (d *duel) winner() int {
	switch d.rec.End {
	case EndResigned:
		return 2 - d.rec.Resigner
	case EndCompared:
		c0, c1 := d.cracked(0), d.cracked(1)
		switch {
		case c0 && c1 && d.used(0) != d.used(1):
			if d.used(0) < d.used(1) {
				return 0
			}
			return 1
		case c0 && !c1:
			return 0
		case c1 && !c0:
			return 1
		}
	}
	return -1
}

// settle returns the end at now, recorded or following from time alone.
func (d *duel) settle(now time.Time) (games.End, time.Time) {
	if d.rec.End != "" {
		return d.rec.End, d.rec.EndedAt
	}
	if d.rec.Secrets[1] == "" {
		if deadline := d.rec.Created.Add(games.InviteTTL); !now.Before(deadline) {
			return EndExpired, deadline
		}
		return "", time.Time{}
	}
	if deadline := d.rec.Last.Add(games.AbandonAfter); !now.Before(deadline) {
		return EndAbandoned, deadline
	}
	return "", time.Time{}
}

// Notice says that a child is waited for: invited, or the duel began.
type Notice struct {
	TenantID, ChildID, Scope string
	Invite                   bool
}

// Store is single-writer per file.
type Store struct {
	mu     sync.Mutex
	path   string
	access *games.Access
	now    func() time.Time
	duels  map[string]*duel
	notify func(Notice)

	// write replaces the file; newID makes duel ids. Fields so tests can
	// fail them.
	write func(path string, data []byte) error
	newID func() (string, error)
}

func randomID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// Open loads the file or prepares a new one. It fails closed on insecure
// permissions, unknown fields and any duel that does not replay.
func Open(path string, access *games.Access, now func() time.Time) (*Store, error) {
	if path == "" || access == nil || now == nil {
		return nil, games.ErrInvalid
	}
	s := &Store{path: path, access: access, now: now, duels: map[string]*duel{}, write: writeFile, newID: randomID}
	stat, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if !stat.Mode().IsRegular() || stat.Mode().Perm()&0077 != 0 || stat.Size() > maxFile {
		return nil, fmt.Errorf("%w: duel file must be a private regular file", games.ErrInvalid)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var f struct {
		Duels []record `json:"duels"`
	}
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("%w: decode duel file", games.ErrInvalid)
	}
	for _, rec := range f.Duels {
		d, err := load(rec)
		if err != nil {
			return nil, err
		}
		if s.duels[rec.ID] != nil {
			return nil, fmt.Errorf("%w: duplicate duel", games.ErrInvalid)
		}
		s.duels[rec.ID] = d
	}
	return s, nil
}

// SetNotifier is called after an invitation and an acceptance that leave a
// child waited for. It must not block.
func (s *Store) SetNotifier(f func(Notice)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notify = f
}

// writeFile replaces a file atomically and durably with mode 0600.
func writeFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".yapuno-code-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return err
	}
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
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// commit writes all duels with next in place (nil removes id) and only
// then changes the state in memory.
func (s *Store) commit(id string, next *duel) error {
	all := make(map[string]*duel, len(s.duels)+1)
	for k, v := range s.duels {
		all[k] = v
	}
	if next == nil {
		delete(all, id)
	} else {
		all[id] = next
	}
	return s.replace(all)
}

func (s *Store) replace(all map[string]*duel) error {
	recs := make([]record, 0, len(all))
	for _, d := range all {
		recs = append(recs, d.rec)
	}
	sort.Slice(recs, func(i, j int) bool { return recs[i].ID < recs[j].ID })
	data, err := json.Marshal(struct {
		Duels []record `json:"duels"`
	}{recs})
	if err != nil {
		return err
	}
	if err := s.write(s.path, data); err != nil {
		return err
	}
	s.duels = all
	return nil
}

func (s *Store) view(d *duel, self authz.Participant, now time.Time) View {
	me := d.side(self)
	other := 1 - me
	v := View{ID: d.rec.ID, Scope: d.rec.Scope, Family: d.rec.Family, Level: d.level, YouInvited: me == 0,
		Version: d.rec.Seq, Phase: games.Invited}
	if s := d.rec.Secrets[me]; s != "" {
		v.YourSecret, _ = d.level.Parse(s)
	}
	if d.games[0] != nil {
		v.Phase = games.Running
		v.YourGuesses, v.TheirGuesses = d.games[me].Guesses(), d.games[other].Guesses()
		v.YourLeft, v.YouCracked, v.YouDone = d.games[me].Left(), d.cracked(me), d.done(me)
		v.TheyCracked, v.TheyDone = d.cracked(other), d.done(other)
	}
	end, at := d.settle(now)
	switch {
	case end != "":
		v.Phase, v.End, v.EndedAt, v.YouDone, v.TheyDone = games.Finished, end, at, true, true
		if s := d.rec.Secrets[other]; s != "" {
			v.TheirSecret, _ = d.level.Parse(s)
		}
		switch w := d.winner(); {
		case w == me:
			v.Result = Won
		case w == other:
			v.Result = Lost
		case end == EndCompared:
			v.Result = Draw
		}
	case v.Phase == games.Invited:
		v.Expires = d.rec.Created.Add(games.InviteTTL)
	default:
		v.Expires = d.rec.Last.Add(games.AbandonAfter)
	}
	return v
}

func fingerprint(a Action) string { return fmt.Sprintf("%s %s %d", a.Kind, a.Code, a.Count) }

func inviteFingerprint(level, code string) string { return "invite " + level + " " + code }

// Invite starts a duel in a scope: with the other child of a contact or
// with one of the child's own guardians. secret is the code the other
// player will crack.
func (s *Store) Invite(p games.Principal, scope, clientID, level, secret string) (View, error) {
	return s.invite(games.ChildActor(p), scope, clientID, level, secret)
}

// GuardianInvite starts a duel of a guardian with their own child.
func (s *Store) GuardianInvite(g games.GuardianPrincipal, childID, clientID, level, secret string) (View, error) {
	return s.invite(games.GuardianActor(g), games.FamilyScope(g.TenantID, g.GuardianID, childID), clientID, level, secret)
}

func (s *Store) invite(a games.Actor, scope, clientID, levelName, secret string) (View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	peer, family, ok := s.access.Allowed(a, scope)
	if !ok {
		return View{}, games.ErrForbidden
	}
	level, ok := codebreaker.LevelByName(levelName)
	if !ok || !clientIDPattern.MatchString(clientID) {
		return View{}, games.ErrInvalid
	}
	if _, err := level.Parse(secret); err != nil {
		return View{}, games.ErrInvalid
	}
	now := s.now().UTC()
	me := a.Participant()
	recent := 0
	for _, d := range s.duels {
		if d.rec.Scope != scope {
			continue
		}
		for _, st := range d.rec.Stamps {
			if st.Side == 0 && d.players[0] == me && st.ClientID == clientID && strings.HasPrefix(st.Fingerprint, "invite ") {
				if st.Fingerprint != inviteFingerprint(levelName, secret) {
					return View{}, games.ErrConflict
				}
				return s.view(d, me, now), nil
			}
		}
		if end, _ := d.settle(now); end == "" {
			return View{}, games.ErrBusy
		}
		if d.players[0] == me && d.rec.Created.After(now.Add(-24*time.Hour)) {
			recent++
		}
	}
	if recent >= MaxInvitesPerDay {
		return View{}, games.ErrRateLimited
	}
	id, err := s.newID()
	if err != nil {
		return View{}, games.ErrUnavailable
	}
	rec := record{ID: id, Scope: scope, Family: family, Players: [2]player{playerOf(me), playerOf(peer)}, Level: level.Name,
		Created: now, Last: now, Secrets: [2]string{secret, ""}, Seq: 1,
		Stamps: []stamp{{Side: 0, ClientID: clientID, Fingerprint: inviteFingerprint(levelName, secret)}}}
	d, err := load(rec)
	if err != nil {
		return View{}, err
	}
	if err := s.commit(id, d); err != nil {
		return View{}, games.ErrUnavailable
	}
	s.announce(d, peer, true)
	return s.view(d, me, now), nil
}

// announce tells the notifier that a child is waited for.
func (s *Store) announce(d *duel, waited authz.Participant, invite bool) {
	if s.notify == nil || waited.Kind != authz.ParticipantChild {
		return
	}
	s.notify(Notice{TenantID: waited.TenantID, ChildID: waited.ID, Scope: d.rec.Scope, Invite: invite})
}

// authorized returns a duel of which the actor is a player, if the actor
// may play it now.
func (s *Store) authorized(a games.Actor, id string) (*duel, int, bool) {
	d, ok := s.duels[id]
	if !ok {
		return nil, -1, false
	}
	peer, family, ok := s.access.Allowed(a, d.rec.Scope)
	me := d.side(a.Participant())
	if !ok || me < 0 || family != d.rec.Family || peer != d.players[1-me] {
		return nil, -1, false
	}
	return d, me, true
}

// Act performs one action. The second result is true when this client id
// was already stored for the same action; nothing is written then.
func (s *Store) Act(p games.Principal, id string, a Action) (View, bool, error) {
	return s.act(games.ChildActor(p), id, a)
}

// GuardianAct is Act for a guardian in a duel with their own child.
func (s *Store) GuardianAct(g games.GuardianPrincipal, id string, a Action) (View, bool, error) {
	return s.act(games.GuardianActor(g), id, a)
}

func (s *Store) act(actor games.Actor, id string, a Action) (View, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, me, ok := s.authorized(actor, id)
	if !ok {
		return View{}, false, games.ErrForbidden
	}
	self := actor.Participant()
	if !clientIDPattern.MatchString(a.ClientID) {
		return View{}, false, games.ErrInvalid
	}
	now := s.now().UTC()
	for _, st := range d.rec.Stamps {
		if st.Side == me && st.ClientID == a.ClientID {
			if st.Fingerprint != fingerprint(a) {
				return View{}, false, games.ErrConflict
			}
			return s.view(d, self, now), true, nil
		}
	}
	switch a.Kind {
	case Accept, Guess:
	case Decline, Withdraw, Resign:
		if a.Code != "" || a.Count != 0 {
			return View{}, false, games.ErrInvalid
		}
	default:
		return View{}, false, games.ErrInvalid
	}
	if a.Kind == Accept && a.Count != 0 {
		return View{}, false, games.ErrInvalid
	}
	if end, _ := d.settle(now); end != "" {
		return View{}, false, games.ErrNotNow
	}
	rec := d.rec
	rec.Guesses = [2][]string{append([]string(nil), d.rec.Guesses[0]...), append([]string(nil), d.rec.Guesses[1]...)}
	rec.Stamps = append(append([]stamp(nil), d.rec.Stamps...), stamp{Side: me, ClientID: a.ClientID, Fingerprint: fingerprint(a)})
	at := now
	if at.Before(rec.Last) {
		at = rec.Last
	}
	rec.Last, rec.Seq = at, rec.Seq+1
	started := false
	switch a.Kind {
	case Accept:
		if me != 1 || d.games[0] != nil {
			return View{}, false, games.ErrNotNow
		}
		if _, err := d.level.Parse(a.Code); err != nil {
			return View{}, false, games.ErrInvalid
		}
		rec.Secrets[1], started = a.Code, true
	case Decline, Withdraw:
		if d.games[0] != nil || (a.Kind == Decline) != (me == 1) {
			return View{}, false, games.ErrNotNow
		}
		rec.EndedAt = at
		if a.Kind == Decline {
			rec.End = EndDeclined
		} else {
			rec.End = EndWithdrawn
		}
	case Resign:
		if d.games[0] == nil {
			return View{}, false, games.ErrNotNow
		}
		rec.End, rec.EndedAt, rec.Resigner = EndResigned, at, me+1
	case Guess:
		if d.games[0] == nil || d.done(me) {
			return View{}, false, games.ErrNotNow
		}
		if a.Count != d.used(me) {
			return View{}, false, games.ErrStale
		}
		if _, err := d.level.Parse(a.Code); err != nil {
			return View{}, false, games.ErrInvalid
		}
		rec.Guesses[me] = append(rec.Guesses[me], a.Code)
	}
	// A duel whose result can no longer change ends now.
	next, err := load(rec)
	if rec.End == "" {
		decided := rec
		decided.End, decided.EndedAt = EndCompared, at
		if d, derr := load(decided); derr == nil {
			next, err = d, nil
		}
	}
	if err != nil {
		return View{}, false, games.ErrUnavailable
	}
	if err := s.commit(id, next); err != nil {
		return View{}, false, games.ErrUnavailable
	}
	if started {
		s.announce(next, next.players[0], false)
	}
	return s.view(next, self, now), false, nil
}

// Game returns one duel for one of its players.
func (s *Store) Game(p games.Principal, id string) (View, error) {
	return s.game(games.ChildActor(p), id)
}

// GuardianGame is Game for a guardian.
func (s *Store) GuardianGame(g games.GuardianPrincipal, id string) (View, error) {
	return s.game(games.GuardianActor(g), id)
}

func (s *Store) game(a games.Actor, id string) (View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, _, ok := s.authorized(a, id)
	if !ok {
		return View{}, games.ErrForbidden
	}
	return s.view(d, a.Participant(), s.now().UTC()), nil
}

// Latest returns the unfinished duel of a scope, or else its most recent
// one. The second result is false when the scope has no duel.
func (s *Store) Latest(p games.Principal, scope string) (View, bool, error) {
	return s.latest(games.ChildActor(p), scope)
}

// GuardianLatest is Latest for a guardian and one of their children.
func (s *Store) GuardianLatest(g games.GuardianPrincipal, childID string) (View, bool, error) {
	return s.latest(games.GuardianActor(g), games.FamilyScope(g.TenantID, g.GuardianID, childID))
}

func (s *Store) latest(a games.Actor, scope string) (View, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, _, ok := s.access.Allowed(a, scope); !ok {
		return View{}, false, games.ErrForbidden
	}
	now := s.now().UTC()
	var best *duel
	bestOpen := false
	for _, d := range s.duels {
		if d.rec.Scope != scope {
			continue
		}
		end, _ := d.settle(now)
		open := end == ""
		if best == nil || (open && !bestOpen) || (open == bestOpen && (d.rec.Created.After(best.rec.Created) ||
			(d.rec.Created.Equal(best.rec.Created) && d.rec.ID > best.rec.ID))) {
			best, bestOpen = d, open
		}
	}
	if best == nil {
		return View{}, false, nil
	}
	return s.view(best, a.Participant(), now), true, nil
}

// Waiting reports whether the child is waited for in the scope right now:
// invited (invite), or able to guess. It authorizes like Latest.
func (s *Store) Waiting(p games.Principal, scope string, invite bool) bool {
	v, found, err := s.Latest(p, scope)
	if err != nil || !found {
		return false
	}
	if invite {
		return v.YourTurnToAnswer()
	}
	return v.YourTurn()
}

// Compact deletes duels whose relationship no longer exists and duels that
// ended more than games.Retention ago.
func (s *Store) Compact() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now().UTC()
	keep := map[string]*duel{}
	for id, d := range s.duels {
		if !s.access.Exists(d.rec.Scope, d.rec.Family, d.players[0], d.players[1]) {
			continue
		}
		if end, at := d.settle(now); end != "" && !now.Before(at.Add(games.Retention)) {
			continue
		}
		keep[id] = d
	}
	if len(keep) == len(s.duels) {
		return nil
	}
	return s.replace(keep)
}
