package signup

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/pblumer/yapuno/internal/guardianpassword"
)

func TestTheLastStepAsksForAPasswordAndKeepsOnlyItsHash(t *testing.T) {
	r := newRig(t)
	code, _ := r.invite(t)
	token := r.confirmed(t, code, "bruno@example.org", "Leo")
	page := r.get("/join/verify?token=" + token).Body.String()
	for _, want := range []string{`autocomplete="username" value="bruno@example.org"`, `name="password" autocomplete="new-password"`, `name="password_repeat" autocomplete="new-password"`,
		"mindestens 12 Zeichen", "Mit E-Mail und Passwort meldest du dich danach an"} {
		if !strings.Contains(page, want) {
			t.Errorf("confirm page lacks %q", want)
		}
	}
	done := r.post("/join/verify", url.Values{"token": {token}, "password": {"Mond hinter dem Hügel"}, "password_repeat": {"Mond hinter dem Hügel"}})
	if done.Code != http.StatusSeeOther || len(r.families.created) != 1 {
		t.Fatalf("finish: %d %s", done.Code, done.Body)
	}
	hash := r.directory.hashOf("bruno@example.org")
	if strings.Contains(hash, "Mond") || !guardianpassword.Valid(hash) {
		t.Fatalf("stored: %q", hash)
	}
	if ok, err := guardianpassword.Verify(context.Background(), hash, "Mond hinter dem Hügel"); err != nil || !ok {
		t.Fatalf("hash does not verify: %v %v", ok, err)
	}
}

func TestAnUnsuitablePasswordIsExplainedAndTheRegistrationLinkStaysUsable(t *testing.T) {
	r := newConnectingRig(t)
	code, _ := r.inviteFor(t, "lea")
	token := r.confirmed(t, code, "bruno@example.org", "Leo")
	for name, c := range map[string]struct{ password, repeat, want string }{
		"different":   {"Mond hinter dem Hügel", "Mond hinter dem Huegel", "stimmen nicht überein"},
		"too short":   {"kurz", "kurz", "mindestens 12 Zeichen"},
		"the address": {"bruno@example.org", "bruno@example.org", "E-Mail-Adresse"},
	} {
		w := r.post("/join/verify", url.Values{"token": {token}, "connect": {"yes"}, "password": {c.password}, "password_repeat": {c.repeat}})
		body := w.Body.String()
		// The guardian answers again, with the same choice in front of them.
		if w.Code != http.StatusBadRequest || !strings.Contains(body, c.want) || !strings.Contains(body, `role="alert"`) || !strings.Contains(body, `name="token" value="`+token+`"`) ||
			!strings.Contains(body, `name="connect" value="yes"`) || !strings.Contains(body, "Dürfen Leo und Lea miteinander schreiben?") {
			t.Errorf("%s: %d %s", name, w.Code, body)
		}
		if strings.Contains(body, "Hügel") {
			t.Errorf("%s: password echoed", name)
		}
	}
	if len(r.families.created) != 0 || len(r.sessions.issued) != 0 {
		t.Fatal("a refused password registered a family")
	}
	if w := r.post("/join/verify", url.Values{"token": {token}, "connect": {"yes"}, "password": {"Mond hinter dem Hügel"}, "password_repeat": {"Mond hinter dem Hügel"}}); w.Code != http.StatusSeeOther || len(r.connections.made) != 1 {
		t.Fatalf("the link was spent by a refused password: %d", w.Code)
	}
}

func TestTheRegistrationIsFinishedOnlyFromAPageOfThisOrigin(t *testing.T) {
	r := newRig(t)
	code, _ := r.invite(t)
	token := r.confirmed(t, code, "bruno@example.org", "Leo")
	form := url.Values{"token": {token}, "password": {"Mond hinter dem Hügel"}, "password_repeat": {"Mond hinter dem Hügel"}}
	req := httptest.NewRequest(http.MethodPost, "/join/verify", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()
	r.routes.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || len(r.families.created) != 0 {
		t.Fatalf("cross-site: %d", rec.Code)
	}
	if w := r.post("/join/verify", form); w.Code != http.StatusSeeOther {
		t.Fatalf("the refused request spent the link: %d", w.Code)
	}
}

func TestEveryPasswordFieldIsNeededExactlyOnce(t *testing.T) {
	r := newRig(t)
	code, _ := r.invite(t)
	token := r.confirmed(t, code, "bruno@example.org", "Leo")
	for name, form := range map[string]url.Values{
		"no repeat":     {"token": {token}, "password": {"Mond hinter dem Hügel"}},
		"no password":   {"token": {token}, "password_repeat": {"Mond hinter dem Hügel"}},
		"two passwords": {"token": {token}, "password": {"Mond hinter dem Hügel", "x"}, "password_repeat": {"Mond hinter dem Hügel"}},
	} {
		if w := r.post("/join/verify", form); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	if len(r.families.created) != 0 {
		t.Fatal("a family was created")
	}
}
