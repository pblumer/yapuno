package childweb

import (
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pblumer/yapuno/internal/codegames"
	"github.com/pblumer/yapuno/internal/games"
	"github.com/pblumer/yapuno/internal/messages"
	"github.com/pblumer/yapuno/internal/play"
	"github.com/pblumer/yapuno/internal/practice"
)

type codeWorld struct {
	*playWorld
	duels *codegames.Store
}

func newCodeWorld(t *testing.T) *codeWorld {
	t.Helper()
	pw := newPlayWorld(t)
	dir := t.TempDir()
	access, err := games.NewAccess(play.GameCode, pw.contacts, pw.pairing, pw.families, pw.settings)
	if err != nil {
		t.Fatal(err)
	}
	duels, err := codegames.Open(filepath.Join(dir, "code.json"), access, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	solo, err := practice.OpenCode(filepath.Join(dir, "code-practice.json"), pw.pairing, pw.families, pw.settings, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	chats, err := messages.Open(filepath.Join(dir, "messages.log"), pw.contacts, pw.pairing, pw.families, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = chats.Close() })
	if pw.handler, err = New(pw.sessions, pw.families, Options{Contacts: pw.contacts, Games: pw.store, Code: duels, CodePractice: solo, Messages: chats}); err != nil {
		t.Fatal(err)
	}
	return &codeWorld{playWorld: pw, duels: duels}
}

func (cw *codeWorld) fields(t *testing.T, cookie *http.Cookie, path string) url.Values {
	t.Helper()
	body := cw.get(path, cookie).Body.String()
	v := url.Values{}
	for _, re := range []struct {
		name string
		m    []string
	}{{"csrf_token", csrfInput.FindStringSubmatch(body)}, {"client_id", clientIDInput.FindStringSubmatch(body)}, {"game", gameInput.FindStringSubmatch(body)}} {
		if re.m != nil {
			v.Set(re.name, re.m[1])
		}
	}
	if v.Get("csrf_token") == "" {
		t.Fatalf("no form on %s: %s", path, body)
	}
	return v
}

func pick(v url.Values, code string) url.Values {
	for i, c := range code {
		v.Set("p"+string(rune('1'+i)), string(c))
	}
	return v
}

func TestCodeDuelThroughForms(t *testing.T) {
	cw := newCodeWorld(t)
	path := "/child/code/" + cw.ab
	home := cw.get("/child", cw.alex).Body.String()
	if !strings.Contains(home, `href="/child/together/`+cw.ab+`"`) || !strings.Contains(home, `href="/child/code-practice"`) {
		t.Fatalf("home: %s", home)
	}
	if hub := cw.get("/child/together/"+cw.ab, cw.alex).Body.String(); !strings.Contains(hub, `href="`+path+`"`) || !strings.Contains(hub, "Codeknacker") {
		t.Fatalf("games with Bea: %s", hub)
	}
	if page := cw.get(path+"?level=normal", cw.alex).Body.String(); !strings.Contains(page, `name="p4"`) {
		t.Fatal("the normal level has four places")
	}
	f := cw.fields(t, cw.alex, path)
	f.Set("level", "easy")
	if rec := cw.post(cw.alex, path+"/invite", pick(f, "113")); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Dieser Code passt nicht") {
		t.Fatalf("repeated colour in easy: %d", rec.Code)
	}
	if rec := cw.post(cw.alex, path+"/invite", pick(f, "123")); rec.Code != http.StatusSeeOther {
		t.Fatalf("invite: %d %s", rec.Code, rec.Body.String())
	}
	if home := cw.get("/child", cw.bea).Body.String(); !strings.Contains(home, "Mit Alex spielen. Einladung: Codeknacker") {
		t.Fatal("invitation not on Bea's home page")
	}
	bea := cw.get(path, cw.bea).Body.String()
	if strings.Contains(bea, `aria-label="Rot, Gelb, Grün"`) {
		t.Fatal("Bea sees Alex's secret")
	}
	f = cw.fields(t, cw.bea, path)
	f.Set("kind", "accept")
	if rec := cw.post(cw.bea, path+"/act", pick(f, "321")); rec.Code != http.StatusSeeOther {
		t.Fatalf("accept: %d %s", rec.Code, rec.Body.String())
	}
	guess := func(c *http.Cookie, code, count string) int {
		t.Helper()
		f := cw.fields(t, c, path)
		f.Set("kind", "guess")
		f.Set("count", count)
		return cw.post(c, path+"/act", pick(f, code)).Code
	}
	if code := guess(cw.bea, "1234", "0"); code != http.StatusBadRequest {
		t.Fatalf("four places in easy: %d", code)
	}
	if code := guess(cw.bea, "312", "5"); code != http.StatusConflict {
		t.Fatalf("stale count: %d", code)
	}
	if code := guess(cw.bea, "123", "0"); code != http.StatusSeeOther {
		t.Fatalf("Bea cracks: %d", code)
	}
	if page := cw.get(path, cw.bea).Body.String(); !strings.Contains(page, "Geknackt, mit dem ersten Versuch! Warte auf Alex.") {
		t.Fatalf("Bea waits: %s", page)
	}
	if code := guess(cw.alex, "123", "0"); code != http.StatusSeeOther {
		t.Fatalf("Alex guesses: %d", code)
	}
	alex := cw.get(path, cw.alex).Body.String()
	if !strings.Contains(alex, "Bea hat gewonnen.") || !strings.Contains(alex, `aria-label="Grün, Gelb, Rot"`) {
		t.Fatalf("Alex after the end: %s", alex)
	}
	if rec := cw.get(path+"/state", cw.alex); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "tenant") {
		t.Fatalf("state: %d %s", rec.Code, rec.Body.String())
	}
}

func TestCodeRoutesRefuse(t *testing.T) {
	cw := newCodeWorld(t)
	path := "/child/code/" + cw.ab
	f := cw.fields(t, cw.alex, path)
	f.Set("level", "easy")
	if rec := cw.post(cw.alex, path+"/invite", pick(f, "123")); rec.Code != http.StatusSeeOther {
		t.Fatal(rec.Code)
	}
	f = cw.fields(t, cw.bea, path)
	game := f.Get("game")
	// The duel is not reachable through another contact's path.
	other := cw.fields(t, cw.cem, "/child/code/"+cw.ac)
	other.Set("game", game)
	other.Set("kind", "decline")
	if rec := cw.post(cw.cem, "/child/code/"+cw.ac+"/act", other); rec.Code != http.StatusForbidden {
		t.Fatalf("other path: %d", rec.Code)
	}
	// A decline carries no code; a count belongs to a guess only.
	f.Set("kind", "decline")
	if rec := cw.post(cw.bea, path+"/act", pick(f, "321")); rec.Code != http.StatusBadRequest {
		t.Fatalf("decline with code: %d", rec.Code)
	}
	f = cw.fields(t, cw.bea, path)
	f.Set("kind", "accept")
	f.Set("count", "0")
	if rec := cw.post(cw.bea, path+"/act", pick(f, "321")); rec.Code != http.StatusBadRequest {
		t.Fatalf("accept with count: %d", rec.Code)
	}
	f.Del("count")
	f.Set("csrf_token", "wrong")
	if rec := cw.post(cw.bea, path+"/act", pick(f, "321")); rec.Code != http.StatusForbidden {
		t.Fatalf("bad csrf: %d", rec.Code)
	}
	// Bea's guardians switch the game off: no page, no state, no link.
	if err := cw.settings.SetEnabled("guardian-b", "tenant-b", "child-b", play.GameCode, false); err != nil {
		t.Fatal(err)
	}
	if rec := cw.get(path, cw.bea); rec.Code != http.StatusSeeOther {
		t.Fatalf("page after switch-off: %d", rec.Code)
	}
	if rec := cw.get(path+"/state", cw.alex); rec.Code != http.StatusForbidden {
		t.Fatalf("state after switch-off: %d", rec.Code)
	}
	if strings.Contains(cw.get("/child/together/"+cw.ab, cw.alex).Body.String(), path) {
		t.Fatal("game listed after switch-off")
	}
	if !strings.Contains(cw.get("/child/together/"+cw.ac, cw.alex).Body.String(), `href="/child/code/`+cw.ac+`"`) {
		t.Fatal("code-breaking game with Cem missing")
	}
}

func TestCodePracticeRoutes(t *testing.T) {
	cw := newCodeWorld(t)
	page := cw.get("/child/code-practice", cw.alex)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "Codeknacker gegen den Computer") {
		t.Fatalf("page: %d", page.Code)
	}
	f := cw.fields(t, cw.alex, "/child/code-practice")
	f.Set("level", "normal")
	if rec := cw.post(cw.alex, "/child/code-practice/start", f); rec.Code != http.StatusSeeOther {
		t.Fatalf("start: %d %s", rec.Code, rec.Body.String())
	}
	f = cw.fields(t, cw.alex, "/child/code-practice")
	f.Set("count", "0")
	if rec := cw.post(cw.alex, "/child/code-practice/guess", pick(f, "1122")); rec.Code != http.StatusSeeOther {
		t.Fatalf("guess: %d %s", rec.Code, rec.Body.String())
	}
	if body := cw.get("/child/code-practice", cw.alex).Body.String(); !strings.Contains(body, "Noch 9 Versuche") || !strings.Contains(body, `name="count" value="1"`) {
		t.Fatalf("after a guess: %s", body)
	}
	f = cw.fields(t, cw.alex, "/child/code-practice")
	f.Set("count", "x")
	if rec := cw.post(cw.alex, "/child/code-practice/guess", pick(f, "1122")); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad count: %d", rec.Code)
	}
	f = cw.fields(t, cw.alex, "/child/code-practice")
	if rec := cw.post(cw.alex, "/child/code-practice/giveup", f); rec.Code != http.StatusSeeOther {
		t.Fatalf("give up: %d", rec.Code)
	}
	if body := cw.get("/child/code-practice", cw.alex).Body.String(); !strings.Contains(body, "Du hast aufgegeben") {
		t.Fatalf("after giving up: %s", body)
	}
	if rec := cw.get("/child/code.js", nil); rec.Code != http.StatusOK {
		t.Fatalf("script: %d", rec.Code)
	}
	if err := cw.settings.SetEnabled("guardian-a", "tenant-a", "child-a", play.GameCode, false); err != nil {
		t.Fatal(err)
	}
	if rec := cw.get("/child/code-practice", cw.alex); rec.Code != http.StatusSeeOther {
		t.Fatalf("practice after switch-off: %d", rec.Code)
	}
	if strings.Contains(cw.get("/child", cw.alex).Body.String(), "code-practice") {
		t.Fatal("practice link after switch-off")
	}
}
