package guardianpassword

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAHashVerifiesOnlyItsOwnPassword(t *testing.T) {
	ctx := context.Background()
	encoded, err := Hash(ctx, "Sonne über dem Berg")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(encoded, "$argon2id$v=19$m=19456,t=2,p=1$") || !Valid(encoded) {
		t.Fatalf("unexpected encoding %q", encoded)
	}
	if ok, err := Verify(ctx, encoded, "Sonne über dem Berg"); err != nil || !ok {
		t.Fatalf("own password refused: %v %v", ok, err)
	}
	for _, wrong := range []string{"", "sonne über dem berg", "Sonne über dem Berg ", "Sonne uber dem Berg"} {
		if ok, err := Verify(ctx, encoded, wrong); err != nil || ok {
			t.Fatalf("%q accepted", wrong)
		}
	}
}

func TestTwoHashesOfOnePasswordDiffer(t *testing.T) {
	ctx := context.Background()
	a, errA := Hash(ctx, "ein langes Passwort")
	b, errB := Hash(ctx, "ein langes Passwort")
	if errA != nil || errB != nil || a == b {
		t.Fatalf("salt is not random: %q %q", a, b)
	}
}

func TestAMissingHashNeverVerifies(t *testing.T) {
	// An account without a password is checked against a stand-in hash, so
	// it takes as long as a real check and still fails.
	if ok, err := Verify(context.Background(), "", "irgendein Passwort"); err != nil || ok {
		t.Fatalf("empty hash accepted: %v %v", ok, err)
	}
}

func TestOnlyWellFormedHashesWithinLimitsAreValid(t *testing.T) {
	good, err := Hash(context.Background(), "ein langes Passwort")
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(good, "$")
	salt, key := parts[4], parts[5]
	for name, encoded := range map[string]string{
		"empty":          "",
		"argon2i":        "$argon2i$v=19$m=19456,t=2,p=1$" + salt + "$" + key,
		"old version":    "$argon2id$v=16$m=19456,t=2,p=1$" + salt + "$" + key,
		"huge memory":    "$argon2id$v=19$m=4194304,t=2,p=1$" + salt + "$" + key,
		"tiny memory":    "$argon2id$v=19$m=64,t=2,p=1$" + salt + "$" + key,
		"many passes":    "$argon2id$v=19$m=19456,t=100,p=1$" + salt + "$" + key,
		"no passes":      "$argon2id$v=19$m=19456,t=0,p=1$" + salt + "$" + key,
		"many lanes":     "$argon2id$v=19$m=19456,t=2,p=64$" + salt + "$" + key,
		"short salt":     "$argon2id$v=19$m=19456,t=2,p=1$" + salt[:8] + "$" + key,
		"short key":      "$argon2id$v=19$m=19456,t=2,p=1$" + salt + "$" + key[:20],
		"padded":         good + "=",
		"extra field":    good + "$x",
		"spaces":         " " + good,
		"plain password": "ein langes Passwort",
		"param order":    "$argon2id$v=19$t=2,m=19456,p=1$" + salt + "$" + key,
		"leading zero":   "$argon2id$v=19$m=019456,t=2,p=1$" + salt + "$" + key,
	} {
		if Valid(encoded) {
			t.Errorf("%s: accepted %q", name, encoded)
		}
		if ok, err := Verify(context.Background(), encoded, "ein langes Passwort"); ok || (encoded != "" && err == nil) {
			t.Errorf("%s: verified %v %v", name, ok, err)
		}
	}
}

func TestPasswordRules(t *testing.T) {
	email := "anna@example.org"
	for password, want := range map[string]error{
		"vierzehn Zeich":                       ErrTooShort,
		"fünfzehn Zeiche":                      nil,
		"elf Zeichen":                          ErrTooShort,
		"Grüezi mitenand":                      nil,
		strings.Repeat("a", 129):               ErrTooLong,
		strings.Repeat("ä", 128):               nil,
		"ANNA@example.org":                     ErrLikeEmail,
		" anna@example.org ":                   ErrLikeEmail,
		"Passwort mit\x00Null":                 ErrInvalid,
		"Passwort mit\nZeilenumbruch":          ErrInvalid,
		"Passwort mit\tTabulator":              ErrInvalid,
		"kein gültiges UTF-8 \xff\xfe\xfd\xfc": ErrInvalid,
		"            ":                         ErrTooShort,
	} {
		if got := Check(password, email); !errors.Is(got, want) {
			t.Errorf("%q: got %v, want %v", password, got, want)
		}
	}
}

func TestHashingIsBoundedAndHonoursCancellation(t *testing.T) {
	// Fill every slot, then a further caller must give up with its context.
	for i := 0; i < cap(slots); i++ {
		slots <- struct{}{}
	}
	defer func() {
		for i := 0; i < cap(slots); i++ {
			<-slots
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := Hash(ctx, "ein langes Passwort"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("hash did not wait for a slot: %v", err)
	}
	if _, err := Verify(ctx, "", "ein langes Passwort"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("verify did not wait for a slot: %v", err)
	}
}

func TestConcurrentChecksAgree(t *testing.T) {
	encoded, err := Hash(context.Background(), "ein langes Passwort")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan bool, 12)
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			password := "ein langes Passwort"
			if i%2 == 1 {
				password = "ein falsches Passwort"
			}
			ok, err := Verify(context.Background(), encoded, password)
			results <- err == nil && ok == (i%2 == 0)
		}(i)
	}
	wg.Wait()
	close(results)
	for ok := range results {
		if !ok {
			t.Fatal("a concurrent check gave a wrong answer")
		}
	}
}
