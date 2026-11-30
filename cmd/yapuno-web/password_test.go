package main

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAProvisionedGuardianChoosesAPasswordAndSignsInWithItEndToEnd(t *testing.T) {
	s := newRememberingServer(t, false)
	// Provisioned without a password: no password signs in, and the answer
	// is the one for a wrong password.
	w := s.do(http.MethodPost, "/login", nil, url.Values{"email": {"anna@example.org"}, "password": {testPassword}})
	if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "Passwort vergessen") {
		t.Fatalf("sign-in without a password: %d", w.Code)
	}
	// Another device is signed in, for example from before.
	tablet := s.remember("guardian-a", "tenant-a")
	if !s.signedIn(tablet) {
		t.Fatal("tablet not signed in")
	}
	token := s.requestLink("anna@example.org")
	page := s.do(http.MethodGet, "/login/verify?token="+token, nil, nil).Body.String()
	if !strings.Contains(page, "Neues Passwort festlegen") || !strings.Contains(page, `autocomplete="username" value="anna@example.org"`) {
		t.Fatalf("link page: %s", page)
	}
	w = s.do(http.MethodPost, "/login/verify", nil, url.Values{"token": {token}, "password": {"Mond hinter dem Hügel"}, "password_repeat": {"Mond hinter dem Hügel"}})
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/family?done=password-set" || len(w.Result().Cookies()) != 1 {
		t.Fatalf("choose: %d %q", w.Code, w.Header().Get("Location"))
	}
	phone := w.Result().Cookies()[0]
	if page := s.do(http.MethodGet, "/family?done=password-set", phone, nil).Body.String(); !strings.Contains(page, "Dein Passwort ist gespeichert") {
		t.Fatal("the family page does not confirm the new password")
	}
	if s.signedIn(tablet) {
		t.Fatal("a new password left another device signed in")
	}
	// The hash is in the identity file, the password is not.
	raw, err := os.ReadFile(filepath.Join(s.root, "guardians.json"))
	if err != nil || !strings.Contains(string(raw), `"password_hash":"$argon2id$`) || strings.Contains(string(raw), "Mond") {
		t.Fatalf("identity file: %v %s", err, raw)
	}
	// After a restart the password still signs in; a wrong one does not.
	s.start(false)
	if w := s.do(http.MethodPost, "/login", nil, url.Values{"email": {"anna@example.org"}, "password": {"Mond hinter dem Hügel"}, "remember": {"yes"}}); w.Code != http.StatusSeeOther ||
		w.Header().Get("Location") != "/family" || len(w.Result().Cookies()) != 1 || w.Result().Cookies()[0].MaxAge != 30*24*60*60 {
		t.Fatalf("password sign-in after a restart: %d %+v", w.Code, w.Result().Cookies())
	}
	if w := s.do(http.MethodPost, "/login", nil, url.Values{"email": {"anna@example.org"}, "password": {testPassword}}); w.Code != http.StatusUnauthorized || len(w.Result().Cookies()) != 0 {
		t.Fatalf("wrong password: %d", w.Code)
	}
}

func TestADeactivatedGuardianCannotSignInWithTheRightPassword(t *testing.T) {
	s := newSecurityServer(t, false)
	s.signIn("anna@example.org", false)
	guardians := filepath.Join(s.root, "guardians.json")
	raw, err := os.ReadFile(guardians)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(raw), `"guardian_id":"guardian-a","tenant_id":"tenant-a","active":true`, `"guardian_id":"guardian-a","tenant_id":"tenant-a","active":false`, 1)
	if edited == string(raw) {
		t.Fatal("guardian entry not found")
	}
	if err := os.WriteFile(guardians, []byte(edited), 0600); err != nil {
		t.Fatal(err)
	}
	if w := s.do(http.MethodPost, "/login", nil, url.Values{"email": {"anna@example.org"}, "password": {testPassword}}); w.Code != http.StatusUnauthorized || len(w.Result().Cookies()) != 0 {
		t.Fatalf("deactivated guardian: %d", w.Code)
	}
}

func TestTheEmergencyLockRefusesTheRightPassword(t *testing.T) {
	s := newSecurityServer(t, true)
	anna := s.signIn("anna@example.org", false)
	if w := s.act(anna, "lock", url.Values{"confirm": {"yes"}}); w.Code != http.StatusOK {
		t.Fatalf("lock: %d", w.Code)
	}
	if w := s.do(http.MethodPost, "/login", nil, url.Values{"email": {"anna@example.org"}, "password": {testPassword}}); w.Code != http.StatusUnauthorized || len(w.Result().Cookies()) != 0 {
		t.Fatalf("locked guardian: %d", w.Code)
	}
}
