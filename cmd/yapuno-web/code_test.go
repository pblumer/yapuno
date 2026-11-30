package main

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/pblumer/yapuno/internal/games"
	"github.com/pblumer/yapuno/internal/play"
)

var codeGameField = regexp.MustCompile(`name="(client_id|game|csrf_token)" value="([^"]+)"`)

func codeForm(s *chatServer, path string, cookie *http.Cookie, code string) url.Values {
	v := url.Values{}
	for _, f := range codeGameField.FindAllStringSubmatch(s.do(http.MethodGet, path, cookie, nil).Body.String(), -1) {
		v.Set(f[1], f[2])
	}
	for i, c := range code {
		v.Set("p"+string(rune('1'+i)), string(c))
	}
	return v
}

func TestCodeBreakingEndToEndWithPushFamilyAndSwitch(t *testing.T) {
	s := newChatServer(t, false)
	s.chess, s.code, s.withPush = true, true, true
	s.start(false)
	_, alex := s.device("guardian-a", alexParty)
	_, bea := s.device("guardian-b", beaParty)
	anna := s.issue("guardian-a", "tenant-a")
	for _, c := range []struct {
		cookie   *http.Cookie
		endpoint string
	}{{alex, alexEndpoint}, {bea, beaEndpoint}} {
		if code := s.subscribe(c.cookie, c.endpoint); code != http.StatusNoContent {
			t.Fatalf("subscribe: %d", code)
		}
	}
	path := "/child/code/" + s.link
	if home := s.do(http.MethodGet, "/child", alex, nil).Body.String(); !strings.Contains(home, `href="/child/together/`+s.link+`"`) || !strings.Contains(home, `href="/child/code-practice"`) {
		t.Fatalf("child home: %s", home)
	}
	if hub := s.do(http.MethodGet, "/child/together/"+s.link, alex, nil).Body.String(); !strings.Contains(hub, `href="`+path+`"`) {
		t.Fatalf("games with Bea: %s", hub)
	}
	f := codeForm(s, path, alex, "123")
	f.Set("level", "easy")
	if w := s.do(http.MethodPost, path+"/invite", alex, f); w.Code != http.StatusSeeOther {
		t.Fatalf("invite: %d %s", w.Code, w.Body.String())
	}
	if pushes := s.flush(); len(pushes) != 1 || pushes[0].endpoint != beaEndpoint || pushes[0].body != "" {
		t.Fatalf("invitation push: %+v", pushes)
	}
	if got := s.notice(bea); !got["invite"] {
		t.Fatalf("Bea's notice: %v", got)
	}
	f = codeForm(s, path, bea, "321")
	f.Set("kind", "accept")
	if w := s.do(http.MethodPost, path+"/act", bea, f); w.Code != http.StatusSeeOther {
		t.Fatalf("accept: %d %s", w.Code, w.Body.String())
	}
	// Alex invited and waited; now Alex is told it is his turn.
	if pushes := s.flush(); len(pushes) != 1 || pushes[0].endpoint != alexEndpoint {
		t.Fatalf("start push: %+v", pushes)
	}
	if got := s.notice(alex); !got["turn"] || got["invite"] {
		t.Fatalf("Alex's notice: %v", got)
	}
	f = codeForm(s, path, alex, "321")
	f.Set("kind", "guess")
	f.Set("count", "0")
	if w := s.do(http.MethodPost, path+"/act", alex, f); w.Code != http.StatusSeeOther {
		t.Fatalf("guess: %d %s", w.Code, w.Body.String())
	}
	if page := s.do(http.MethodGet, path, alex, nil).Body.String(); !strings.Contains(page, "Geknackt, mit dem ersten Versuch! Warte auf Bea.") {
		t.Fatalf("Alex's page: %s", page)
	}
	f = codeForm(s, path, bea, "132")
	f.Set("kind", "guess")
	f.Set("count", "0")
	if w := s.do(http.MethodPost, path+"/act", bea, f); w.Code != http.StatusSeeOther {
		t.Fatalf("Bea guesses: %d", w.Code)
	}
	if page := s.do(http.MethodGet, path, bea, nil).Body.String(); !strings.Contains(page, "Alex hat gewonnen.") {
		t.Fatalf("Bea's page: %s", page)
	}

	// Practice against the computer.
	if w := s.do(http.MethodGet, "/child/code-practice", alex, nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Codeknacker gegen den Computer") {
		t.Fatalf("practice: %d", w.Code)
	}
	// The guardian's side: overview, page, chat, and the child's link.
	if o := s.do(http.MethodGet, "/family", anna, nil).Body.String(); !strings.Contains(o, `href="/family/together/child-a"`) || !strings.Contains(s.do(http.MethodGet, "/family/together/child-a", anna, nil).Body.String(), `href="/family/code/child-a"`) {
		t.Fatalf("overview: %s", o)
	}
	if w := s.do(http.MethodGet, "/family/code/child-a", anna, nil); w.Code != http.StatusOK {
		t.Fatalf("guardian page: %d", w.Code)
	}
	if w := s.do(http.MethodGet, "/family/code.js", anna, nil); w.Code != http.StatusOK {
		t.Fatalf("guardian script: %d", w.Code)
	}
	guardianChat := regexp.MustCompile(`href="/family/chat/([0-9a-f]{32})"`).FindStringSubmatch(s.do(http.MethodGet, "/family/chat", anna, nil).Body.String())
	if guardianChat == nil || !strings.Contains(s.do(http.MethodGet, "/family/chat/"+guardianChat[1], anna, nil).Body.String(), `href="/family/together/child-a"`) {
		t.Fatal("no code link in the guardian's chat")
	}
	family := games.FamilyScope("tenant-a", "guardian-a", "child-a")
	if !strings.Contains(s.do(http.MethodGet, "/child/together/"+family, alex, nil).Body.String(), `href="/child/code/`+family+`"`) {
		t.Fatal("no code link next to the guardian")
	}
	// The own switch: off for Bea, the pair cannot play.
	if err := s.settings.SetEnabled("guardian-b", "tenant-b", "child-b", play.GameCode, false); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(s.do(http.MethodGet, "/child/together/"+s.link, alex, nil).Body.String(), `href="`+path+`"`) {
		t.Fatal("link although Bea may not play")
	}
	if w := s.do(http.MethodGet, path, alex, nil); w.Code != http.StatusSeeOther {
		t.Fatalf("page although Bea may not play: %d", w.Code)
	}
}

func TestCodeBreakingConfigurationAndPurge(t *testing.T) {
	s := newSecurityServer(t, false)
	s.signupPath = filepath.Join(s.root, "signup.json")
	s.chatPath = filepath.Join(s.root, "guardian-chat.log")
	s.chess, s.code = true, true
	s.start(false)
	if _, err := newHandler("https://app.example.org", s.families, s.guardians, &fakeMailer{}, s.sessions, optionalStores{pairing: s.pairing, contacts: s.contacts, play: s.settings, code: s.codeStore, codeAccess: s.codeAccess}); err == nil {
		t.Fatal("the code-breaking game without chess accepted")
	}
	if _, err := newHandler("https://app.example.org", s.families, s.guardians, &fakeMailer{}, s.sessions, optionalStores{pairing: s.pairing, contacts: s.contacts, play: s.settings, games: s.games, codePractice: s.codePractice}); err == nil {
		t.Fatal("practice without duels accepted")
	}
	if inactive := (optionalStores{games: s.games}).inactive(); !contains(inactive, "Codeknacker") {
		t.Fatalf("inactive: %v", inactive)
	}
	cs := &chatServer{securityServer: s}
	link := cs.connect("guardian-a", alexParty, "guardian-b", beaParty)
	alexDevice, _ := cs.device("guardian-a", alexParty)
	alexP := games.Principal{Party: alexParty, DeviceID: alexDevice}
	if _, err := s.codeStore.Invite(alexP, link, "client-id-0000000001", "easy", "123"); err != nil {
		t.Fatal(err)
	}
	duelPath := filepath.Join(s.root, "code.json")
	if raw, _ := os.ReadFile(duelPath); !strings.Contains(string(raw), link) {
		t.Fatal("precondition: the duel is on disk")
	}
	gb := s.issue("guardian-b", "tenant-b")
	form := url.Values{"csrf_token": {s.csrf(gb, "/family/contacts?child_id=child-b")}, "child_id": {"child-b"}, "link_id": {link}, "confirm": {"yes"}}
	if w := s.do(http.MethodPost, "/family/contacts/remove", gb, form); w.Code != http.StatusSeeOther {
		t.Fatalf("remove contact: %d", w.Code)
	}
	if raw, _ := os.ReadFile(duelPath); strings.Contains(string(raw), link) {
		t.Fatalf("duel of the ended contact still on disk: %s", raw)
	}
	anna := s.issue("guardian-a", "tenant-a")
	if w := s.do(http.MethodPost, "/family/children", anna, url.Values{"csrf_token": {s.csrf(anna, "/family/children")}, "name": {"Ari"}}); w.Code != http.StatusSeeOther {
		t.Fatalf("second child: %d", w.Code)
	}
	if _, err := s.codeStore.GuardianInvite(games.GuardianPrincipal{TenantID: "tenant-a", GuardianID: "guardian-a"}, "child-a", "client-id-0000000002", "easy", "123"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.codePractice.Start(alexP, "easy"); err != nil {
		t.Fatal(err)
	}
	w := s.do(http.MethodPost, "/family/children/delete", anna, url.Values{"csrf_token": {s.csrf(anna, "/family/children/delete?child_id=child-a")}, "child_id": {"child-a"}, "name": {"Alex"}})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("delete: %d", w.Code)
	}
	for _, name := range []string{"code.json", "code-practice.json"} {
		raw, err := os.ReadFile(filepath.Join(s.root, name))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), `"child-a"`) {
			t.Fatalf("%s still holds the deleted child: %s", name, raw)
		}
	}
}
