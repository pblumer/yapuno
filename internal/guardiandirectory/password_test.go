package guardiandirectory

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/pblumer/yapuno/internal/guardianpassword"
)

func hashOf(t *testing.T, password string) string {
	t.Helper()
	encoded, err := guardianpassword.Hash(context.Background(), password)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func TestAStoredPasswordHashIsReturnedWithThePrincipal(t *testing.T) {
	families := grants{"family-a/anna": true, "family-b/bruno": true}
	d, path := writable(t, families)
	ctx := context.Background()
	if p, err := d.LookupGuardian(ctx, "anna@example.org"); err != nil || !p.Active || p.PasswordHash != "" {
		t.Fatalf("guardian without a password: %+v %v", p, err)
	}
	hash := hashOf(t, "ein langes Passwort")
	if err := d.SetPassword("anna", "family-a", hash); err != nil {
		t.Fatal(err)
	}
	if p, _ := d.LookupGuardian(ctx, "anna@example.org"); p.PasswordHash != hash || !p.Active {
		t.Fatalf("hash not returned: %+v", p)
	}
	// A new guardian may bring a hash along when registering.
	second := hashOf(t, "noch ein Passwort")
	if err := d.Register("bruno@example.org", "bruno", "family-b", second); err != nil {
		t.Fatal(err)
	}
	if p, _ := d.LookupGuardian(ctx, "bruno@example.org"); p.PasswordHash != second {
		t.Fatalf("registered hash lost: %+v", p)
	}
	// Replacing a password keeps everything else of the entry.
	third := hashOf(t, "ein neues Passwort")
	if err := d.SetPassword("anna", "family-a", third); err != nil {
		t.Fatal(err)
	}
	if p, _ := d.LookupGuardian(ctx, "anna@example.org"); p.PasswordHash != third || p.GuardianID != "anna" || p.TenantID != "family-a" {
		t.Fatalf("replaced entry: %+v", p)
	}
	content, _ := os.ReadFile(path)
	if strings.Contains(string(content), "Passwort") || strings.Count(string(content), `"password_hash"`) != 2 {
		t.Fatalf("file content: %s", content)
	}
	if info, _ := os.Lstat(path); info.Mode().Perm() != 0600 {
		t.Fatalf("mode %v", info.Mode())
	}
}

func TestAHashIsNeverReturnedForAGuardianWhoIsNotAdmitted(t *testing.T) {
	families := grants{"family-a/anna": true}
	d, _ := writable(t, families)
	if err := d.SetPassword("anna", "family-a", hashOf(t, "ein langes Passwort")); err != nil {
		t.Fatal(err)
	}
	delete(families, "family-a/anna")
	if p, _ := d.LookupGuardian(context.Background(), "anna@example.org"); p.Active || p.PasswordHash != "" {
		t.Fatalf("hash of a guardian without a child: %+v", p)
	}
}

func TestSetPasswordRefusesUnknownGuardiansAndBadHashes(t *testing.T) {
	d, path := writable(t, grants{"family-a/anna": true})
	before, _ := os.ReadFile(path)
	good := hashOf(t, "ein langes Passwort")
	for name, call := range map[string]func() error{
		"unknown guardian": func() error { return d.SetPassword("nobody", "family-a", good) },
		"other tenant":     func() error { return d.SetPassword("anna", "family-x", good) },
		"empty ids":        func() error { return d.SetPassword("", "", good) },
		"empty hash":       func() error { return d.SetPassword("anna", "family-a", "") },
		"plain password":   func() error { return d.SetPassword("anna", "family-a", "ein langes Passwort") },
		"register plain":   func() error { return d.Register("new@example.org", "new", "family-n", "ein langes Passwort") },
	} {
		if err := call(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatalf("file changed: %s", after)
	}
}

func TestADeactivatedGuardianCannotSetAPassword(t *testing.T) {
	d, path := writable(t, grants{"family-a/anna": true})
	if err := os.WriteFile(path, []byte(`{"guardians":[{"email":"anna@example.org","guardian_id":"anna","tenant_id":"family-a","active":false}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := d.SetPassword("anna", "family-a", hashOf(t, "ein langes Passwort")); !errors.Is(err, ErrInvalid) {
		t.Fatalf("deactivated guardian: %v", err)
	}
}

func TestAMalformedStoredHashFailsClosed(t *testing.T) {
	d, path := writable(t, grants{"family-a/anna": true})
	if err := os.WriteFile(path, []byte(`{"guardians":[{"email":"anna@example.org","guardian_id":"anna","tenant_id":"family-a","active":true,"password_hash":"geheim"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := d.LookupGuardian(context.Background(), "anna@example.org"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("plain text in the hash field accepted: %v", err)
	}
	if d.ActiveGuardian(context.Background(), "anna", "family-a") {
		t.Fatal("session admitted with an unreadable directory")
	}
}
