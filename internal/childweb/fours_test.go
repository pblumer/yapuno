package childweb

import (
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pblumer/yapuno/internal/games"
	"github.com/pblumer/yapuno/internal/messages"
	"github.com/pblumer/yapuno/internal/play"
	"github.com/pblumer/yapuno/internal/practice"
)

// foursWorld is a play world with four in a row next to chess.
type foursWorld struct {
	*playWorld
	fours  *games.Store
	foursP *practice.FoursStore
	chats  *messages.Store
}

func newFoursWorld(t *testing.T) *foursWorld {
	t.Helper()
	pw := newPlayWorld(t)
	dir := t.TempDir()
	store, err := games.OpenVariant(games.Fours, filepath.Join(dir, "fours.log"), pw.contacts, pw.pairing, pw.families, pw.settings, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	fp, err := practice.OpenFours(filepath.Join(dir, "fours-practice.json"), pw.pairing, pw.families, pw.settings, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	chats, err := messages.Open(filepath.Join(dir, "messages.log"), pw.contacts, pw.pairing, pw.families, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = chats.Close() })
	if pw.handler, err = New(pw.sessions, pw.families, Options{Contacts: pw.contacts, Games: pw.store, Fours: store, FoursPractice: fp, Messages: chats}); err != nil {
		t.Fatal(err)
	}
	return &foursWorld{playWorld: pw, fours: store, foursP: fp, chats: chats}
}

func (fw *foursWorld) form(t *testing.T, cookie *http.Cookie, path string) pageForm {
	t.Helper()
	body := fw.get(path, cookie).Body.String()
	var f pageForm
	if m := csrfInput.FindStringSubmatch(body); m != nil {
		f.csrf = m[1]
	}
	if m := clientIDInput.FindStringSubmatch(body); m != nil {
		f.client = m[1]
	}
	if m := gameInput.FindStringSubmatch(body); m != nil {
		f.game = m[1]
	}
	if m := plyInput.FindStringSubmatch(body); m != nil {
		f.ply = m[1]
	}
	if f.csrf == "" || f.client == "" {
		t.Fatalf("no form on %s: %s", path, body)
	}
	return f
}

func TestFoursThroughForms(t *testing.T) {
	fw := newFoursWorld(t)
	path := "/child/fours/" + fw.ab
	home := fw.get("/child", fw.alex).Body.String()
	if !strings.Contains(home, `href="/child/together/`+fw.ab+`" aria-label="Mit Bea spielen"`) || strings.Contains(home, path) {
		t.Fatalf("home links: %s", home)
	}
	hub := fw.get("/child/together/"+fw.ab, fw.alex).Body.String()
	if !strings.Contains(hub, `href="`+path+`"`) || !strings.Contains(hub, `href="/child/play/`+fw.ab+`"`) || !strings.Contains(hub, "Mit Bea spielen") {
		t.Fatalf("games with Bea: %s", hub)
	}
	if !strings.Contains(home, `href="/child/fours-practice"`) {
		t.Fatal("practice link missing")
	}
	f := fw.form(t, fw.alex, path)
	if rec := fw.post(fw.alex, path+"/invite", url.Values{"csrf_token": {f.csrf}, "client_id": {f.client}, "mode": {"live-10"}}); rec.Code != http.StatusBadRequest {
		t.Fatalf("chess mode: %d", rec.Code)
	}
	if rec := fw.post(fw.alex, path+"/invite", url.Values{"csrf_token": {f.csrf}, "client_id": {f.client}, "mode": {"correspondence"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("invite: %d %s", rec.Code, rec.Body.String())
	}
	if home := fw.get("/child", fw.bea).Body.String(); !strings.Contains(home, "Mit Alex spielen. Einladung: Vier gewinnt") {
		t.Fatalf("invitation not on home: %s", home)
	}
	// The chess page of the same two is not affected.
	if body := fw.get("/child/play/"+fw.ab, fw.bea).Body.String(); strings.Contains(body, "möchte mit dir") {
		t.Fatal("four in a row leaked into chess")
	}
	f = fw.form(t, fw.bea, path)
	if rec := fw.post(fw.bea, path+"/act", url.Values{"csrf_token": {f.csrf}, "client_id": {f.client}, "game": {f.game}, "kind": {"accept"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("accept: %d", rec.Code)
	}
	first, second := fw.alex, fw.bea
	if !strings.Contains(fw.get(path, fw.alex).Body.String(), "Du bist am Zug.") {
		first, second = fw.bea, fw.alex
	}
	drop := func(cookie *http.Cookie, col string) *http.Response {
		f := fw.form(t, cookie, path)
		rec := fw.post(cookie, path+"/act", url.Values{"csrf_token": {f.csrf}, "client_id": {f.client}, "game": {f.game}, "kind": {"move"}, "move": {col}, "ply": {f.ply}})
		return rec.Result()
	}
	if r := drop(first, "9"); r.StatusCode != http.StatusBadRequest {
		t.Fatalf("no column: %d", r.StatusCode)
	}
	for i, col := range []string{"1", "1", "2", "2", "3", "3"} {
		who := first
		if i%2 == 1 {
			who = second
		}
		if r := drop(who, col); r.StatusCode != http.StatusSeeOther {
			t.Fatalf("drop %d: %d", i, r.StatusCode)
		}
	}
	if r := drop(first, "4"); r.StatusCode != http.StatusSeeOther {
		t.Fatalf("winning drop: %d", r.StatusCode)
	}
	if body := fw.get(path, first).Body.String(); !strings.Contains(body, "Vier in einer Reihe! Du hast gewonnen.") {
		t.Fatalf("winner page: %s", body)
	}
	if body := fw.get(path, second).Body.String(); !strings.Contains(body, "hat gewonnen.") || !strings.Contains(body, "einladen") {
		t.Fatalf("loser page: %s", body)
	}
	if code, sig := fw.sigAt(t, fw.alex, path); code != http.StatusOK || sig == "none" {
		t.Fatalf("state: %d %q", code, sig)
	}
}

func (fw *foursWorld) sigAt(t *testing.T, cookie *http.Cookie, path string) (int, string) {
	t.Helper()
	rec := fw.get(path+"/state", cookie)
	sig := ""
	if i := strings.Index(rec.Body.String(), `"sig":"`); i >= 0 {
		sig = strings.SplitN(rec.Body.String()[i+7:], `"`, 2)[0]
	}
	return rec.Code, sig
}

func TestFoursFollowsItsOwnSwitch(t *testing.T) {
	fw := newFoursWorld(t)
	if err := fw.settings.SetEnabled("guardian-b", "tenant-b", "child-b", play.GameFours, false); err != nil {
		t.Fatal(err)
	}
	hub := fw.get("/child/together/"+fw.ab, fw.alex).Body.String()
	if strings.Contains(hub, "/child/fours/"+fw.ab) || !strings.Contains(hub, "/child/play/"+fw.ab) {
		t.Fatalf("games with Bea after her switch: %s", hub)
	}
	if !strings.Contains(fw.get("/child/together/"+fw.ac, fw.alex).Body.String(), "/child/fours/"+fw.ac) {
		t.Fatal("four in a row with Cem missing")
	}
	if rec := fw.get("/child/fours/"+fw.ab, fw.alex); rec.Code != http.StatusSeeOther {
		t.Fatalf("page after switch: %d", rec.Code)
	}
	if code, _ := fw.sigAt(t, fw.alex, "/child/fours/"+fw.ab); code != http.StatusForbidden {
		t.Fatalf("state after switch: %d", code)
	}
	chat := fw.get("/child/chat/"+fw.ab, fw.alex).Body.String()
	if !strings.Contains(chat, `href="/child/together/`+fw.ab+`" aria-label="Mit Bea spielen"`) {
		t.Fatal("chess still allows the chat link")
	}
	// Alex's own switch takes away practice too.
	if err := fw.settings.SetEnabled("guardian-a", "tenant-a", "child-a", play.GameFours, false); err != nil {
		t.Fatal(err)
	}
	if home := fw.get("/child", fw.alex).Body.String(); strings.Contains(home, "fours") {
		t.Fatal("links after Alex's own switch")
	}
	if rec := fw.get("/child/fours-practice", fw.alex); rec.Code != http.StatusSeeOther {
		t.Fatalf("practice after switch: %d", rec.Code)
	}
}

func TestFoursPracticeRoutes(t *testing.T) {
	fw := newFoursWorld(t)
	page := fw.get("/child/fours-practice", fw.alex)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "Vier gewinnt gegen den Computer") {
		t.Fatalf("page: %d", page.Code)
	}
	f := fw.form(t, fw.alex, "/child/fours-practice")
	if rec := fw.post(fw.alex, "/child/fours-practice/start", url.Values{"csrf_token": {f.csrf}, "client_id": {f.client}, "level": {"hard"}, "color": {"white"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("start: %d %s", rec.Code, rec.Body.String())
	}
	f = fw.form(t, fw.alex, "/child/fours-practice")
	if rec := fw.post(fw.alex, "/child/fours-practice/act", url.Values{"csrf_token": {f.csrf}, "client_id": {f.client}, "game": {""}, "kind": {"move"}, "move": {"4"}, "ply": {"0"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("move: %d %s", rec.Code, rec.Body.String())
	}
	body := fw.get("/child/fours-practice", fw.alex).Body.String()
	if !strings.Contains(body, "Du: Spalte 4") && !strings.Contains(body, "Der Computer: Spalte") {
		t.Fatalf("after move: %s", body)
	}
	if rec := fw.post(fw.alex, "/child/fours-practice/act", url.Values{"csrf_token": {"wrong"}, "client_id": {f.client}, "game": {""}, "kind": {"resign"}}); rec.Code != http.StatusForbidden {
		t.Fatalf("bad csrf: %d", rec.Code)
	}
	if rec := fw.post(fw.alex, "/child/fours-practice/act", url.Values{"csrf_token": {f.csrf}, "client_id": {f.client}, "game": {"x"}, "kind": {"resign"}}); rec.Code != http.StatusBadRequest {
		t.Fatalf("game field: %d", rec.Code)
	}
	if rec := fw.post(nil, "/child/fours-practice/act", url.Values{"csrf_token": {f.csrf}, "client_id": {f.client}, "kind": {"resign"}}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("signed out: %d", rec.Code)
	}
	if rec := fw.get("/child/fours.js", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "YapunoChess") {
		t.Fatalf("script: %d", rec.Code)
	}
}
