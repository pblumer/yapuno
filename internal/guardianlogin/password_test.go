package guardianlogin

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/pblumer/yapuno/internal/guardianpassword"
)

const parentPassword = "Sonne über dem Berg"

func hashFor(t *testing.T, password string) string {
	t.Helper()
	encoded, err := guardianpassword.Hash(context.Background(), password)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

// passwordHarness is an installation with a guardian who has a password and
// on which guardians can stay signed in.
func passwordHarness(t *testing.T) (*Handler, *directory, *sender, *rememberingIssuer, *time.Time) {
	t.Helper()
	now := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	dir := &directory{principal: Principal{GuardianID: "g-1", TenantID: "t-1", Email: "parent@example.org", Active: true, PasswordHash: hashFor(t, parentPassword)}}
	mail, sessions := &sender{}, &rememberingIssuer{}
	h, err := New(Config{Origin: "https://yapuno.example.org", Directory: dir, Sender: mail, Sessions: sessions, Now: func() time.Time { return now },
		Passwords: dir, EndSessions: sessions, Remembered: sessions, RememberDays: 30, SessionMinutes: 30})
	if err != nil {
		t.Fatal(err)
	}
	return h, dir, mail, sessions, &now
}

func signIn(h *Handler, email, password string) *httptest.ResponseRecorder {
	return post(h, "/login", url.Values{"email": {email}, "password": {password}})
}

func TestTheRightPasswordSignsTheGuardianIn(t *testing.T) {
	h, _, mail, sessions, _ := passwordHarness(t)
	w := signIn(h, " Parent@Example.org ", parentPassword)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/family" {
		t.Fatalf("sign-in: %d %q", w.Code, w.Header().Get("Location"))
	}
	if sessions.calls() != 1 || sessions.longCalls() != 0 || sessions.guardianID != "g-1" || sessions.tenantID != "t-1" {
		t.Fatalf("sessions: %d short, %d remembered, %q/%q", sessions.calls(), sessions.longCalls(), sessions.guardianID, sessions.tenantID)
	}
	if len(mail.links) != 0 {
		t.Fatal("a password sign-in sent mail")
	}
	// With the tick the session is remembered.
	if w := post(h, "/login", url.Values{"email": {"parent@example.org"}, "password": {parentPassword}, "remember": {"yes"}}); w.Code != http.StatusSeeOther || sessions.longCalls() != 1 {
		t.Fatalf("remembered sign-in: %d, %d remembered", w.Code, sessions.longCalls())
	}
}

func TestAWrongPasswordAnUnknownAddressAndAMissingPasswordLookTheSame(t *testing.T) {
	h, dir, _, sessions, _ := passwordHarness(t)
	wrong := signIn(h, "parent@example.org", "Sonne über dem Berg!")
	unknown := signIn(h, "nobody@example.org", parentPassword)
	if wrong.Code != http.StatusUnauthorized || unknown.Code != wrong.Code {
		t.Fatalf("codes: %d %d", wrong.Code, unknown.Code)
	}
	for _, body := range []string{wrong.Body.String(), unknown.Body.String()} {
		if !strings.Contains(body, `role="alert"`) || !strings.Contains(body, "E-Mail-Adresse oder Passwort stimmt nicht") || !strings.Contains(body, `href="/login/reset"`) {
			t.Fatalf("answer: %s", body)
		}
	}
	// A guardian who has not chosen a password yet cannot be told apart either.
	dir.principal.PasswordHash = ""
	none := signIn(h, "parent@example.org", parentPassword)
	if none.Code != wrong.Code || strings.ReplaceAll(none.Body.String(), "parent@example.org", "") != strings.ReplaceAll(wrong.Body.String(), "parent@example.org", "") {
		t.Fatalf("missing password distinguishable: %d %s", none.Code, none.Body)
	}
	// A deactivated guardian with the right password is refused alike.
	dir.principal.PasswordHash, dir.principal.Active = hashFor(t, parentPassword), false
	if w := signIn(h, "parent@example.org", parentPassword); w.Code != http.StatusUnauthorized {
		t.Fatalf("deactivated guardian: %d", w.Code)
	}
	if sessions.calls()+sessions.longCalls() != 0 {
		t.Fatal("a session was issued")
	}
}

func TestTheAddressIsKeptButThePasswordIsNeverEchoed(t *testing.T) {
	h, _, _, _, _ := passwordHarness(t)
	body := signIn(h, "parent@example.org", "falsches <b>Passwort</b>").Body.String()
	if !strings.Contains(body, `value="parent@example.org"`) || strings.Contains(body, "falsches") || strings.Contains(body, "<b>") {
		t.Fatalf("form after failure: %s", body)
	}
	if body := signIn(h, `"><b>x@example.org`, parentPassword).Body.String(); strings.Contains(body, "<b>x") {
		t.Fatal("address rendered as markup")
	}
}

func TestTooManyWrongPasswordsPauseSignInForThatAddress(t *testing.T) {
	h, _, _, sessions, now := passwordHarness(t)
	for i := 0; i < maxFailures; i++ {
		if w := signIn(h, "parent@example.org", "ein falsches Passwort"); w.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: %d", i, w.Code)
		}
	}
	paused := signIn(h, "parent@example.org", parentPassword)
	if paused.Code != http.StatusTooManyRequests || !strings.Contains(paused.Body.String(), "Zu viele") || !strings.Contains(paused.Body.String(), `href="/login/reset"`) || sessions.calls() != 0 {
		t.Fatalf("pause: %d %s", paused.Code, paused.Body)
	}
	// Another address is not affected, and the pause ends.
	if w := signIn(h, "other@example.org", "ein falsches Passwort"); w.Code != http.StatusUnauthorized {
		t.Fatalf("other address paused: %d", w.Code)
	}
	*now = now.Add(failureWindow)
	if w := signIn(h, "parent@example.org", parentPassword); w.Code != http.StatusSeeOther || sessions.calls() != 1 {
		t.Fatalf("after the pause: %d", w.Code)
	}
}

func TestASuccessfulSignInForgetsEarlierFailures(t *testing.T) {
	h, _, _, sessions, _ := passwordHarness(t)
	for round := 0; round < 3; round++ {
		for i := 0; i < maxFailures-1; i++ {
			signIn(h, "parent@example.org", "ein falsches Passwort")
		}
		if w := signIn(h, "parent@example.org", parentPassword); w.Code != http.StatusSeeOther {
			t.Fatalf("round %d: %d", round, w.Code)
		}
	}
	if sessions.calls() != 3 {
		t.Fatalf("sessions: %d", sessions.calls())
	}
}

func TestPasswordSignInOnlyFromAPageOfThisOrigin(t *testing.T) {
	h, _, _, sessions, _ := passwordHarness(t)
	form := url.Values{"email": {"parent@example.org"}, "password": {parentPassword}}
	for name, headers := range map[string]map[string]string{
		"no origin":       {},
		"other site":      {"Origin": "https://evil.example"},
		"plain http":      {"Origin": "http://yapuno.example.org"},
		"cross-site":      {"Origin": "https://yapuno.example.org", "Sec-Fetch-Site": "cross-site"},
		"null, no fetch":  {"Origin": "null"},
		"null, same-site": {"Origin": "null", "Sec-Fetch-Site": "same-site"},
	} {
		if w := postWith(h, "/login", form, headers); w.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	if sessions.calls() != 0 {
		t.Fatal("a session was issued")
	}
	// Safari and Firefox send "Origin: null" from a no-referrer page.
	if w := postWith(h, "/login", form, map[string]string{"Origin": "null", "Sec-Fetch-Site": "same-origin"}); w.Code != http.StatusSeeOther {
		t.Fatalf("WebKit form: %d", w.Code)
	}
}

func TestMalformedSignInFormsAreRefused(t *testing.T) {
	h, _, _, sessions, _ := passwordHarness(t)
	for name, form := range map[string]url.Values{
		"no password":    {"email": {"parent@example.org"}},
		"no address":     {"password": {parentPassword}},
		"two passwords":  {"email": {"parent@example.org"}, "password": {parentPassword, parentPassword}},
		"two addresses":  {"email": {"parent@example.org", "other@example.org"}, "password": {parentPassword}},
		"two choices":    {"email": {"parent@example.org"}, "password": {parentPassword}, "remember": {"yes", "no"}},
		"bad address":    {"email": {"not an address"}, "password": {parentPassword}},
		"empty password": {"email": {"parent@example.org"}, "password": {""}},
	} {
		if w := post(h, "/login", form); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	if sessions.calls()+sessions.longCalls() != 0 {
		t.Fatal("a session was issued")
	}
}

func TestAnUnreadableDirectoryRefusesSignIn(t *testing.T) {
	h, dir, _, sessions, _ := passwordHarness(t)
	dir.errorFlag = true
	if w := signIn(h, "parent@example.org", parentPassword); w.Code != http.StatusServiceUnavailable || sessions.calls() != 0 {
		t.Fatalf("offline directory: %d", w.Code)
	}
}

// setPassword follows a link and chooses a password on its page.
func setPassword(h *Handler, token, password, repeat string, extra url.Values) *httptest.ResponseRecorder {
	form := url.Values{"token": {token}, "password": {password}, "password_repeat": {repeat}}
	for k, v := range extra {
		form[k] = v
	}
	return post(h, "/login/verify", form)
}

func TestTheLinkLetsTheGuardianChooseAPasswordAndSignsThemIn(t *testing.T) {
	h, dir, mail, sessions, _ := passwordHarness(t)
	dir.principal.PasswordHash = ""
	token := linkToken(t, h, mail)
	page := get(h, "/login/verify?token="+token)
	body := page.Body.String()
	for _, want := range []string{"Neues Passwort festlegen", `autocomplete="username" value="parent@example.org"`, `name="password" autocomplete="new-password"`,
		`name="password_repeat" autocomplete="new-password"`, "mindestens 12 Zeichen", "auf allen anderen Geräten abgemeldet", "Passwort speichern und anmelden", `name="remember"`} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if page.Code != http.StatusOK || dir.sets != 0 || sessions.calls() != 0 {
		t.Fatal("showing the page changed something")
	}
	w := setPassword(h, token, "Mond hinter dem Hügel", "Mond hinter dem Hügel", nil)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/family?done=password-set" {
		t.Fatalf("set: %d %q", w.Code, w.Header().Get("Location"))
	}
	if dir.sets != 1 || dir.setFor != "t-1/g-1" || sessions.revoked != 1 || sessions.calls() != 1 {
		t.Fatalf("set %d for %q, revoked %d, sessions %d", dir.sets, dir.setFor, sessions.revoked, sessions.calls())
	}
	if ok, err := guardianpassword.Verify(context.Background(), dir.principal.PasswordHash, "Mond hinter dem Hügel"); err != nil || !ok {
		t.Fatalf("stored hash does not verify: %v %v", ok, err)
	}
	// From now on the password signs in, and the link is spent.
	if w := signIn(h, "parent@example.org", "Mond hinter dem Hügel"); w.Code != http.StatusSeeOther {
		t.Fatalf("sign-in with the new password: %d", w.Code)
	}
	if w := setPassword(h, token, "noch ein anderes Passwort", "noch ein anderes Passwort", nil); w.Code != http.StatusForbidden || dir.sets != 1 {
		t.Fatalf("replay: %d", w.Code)
	}
}

func TestOtherDevicesAreSignedOutBeforeTheNewSessionIsIssued(t *testing.T) {
	h, _, mail, sessions, _ := passwordHarness(t)
	sessions.order = &[]string{}
	setPassword(h, linkToken(t, h, mail), "Mond hinter dem Hügel", "Mond hinter dem Hügel", url.Values{"remember": {"yes"}})
	if got := strings.Join(*sessions.order, ","); got != "revoke,remembered" {
		t.Fatalf("order: %s", got)
	}
}

func TestAnUnsuitablePasswordIsExplainedAndTheLinkStaysUsable(t *testing.T) {
	h, dir, mail, sessions, _ := passwordHarness(t)
	token := linkToken(t, h, mail)
	for name, c := range map[string]struct{ password, repeat, want string }{
		"different":   {"Mond hinter dem Hügel", "Mond hinter dem Huegel", "stimmen nicht überein"},
		"too short":   {"kurz", "kurz", "mindestens 12 Zeichen"},
		"too long":    {strings.Repeat("x", 129), strings.Repeat("x", 129), "höchstens 128 Zeichen"},
		"the address": {"parent@example.org", "parent@example.org", "E-Mail-Adresse"},
		"line break":  {"Mond hinter\ndem Hügel", "Mond hinter\ndem Hügel", "nicht erlaubt"},
	} {
		w := setPassword(h, token, c.password, c.repeat, nil)
		body := w.Body.String()
		if w.Code != http.StatusBadRequest || !strings.Contains(body, c.want) || !strings.Contains(body, `role="alert"`) || !strings.Contains(body, `name="token" value="`+token+`"`) {
			t.Errorf("%s: %d %s", name, w.Code, body)
		}
		if strings.Contains(body, "Hügel") || strings.Contains(body, "kurz\"") {
			t.Errorf("%s: password echoed", name)
		}
	}
	if dir.sets != 0 || sessions.calls()+sessions.longCalls()+sessions.revoked != 0 {
		t.Fatal("a refused password changed something")
	}
	if w := setPassword(h, token, "Mond hinter dem Hügel", "Mond hinter dem Hügel", nil); w.Code != http.StatusSeeOther {
		t.Fatalf("the link was spent by a refused password: %d", w.Code)
	}
}

func TestSettingAPasswordEndsThePauseAndCancelsOtherLinks(t *testing.T) {
	h, _, mail, _, now := passwordHarness(t)
	for i := 0; i < maxFailures; i++ {
		signIn(h, "parent@example.org", "ein falsches Passwort")
	}
	first := linkToken(t, h, mail)
	*now = now.Add(2 * time.Minute)
	second := linkToken(t, h, mail)
	if w := setPassword(h, second, "Mond hinter dem Hügel", "Mond hinter dem Hügel", nil); w.Code != http.StatusSeeOther {
		t.Fatalf("set: %d", w.Code)
	}
	if w := signIn(h, "parent@example.org", "Mond hinter dem Hügel"); w.Code != http.StatusSeeOther {
		t.Fatalf("still paused after a new password: %d", w.Code)
	}
	if w := setPassword(h, first, "noch ein anderes Passwort", "noch ein anderes Passwort", nil); w.Code != http.StatusForbidden {
		t.Fatalf("an older link survived: %d", w.Code)
	}
}

func TestAPasswordThatCannotBeStoredSignsNobodyIn(t *testing.T) {
	h, dir, mail, sessions, _ := passwordHarness(t)
	dir.failSet = true
	w := setPassword(h, linkToken(t, h, mail), "Mond hinter dem Hügel", "Mond hinter dem Hügel", nil)
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "nicht gespeichert") || sessions.calls()+sessions.longCalls()+sessions.revoked != 0 {
		t.Fatalf("failed store: %d, %d sessions, %d revoked", w.Code, sessions.calls(), sessions.revoked)
	}
}

func TestADeactivatedGuardianCannotUseAnOlderLink(t *testing.T) {
	h, dir, mail, sessions, _ := passwordHarness(t)
	token := linkToken(t, h, mail)
	dir.principal.Active = false
	if w := setPassword(h, token, "Mond hinter dem Hügel", "Mond hinter dem Hügel", nil); w.Code != http.StatusForbidden || dir.sets != 0 || sessions.calls() != 0 {
		t.Fatalf("deactivated: %d", w.Code)
	}
}

func TestChoosingAPasswordOnlyFromAPageOfThisOrigin(t *testing.T) {
	h, dir, mail, _, _ := passwordHarness(t)
	token := linkToken(t, h, mail)
	form := url.Values{"token": {token}, "password": {"Mond hinter dem Hügel"}, "password_repeat": {"Mond hinter dem Hügel"}}
	if w := postWith(h, "/login/verify", form, map[string]string{"Origin": "https://evil.example"}); w.Code != http.StatusForbidden || dir.sets != 0 {
		t.Fatalf("cross-site: %d", w.Code)
	}
	if w := post(h, "/login/verify", form); w.Code != http.StatusSeeOther {
		t.Fatalf("the refused request spent the link: %d", w.Code)
	}
}

func TestAnUnknownLinkShowsNoPasswordForm(t *testing.T) {
	h, _, _, _, now := passwordHarness(t)
	for name, target := range map[string]string{
		"unknown":   "/login/verify?token=" + strings.Repeat("A", 43),
		"malformed": "/login/verify?token=short",
	} {
		if w := get(h, target); w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), `name="password"`) || !strings.Contains(w.Body.String(), "ungültig oder abgelaufen") {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	_ = now
}

func TestTheResetPageAsksForTheAddressOnly(t *testing.T) {
	h, _, _, _, _ := passwordHarness(t)
	page := get(h, "/login/reset")
	body := page.Body.String()
	if page.Code != http.StatusOK || !strings.Contains(body, `action="/login/request"`) || !strings.Contains(body, `type="email" name="email" autocomplete="email" required maxlength="254"`) ||
		strings.Contains(body, `type="password"`) || !strings.Contains(body, `href="/login"`) {
		t.Fatalf("reset page: %d %s", page.Code, body)
	}
}

func TestPasswordsNeedAStoreAndSessionsThatCanBeEnded(t *testing.T) {
	h, _, _, _, _ := passwordHarness(t)
	for name, change := range map[string]func(*Config){
		"no store":        func(c *Config) { c.Passwords = nil },
		"no session ends": func(c *Config) { c.EndSessions = nil },
	} {
		cfg := h.cfg
		change(&cfg)
		if _, err := New(cfg); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

var errStore = errors.New("disk full")
