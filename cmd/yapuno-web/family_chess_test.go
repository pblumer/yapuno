package main

import (
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/pblumer/yapuno/internal/devicepairing/pairingtest"
	"github.com/pblumer/yapuno/internal/play"
)

var (
	familyPlayLink = regexp.MustCompile(`href="/child/together/([0-9a-f]{32})" aria-label="Mit `)
	chessFormField = regexp.MustCompile(`name="(client_id|game|csrf_token)" value="([^"]+)"`)
)

func TestChildPlaysOwnGuardianAndSeesOnlyOwnRating(t *testing.T) {
	s := newSecurityServer(t, false)
	s.chatPath = filepath.Join(s.root, "guardian-chat.log")
	s.chess = true
	s.start(false)
	deviceID, key := pairingtest.Pair(t, s.pairing, "guardian-a", "tenant-a", "child-a")
	alex := childLogin(t, s.handler, deviceID, key)
	anna := s.issue("guardian-a", "tenant-a")
	// On by default; switched off, there is no family game either.
	if err := s.settings.SetEnabled("guardian-a", "tenant-a", "child-a", play.GameChess, false); err != nil {
		t.Fatal(err)
	}
	if familyPlayLink.MatchString(s.do(http.MethodGet, "/child", alex, nil).Body.String()) {
		t.Fatal("family chess offered while chess is switched off")
	}
	if err := s.settings.SetEnabled("guardian-a", "tenant-a", "child-a", play.GameChess, true); err != nil {
		t.Fatal(err)
	}
	m := familyPlayLink.FindStringSubmatch(s.do(http.MethodGet, "/child", alex, nil).Body.String())
	if m == nil {
		t.Fatal("no chess link next to the guardian")
	}
	scope := m[1]
	// Both sides of the family chat link to the game.
	childChat := regexp.MustCompile(`href="/child/chat/([0-9a-f]{32})"`).FindStringSubmatch(s.do(http.MethodGet, "/child", alex, nil).Body.String())
	if childChat == nil || !strings.Contains(s.do(http.MethodGet, "/child/chat/"+childChat[1], alex, nil).Body.String(), `href="/child/together/`+scope+`"`) {
		t.Fatal("no chess link in the child's chat with its guardian")
	}
	guardianChat := regexp.MustCompile(`href="/family/chat/([0-9a-f]{32})"`).FindStringSubmatch(s.do(http.MethodGet, "/family/chat", anna, nil).Body.String())
	if guardianChat == nil || !strings.Contains(s.do(http.MethodGet, "/family/chat/"+guardianChat[1], anna, nil).Body.String(), `href="/family/together/child-a"`) {
		t.Fatal("no chess link in the guardian's chat with the child")
	}
	// Switched off, neither side of the chat offers chess.
	if err := s.settings.SetEnabled("guardian-a", "tenant-a", "child-a", play.GameChess, false); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(s.do(http.MethodGet, "/family/chat/"+guardianChat[1], anna, nil).Body.String(), "/family/together/") ||
		strings.Contains(s.do(http.MethodGet, "/child/chat/"+childChat[1], alex, nil).Body.String(), "/child/together/") {
		t.Fatal("chess link in the chat although chess is switched off")
	}
	if err := s.settings.SetEnabled("guardian-a", "tenant-a", "child-a", play.GameChess, true); err != nil {
		t.Fatal(err)
	}
	formOf := func(path string, cookie *http.Cookie) url.Values {
		v := url.Values{}
		for _, f := range chessFormField.FindAllStringSubmatch(s.do(http.MethodGet, path, cookie, nil).Body.String(), -1) {
			v.Set(f[1], f[2])
		}
		return v
	}
	// The guardian invites from the family area.
	if !strings.Contains(s.do(http.MethodGet, "/family", anna, nil).Body.String(), `href="/family/together/child-a"`) ||
		!strings.Contains(s.do(http.MethodGet, "/family/together/child-a", anna, nil).Body.String(), `href="/family/play/child-a"`) {
		t.Fatal("no chess link on the family overview")
	}
	f := formOf("/family/play/child-a", anna)
	f.Set("mode", "correspondence")
	if w := s.do(http.MethodPost, "/family/play/child-a/invite", anna, f); w.Code != http.StatusSeeOther {
		t.Fatalf("guardian invites: %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(s.do(http.MethodGet, "/child", alex, nil).Body.String(), ". Einladung: Schach") {
		t.Fatal("child not told about the invitation")
	}
	f = formOf("/child/play/"+scope, alex)
	f.Set("kind", "accept")
	if w := s.do(http.MethodPost, "/child/play/"+scope+"/act", alex, f); w.Code != http.StatusSeeOther {
		t.Fatalf("child accepts: %d", w.Code)
	}
	// Alex resigns; the game is rated, and only Alex sees Alex's rating.
	f = formOf("/child/play/"+scope, alex)
	f.Set("kind", "resign")
	if w := s.do(http.MethodPost, "/child/play/"+scope+"/act", alex, f); w.Code != http.StatusSeeOther {
		t.Fatalf("resign: %d", w.Code)
	}
	home := s.do(http.MethodGet, "/child", alex, nil).Body.String()
	if !strings.Contains(home, "Deine Schachwertung: <strong>980</strong>") {
		t.Fatalf("child's rating: %s", home)
	}
	// A rating is a standalone number; random identifiers on the page (the
	// game id in data-sig is 32 hex characters) may contain the same digits.
	rating := regexp.MustCompile(`(^|[^0-9A-Za-z])(980|1020)([^0-9A-Za-z]|$)`)
	for _, page := range []string{"/family", "/family/play/child-a", "/family/games?child_id=child-a"} {
		if body := s.do(http.MethodGet, page, anna, nil).Body.String(); strings.Contains(body, "Schachwertung") || rating.MatchString(body) {
			t.Fatalf("guardian sees a rating on %s", page)
		}
	}
	// Guardians of another family get nowhere near Alex's game.
	bruno := s.issue("guardian-b", "tenant-b")
	if w := s.do(http.MethodGet, "/family/play/child-a", bruno, nil); w.Code != http.StatusSeeOther {
		t.Fatalf("other guardian opened the game: %d", w.Code)
	}
	if w := s.do(http.MethodGet, "/child/play/"+scope+"/state", bruno, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("guardian session on child route: %d", w.Code)
	}
}
