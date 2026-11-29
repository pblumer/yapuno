// Package guardianlogin signs guardians in with their email address and a
// password. A one-time link sent to the address lets a guardian choose a
// password the first time and whenever they forgot it. It requires trusted,
// pre-provisioned guardian identities; neither the address nor the password
// is evidence of guardianship.
package guardianlogin

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"html/template"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pblumer/yapuno/internal/guardianpassword"
	"github.com/pblumer/yapuno/internal/publicpage"
	"github.com/pblumer/yapuno/internal/sameorigin"
)

// Principal is resolved from authoritative, independently provisioned records.
// It must never be derived from an untrusted login form or email message.
type Principal struct {
	GuardianID string
	TenantID   string
	Email      string
	Active     bool
	// PasswordHash is the stored Argon2id hash, empty while the guardian has
	// not chosen a password.
	PasswordHash string
}

type Directory interface {
	LookupGuardian(ctx context.Context, normalizedEmail string) (Principal, error)
}

// PasswordStore keeps the password hash of a guardian. SetPassword is only
// called for a guardian who has just been authenticated by a link.
type PasswordStore interface {
	SetPassword(guardianID, tenantID, passwordHash string) error
}

// SessionEnder ends every session of one guardian, remembered ones included.
// A new password signs the guardian out on every other device.
type SessionEnder interface {
	RevokeAll(guardianID, tenantID string) int
}

// Sender delivers the one-time link with which a guardian chooses a password.
type Sender interface {
	SendSignInLink(ctx context.Context, email, link string) error
}

type SessionIssuer interface {
	IssueVerified(w http.ResponseWriter, guardianID, tenantID string) error
}

// RememberedIssuer issues a session that lasts for days on the device that
// signs in. It must make the session durable before it sets a cookie.
type RememberedIssuer interface {
	IssueRemembered(w http.ResponseWriter, guardianID, tenantID string) error
}

type Config struct {
	Origin      string
	Directory   Directory
	Passwords   PasswordStore
	Sender      Sender
	Sessions    SessionIssuer
	EndSessions SessionEnder
	Now         func() time.Time
	// Remembered is optional. With it the sign-in offers to stay signed in
	// on this device for RememberDays; SessionMinutes is how long an
	// ordinary session lasts, so the page can say what the alternative is.
	Remembered     RememberedIssuer
	RememberDays   int
	SessionMinutes int
	// PairingPage says that /pair exists, so the sign-in page can lead a
	// child's device there.
	PairingPage bool
}

type challenge struct {
	email      string
	guardianID string
	tenantID   string
	expires    time.Time
}

// failures counts wrong passwords for one address within a window.
type failures struct {
	count int
	since time.Time
}

// Handler stores pending links and failed attempts in memory and is intended
// for a single-process prototype. Use a shared atomic store before scaling
// horizontally.
type Handler struct {
	cfg     Config
	css     template.CSS
	mu      sync.Mutex
	pending map[[32]byte]challenge
	recent  map[string]time.Time
	failed  map[string]failures
}

const (
	linkTTL       = 10 * time.Minute
	emailCooldown = 60 * time.Second
	maxPending    = 10000
	// After maxFailures wrong passwords within failureWindow, the address
	// cannot sign in with a password until the window has passed. A new
	// password chosen through a link ends the pause at once.
	maxFailures   = 10
	failureWindow = 15 * time.Minute
)

func New(cfg Config) (*Handler, error) {
	u, err := url.Parse(cfg.Origin)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || u.Opaque != "" ||
		cfg.Directory == nil || cfg.Passwords == nil || cfg.Sender == nil || cfg.Sessions == nil || cfg.EndSessions == nil || cfg.Now == nil {
		return nil, errors.New("invalid guardian login configuration")
	}
	if (cfg.Remembered == nil) != (cfg.RememberDays == 0) || cfg.RememberDays < 0 || cfg.RememberDays > 31 || (cfg.Remembered != nil && cfg.SessionMinutes < 1) {
		return nil, errors.New("invalid policy for remembered guardian sessions")
	}
	css, err := publicpage.Styles()
	if err != nil {
		return nil, err
	}
	return &Handler{cfg: cfg, css: css, pending: make(map[[32]byte]challenge), recent: make(map[string]time.Time), failed: make(map[string]failures)}, nil
}

func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /login", h.showForm)
	mux.HandleFunc("POST /login", h.signIn)
	mux.HandleFunc("GET /login/reset", h.showReset)
	mux.HandleFunc("POST /login/request", h.requestLink)
	mux.HandleFunc("GET /login/verify", h.showChoose)
	mux.HandleFunc("POST /login/verify", h.choosePassword)
	return mux
}

func secureHeaders(w http.ResponseWriter) { publicpage.Headers(w) }

// loginNotices are the only texts the login page can be asked to show.
var loginNotices = map[string]string{
	"signed-out":            "Du bist abgemeldet.",
	"signed-out-everywhere": "Du bist überall abgemeldet. Noch nicht benutzte Links zum Festlegen des Passworts sind ungültig.",
	// Shown after a guardian deleted their own family.
	"family-deleted":            "Eure Familie ist gelöscht. Du bist abgemeldet.",
	"family-deleted-incomplete": "Eure Familie ist gelöscht und du bist abgemeldet. Einzelne Angaben konnten nicht entfernt werden; wende dich an den Betreiber dieser Yapuno-Installation.",
}

// remember renders the choice to stay signed in, where the installation
// offers it. Nothing is ticked for the guardian.
const remember = `{{if .Days}}<label class="yp-check"><input type="checkbox" name="remember" value="yes"> <span>Auf diesem Gerät {{.Days}} Tage angemeldet bleiben</span></label>
<p class="yp-muted">Setze den Haken nur auf einem Gerät, das nur du benutzt. Ohne Haken wirst du nach {{.Minutes}} Minuten abgemeldet. Unter «Sicherheit und Abmelden» meldest du dich jederzeit überall ab.</p>{{end}}`

var loginForm = template.Must(template.New("login").Parse(publicpage.Open + `
<h1>Bei Yapuno anmelden</h1>
{{if .Notice}}<p class="yp-status" role="status">{{.Notice}}</p>{{end}}
{{if .Error}}<p class="yp-status" role="alert">{{.Error}}</p>{{end}}
<p class="yp-muted">Für Eltern, die bei Yapuno schon registriert sind.</p>
<section aria-labelledby="yp-login"><h2 id="yp-login">Mit E-Mail und Passwort</h2>
<form method="post" action="/login"><label class="yp-field">E-Mail-Adresse<input type="email" name="email" autocomplete="username" required maxlength="254" value="{{.Email}}"></label>
<label class="yp-field">Passwort<input type="password" name="password" autocomplete="current-password" required maxlength="128"></label>
` + remember + `<button type="submit">Anmelden</button></form>
<p><a class="yp-link" href="/login/reset">Passwort vergessen oder noch keines?</a></p></section>
{{if .Pairing}}<section aria-labelledby="yp-child"><h2 id="yp-child">Handy oder Tablet eines Kindes?</h2>
<p class="yp-muted">Kinder melden sich nicht mit einer E-Mail-Adresse an. Ihr Gerät wird einmal mit einem Code verbunden.</p>
<p><a class="yp-link" href="/pair">Gerät eines Kindes verbinden</a></p></section>{{end}}
` + publicpage.Close))

var resetForm = template.Must(template.New("reset").Parse(publicpage.Open + `
<h1>Passwort festlegen</h1>
<p class="yp-muted">Du hast dein Passwort vergessen oder noch keines? Wir schicken dir einen Link. Damit legst du ein neues Passwort fest.</p>
<section aria-labelledby="yp-reset"><h2 id="yp-reset">Link anfordern</h2>
<form method="post" action="/login/request"><label class="yp-field">E-Mail-Adresse<input type="email" name="email" autocomplete="email" required maxlength="254"></label><button type="submit">Link senden</button></form></section>
<p><a class="yp-link" href="/login">Zurück zur Anmeldung</a></p>
` + publicpage.Close))

var messagePage = template.Must(template.New("message").Parse(publicpage.Open + `
<h1>{{.Title}}</h1>
<p class="yp-status" role="{{.Role}}">{{.Text}}</p>
{{if .Detail}}<p class="yp-muted">{{.Detail}}</p>{{end}}
<p><a class="yp-link" href="/login">Zur Anmeldung</a></p>
` + publicpage.Close))

// message answers with a fixed German text. role is "status" or "alert".
func (h *Handler) message(w http.ResponseWriter, status int, role, title, text, detail string) {
	w.WriteHeader(status)
	_ = messagePage.Execute(w, struct {
		Title, Role, Text, Detail string
		CSS                       template.CSS
	}{title, role, text, detail, h.css})
}

func (h *Handler) invalidLink(w http.ResponseWriter) {
	h.message(w, http.StatusForbidden, "alert", "Link ungültig", "Dieser Link ist ungültig oder abgelaufen.",
		"Links zum Festlegen des Passworts gelten 10 Minuten und nur einmal. Fordere einen neuen an.")
}

// loginPage renders the sign-in form. email is shown again after a failed
// attempt; the password never is.
func (h *Handler) loginPage(w http.ResponseWriter, status int, notice, problem, email string) {
	w.WriteHeader(status)
	_ = loginForm.Execute(w, struct {
		Title, Notice, Error, Email string
		Days, Minutes               int
		Pairing                     bool
		CSS                         template.CSS
	}{"Anmeldung", notice, problem, email, h.cfg.RememberDays, h.cfg.SessionMinutes, h.cfg.PairingPage, h.css})
}

func (h *Handler) showForm(w http.ResponseWriter, r *http.Request) {
	secureHeaders(w)
	notice := ""
	// Only a single, known key selects a text; the query is never rendered.
	if values := r.URL.Query()["notice"]; len(values) == 1 {
		notice = loginNotices[values[0]]
	}
	h.loginPage(w, http.StatusOK, notice, "", "")
}

func (h *Handler) showReset(w http.ResponseWriter, r *http.Request) {
	secureHeaders(w)
	_ = resetForm.Execute(w, struct {
		Title string
		CSS   template.CSS
	}{"Passwort festlegen", h.css})
}

func normalizeEmail(raw string) (string, bool) {
	email := strings.ToLower(strings.TrimSpace(raw))
	if len(email) > 254 || email == "" || strings.ContainsAny(email, "\r\n\x00") {
		return "", false
	}
	parsed, err := mail.ParseAddress(email)
	return email, err == nil && parsed.Address == email && parsed.Name == "" && strings.Count(email, "@") == 1
}

func randomToken() (string, error) {
	var token [32]byte
	if _, err := rand.Read(token[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(token[:]), nil
}

// admitted reports whether a principal from the directory may sign in as
// the guardian of this address.
func admitted(p Principal, email string) bool {
	return p.Active && p.GuardianID != "" && p.TenantID != "" && strings.EqualFold(p.Email, email)
}

// paused reports whether an address has used up its attempts.
func (h *Handler) paused(email string, now time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	f, exists := h.failed[email]
	if exists && !now.Before(f.since.Add(failureWindow)) {
		delete(h.failed, email)
		return false
	}
	return exists && f.count >= maxFailures
}

// fail counts a wrong password. It returns false when no more addresses can
// be tracked; the caller then refuses, so that the limit cannot be escaped
// by filling the table.
func (h *Handler) fail(email string, now time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	f, exists := h.failed[email]
	if !exists || !now.Before(f.since.Add(failureWindow)) {
		if len(h.failed) >= maxPending {
			for address, item := range h.failed {
				if !now.Before(item.since.Add(failureWindow)) {
					delete(h.failed, address)
				}
			}
			if len(h.failed) >= maxPending {
				return false
			}
		}
		f = failures{since: now}
	}
	f.count++
	h.failed[email] = f
	return true
}

func (h *Handler) forgive(email string) {
	h.mu.Lock()
	delete(h.failed, email)
	h.mu.Unlock()
}

func (h *Handler) signIn(w http.ResponseWriter, r *http.Request) {
	secureHeaders(w)
	// A form of another site must not sign this browser in, not even into an
	// account the other site knows the password of.
	if !sameorigin.Request(r) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil || len(r.PostForm["email"]) != 1 || len(r.PostForm["password"]) != 1 || len(r.PostForm["remember"]) > 1 {
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return
	}
	email, ok := normalizeEmail(r.PostForm.Get("email"))
	password := r.PostForm.Get("password")
	if !ok || password == "" {
		h.loginPage(w, http.StatusBadRequest, "", "Gib deine E-Mail-Adresse und dein Passwort ein.", "")
		return
	}
	now := h.cfg.Now()
	if h.paused(email, now) {
		h.loginPage(w, http.StatusTooManyRequests, "", "Zu viele falsche Versuche. Warte "+strconv.Itoa(int(failureWindow/time.Minute))+" Minuten oder lege über «Passwort vergessen» ein neues fest.", email)
		return
	}
	principal, err := h.cfg.Directory.LookupGuardian(r.Context(), email)
	if err != nil {
		h.message(w, http.StatusServiceUnavailable, "alert", "Nicht möglich", "Die Anmeldung ist gerade nicht möglich.", "Versuche es in einer Minute noch einmal.")
		return
	}
	// Unknown addresses and guardians without a password are checked against
	// a stand-in hash: the answer and its timing do not tell them apart.
	stored := ""
	if admitted(principal, email) {
		stored = principal.PasswordHash
	}
	match, err := guardianpassword.Verify(r.Context(), stored, password)
	if err != nil {
		h.message(w, http.StatusServiceUnavailable, "alert", "Nicht möglich", "Die Anmeldung ist gerade nicht möglich.", "Versuche es in einer Minute noch einmal.")
		return
	}
	if !match {
		if !h.fail(email, now) {
			h.message(w, http.StatusServiceUnavailable, "alert", "Nicht möglich", "Die Anmeldung ist gerade nicht möglich.", "Versuche es in einer Minute noch einmal.")
			return
		}
		h.loginPage(w, http.StatusUnauthorized, "", "E-Mail-Adresse oder Passwort stimmt nicht. Noch kein Passwort? Lege über «Passwort vergessen» eines fest.", email)
		return
	}
	h.forgive(email)
	h.issue(w, r, principal, r.PostForm.Get("remember") == "yes", "/family")
}

// issue signs the guardian in on this device and sends them to target. With
// remember it tries a remembered session first and says so if that failed.
func (h *Handler) issue(w http.ResponseWriter, r *http.Request, p Principal, remember bool, target string) {
	if remember && h.cfg.Remembered != nil {
		if err := h.cfg.Remembered.IssueRemembered(w, p.GuardianID, p.TenantID); err == nil {
			http.Redirect(w, r, target, http.StatusSeeOther)
			return
		}
		// Sign the guardian in for the ordinary time and say that staying
		// signed in did not work.
		target = "/family?done=not-remembered"
	}
	if err := h.cfg.Sessions.IssueVerified(w, p.GuardianID, p.TenantID); err != nil {
		h.message(w, http.StatusServiceUnavailable, "alert", "Nicht möglich", "Die Anmeldung ist gerade nicht möglich.", "Versuche es in einer Minute noch einmal.")
		return
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func (h *Handler) requestLink(w http.ResponseWriter, r *http.Request) {
	secureHeaders(w)
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	if err := r.ParseForm(); err != nil || len(r.PostForm["email"]) != 1 {
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return
	}
	email, ok := normalizeEmail(r.PostForm.Get("email"))
	if !ok {
		h.message(w, http.StatusBadRequest, "alert", "Adresse prüfen", "Das ist keine gültige E-Mail-Adresse.", "Gib die Adresse ohne Namen und ohne Leerzeichen ein.")
		return
	}
	// Same generic response for provisioned and unknown email accounts.
	defer h.message(w, http.StatusOK, "status", "Schau in dein Postfach", "Falls diese Adresse zugelassen ist, erhältst du einen Link, mit dem du dein Passwort festlegst.",
		"Der Link gilt 10 Minuten und nur einmal. Keine E-Mail erhalten? Prüfe den Spam-Ordner oder fordere in einer Minute einen neuen Link an.")
	now := h.cfg.Now()
	h.mu.Lock()
	if last, exists := h.recent[email]; exists && now.Sub(last) < emailCooldown {
		h.mu.Unlock()
		return
	}
	if len(h.recent) >= maxPending {
		for address, last := range h.recent {
			if now.Sub(last) >= emailCooldown {
				delete(h.recent, address)
			}
		}
		if len(h.recent) >= maxPending {
			h.mu.Unlock()
			return
		}
	}
	if len(h.pending) >= maxPending {
		for digest, item := range h.pending {
			if !now.Before(item.expires) {
				delete(h.pending, digest)
			}
		}
		if len(h.pending) >= maxPending {
			h.mu.Unlock()
			return
		}
	}
	h.recent[email] = now
	h.mu.Unlock()
	principal, err := h.cfg.Directory.LookupGuardian(r.Context(), email)
	if err != nil || !admitted(principal, email) {
		return
	}
	token, err := randomToken()
	if err != nil {
		return
	}
	digest := sha256.Sum256([]byte(token))
	h.mu.Lock()
	h.pending[digest] = challenge{email: email, guardianID: principal.GuardianID, tenantID: principal.TenantID, expires: now.Add(linkTTL)}
	h.mu.Unlock()
	link := strings.TrimRight(h.cfg.Origin, "/") + "/login/verify?token=" + url.QueryEscape(token)
	if err := h.cfg.Sender.SendSignInLink(r.Context(), email, link); err != nil {
		h.mu.Lock()
		delete(h.pending, digest)
		h.mu.Unlock()
	}
}

var choose = template.Must(template.New("choose").Parse(publicpage.Open + `
<h1>Neues Passwort festlegen</h1>
{{if .Error}}<p class="yp-status" role="alert">{{.Error}}</p>{{end}}
<p class="yp-muted">Für {{.Email}}. Das Passwort braucht mindestens {{.Min}} Zeichen; Leerzeichen sind erlaubt. Ein Satz, den du dir leicht merken kannst, eignet sich gut. Mit dem Speichern wirst du auf allen anderen Geräten abgemeldet.</p>
<section aria-labelledby="yp-finish"><h2 id="yp-finish">Letzter Schritt</h2>
<form method="post" action="/login/verify"><input type="hidden" name="token" value="{{.Token}}"><input type="email" autocomplete="username" value="{{.Email}}" hidden readonly>
<label class="yp-field">Neues Passwort<input type="password" name="password" autocomplete="new-password" required minlength="{{.Min}}" maxlength="{{.Max}}"></label>
<label class="yp-field">Neues Passwort wiederholen<input type="password" name="password_repeat" autocomplete="new-password" required minlength="{{.Min}}" maxlength="{{.Max}}"></label>
` + remember + `<button type="submit">Passwort speichern und anmelden</button></form></section>
` + publicpage.Close))

func (h *Handler) choosePage(w http.ResponseWriter, status int, token, email, problem string) {
	w.WriteHeader(status)
	_ = choose.Execute(w, struct {
		Title, Token, Email, Error string
		Days, Minutes, Min, Max    int
		CSS                        template.CSS
	}{"Passwort festlegen", token, email, problem, h.cfg.RememberDays, h.cfg.SessionMinutes, guardianpassword.MinLength, guardianpassword.MaxLength, h.css})
}

// lookup returns the pending link a token stands for without spending it.
func (h *Handler) lookup(token string) (challenge, [32]byte, bool) {
	decoded, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(decoded) != 32 || len(token) != 43 {
		return challenge{}, [32]byte{}, false
	}
	digest := sha256.Sum256([]byte(token))
	h.mu.Lock()
	ch, exists := h.pending[digest]
	h.mu.Unlock()
	return ch, digest, exists && h.cfg.Now().Before(ch.expires)
}

// showChoose shows the form of a link. Showing it spends nothing, so a mail
// program that opens links in advance does not use them up.
func (h *Handler) showChoose(w http.ResponseWriter, r *http.Request) {
	secureHeaders(w)
	tokens := r.URL.Query()["token"]
	if len(tokens) != 1 {
		http.Error(w, "Invalid link", http.StatusBadRequest)
		return
	}
	ch, _, ok := h.lookup(tokens[0])
	if !ok {
		h.invalidLink(w)
		return
	}
	h.choosePage(w, http.StatusOK, tokens[0], ch.email, "")
}

// passwordProblems explains why a password is refused, in the words of the page.
var passwordProblems = map[error]string{
	guardianpassword.ErrTooShort:  "Das Passwort ist zu kurz. Es braucht mindestens " + strconv.Itoa(guardianpassword.MinLength) + " Zeichen.",
	guardianpassword.ErrTooLong:   "Das Passwort ist zu lang. Es darf höchstens " + strconv.Itoa(guardianpassword.MaxLength) + " Zeichen haben.",
	guardianpassword.ErrLikeEmail: "Deine E-Mail-Adresse eignet sich nicht als Passwort.",
	guardianpassword.ErrInvalid:   "Das Passwort enthält Zeichen, die nicht erlaubt sind, zum Beispiel einen Zeilenumbruch.",
}

func (h *Handler) choosePassword(w http.ResponseWriter, r *http.Request) {
	secureHeaders(w)
	if !sameorigin.Request(r) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	// Two passwords of 128 characters fit even fully percent-encoded.
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	// Every field once; two answers are no answer. This is checked before
	// the link is spent.
	if err := r.ParseForm(); err != nil || len(r.PostForm["token"]) != 1 || len(r.PostForm["password"]) != 1 || len(r.PostForm["password_repeat"]) != 1 || len(r.PostForm["remember"]) > 1 {
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return
	}
	token, password := r.PostForm.Get("token"), r.PostForm.Get("password")
	ch, digest, ok := h.lookup(token)
	if !ok {
		h.invalidLink(w)
		return
	}
	if password != r.PostForm.Get("password_repeat") {
		h.choosePage(w, http.StatusBadRequest, token, ch.email, "Die beiden Passwörter stimmen nicht überein.")
		return
	}
	if err := guardianpassword.Check(password, ch.email); err != nil {
		h.choosePage(w, http.StatusBadRequest, token, ch.email, passwordProblems[err])
		return
	}
	hash, err := guardianpassword.Hash(r.Context(), password)
	if err != nil {
		h.message(w, http.StatusServiceUnavailable, "alert", "Nicht möglich", "Das Passwort konnte gerade nicht gespeichert werden.", "Öffne den Link in einer Minute noch einmal.")
		return
	}
	h.mu.Lock()
	ch, exists := h.pending[digest]
	// Consuming under the lock prevents replay even for concurrent requests.
	if exists {
		delete(h.pending, digest)
	}
	h.mu.Unlock()
	if !exists || !h.cfg.Now().Before(ch.expires) {
		h.invalidLink(w)
		return
	}
	// Re-check active identity after issuance; revocation must win.
	principal, err := h.cfg.Directory.LookupGuardian(r.Context(), ch.email)
	if err != nil || !admitted(principal, ch.email) || principal.GuardianID != ch.guardianID || principal.TenantID != ch.tenantID {
		h.invalidLink(w)
		return
	}
	if err := h.cfg.Passwords.SetPassword(principal.GuardianID, principal.TenantID, hash); err != nil {
		h.message(w, http.StatusServiceUnavailable, "alert", "Nicht möglich", "Das Passwort wurde nicht gespeichert.", "Dein bisheriges Passwort gilt weiter. Fordere in einer Minute einen neuen Link an.")
		return
	}
	// Whoever knew the old password, or held a session, is out now: every
	// other session and every other link of this guardian ends.
	h.cfg.EndSessions.RevokeAll(principal.GuardianID, principal.TenantID)
	h.Cancel(principal.GuardianID, principal.TenantID)
	h.forgive(ch.email)
	h.issue(w, r, principal, r.PostForm.Get("remember") == "yes", "/family?done=password-set")
}

// Cancel invalidates every unused link of one guardian and returns how many
// were pending. It belongs to "sign out everywhere": a link already sitting
// in a mailbox must not outlive that decision. It does not prevent a new
// link from being requested.
func (h *Handler) Cancel(guardianID, tenantID string) int {
	if guardianID == "" || tenantID == "" {
		return 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	cancelled := 0
	for digest, item := range h.pending {
		if item.guardianID == guardianID && item.tenantID == tenantID {
			delete(h.pending, digest)
			cancelled++
		}
	}
	return cancelled
}
