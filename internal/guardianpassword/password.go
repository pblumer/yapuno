// Package guardianpassword hashes and checks guardian passwords with
// Argon2id (RFC 9106) from golang.org/x/crypto. It implements no primitive of
// its own: it chooses parameters, encodes them in the usual PHC string form
// and bounds how many checks run at once.
package guardianpassword

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Password rules. Length is counted in characters, not bytes; spaces and
// every printable character are allowed, nothing else is required. The
// minimum follows NIST SP 800-63B-4 for a password that is the only factor.
const (
	MinLength = 15
	MaxLength = 128
)

var (
	ErrTooShort  = errors.New("password too short")
	ErrTooLong   = errors.New("password too long")
	ErrLikeEmail = errors.New("password is the email address")
	ErrInvalid   = errors.New("password contains characters that are not allowed")
	// ErrMalformed means a stored hash cannot be used. It never means that
	// the password was wrong.
	ErrMalformed = errors.New("malformed password hash")
)

// Parameters of new hashes: the first OWASP recommendation for Argon2id,
// 19 MiB of memory, two passes, one lane.
const (
	memoryKiB = 19456
	passes    = 2
	lanes     = 1
	saltBytes = 16
	keyBytes  = 32
)

// Stored hashes are accepted within these bounds only, so that a tampered
// file cannot make one check take gigabytes or minutes.
const (
	minMemoryKiB = 7168
	maxMemoryKiB = 65536
	maxPasses    = 5
	maxLanes     = 4
)

// slots bounds the number of concurrent hash computations, and with it the
// memory they take (four times 19 MiB with the default parameters).
var slots = make(chan struct{}, 4)

var params = regexp.MustCompile(`^m=([1-9][0-9]{0,6}),t=([1-9][0-9]?),p=([1-9][0-9]?)$`)

var encoding = base64.RawStdEncoding.Strict()

// Check applies the password rules. email is the address the password
// belongs to; the address itself is not accepted as a password.
func Check(password, email string) error {
	if !utf8.ValidString(password) {
		return ErrInvalid
	}
	for _, r := range password {
		if unicode.IsControl(r) {
			return ErrInvalid
		}
	}
	if utf8.RuneCountInString(strings.TrimSpace(password)) < MinLength {
		return ErrTooShort
	}
	if utf8.RuneCountInString(password) > MaxLength {
		return ErrTooLong
	}
	if email != "" && strings.EqualFold(strings.TrimSpace(password), strings.TrimSpace(email)) {
		return ErrLikeEmail
	}
	return nil
}

func acquire(ctx context.Context) error {
	select {
	case slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func release() { <-slots }

// Hash returns the encoded Argon2id hash of a password with a fresh salt.
// The caller applies Check first.
func Hash(ctx context.Context, password string) (string, error) {
	salt := make([]byte, saltBytes)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	if err := acquire(ctx); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, passes, memoryKiB, lanes, keyBytes)
	release()
	return "$argon2id$v=19$m=" + strconv.Itoa(memoryKiB) + ",t=" + strconv.Itoa(passes) + ",p=" + strconv.Itoa(lanes) +
		"$" + encoding.EncodeToString(salt) + "$" + encoding.EncodeToString(key), nil
}

type parsed struct {
	memory, passes uint32
	lanes          uint8
	salt, key      []byte
}

func parse(encoded string) (parsed, bool) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" || parts[2] != "v=19" {
		return parsed{}, false
	}
	m := params.FindStringSubmatch(parts[3])
	if m == nil {
		return parsed{}, false
	}
	memory, errM := strconv.Atoi(m[1])
	t, errT := strconv.Atoi(m[2])
	p, errP := strconv.Atoi(m[3])
	if errM != nil || errT != nil || errP != nil || memory < minMemoryKiB || memory > maxMemoryKiB || t > maxPasses || p > maxLanes || memory < 8*p {
		return parsed{}, false
	}
	salt, errS := encoding.DecodeString(parts[4])
	key, errK := encoding.DecodeString(parts[5])
	if errS != nil || errK != nil || len(salt) != saltBytes || len(key) != keyBytes {
		return parsed{}, false
	}
	return parsed{memory: uint32(memory), passes: uint32(t), lanes: uint8(p), salt: salt, key: key}, true
}

// Valid reports whether a stored hash can be used by Verify.
func Valid(encoded string) bool {
	_, ok := parse(encoded)
	return ok
}

var (
	standInOnce sync.Once
	standIn     parsed
)

// Verify reports whether password matches encoded. An empty encoded stands
// for an account without a password: the check then runs against a stand-in
// hash, takes as long as a real one and fails. A malformed hash returns
// ErrMalformed without computing anything.
func Verify(ctx context.Context, encoded, password string) (bool, error) {
	var stored parsed
	missing := encoded == ""
	if missing {
		standInOnce.Do(func() {
			salt := make([]byte, saltBytes)
			_, _ = rand.Read(salt)
			standIn = parsed{memory: memoryKiB, passes: passes, lanes: lanes, salt: salt, key: make([]byte, keyBytes)}
		})
		stored = standIn
	} else {
		var ok bool
		if stored, ok = parse(encoded); !ok {
			return false, ErrMalformed
		}
	}
	if err := acquire(ctx); err != nil {
		return false, err
	}
	key := argon2.IDKey([]byte(password), stored.salt, stored.passes, stored.memory, stored.lanes, keyBytes)
	release()
	return subtle.ConstantTimeCompare(key, stored.key) == 1 && !missing, nil
}
