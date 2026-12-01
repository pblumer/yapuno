// Command yapuno-web serves the guardian login and family administration portal.
// It only accepts loopback connections and requires HTTPS termination at a
// trusted reverse proxy. It is an engineering preview, not a child pilot.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
	// Quiet times are read in a named time zone; the database is embedded
	// so that the server does not depend on the host's files.
	_ "time/tzdata"

	"github.com/pblumer/yapuno/internal/appearance"
	"github.com/pblumer/yapuno/internal/authz"
	"github.com/pblumer/yapuno/internal/calls"
	"github.com/pblumer/yapuno/internal/chatpage"
	"github.com/pblumer/yapuno/internal/childsession"
	"github.com/pblumer/yapuno/internal/childweb"
	"github.com/pblumer/yapuno/internal/codegames"
	"github.com/pblumer/yapuno/internal/contacts"
	"github.com/pblumer/yapuno/internal/devicepairing"
	"github.com/pblumer/yapuno/internal/erasure"
	"github.com/pblumer/yapuno/internal/familydashboard"
	"github.com/pblumer/yapuno/internal/familystore"
	"github.com/pblumer/yapuno/internal/familyweb"
	"github.com/pblumer/yapuno/internal/fontassets"
	"github.com/pblumer/yapuno/internal/games"
	"github.com/pblumer/yapuno/internal/guardianchat"
	"github.com/pblumer/yapuno/internal/guardiandirectory"
	"github.com/pblumer/yapuno/internal/guardianlock"
	"github.com/pblumer/yapuno/internal/guardianlogin"
	"github.com/pblumer/yapuno/internal/guardianmailer"
	"github.com/pblumer/yapuno/internal/guardiannames"
	"github.com/pblumer/yapuno/internal/guardiansession"
	"github.com/pblumer/yapuno/internal/invitenotice"
	"github.com/pblumer/yapuno/internal/messages"
	"github.com/pblumer/yapuno/internal/pairingweb"
	"github.com/pblumer/yapuno/internal/play"
	"github.com/pblumer/yapuno/internal/practice"
	"github.com/pblumer/yapuno/internal/rating"
	"github.com/pblumer/yapuno/internal/reports"
	"github.com/pblumer/yapuno/internal/signup"
	"github.com/pblumer/yapuno/internal/webpush"
)

// version is set at build time (-ldflags "-X main.version=..."). It is shown
// on the family overview so an operator can tell which build is running.
var version = ""

// reminderInterval is how often unseen reports are checked for a due reminder.
const reminderInterval = 5 * time.Minute

// verifiedSessions invalidates already-issued sessions when guardian identity
// or their last child-scoped grant has been revoked in the authoritative data.
type verifiedSessions struct {
	sessions  *guardiansession.Manager
	directory *guardiandirectory.Directory
}

func (v verifiedSessions) Authenticate(r *http.Request) (familyweb.Session, error) {
	session, err := v.sessions.Authenticate(r)
	if err != nil {
		return familyweb.Session{}, err
	}
	if !v.directory.ActiveGuardian(r.Context(), session.GuardianID, session.TenantID) {
		return familyweb.Session{}, guardiansession.ErrUnauthenticated
	}
	return session, nil
}

// optionalStores enables optional preview features when configured.
type optionalStores struct {
	pairing    *devicepairing.Store
	appearance *appearance.Store
	contacts   *contacts.Store
	messages   *messages.Store
	// guardianLocks enables the emergency lock of a guardian's own access.
	guardianLocks *guardianlock.Store
	// reports lets children report single messages to their own guardians.
	reports *reports.Store
	// signup switches invited self-registration on: guardians invite other
	// families, who register themselves and create their own child profiles.
	// Guardianship is then self-declared; see docs/adr/draft-invited-self-registration.md.
	signup *signup.Store
	// guardianChat lets guardians chat with their own children and with
	// guardians of families whose children are connected to theirs.
	guardianChat *guardianchat.Store
	// guardianNames lets guardians choose a name for their own children and
	// one for guardians of connected families. It needs guardianChat, the
	// only place where these names are shown.
	guardianNames *guardiannames.Store
	// play records which games guardians allow for each child; games stores
	// chess games between approved contacts. games needs play, pairing and
	// contacts.
	play  *play.Settings
	games *games.Store
	// callSettings records whether other children may call a child and the
	// child's quiet time; it needs messages (the children's chat).
	callSettings *calls.Settings
	// relay hands out credentials for the TURN relay that carries calls;
	// callSettings and relay go together.
	relay *calls.Relay
	// practice stores games against the computer; it needs games.
	practice *practice.Store
	// fours stores games of four in a row like games; it needs games.
	// foursPractice stores them against the computer; it needs fours.
	fours         *games.Store
	foursPractice *practice.FoursStore
	// code stores duels of the code-breaking game with codeAccess, its
	// access decision; it needs games. codePractice stores games against
	// the computer; it needs code.
	code         *codegames.Store
	codeAccess   *games.Access
	codePractice *practice.CodeStore
	// ratings keeps each child's private chess rating; it needs games.
	ratings *rating.Store
	// pushKey and push switch content-free notifications to children's
	// devices on; both or neither. See docs/adr/draft-web-push.md.
	pushKey *webpush.Key
	push    *webpush.Store
	// pushClient sends the pushes; nil means webpush.NewClient.
	pushClient webpush.Doer
	// now is the clock for report notices and reminders; nil means time.Now.
	now func() time.Time
}

// inactive names, in German, what this installation does not offer. The
// family overview shows the list.
func (o optionalStores) inactive() []string {
	var out []string
	for _, f := range []struct {
		off  bool
		name string
	}{
		{o.pairing == nil, "Geräte verbinden"},
		{o.contacts == nil, "Kontakte zwischen Familien"},
		{o.messages == nil, "Chat der Kinder"},
		{o.guardianChat == nil, "Chat für Eltern"},
		{o.reports == nil, "Melden"},
		{o.appearance == nil, "Mein Look"},
		{o.guardianLocks == nil, "Notfallsperre"},
		{o.guardianNames == nil, "Namen für Eltern"},
		{o.push == nil, "Benachrichtigungen"},
		{o.signup == nil, "Registrierung per Einladung"},
		{o.games == nil, "Schach"},
		{o.fours == nil, "Vier gewinnt"},
		{o.code == nil, "Codeknacker"},
	} {
		if f.off {
			out = append(out, f.name)
		}
	}
	return out
}

// noConnections and noDevices stand in for the contact and pairing stores
// when those are not configured: nobody is connected, no device is approved.
type noConnections struct{}

func (noConnections) Connections(contacts.Party) []contacts.Connection { return nil }

type noDevices struct{}

func (noDevices) ActiveDevice(string, string, string) (devicepairing.Device, bool) {
	return devicepairing.Device{}, false
}

// childThreads shows a child its conversations with its own guardians.
// Guardians have no display names yet, so they are numbered in a stable order.
type childThreads struct {
	side guardianchat.ChildSide
	// names is nil where guardians have no names.
	names *guardiannames.Store
}

func childPrincipal(s childsession.Session) messages.Principal {
	return messages.Principal{Party: contacts.Party{TenantID: s.TenantID, ChildID: s.ChildID}, DeviceID: s.DeviceID}
}

func (c childThreads) FamilyThreads(s childsession.Session) []childweb.FamilyThread {
	threads := c.side.Threads(childPrincipal(s))
	out := make([]childweb.FamilyThread, 0, len(threads))
	for i, t := range threads {
		name := "Dein Elternteil"
		if len(threads) > 1 {
			name = "Elternteil " + strconv.Itoa(i+1)
		}
		// The name this guardian chose for their own children.
		if c.names != nil {
			if chosen := c.names.Get(t.Peer.TenantID, t.Peer.ID).ForChildren; chosen != "" {
				name = chosen
			}
		}
		out = append(out, childweb.FamilyThread{ID: t.ID, Name: name,
			Guardian: appearance.Subject{Kind: appearance.KindGuardian, TenantID: t.Peer.TenantID, ID: t.Peer.ID}})
	}
	return out
}

// routedMessages sends each request of the child pages to the store that
// owns the conversation: the chat with a guardian, or the chat between
// children. Each store authorizes the request itself.
type routedMessages struct {
	family   guardianchat.ChildSide
	children childweb.Messages // nil when the children's chat is off
}

func (r routedMessages) Send(p messages.Principal, id, clientID, body string) (messages.Message, bool, error) {
	if r.family.Has(p, id) {
		return r.family.Send(p, id, clientID, body)
	}
	if r.children == nil {
		return messages.Message{}, false, messages.ErrForbidden
	}
	return r.children.Send(p, id, clientID, body)
}

func (r routedMessages) History(p messages.Principal, id string, after uint64, limit int) ([]messages.Message, error) {
	if r.family.Has(p, id) {
		return r.family.History(p, id, after, limit)
	}
	if r.children == nil {
		return nil, messages.ErrForbidden
	}
	return r.children.History(p, id, after, limit)
}

func (r routedMessages) Recent(p messages.Principal, id string, limit int) ([]messages.Message, error) {
	if r.family.Has(p, id) {
		return r.family.Recent(p, id, limit)
	}
	if r.children == nil {
		return nil, messages.ErrForbidden
	}
	return r.children.Recent(p, id, limit)
}

const (
	// guardianSessionLifetime is how long a guardian stays signed in.
	guardianSessionLifetime = 30 * time.Minute
	// rememberGuardiansFor applies instead when the guardian asked to stay
	// signed in on a device and a session file is configured.
	rememberGuardiansFor = 30 * 24 * time.Hour
)

// app is the HTTP handler plus the background work that belongs to it.
type app struct {
	handler http.Handler
	// reminder is nil unless guardians are e-mailed about reports.
	reminder *reports.Reminder
	// notifier is nil unless children's devices are sent notifications.
	notifier *webpush.Notifier
}

// notifyingMessages tells the other child's devices once a message between
// two children is stored. A retry of a stored message tells nobody.
type notifyingMessages struct {
	*messages.Store
	contacts *contacts.Store
	notify   func(tenantID, childID, conversationID string)
}

func (m notifyingMessages) Send(p messages.Principal, id, clientID, body string) (messages.Message, bool, error) {
	msg, duplicate, err := m.Store.Send(p, id, clientID, body)
	if err == nil && !duplicate {
		if peer, _, ok := m.contacts.Grant(id, p.Party); ok {
			m.notify(peer.TenantID, peer.ChildID, id)
		}
	}
	return msg, duplicate, err
}

// notifyingGuardianChat tells a child's devices once one of the child's own
// guardians wrote to it. Messages between adults and messages a child writes
// to a guardian tell nobody: guardians have no device binding yet.
type notifyingGuardianChat struct {
	*guardianchat.Store
	notify func(tenantID, childID, conversationID string)
}

func (c notifyingGuardianChat) Send(a guardianchat.Actor, id, clientID, body string) (guardianchat.Message, bool, error) {
	msg, duplicate, err := c.Store.Send(a, id, clientID, body)
	if err != nil || duplicate || a.Participant.Kind != authz.ParticipantAdult {
		return msg, duplicate, err
	}
	for _, t := range c.Store.Threads(a) {
		if t.ID == id && t.Kind == guardianchat.Family && t.Peer.Kind == authz.ParticipantChild {
			c.notify(t.Peer.TenantID, t.Peer.ID, id)
		}
	}
	return msg, duplicate, err
}

// newNotifier builds the push notifier. A device is told about a message
// only if its child may read the conversation now, and about a game only if
// its child may play there and is still waited for, by the rules of the
// store that owns it.
func newNotifier(opt optionalStores, now func() time.Time) (*webpush.Notifier, error) {
	may := func(d webpush.Device, n webpush.Notice) bool {
		party := contacts.Party{TenantID: d.TenantID, ChildID: d.ChildID}
		switch n.Kind {
		case webpush.KindTurn, webpush.KindInvite:
			p := games.Principal{Party: party, DeviceID: d.DeviceID}
			invite := n.Kind == webpush.KindInvite
			return opt.games != nil && opt.games.Waiting(p, n.ID, invite) || opt.fours != nil && opt.fours.Waiting(p, n.ID, invite) ||
				opt.code != nil && opt.code.Waiting(p, n.ID, invite)
		case webpush.KindMessage:
		default:
			return false
		}
		conversationID := n.ID
		p := messages.Principal{Party: party, DeviceID: d.DeviceID}
		if opt.guardianChat != nil && opt.guardianChat.ForChildren().Has(p, conversationID) {
			return true
		}
		return opt.messages != nil && opt.messages.CanRead(p, conversationID)
	}
	client := opt.pushClient
	if client == nil {
		client = webpush.NewClient()
	}
	return webpush.NewNotifier(opt.push, opt.pushKey, may, client, now)
}

// runner is one pass of periodic work.
type runner interface {
	Run(ctx context.Context) int
}

// remindEvery calls the reminder at a fixed interval until ctx ends.
func remindEvery(ctx context.Context, r runner, every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.Run(ctx)
		}
	}
}

// newHandler builds the application and returns only its HTTP handler.
func newHandler(origin string, store *familystore.Store, directory *guardiandirectory.Directory, sender guardianlogin.Sender, sessions *guardiansession.Manager, opt optionalStores) (http.Handler, error) {
	a, err := newApp(origin, store, directory, sender, sessions, opt)
	if err != nil {
		return nil, err
	}
	return a.handler, nil
}

// purgingContacts deletes the messages of a contact from disk as soon as a
// guardian ends that contact. Access already stops with the removal itself;
// a failed purge is retried by the next compaction.
type purgingContacts struct {
	*contacts.Store
	messages *messages.Store     // nil when the children's chat is off
	guardian *guardianchat.Store // nil when the guardians' chat is off
	games    *games.Store        // nil when chess is off
	fours    *games.Store        // nil when four in a row is off
	code     *codegames.Store    // nil when the code-breaking game is off
}

func (p purgingContacts) Remove(guardianID, tenantID, childID, linkID string) error {
	if err := p.Store.Remove(guardianID, tenantID, childID, linkID); err != nil {
		return err
	}
	if p.messages != nil {
		if err := p.messages.Compact(); err != nil {
			log.Printf("message purge after contact removal failed; it will be retried at the next compaction")
		}
	}
	// The children's games end with the contact.
	for _, g := range []*games.Store{p.games, p.fours} {
		if g == nil {
			continue
		}
		if err := g.Compact(); err != nil {
			log.Printf("game purge after contact removal failed; it will be retried at the next compaction")
		}
	}
	if p.code != nil {
		if err := p.code.Compact(); err != nil {
			log.Printf("game purge after contact removal failed; it will be retried at the next compaction")
		}
	}
	// The conversation of the two families' guardians ends with the contact.
	if p.guardian != nil {
		if err := p.guardian.Compact(); err != nil {
			log.Printf("guardian chat purge after contact removal failed; it will be retried at the next compaction")
		}
	}
	return nil
}

// invitedContacts connects the child an invitation names with the child of
// the family that registered through it. The inviting guardian approved by
// naming the child, the new guardian in the last step of the registration;
// the contact store checks the current authority of both.
type invitedContacts struct {
	families interface {
		Cards(guardianID, tenantID string) []familydashboard.ChildCard
	}
	contacts *contacts.Store
	// notify, if set, tells the guardians of the inviting child afterwards.
	notify func(tenantID, childID string)
}

func (c invitedContacts) Inviting(guardianID, tenantID, childID string) (string, bool) {
	for _, card := range c.families.Cards(guardianID, tenantID) {
		if card.ID == childID && card.Permissions.ApproveContacts {
			return card.DisplayName, true
		}
	}
	return "", false
}

func (c invitedContacts) Connect(inviterGuardian, inviterTenant, inviterChild, guardianID, tenantID, childID string) error {
	_, err := c.contacts.Connect(inviterGuardian, contacts.Party{TenantID: inviterTenant, ChildID: inviterChild},
		guardianID, contacts.Party{TenantID: tenantID, ChildID: childID})
	if err == nil && c.notify != nil {
		// The inviting guardian approved before knowing who would register.
		c.notify(inviterTenant, inviterChild)
	}
	return err
}

// invitationsOfChild lets the deletion of one child reach the invitations
// that name it. What a deleted family leaves in the invitation store is
// removed later, once the family is gone.
type invitationsOfChild struct{ invitations *signup.Store }

func (i invitationsOfChild) PurgeChild(tenantID, childID string) error {
	return i.invitations.PurgeChild(tenantID, childID)
}

func (invitationsOfChild) PurgeTenant(string) error { return nil }

// newEraser assembles the deletion of a child or a family from the stores
// this installation runs. The order is fixed by the erasure package: first
// what a child acts with, then the profile, then identities and sessions,
// then what restricts or records guardians, then the message logs.
func newEraser(families *familystore.Store, directory *guardiandirectory.Directory, sessions *guardiansession.Manager, links *guardianlogin.Handler, opt optionalStores) (*erasure.Service, error) {
	cfg := erasure.Config{
		Families:   families,
		Identities: directory,
		SignOut: []func(guardianID, tenantID string){
			func(g, t string) { sessions.RevokeAll(g, t) },
			func(g, t string) { links.Cancel(g, t) },
		},
	}
	// Assign only stores that exist: a typed nil would be a non-nil interface.
	if opt.pairing != nil {
		cfg.Before = append(cfg.Before, erasure.Dependent{Name: "devices", Store: opt.pairing})
	}
	if opt.push != nil {
		cfg.Before = append(cfg.Before, erasure.Dependent{Name: "push subscriptions", Store: opt.push})
	}
	if opt.contacts != nil {
		cfg.Before = append(cfg.Before, erasure.Dependent{Name: "contacts", Store: opt.contacts})
	}
	if opt.reports != nil {
		cfg.Before = append(cfg.Before, erasure.Dependent{Name: "reports", Store: opt.reports})
	}
	if opt.appearance != nil {
		cfg.Before = append(cfg.Before, erasure.Dependent{Name: "looks", Store: opt.appearance})
	}
	if opt.guardianNames != nil {
		cfg.Records = append(cfg.Records, erasure.TenantDependent{Name: "guardian names", Store: opt.guardianNames})
	}
	if opt.signup != nil {
		cfg.Before = append(cfg.Before, erasure.Dependent{Name: "invitations naming the child", Store: invitationsOfChild{opt.signup}})
		cfg.After = append(cfg.After, erasure.TenantDependent{Name: "invitations", Store: opt.signup})
	}
	if opt.guardianLocks != nil {
		cfg.After = append(cfg.After, erasure.TenantDependent{Name: "locks", Store: opt.guardianLocks})
	}
	if opt.play != nil {
		cfg.Before = append(cfg.Before, erasure.Dependent{Name: "game settings", Store: opt.play})
	}
	if opt.callSettings != nil {
		cfg.Before = append(cfg.Before, erasure.Dependent{Name: "call settings", Store: opt.callSettings})
	}
	if opt.practice != nil {
		cfg.Before = append(cfg.Before, erasure.Dependent{Name: "practice games", Store: opt.practice})
	}
	if opt.foursPractice != nil {
		cfg.Before = append(cfg.Before, erasure.Dependent{Name: "practice games of four in a row", Store: opt.foursPractice})
	}
	if opt.codePractice != nil {
		cfg.Before = append(cfg.Before, erasure.Dependent{Name: "practice games of the code-breaking game", Store: opt.codePractice})
	}
	if opt.ratings != nil {
		cfg.Before = append(cfg.Before, erasure.Dependent{Name: "chess ratings", Store: opt.ratings})
	}
	if opt.messages != nil {
		cfg.Logs = append(cfg.Logs, erasure.Log{Name: "the children's chat", Log: opt.messages})
	}
	if opt.games != nil {
		cfg.Logs = append(cfg.Logs, erasure.Log{Name: "chess games", Log: opt.games})
	}
	if opt.fours != nil {
		cfg.Logs = append(cfg.Logs, erasure.Log{Name: "games of four in a row", Log: opt.fours})
	}
	if opt.code != nil {
		cfg.Logs = append(cfg.Logs, erasure.Log{Name: "duels of the code-breaking game", Log: opt.code})
	}
	if opt.guardianChat != nil {
		cfg.Logs = append(cfg.Logs, erasure.Log{Name: "the guardians' chat", Log: opt.guardianChat})
	}
	return erasure.New(cfg)
}

func newApp(origin string, store *familystore.Store, directory *guardiandirectory.Directory, sender guardianlogin.Sender, sessions *guardiansession.Manager, opt optionalStores) (*app, error) {
	if store == nil || directory == nil || sender == nil || sessions == nil {
		return nil, errors.New("missing trusted Yapuno dependency")
	}
	now := opt.now
	if now == nil {
		now = time.Now
	}
	var reminder *reports.Reminder
	if opt.messages != nil && (opt.contacts == nil || opt.pairing == nil) {
		return nil, errors.New("messaging requires the contact and pairing stores")
	}
	if opt.reports != nil && opt.messages == nil {
		return nil, errors.New("reports require messaging")
	}
	if opt.guardianNames != nil && opt.guardianChat == nil {
		return nil, errors.New("guardian names require the guardian chat")
	}
	if (opt.pushKey == nil) != (opt.push == nil) {
		return nil, errors.New("notifications require both the push key and the subscription file")
	}
	var notifier *webpush.Notifier
	if opt.push != nil {
		if opt.pairing == nil || (opt.messages == nil && opt.guardianChat == nil) {
			return nil, errors.New("notifications require device pairing and a chat")
		}
		var err error
		if notifier, err = newNotifier(opt, now); err != nil {
			return nil, err
		}
		// A child is told when it is invited to a game or it is its move.
		for _, store := range []*games.Store{opt.games, opt.fours} {
			if store == nil {
				continue
			}
			store.SetNotifier(func(g games.Notice) {
				kind := webpush.KindTurn
				if g.Invite {
					kind = webpush.KindInvite
				}
				notifier.Send(g.TenantID, g.ChildID, webpush.Notice{Kind: kind, ID: g.Scope})
			})
		}
		if opt.code != nil {
			opt.code.SetNotifier(func(c codegames.Notice) {
				kind := webpush.KindTurn
				if c.Invite {
					kind = webpush.KindInvite
				}
				notifier.Send(c.TenantID, c.ChildID, webpush.Notice{Kind: kind, ID: c.Scope})
			})
		}
	}
	var locker *guardianlock.Locker
	if opt.guardianLocks != nil {
		// From here on every sign-in and every request also checks the lock.
		lockAware, err := directory.WithLocks(opt.guardianLocks)
		if err != nil {
			return nil, err
		}
		directory = lockAware
		notifier, ok := sender.(guardianlock.Notifier)
		if !ok {
			return nil, errors.New("guardian locks require a mailer that can send lock notices")
		}
		if locker, err = guardianlock.NewLocker(opt.guardianLocks, store, directory, notifier); err != nil {
			return nil, err
		}
	}
	loginConfig := guardianlogin.Config{Origin: origin, Directory: directory, Passwords: directory, Sender: sender, Sessions: sessions, EndSessions: sessions, Now: time.Now, PairingPage: opt.pairing != nil}
	inactive := opt.inactive()
	if sessions.Remembers() {
		// The sign-in offers to stay signed in on that device.
		loginConfig.Remembered = sessions
		loginConfig.RememberDays = int(sessions.RememberedFor() / (24 * time.Hour))
		loginConfig.SessionMinutes = int(sessions.Lifetime() / time.Minute)
	} else {
		inactive = append(inactive, "Angemeldet bleiben")
	}
	login, err := guardianlogin.New(loginConfig)
	if err != nil {
		return nil, err
	}
	auth := verifiedSessions{sessions: sessions, directory: directory}
	familyOptions := familyweb.Options{DevicePages: opt.pairing != nil, ContactPages: opt.contacts != nil, SecurityPages: true, Inactive: inactive, Version: version}
	if opt.guardianChat != nil {
		// From here on the chat asks the directory that knows the locks.
		if err := opt.guardianChat.SetGuardians(directory); err != nil {
			return nil, err
		}
		familyOptions.Chat = opt.guardianChat
		if opt.guardianNames != nil {
			familyOptions.Names = opt.guardianNames
		}
	}
	// Assign only a non-nil store: a typed nil pointer would be a non-nil interface.
	var looks familyweb.AppearanceStore
	if opt.appearance != nil {
		looks = opt.appearance
		familyOptions.Looks = looks
	}
	if opt.reports != nil {
		familyOptions.Reports = opt.reports
	}
	var registrationMailer signup.Mailer
	if opt.signup != nil {
		mailer, ok := sender.(signup.Mailer)
		if !ok {
			return nil, errors.New("self-registration requires a mailer that can send registration links")
		}
		registrationMailer = mailer
		familyOptions.Children, familyOptions.InvitePages = store, true
		// Guardians who create families and profiles themselves can also
		// delete them.
		familyOptions.DeletePages = true
	}
	if (opt.callSettings == nil) != (opt.relay == nil) {
		return nil, errors.New("call settings and the relay go together")
	}
	// One switchboard for every call, so that nobody is in two calls: between
	// two children of a contact (switch and quiet times), and in the
	// guardians' conversations (with the own child, between guardians).
	var callAPI chatpage.CallAPI
	if opt.callSettings != nil {
		if opt.messages == nil || opt.contacts == nil || opt.pairing == nil {
			return nil, errors.New("calls require the children's chat")
		}
		familyOptions.CallPages = true
		access, err := calls.NewAccess(opt.contacts, opt.pairing, store, opt.callSettings)
		if err != nil {
			return nil, err
		}
		gates := calls.Gates{access}
		if opt.guardianChat != nil {
			gates = append(gates, guardianCallGate(opt.guardianChat))
		}
		board, err := calls.NewSwitchboard(gates, now)
		if err != nil {
			return nil, err
		}
		callAPI = chatpage.CallAPI{Board: board, Relay: opt.relay, Now: now}
	}
	if opt.games != nil {
		if opt.play == nil || opt.contacts == nil || opt.pairing == nil {
			return nil, errors.New("chess requires game settings, contacts and device pairing")
		}
		familyOptions.GamePages = true
		// Guardians play their own children where the guardians' chat,
		// which shows a child its guardians, is on. The directory knows
		// emergency locks.
		if opt.guardianChat != nil {
			if err := opt.games.EnableFamilies(store, directory); err != nil {
				return nil, err
			}
			familyOptions.FamilyGames = opt.games
		}
	}
	if opt.fours != nil {
		if opt.games == nil {
			return nil, errors.New("four in a row requires chess, whose settings it shares")
		}
		if opt.guardianChat != nil {
			if err := opt.fours.EnableFamilies(store, directory); err != nil {
				return nil, err
			}
			familyOptions.FamilyFours = opt.fours
		}
	}
	if opt.foursPractice != nil && opt.fours == nil {
		return nil, errors.New("practice of four in a row requires four in a row")
	}
	if opt.code != nil {
		if opt.games == nil || opt.codeAccess == nil {
			return nil, errors.New("the code-breaking game requires chess, whose settings it shares, and its access decision")
		}
		if opt.guardianChat != nil {
			if err := opt.codeAccess.EnableFamilies(store, directory); err != nil {
				return nil, err
			}
			familyOptions.FamilyCode = opt.code
		}
	}
	if opt.codePractice != nil && opt.code == nil {
		return nil, errors.New("practice of the code-breaking game requires the code-breaking game")
	}
	if opt.ratings != nil {
		if opt.games == nil {
			return nil, errors.New("ratings require chess")
		}
		opt.games.SetRater(opt.ratings)
		if opt.practice != nil {
			opt.practice.SetRater(opt.ratings)
		}
	}
	if opt.practice != nil && opt.games == nil {
		return nil, errors.New("practice requires chess")
	}
	family, err := familyweb.NewWithOptions(auth, store, familyOptions)
	if err != nil {
		return nil, err
	}
	parsed, err := url.Parse(origin)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	loginRoutes, familyRoutes := login.Routes(), family
	// Self-hosted fonts are public static files; no session is involved.
	mux.Handle(fontassets.Prefix, fontassets.Handler())
	mux.Handle("/login", loginRoutes)
	mux.Handle("/login/", loginRoutes)
	mux.Handle("/family", familyRoutes)
	mux.Handle("/family/", familyRoutes)
	// Sign-out is always available; the emergency lock needs its store.
	securityOptions := familyweb.SecurityOptions{Looks: looks, DeleteFamily: opt.signup != nil}
	if locker != nil {
		securityOptions.Locker = locker
		if opt.pairing != nil {
			securityOptions.Devices = opt.pairing
		}
	}
	securityRoutes, err := familyweb.NewSecurityPages(auth, sessions, login, store, securityOptions)
	if err != nil {
		return nil, err
	}
	mux.Handle("/family/security", securityRoutes)
	mux.Handle("/family/security/", securityRoutes)
	if opt.signup != nil {
		// The lock-aware directory voids invitations of locked guardians.
		joinConfig := signup.Config{Origin: origin, Store: opt.signup, Directory: directory, Families: store, Mailer: registrationMailer, Sessions: sessions, Now: time.Now}
		inviteOptions := familyweb.InviteOptions{Looks: looks}
		if opt.contacts != nil {
			// With contacts an invitation can also connect the children.
			parentsChat := opt.guardianChat != nil
			connections := invitedContacts{families: store, contacts: opt.contacts}
			// The lock-aware directory keeps locked guardians out of the recipients.
			if mailer, ok := sender.(invitenotice.Mailer); ok {
				notifier, err := invitenotice.New(store, directory, mailer)
				if err != nil {
					return nil, err
				}
				connections.notify, inviteOptions.Notice = notifier.Connected, true
			}
			joinConfig.Connections, joinConfig.ParentsChat = connections, parentsChat
			inviteOptions.Connect, inviteOptions.ParentsChat = true, parentsChat
		}
		// The registering guardian may give a name for other adults.
		if opt.guardianNames != nil {
			joinConfig.Names = opt.guardianNames
		}
		join, err := signup.New(joinConfig)
		if err != nil {
			return nil, err
		}
		joinRoutes := join.Routes()
		mux.Handle("/join", joinRoutes)
		mux.Handle("/join/", joinRoutes)
		inviteRoutes, err := familyweb.NewInvitePages(auth, opt.signup, store, origin, inviteOptions)
		if err != nil {
			return nil, err
		}
		mux.Handle("/family/invite", inviteRoutes)
		mux.Handle("/family/invite/", inviteRoutes)
		eraser, err := newEraser(store, directory, sessions, login, opt)
		if err != nil {
			return nil, err
		}
		deleteRoutes, err := familyweb.NewDeletePages(auth, eraser, store, store, sessions, looks)
		if err != nil {
			return nil, err
		}
		mux.Handle("/family/children/delete", deleteRoutes)
		mux.Handle("/family/delete", deleteRoutes)
	}
	if opt.guardianChat != nil {
		// Assign only a store that exists: a typed nil would be a non-nil interface.
		var chosenNames familyweb.GuardianNames
		if opt.guardianNames != nil {
			chosenNames = opt.guardianNames
			nameRoutes, err := familyweb.NewNamePages(auth, opt.guardianNames, looks)
			if err != nil {
				return nil, err
			}
			mux.Handle("/family/name", nameRoutes)
		}
		var guardianChat familyweb.GuardianChat = opt.guardianChat
		if notifier != nil {
			guardianChat = notifyingGuardianChat{Store: opt.guardianChat, notify: notifier.Notify}
		}
		var chatGames, chatFours familyweb.FamilyGames
		if familyOptions.FamilyGames != nil {
			chatGames = opt.games
		}
		if familyOptions.FamilyFours != nil {
			chatFours = opt.fours
		}
		var chatCode familyweb.FamilyCodeDuels
		if familyOptions.FamilyCode != nil {
			chatCode = opt.code
		}
		chatRoutes, err := familyweb.NewChatPagesWithCalls(auth, guardianChat, store, chosenNames, looks, chatGames, chatFours, chatCode, callAPI)
		if err != nil {
			return nil, err
		}
		for _, pattern := range []string{"/family/chat", "/family/chat/", "/family/chat.js", "/family/chat-utils.js", "/family/call.js", "/family/call-utils.js"} {
			mux.Handle(pattern, chatRoutes)
		}
	}
	if opt.appearance != nil {
		lookRoutes, err := familyweb.NewLookPages(auth, opt.appearance)
		if err != nil {
			return nil, err
		}
		mux.Handle("/family/look", lookRoutes)
	}
	if opt.callSettings != nil {
		callRoutes, err := familyweb.NewCallPages(auth, opt.callSettings, store, looks)
		if err != nil {
			return nil, err
		}
		mux.Handle("/family/calls", callRoutes)
	}
	if opt.games != nil {
		gameRoutes, err := familyweb.NewGamePages(auth, opt.play, store, looks)
		if err != nil {
			return nil, err
		}
		mux.Handle("/family/games", gameRoutes)
		if familyOptions.FamilyGames != nil {
			playRoutes, err := familyweb.NewPlayPages(auth, opt.games, store, looks)
			if err != nil {
				return nil, err
			}
			mux.Handle("/family/play/", playRoutes)
			mux.Handle("/family/chess.js", playRoutes)
			mux.Handle("/family/chess-utils.js", playRoutes)
		}
		if familyOptions.FamilyFours != nil {
			foursRoutes, err := familyweb.NewFoursPages(auth, opt.fours, store, looks)
			if err != nil {
				return nil, err
			}
			mux.Handle("/family/fours/", foursRoutes)
			mux.Handle("/family/fours.js", foursRoutes)
		}
		if stores := (familyweb.GameStores{Chess: familyOptions.FamilyGames, Fours: familyOptions.FamilyFours, Code: familyOptions.FamilyCode}); stores.Chess != nil || stores.Fours != nil || stores.Code != nil {
			togetherRoutes, err := familyweb.NewTogetherPages(auth, stores, store, looks)
			if err != nil {
				return nil, err
			}
			mux.Handle("/family/together/", togetherRoutes)
		}
		if familyOptions.FamilyCode != nil {
			codeRoutes, err := familyweb.NewCodePages(auth, opt.code, store, looks)
			if err != nil {
				return nil, err
			}
			mux.Handle("/family/code/", codeRoutes)
			mux.Handle("/family/code.js", codeRoutes)
		}
	}
	if opt.contacts != nil {
		var contactStore familyweb.ContactStore = opt.contacts
		if opt.messages != nil || opt.guardianChat != nil || opt.games != nil {
			contactStore = purgingContacts{Store: opt.contacts, messages: opt.messages, guardian: opt.guardianChat, games: opt.games, fours: opt.fours, code: opt.code}
		}
		var contactRoutes http.Handler
		if opt.reports != nil {
			contactRoutes, err = familyweb.NewContactPagesWithReports(auth, contactStore, store, looks, opt.reports)
		} else {
			contactRoutes, err = familyweb.NewContactPages(auth, contactStore, store, looks)
		}
		if err != nil {
			return nil, err
		}
		mux.Handle("/family/contacts", contactRoutes)
		mux.Handle("/family/contacts/", contactRoutes)
	}
	if opt.pairing != nil {
		deviceRoutes, err := familyweb.NewDevicePages(auth, opt.pairing, store, origin, looks)
		if err != nil {
			return nil, err
		}
		mux.Handle("/family/devices", deviceRoutes)
		mux.Handle("/family/devices/", deviceRoutes)
		lostRoutes, err := familyweb.NewLostDevicePages(auth, opt.pairing, store, looks)
		if err != nil {
			return nil, err
		}
		mux.Handle("/family/devices/lost", lostRoutes)
		childRoutes, err := pairingweb.New(opt.pairing)
		if err != nil {
			return nil, err
		}
		mux.Handle("/pair", childRoutes)
		mux.Handle("/pair/", childRoutes)
		// Paired devices sign in with their bound key; sessions live in this
		// process only and end on restart, after which devices sign in again.
		childSessions, err := childsession.New(opt.pairing, store, time.Now, 12*time.Hour)
		if err != nil {
			return nil, err
		}
		childOptions := childweb.Options{}
		if opt.contacts != nil {
			childOptions.Contacts = opt.contacts
		}
		if opt.appearance != nil {
			childOptions.Looks = opt.appearance
		}
		if opt.messages != nil {
			childOptions.Messages = opt.messages
			if notifier != nil {
				childOptions.Messages = notifyingMessages{Store: opt.messages, contacts: opt.contacts, notify: notifier.Notify}
			}
		}
		if notifier != nil {
			childOptions.Push = childweb.Push{Key: opt.pushKey, Subscriptions: opt.push}
			if notifier != nil {
				childOptions.Push.Notices = notifier
			}
		}
		if opt.games != nil {
			childOptions.Games = opt.games
		}
		if opt.practice != nil {
			childOptions.Practice = opt.practice
		}
		if opt.fours != nil {
			childOptions.Fours = opt.fours
		}
		if callAPI.Enabled() {
			childOptions.Calls = callAPI
		}
		if opt.foursPractice != nil {
			childOptions.FoursPractice = opt.foursPractice
		}
		if opt.code != nil {
			childOptions.Code = opt.code
		}
		if opt.codePractice != nil {
			childOptions.CodePractice = opt.codePractice
		}
		if opt.ratings != nil {
			childOptions.Ratings = opt.ratings
		}
		if opt.reports != nil {
			childOptions.Reports = opt.reports
			// Guardians are e-mailed about a new report when the mailer can
			// do that; the child page then says so. The lock-aware directory
			// keeps locked guardians out of the recipients.
			if mailer, ok := sender.(reports.Mailer); ok {
				announcer, err := reports.NewAnnouncer(store, directory, mailer, now)
				if err != nil {
					return nil, err
				}
				notifying, err := reports.WithNotices(opt.reports, announcer)
				if err != nil {
					return nil, err
				}
				childOptions.Reports, childOptions.ReportNotices = notifying, true
				// Reports no guardian has opened are reminded by a timer.
				if reminder, err = reports.NewReminder(opt.reports, announcer); err != nil {
					return nil, err
				}
			}
		}
		if opt.guardianChat != nil {
			side := opt.guardianChat.ForChildren()
			childOptions.Family = childThreads{side: side, names: opt.guardianNames}
			childOptions.Messages = routedMessages{family: side, children: childOptions.Messages}
		}
		childPages, err := childweb.New(childSessions, store, childOptions)
		if err != nil {
			return nil, err
		}
		mux.Handle("/child", childPages)
		mux.Handle("/child/", childPages)
	}
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/login", http.StatusSeeOther) })
	// Reject host-header poisoning even behind a TLS-terminating reverse proxy.
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != parsed.Host {
			http.Error(w, "Invalid host", http.StatusMisdirectedRequest)
			return
		}
		mux.ServeHTTP(w, r)
	})
	return &app{handler: handler, reminder: reminder, notifier: notifier}, nil
}

func main() {
	origin := flag.String("origin", os.Getenv("YAPUNO_ORIGIN"), "canonical HTTPS origin")
	listen := flag.String("listen", "127.0.0.1:8086", "loopback address for trusted HTTPS reverse proxy")
	storePath := flag.String("families", os.Getenv("YAPUNO_FAMILIES_FILE"), "durable family state file")
	guardiansPath := flag.String("guardians", os.Getenv("YAPUNO_GUARDIANS_FILE"), "offline-provisioned guardian identity file (0600)")
	pairingPath := flag.String("pairing", os.Getenv("YAPUNO_PAIRING_FILE"), "optional private device pairing file")
	contactsPath := flag.String("contacts", os.Getenv("YAPUNO_CONTACTS_FILE"), "optional private file for guardian-approved contacts")
	messagesPath := flag.String("messages", os.Getenv("YAPUNO_MESSAGES_FILE"), "optional private message log; requires pairing and contacts")
	reportsPath := flag.String("reports", os.Getenv("YAPUNO_REPORTS_FILE"), "optional private file for messages children report to their guardians; requires messages")
	guardianLocksPath := flag.String("guardian-locks", os.Getenv("YAPUNO_GUARDIAN_LOCKS_FILE"), "optional private file for emergency locks of guardian access")
	guardianChatPath := flag.String("guardian-chat", os.Getenv("YAPUNO_GUARDIAN_CHAT_FILE"), "optional private log for chats of guardians with their own children and with guardians of connected families")
	namesPath := flag.String("guardian-names", os.Getenv("YAPUNO_GUARDIAN_NAMES_FILE"), "optional private file for the names guardians choose to be shown by; requires the guardian chat")
	sessionsPath := flag.String("guardian-sessions", os.Getenv("YAPUNO_GUARDIAN_SESSIONS_FILE"), "optional private file; lets guardians stay signed in on a device for 30 days, also across restarts")
	signupPath := flag.String("signup", os.Getenv("YAPUNO_SIGNUP_FILE"), "optional private invitation file; switches invited self-registration on (guardianship is then self-declared)")
	callsPath := flag.String("calls", os.Getenv("YAPUNO_CALLS_FILE"), "optional private file for the calls guardians allow per child and their quiet times; requires the message log")
	turnURLs := flag.String("turn-urls", os.Getenv("YAPUNO_TURN_URLS"), "comma-separated turn: or turns: URLs of the relay for calls; requires -calls")
	turnSecretPath := flag.String("turn-secret", os.Getenv("YAPUNO_TURN_SECRET_FILE"), "private file with the relay's shared secret (at least 32 bytes); requires -calls")
	timeZone := flag.String("time-zone", envOr("YAPUNO_TIME_ZONE", "Europe/Zurich"), "IANA time zone in which quiet times are read")
	playPath := flag.String("play", os.Getenv("YAPUNO_PLAY_FILE"), "optional private file for the games guardians allow per child; requires the games log")
	ratingsPath := flag.String("ratings", os.Getenv("YAPUNO_RATINGS_FILE"), "optional private file for each child's private chess rating; requires the games log")
	practicePath := flag.String("practice", os.Getenv("YAPUNO_PRACTICE_FILE"), "optional private file for practice games against the computer; requires the games log")
	foursPath := flag.String("fours", os.Getenv("YAPUNO_FOURS_FILE"), "optional private log of games of four in a row; requires the games log")
	codePath := flag.String("code", os.Getenv("YAPUNO_CODE_FILE"), "optional private file of duels of the code-breaking game; requires the games log")
	codePracticePath := flag.String("code-practice", os.Getenv("YAPUNO_CODE_PRACTICE_FILE"), "optional private file for the code-breaking game against the computer; requires the duel file")
	foursPracticePath := flag.String("fours-practice", os.Getenv("YAPUNO_FOURS_PRACTICE_FILE"), "optional private file for four in a row against the computer; requires the four-in-a-row log")
	gamesPath := flag.String("games", os.Getenv("YAPUNO_GAMES_FILE"), "optional private log of chess games between approved contacts; requires the play file, pairing and contacts")
	appearancePath := flag.String("appearance", os.Getenv("YAPUNO_APPEARANCE_FILE"), "optional private file for saved looks (theme and figure)")
	pushKeyPath := flag.String("push-key", os.Getenv("YAPUNO_PUSH_KEY_FILE"), "optional private VAPID key (0600, create with yapuno-pushkey); requires -push-subscriptions")
	pushPath := flag.String("push-subscriptions", os.Getenv("YAPUNO_PUSH_SUBSCRIPTIONS_FILE"), "optional private file of children's push subscriptions; requires -push-key, pairing and a chat")
	flag.Parse()
	host, _, err := net.SplitHostPort(*listen)
	if err != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() {
		log.Fatal("listen must specify a numeric loopback IP, e.g. 127.0.0.1:8086")
	}
	if *storePath == "" || *guardiansPath == "" {
		log.Fatal("YAPUNO_FAMILIES_FILE and YAPUNO_GUARDIANS_FILE are required")
	}
	store, err := familystore.Open(*storePath)
	if err != nil {
		log.Fatalf("family store unavailable: %v", err)
	}
	directory, err := guardiandirectory.New(*guardiansPath, store)
	if err != nil {
		log.Fatal("guardian directory unavailable or not private (0600)")
	}
	var pairingStore *devicepairing.Store
	if *pairingPath != "" {
		pairingStore, err = devicepairing.Open(*pairingPath, store, time.Now)
		if err != nil {
			log.Fatal("device pairing store unavailable or insecure")
		}
	}
	var appearanceStore *appearance.Store
	if *appearancePath != "" {
		appearanceStore, err = appearance.Open(*appearancePath)
		if err != nil {
			log.Fatal("appearance store unavailable or insecure")
		}
	}
	var contactStore *contacts.Store
	if *contactsPath != "" {
		contactStore, err = contacts.Open(*contactsPath, store, time.Now)
		if err != nil {
			log.Fatal("contact store unavailable or insecure")
		}
	}
	var messageStore *messages.Store
	if *messagesPath != "" {
		if contactStore == nil || pairingStore == nil {
			log.Fatal("YAPUNO_MESSAGES_FILE requires YAPUNO_CONTACTS_FILE and YAPUNO_PAIRING_FILE")
		}
		messageStore, err = messages.Open(*messagesPath, contactStore, pairingStore, store, time.Now)
		if err != nil {
			log.Fatal("message store unavailable, insecure or corrupt")
		}
		defer messageStore.Close()
	}
	var reportStore *reports.Store
	if *reportsPath != "" {
		if messageStore == nil {
			log.Fatal("YAPUNO_REPORTS_FILE requires YAPUNO_MESSAGES_FILE")
		}
		reportStore, err = reports.Open(*reportsPath, messageStore, store, time.Now)
		if err != nil {
			log.Fatal("report store unavailable, insecure or corrupt")
		}
	}
	var guardianLocks *guardianlock.Store
	if *guardianLocksPath != "" {
		guardianLocks, err = guardianlock.Open(*guardianLocksPath, time.Now)
		if err != nil {
			log.Fatal("guardian lock store unavailable or insecure")
		}
	}
	var guardianChatStore *guardianchat.Store
	if *guardianChatPath != "" {
		var connections guardianchat.Contacts = noConnections{}
		if contactStore != nil {
			connections = contactStore
		}
		var approved guardianchat.Devices = noDevices{}
		if pairingStore != nil {
			approved = pairingStore
		}
		guardianChatStore, err = guardianchat.Open(*guardianChatPath, store, connections, directory, approved, time.Now)
		if err != nil {
			log.Fatal("guardian chat log unavailable, insecure or corrupt")
		}
		defer guardianChatStore.Close()
	}
	var guardianNameStore *guardiannames.Store
	if *namesPath != "" {
		if guardianChatStore == nil {
			log.Fatal("YAPUNO_GUARDIAN_NAMES_FILE requires YAPUNO_GUARDIAN_CHAT_FILE")
		}
		guardianNameStore, err = guardiannames.Open(*namesPath)
		if err != nil {
			log.Fatal("guardian names file unavailable, insecure or corrupt")
		}
	}
	var signupStore *signup.Store
	if *signupPath != "" {
		signupStore, err = signup.Open(*signupPath, time.Now)
		if err != nil {
			log.Fatal("invitation store unavailable, insecure or corrupt")
		}
		log.Printf("invited self-registration is ON: guardianship is self-declared and not verified; use synthetic profiles only")
	}
	var callSettings *calls.Settings
	var relay *calls.Relay
	if *callsPath != "" {
		if messageStore == nil {
			log.Fatal("YAPUNO_CALLS_FILE requires YAPUNO_MESSAGES_FILE")
		}
		loc, err := time.LoadLocation(*timeZone)
		if err != nil || *timeZone == "" || *timeZone == "Local" {
			log.Fatal("YAPUNO_TIME_ZONE must be an IANA time zone name")
		}
		if callSettings, err = calls.OpenSettings(*callsPath, store, loc); err != nil {
			log.Fatal("call settings unavailable, insecure or corrupt")
		}
		secret, err := readPrivateSecret(*turnSecretPath)
		if err != nil {
			log.Fatal("YAPUNO_CALLS_FILE requires YAPUNO_TURN_SECRET_FILE: a private file with at least 32 bytes")
		}
		var urls []string
		for _, u := range strings.Split(*turnURLs, ",") {
			if u = strings.TrimSpace(u); u != "" {
				urls = append(urls, u)
			}
		}
		if relay, err = calls.NewRelay(urls, secret, 10*time.Minute); err != nil {
			log.Fatal("YAPUNO_CALLS_FILE requires YAPUNO_TURN_URLS with turn: or turns: URLs")
		}
	} else if *turnURLs != "" || *turnSecretPath != "" {
		log.Fatal("YAPUNO_TURN_URLS and YAPUNO_TURN_SECRET_FILE require YAPUNO_CALLS_FILE")
	}
	var playSettings *play.Settings
	var gameStore *games.Store
	if (*playPath == "") != (*gamesPath == "") {
		log.Fatal("YAPUNO_PLAY_FILE and YAPUNO_GAMES_FILE are needed together")
	}
	if *gamesPath != "" {
		if contactStore == nil || pairingStore == nil {
			log.Fatal("YAPUNO_GAMES_FILE requires YAPUNO_CONTACTS_FILE and YAPUNO_PAIRING_FILE")
		}
		if playSettings, err = play.OpenSettings(*playPath, store); err != nil {
			log.Fatal("play settings unavailable, insecure or corrupt")
		}
		if gameStore, err = games.Open(*gamesPath, contactStore, pairingStore, store, playSettings, time.Now); err != nil {
			log.Fatal("game log unavailable, insecure or corrupt")
		}
		defer gameStore.Close()
	}
	var ratingStore *rating.Store
	if *ratingsPath != "" {
		if gameStore == nil {
			log.Fatal("YAPUNO_RATINGS_FILE requires YAPUNO_PLAY_FILE and YAPUNO_GAMES_FILE")
		}
		if ratingStore, err = rating.Open(*ratingsPath, time.Now); err != nil {
			log.Fatal("ratings file unavailable, insecure or corrupt")
		}
	}
	var practiceStore *practice.Store
	if *practicePath != "" {
		if gameStore == nil {
			log.Fatal("YAPUNO_PRACTICE_FILE requires YAPUNO_PLAY_FILE and YAPUNO_GAMES_FILE")
		}
		if practiceStore, err = practice.Open(*practicePath, pairingStore, store, playSettings, time.Now); err != nil {
			log.Fatal("practice file unavailable, insecure or corrupt")
		}
	}
	var foursStore *games.Store
	if *foursPath != "" {
		if gameStore == nil {
			log.Fatal("YAPUNO_FOURS_FILE requires YAPUNO_PLAY_FILE and YAPUNO_GAMES_FILE")
		}
		if foursStore, err = games.OpenVariant(games.Fours, *foursPath, contactStore, pairingStore, store, playSettings, time.Now); err != nil {
			log.Fatal("four-in-a-row log unavailable, insecure or corrupt")
		}
		defer foursStore.Close()
	}
	var foursPracticeStore *practice.FoursStore
	if *foursPracticePath != "" {
		if foursStore == nil {
			log.Fatal("YAPUNO_FOURS_PRACTICE_FILE requires YAPUNO_FOURS_FILE")
		}
		if foursPracticeStore, err = practice.OpenFours(*foursPracticePath, pairingStore, store, playSettings, time.Now); err != nil {
			log.Fatal("four-in-a-row practice file unavailable, insecure or corrupt")
		}
	}
	var codeStore *codegames.Store
	var codeAccess *games.Access
	if *codePath != "" {
		if gameStore == nil {
			log.Fatal("YAPUNO_CODE_FILE requires YAPUNO_PLAY_FILE and YAPUNO_GAMES_FILE")
		}
		if codeAccess, err = games.NewAccess(play.GameCode, contactStore, pairingStore, store, playSettings); err != nil {
			log.Fatal("code-breaking game unavailable")
		}
		if codeStore, err = codegames.Open(*codePath, codeAccess, time.Now); err != nil {
			log.Fatal("code-breaking duel file unavailable, insecure or corrupt")
		}
	}
	var codePracticeStore *practice.CodeStore
	if *codePracticePath != "" {
		if codeStore == nil {
			log.Fatal("YAPUNO_CODE_PRACTICE_FILE requires YAPUNO_CODE_FILE")
		}
		if codePracticeStore, err = practice.OpenCode(*codePracticePath, pairingStore, store, playSettings, time.Now); err != nil {
			log.Fatal("code-breaking practice file unavailable, insecure or corrupt")
		}
	}
	var pushKey *webpush.Key
	var pushStore *webpush.Store
	if *pushKeyPath != "" || *pushPath != "" {
		if *pushKeyPath == "" || *pushPath == "" || pairingStore == nil {
			log.Fatal("YAPUNO_PUSH_KEY_FILE and YAPUNO_PUSH_SUBSCRIPTIONS_FILE go together and require YAPUNO_PAIRING_FILE")
		}
		if pushKey, err = webpush.LoadKey(*pushKeyPath, *origin); err != nil {
			log.Fatal("push key unavailable or not private (0600), or the origin is not an HTTPS origin")
		}
		if pushStore, err = webpush.Open(*pushPath, pairingStore); err != nil {
			log.Fatal("push subscription store unavailable, insecure or corrupt")
		}
	}
	smtpPort := 465
	sender, err := guardianmailer.New(guardianmailer.Config{
		Host: os.Getenv("YAPUNO_SMTP_HOST"), Port: smtpPort,
		Username: os.Getenv("YAPUNO_SMTP_USER"), Password: os.Getenv("YAPUNO_SMTP_PASSWORD"),
		From: os.Getenv("YAPUNO_SMTP_FROM"),
	})
	if err != nil {
		log.Fatal("invalid SMTP configuration; TLS 465 is required")
	}
	sessions, err := guardiansession.New(time.Now, guardianSessionLifetime)
	if err != nil {
		log.Fatal(err)
	}
	if *sessionsPath != "" {
		if err := sessions.Remember(*sessionsPath, rememberGuardiansFor); err != nil {
			log.Fatal("guardian session file unavailable, insecure or corrupt")
		}
	}
	application, err := newApp(*origin, store, directory, sender, sessions, optionalStores{pairing: pairingStore, appearance: appearanceStore, contacts: contactStore, messages: messageStore, guardianLocks: guardianLocks, reports: reportStore, signup: signupStore, guardianChat: guardianChatStore, guardianNames: guardianNameStore, play: playSettings, callSettings: callSettings, relay: relay, games: gameStore, practice: practiceStore, fours: foursStore, foursPractice: foursPracticeStore, code: codeStore, codeAccess: codeAccess, codePractice: codePracticeStore, ratings: ratingStore, pushKey: pushKey, push: pushStore})
	if err != nil {
		log.Fatalf("invalid HTTPS origin or dependencies: %v", err)
	}
	listener, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatal(err)
	}
	server := &http.Server{Handler: application.handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 25 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 16}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if application.reminder != nil {
		go remindEvery(ctx, application.reminder, reminderInterval)
	}
	if application.notifier != nil {
		go application.notifier.Run(ctx)
	}
	go func() {
		<-ctx.Done()
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(closeCtx)
	}()
	log.Printf("Yapuno preview listening on %s behind HTTPS proxy for %s (no child pilot)", listener.Addr(), *origin)
	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

// envOr returns the environment variable or, when it is unset or empty, the
// default.
func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

// readPrivateSecret reads a secret from a private regular file (no symbolic
// link, not readable by others) and trims a final line break.
func readPrivateSecret(path string) ([]byte, error) {
	if path == "" {
		return nil, errors.New("no secret file")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 4096 {
		return nil, errors.New("secret file must be a small private regular file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	data = []byte(strings.TrimRight(string(data), "\r\n"))
	if len(data) < 32 {
		return nil, errors.New("secret too short")
	}
	return data, nil
}

// guardianCallGate admits calls in the guardians' conversations exactly as
// the chat admits messages: the conversation must be one the participant
// may use right now (grants, locks, profiles and, for a child, its device).
func guardianCallGate(chat *guardianchat.Store) calls.ThreadGate {
	return calls.ThreadGate{Lookup: func(p calls.Principal, scope string) (authz.Participant, bool) {
		actor := guardianchat.Actor{Participant: p.Who}
		if p.Who.Kind == authz.ParticipantChild {
			actor.DeviceID = p.DeviceID
		}
		for _, th := range chat.Threads(actor) {
			if th.ID == scope {
				return th.Peer, true
			}
		}
		return authz.Participant{}, false
	}}
}
