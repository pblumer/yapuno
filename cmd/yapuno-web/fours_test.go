package main

import (
	"bytes"
	"fmt"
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


func TestFoursEndToEndWithPushFamilyAndSwitch(t *testing.T) {
	s := newChatServer(t, false)
	s.chess, s.fours, s.withPush = true, true, true
	s.start(false)
	alexDevice, alex := s.device("guardian-a", alexParty)
	_, bea := s.device("guardian-b", beaParty)
	anna := s.issue("guardian-a", "tenant-a")
	if code := s.subscribe(bea, beaEndpoint); code != http.StatusNoContent {
		t.Fatalf("Bea subscribes: %d", code)
	}
	path := "/child/fours/" + s.link
	home := s.do(http.MethodGet, "/child", alex, nil).Body.String()
	if !strings.Contains(home, `href="/child/together/`+s.link+`"`) || !strings.Contains(home, `href="/child/fours-practice"`) {
		t.Fatalf("child home: %s", home)
	}
	if hub := s.do(http.MethodGet, "/child/together/"+s.link, alex, nil).Body.String(); !strings.Contains(hub, `href="`+path+`"`) || !strings.Contains(hub, `href="/child/play/`+s.link+`"`) {
		t.Fatalf("games with Bea: %s", hub)
	}
	form := func(cookie *http.Cookie) url.Values {
		v := url.Values{}
		for _, f := range chessFormField.FindAllStringSubmatch(s.do(http.MethodGet, path, cookie, nil).Body.String(), -1) {
			v.Set(f[1], f[2])
		}
		return v
	}
	f := form(alex)
	f.Set("mode", "live-5")
	if w := s.do(http.MethodPost, path+"/invite", alex, f); w.Code != http.StatusSeeOther {
		t.Fatalf("invite: %d %s", w.Code, w.Body.String())
	}
	if pushes := s.flush(); len(pushes) != 1 || pushes[0].endpoint != beaEndpoint || pushes[0].body != "" {
		t.Fatalf("invitation pushes: %+v", pushes)
	}
	if got := s.notice(bea); !got["invite"] || got["turn"] {
		t.Fatalf("Bea's device asks: %v", got)
	}
	f = form(bea)
	f.Set("kind", "accept")
	if w := s.do(http.MethodPost, path+"/act", bea, f); w.Code != http.StatusSeeOther {
		t.Fatalf("accept: %d", w.Code)
	}
	s.flush()
	first, second := alex, bea
	if !strings.Contains(s.do(http.MethodGet, path, alex, nil).Body.String(), "Du bist am Zug.") {
		first, second = bea, alex
	}
	ply := 0
	drop := func(cookie *http.Cookie, col string) {
		t.Helper()
		f := form(cookie)
		f.Set("kind", "move")
		f.Set("move", col)
		f.Set("ply", fmt.Sprint(ply))
		if w := s.do(http.MethodPost, path+"/act", cookie, f); w.Code != http.StatusSeeOther {
			t.Fatalf("drop %s: %d %s", col, w.Code, w.Body.String())
		}
		ply++
	}
	drop(first, "4")
	if first == alex {
		if pushes := s.flush(); len(pushes) != 1 || pushes[0].endpoint != beaEndpoint {
			t.Fatalf("turn push: %+v", pushes)
		}
		if got := s.notice(bea); !got["turn"] {
			t.Fatalf("Bea's turn: %v", got)
		}
	}
	for _, col := range []string{"4", "1", "5", "2", "6"} {
		who := second
		if ply%2 == 0 {
			who = first
		}
		drop(who, col)
	}
	drop(first, "3")
	if body := s.do(http.MethodGet, path, first, nil).Body.String(); !strings.Contains(body, "Vier in einer Reihe! Du hast gewonnen.") {
		t.Fatalf("winner page: %s", body)
	}
	// The chess log holds nothing of it.
	if v, found, err := s.games.Latest(games.Principal{Party: alexParty, DeviceID: alexDevice}, s.link); err != nil || found {
		t.Fatalf("chess store: %+v %v %v", v, found, err)
	}

	// Practice against the computer.
	if w := s.do(http.MethodGet, "/child/fours-practice", alex, nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Vier gewinnt gegen den Computer") {
		t.Fatalf("practice page: %d", w.Code)
	}

	// The guardian plays the own child from the overview and the chat.
	if o := s.do(http.MethodGet, "/family", anna, nil).Body.String(); !strings.Contains(o, `href="/family/together/child-a"`) || !strings.Contains(s.do(http.MethodGet, "/family/together/child-a", anna, nil).Body.String(), `href="/family/fours/child-a"`) {
		t.Fatalf("overview: %s", o)
	}
	if w := s.do(http.MethodGet, "/family/fours/child-a", anna, nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Vier gewinnt mit Alex") {
		t.Fatalf("guardian page: %d", w.Code)
	}
	if w := s.do(http.MethodGet, "/family/fours.js", anna, nil); w.Code != http.StatusOK {
		t.Fatalf("guardian script: %d", w.Code)
	}
	guardianChat := regexp.MustCompile(`href="/family/chat/([0-9a-f]{32})"`).FindStringSubmatch(s.do(http.MethodGet, "/family/chat", anna, nil).Body.String())
	if guardianChat == nil || !strings.Contains(s.do(http.MethodGet, "/family/chat/"+guardianChat[1], anna, nil).Body.String(), `href="/family/together/child-a"`) {
		t.Fatal("no link to four in a row in the guardian's chat with the child")
	}
	family := games.FamilyScope("tenant-a", "guardian-a", "child-a")
	if !strings.Contains(s.do(http.MethodGet, "/child/together/"+family, alex, nil).Body.String(), `href="/child/fours/`+family+`"`) {
		t.Fatal("no link to four in a row next to the guardian")
	}
	if strings.Contains(s.do(http.MethodGet, "/family", anna, nil).Body.String(), "Vier gewinnt,") {
		t.Fatal("four in a row listed as inactive")
	}

	// Switching chess off leaves four in a row; switching it off removes it.
	if err := s.settings.SetEnabled("guardian-b", "tenant-b", "child-b", play.GameChess, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.do(http.MethodGet, "/child/together/"+s.link, alex, nil).Body.String(), `href="`+path+`"`) {
		t.Fatal("chess off took four in a row away")
	}
	if err := s.settings.SetEnabled("guardian-b", "tenant-b", "child-b", play.GameFours, false); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(s.do(http.MethodGet, "/child", alex, nil).Body.String(), `href="/child/together/`+s.link+`"`) {
		t.Fatal("link although Bea may not play")
	}
	if w := s.do(http.MethodGet, path, alex, nil); w.Code != http.StatusSeeOther {
		t.Fatalf("page although Bea may not play: %d", w.Code)
	}
}

func TestFoursConfigurationIsChecked(t *testing.T) {
	s := newChatServer(t, false)
	s.chess, s.fours = true, true
	s.start(false)
	if _, err := newHandler("https://app.example.org", s.families, s.guardians, &fakeMailer{}, s.sessions, optionalStores{pairing: s.pairing, contacts: s.contacts, play: s.settings, fours: s.foursStore}); err == nil {
		t.Fatal("four in a row without chess accepted")
	}
	if _, err := newHandler("https://app.example.org", s.families, s.guardians, &fakeMailer{}, s.sessions, optionalStores{pairing: s.pairing, contacts: s.contacts, play: s.settings, games: s.games, foursPractice: s.foursPractice}); err == nil {
		t.Fatal("practice of four in a row without four in a row accepted")
	}
	if inactive := (optionalStores{games: s.games}).inactive(); !contains(inactive, "Vier gewinnt") {
		t.Fatalf("inactive list: %v", inactive)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func TestFoursGamesGoWithTheContactAndTheChild(t *testing.T) {
	s := newSecurityServer(t, false)
	s.signupPath = filepath.Join(s.root, "signup.json")
	s.chatPath = filepath.Join(s.root, "guardian-chat.log")
	s.chess, s.fours = true, true
	s.start(false)
	cs := &chatServer{securityServer: s}
	link := cs.connect("guardian-a", alexParty, "guardian-b", beaParty)
	alexDevice, _ := cs.device("guardian-a", alexParty)
	beaDevice, _ := cs.device("guardian-b", beaParty)
	alexP, beaP := games.Principal{Party: alexParty, DeviceID: alexDevice}, games.Principal{Party: beaParty, DeviceID: beaDevice}
	v, err := s.foursStore.Invite(alexP, link, "client-id-0000000001", games.Correspondence, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.foursStore.Act(beaP, v.ID, games.Action{Kind: games.Accept, ClientID: "client-id-0000000002"}); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(s.root, "fours.log")
	if raw, _ := os.ReadFile(logPath); !strings.Contains(string(raw), link) {
		t.Fatal("precondition: the game is on disk")
	}
	// Guardian B ends the contact; the game is gone from disk.
	gb := s.issue("guardian-b", "tenant-b")
	form := url.Values{"csrf_token": {s.csrf(gb, "/family/contacts?child_id=child-b")}, "child_id": {"child-b"}, "link_id": {link}, "confirm": {"yes"}}
	if w := s.do(http.MethodPost, "/family/contacts/remove", gb, form); w.Code != http.StatusSeeOther {
		t.Fatalf("remove contact: %d", w.Code)
	}
	if raw, _ := os.ReadFile(logPath); len(bytes.TrimSpace(raw)) != 0 {
		t.Fatalf("games of the ended contact are still on disk: %s", raw)
	}
	// A family game and a practice game of Alex go with Alex's profile.
	anna := s.issue("guardian-a", "tenant-a")
	if w := s.do(http.MethodPost, "/family/children", anna, url.Values{"csrf_token": {s.csrf(anna, "/family/children")}, "name": {"Ari"}}); w.Code != http.StatusSeeOther {
		t.Fatalf("second child: %d", w.Code)
	}
	if _, err := s.foursStore.GuardianInvite(games.GuardianPrincipal{TenantID: "tenant-a", GuardianID: "guardian-a"}, "child-a", "client-id-0000000003", games.Correspondence, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.foursPractice.Start(alexP, "easy", "white"); err != nil {
		t.Fatal(err)
	}
	w := s.do(http.MethodPost, "/family/children/delete", anna, url.Values{"csrf_token": {s.csrf(anna, "/family/children/delete?child_id=child-a")}, "child_id": {"child-a"}, "name": {"Alex"}})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("delete: %d %s", w.Code, w.Body.String())
	}
	for _, name := range []string{"fours.log", "fours-practice.json"} {
		raw, err := os.ReadFile(filepath.Join(s.root, name))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), `"child-a"`) {
			t.Fatalf("%s still holds the deleted child: %s", name, raw)
		}
	}
}
