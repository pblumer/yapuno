package childweb

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/pblumer/yapuno/internal/play"
)

func TestSummaryPrefersYourTurnOverInvitations(t *testing.T) {
	list := []boardGame{{Name: "Schach", Note: "Einladung"}, {Name: "Vier gewinnt"}, {Name: "Codeknacker", Note: "Du bist dran"}}
	if short, long := summary(list); short != "Du bist dran" || long != "Du bist dran: Codeknacker" {
		t.Fatalf("turn first: %q %q", short, long)
	}
	list[2].Note = ""
	if short, long := summary(list); short != "Einladung" || long != "Einladung: Schach" {
		t.Fatalf("invitation: %q %q", short, long)
	}
	list[0].Note, list[1].Note = "", "Du bist am Zug"
	if short, long := summary(list); short != "Du bist dran" || long != "Du bist dran: Vier gewinnt" {
		t.Fatalf("chess-style turn: %q %q", short, long)
	}
	if short, long := summary([]boardGame{{Name: "Schach"}}); short != "" || long != "" {
		t.Fatalf("nothing waits: %q %q", short, long)
	}
}

func TestTogetherPageListsAllowedGamesInOrder(t *testing.T) {
	cw := newCodeWorld(t)
	hub := cw.get("/child/together/"+cw.ab, cw.alex)
	body := hub.Body.String()
	chess, code := strings.Index(body, `href="/child/play/`+cw.ab+`"`), strings.Index(body, `href="/child/code/`+cw.ab+`"`)
	if hub.Code != http.StatusOK || chess < 0 || code < chess || !strings.Contains(body, "<h1>Mit Bea spielen</h1>") {
		t.Fatalf("hub: %d %s", hub.Code, body)
	}
	// What waits is shown next to the game, and on the home page.
	f := cw.fields(t, cw.alex, "/child/code/"+cw.ab)
	f.Set("level", "easy")
	if rec := cw.post(cw.alex, "/child/code/"+cw.ab+"/invite", pick(f, "123")); rec.Code != http.StatusSeeOther {
		t.Fatal(rec.Code)
	}
	if body := cw.get("/child/together/"+cw.ab, cw.bea).Body.String(); !strings.Contains(body, "Codeknacker<small>Einladung</small>") {
		t.Fatalf("note on the hub: %s", body)
	}
	if home := cw.get("/child", cw.bea).Body.String(); !strings.Contains(home, `<small aria-hidden="true">Einladung</small>`) {
		t.Fatal("note on the home page")
	}
	// Nobody else reaches the hub of a contact, and a malformed path is not
	// found.
	if rec := cw.get("/child/together/"+cw.ab, cw.cem); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/child" {
		t.Fatalf("outsider: %d", rec.Code)
	}
	if rec := cw.get("/child/together/"+url.PathEscape("../x"), cw.alex); rec.Code != http.StatusNotFound {
		t.Fatalf("bad id: %d", rec.Code)
	}
	if rec := cw.get("/child/together/"+cw.ab, nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("signed out: %d", rec.Code)
	}
	// With every game switched off there is nothing to choose.
	for _, g := range []string{play.GameChess, play.GameCode} {
		if err := cw.settings.SetEnabled("guardian-b", "tenant-b", "child-b", g, false); err != nil {
			t.Fatal(err)
		}
	}
	if rec := cw.get("/child/together/"+cw.ab, cw.alex); rec.Code != http.StatusSeeOther {
		t.Fatalf("no game left: %d", rec.Code)
	}
	if strings.Contains(cw.get("/child", cw.alex).Body.String(), "/child/together/"+cw.ab) {
		t.Fatal("home link without games")
	}
	if strings.Contains(cw.get("/child/chat/"+cw.ab, cw.alex).Body.String(), "/child/together/") {
		t.Fatal("chat link without games")
	}
}
