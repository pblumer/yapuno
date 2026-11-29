package guardianmailer

import (
	"io"
	"mime/quotedprintable"
	"net/mail"
	"strings"
	"testing"
)

func TestPasswordMailCarriesTheExactLinkInGerman(t *testing.T) {
	link := "https://yapuno.example/login/verify?token=AbCdEfGhIjKlMnOpQrStUvWxYz0123456789-_AbCdEfG"
	raw, err := passwordMail("yapuno@example.org", "anna@example.org", link)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(raw, "\r\n") {
		if len(line) > 78 || strings.ContainsAny(line, "\r\n") {
			t.Fatalf("line not wire-safe: %q", line)
		}
		for _, b := range []byte(line) {
			if b > 126 {
				t.Fatalf("non-ASCII byte on the wire: %q", line)
			}
		}
	}
	msg, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if msg.Header.Get("To") != "anna@example.org" || !strings.Contains(msg.Header.Get("Subject"), "Passwort") || msg.Header.Get("Auto-Submitted") != "auto-generated" {
		t.Fatalf("headers: %v", msg.Header)
	}
	decoded, err := io.ReadAll(quotedprintable.NewReader(msg.Body))
	if err != nil {
		t.Fatal(err)
	}
	body := strings.ReplaceAll(string(decoded), "\r\n", "\n")
	if !strings.Contains(body, "\n"+link+"\n") || strings.Count(body, "https://") != 1 {
		t.Fatalf("link not intact: %q", body)
	}
	for _, want := range []string{"Passwort", "10 Minuten", "nur einmal", "ignoriere", "bisheriges Passwort", "anderen Geräten"} {
		if !strings.Contains(body, want) {
			t.Errorf("body misses %q", want)
		}
	}
	if strings.Contains(body, "ß") {
		t.Error("body uses ß")
	}
	for _, bad := range []string{"", "http://yapuno.example/login/verify?token=x", "https://yapuno.example/x\r\nBcc: a@example.org", "https://yapuno.example/a b", "https://yapuno.example/ä"} {
		if _, err := passwordMail("yapuno@example.org", "anna@example.org", bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
