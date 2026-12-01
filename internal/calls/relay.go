package calls

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Relay hands out time-limited TURN credentials in the form a TURN server
// with a shared secret checks without calling back (coturn's
// "use-auth-secret"): the username is "<expiry>:<random id>" and the
// password is base64(HMAC-SHA1(secret, username)). The username names no
// person, family or device.
type Relay struct {
	urls   []string
	secret []byte
	ttl    time.Duration
}

// Credentials are what a browser needs for one connection to the relay.
type Credentials struct {
	URLs       []string  `json:"urls"`
	Username   string    `json:"username"`
	Credential string    `json:"credential"`
	Expires    time.Time `json:"-"`
}

// NewRelay checks the configuration: turn: or turns: URLs only, a secret of
// at least 32 bytes, a lifetime of more than zero and at most a day.
func NewRelay(urls []string, secret []byte, ttl time.Duration) (*Relay, error) {
	if len(urls) == 0 || len(secret) < 32 || ttl <= 0 || ttl > 24*time.Hour {
		return nil, fmt.Errorf("%w: relay configuration", ErrInvalid)
	}
	for _, u := range urls {
		if !(strings.HasPrefix(u, "turn:") || strings.HasPrefix(u, "turns:")) || strings.ContainsAny(u, " \t\r\n\"'<>") || len(u) > 200 {
			return nil, fmt.Errorf("%w: relay URL", ErrInvalid)
		}
	}
	return &Relay{urls: append([]string(nil), urls...), secret: append([]byte(nil), secret...), ttl: ttl}, nil
}

// Credentials returns a fresh credential valid from now for the lifetime.
func (r *Relay) Credentials(now time.Time) Credentials {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		panic("calls: no randomness")
	}
	expires := now.Add(r.ttl)
	username := strconv.FormatInt(expires.Unix(), 10) + ":" + base64.RawURLEncoding.EncodeToString(id[:])
	mac := hmac.New(sha1.New, r.secret)
	mac.Write([]byte(username))
	return Credentials{URLs: append([]string(nil), r.urls...), Username: username,
		Credential: base64.StdEncoding.EncodeToString(mac.Sum(nil)), Expires: expires}
}
