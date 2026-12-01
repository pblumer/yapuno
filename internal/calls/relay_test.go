package calls

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestRelayCredentialsAreShortLivedAndAnonymous(t *testing.T) {
	secret := []byte("0123456789abcdef0123456789abcdef")
	r, err := NewRelay([]string{"turn:yapuno.app:3478?transport=udp", "turn:yapuno.app:3478?transport=tcp"}, secret, 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	c := r.Credentials(now)
	expiry, id, ok := strings.Cut(c.Username, ":")
	if !ok || expiry != strconv.FormatInt(now.Add(10*time.Minute).Unix(), 10) || len(id) < 16 {
		t.Fatalf("username %q", c.Username)
	}
	mac := hmac.New(sha1.New, secret)
	mac.Write([]byte(c.Username))
	if c.Credential != base64.StdEncoding.EncodeToString(mac.Sum(nil)) {
		t.Fatal("credential is not the coturn REST HMAC of the username")
	}
	if len(c.URLs) != 2 || !c.Expires.Equal(now.Add(10*time.Minute)) {
		t.Fatalf("credentials %+v", c)
	}
	if other := r.Credentials(now); other.Username == c.Username {
		t.Fatal("two credentials share a username")
	}
	c.URLs[0] = "changed"
	if r.Credentials(now).URLs[0] == "changed" {
		t.Fatal("caller can change the relay's URLs")
	}
}

func TestRelayConfigurationIsChecked(t *testing.T) {
	secret := []byte("0123456789abcdef0123456789abcdef")
	for name, c := range map[string]struct {
		urls   []string
		secret []byte
		ttl    time.Duration
	}{
		"no url":       {nil, secret, time.Minute},
		"stun only":    {[]string{"stun:yapuno.app:3478"}, secret, time.Minute},
		"http":         {[]string{"https://yapuno.app"}, secret, time.Minute},
		"short secret": {[]string{"turn:yapuno.app:3478"}, []byte("short"), time.Minute},
		"no ttl":       {[]string{"turn:yapuno.app:3478"}, secret, 0},
		"long ttl":     {[]string{"turn:yapuno.app:3478"}, secret, 25 * time.Hour},
		"space":        {[]string{"turn:yapuno.app:3478 x"}, secret, time.Minute},
	} {
		if _, err := NewRelay(c.urls, c.secret, c.ttl); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if _, err := NewRelay([]string{"turns:yapuno.app:5349?transport=tcp"}, secret, time.Minute); err != nil {
		t.Fatalf("turns refused: %v", err)
	}
}
