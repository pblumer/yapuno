package familyweb

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/pblumer/yapuno/internal/play"
)

func TestTogetherNote(t *testing.T) {
	list := []familyGame{{Name: "Schach", Note: "Einladung"}, {Name: "Vier gewinnt", Note: "Du bist dran"}, {Name: "Codeknacker"}}
	if got := togetherNote(list); got != "Du bist dran: Vier gewinnt" {
		t.Fatalf("%q", got)
	}
	list[1].Note = ""
	if got := togetherNote(list); got != "Einladung: Schach" {
		t.Fatalf("%q", got)
	}
	list[0].Note = ""
	if got := togetherNote(list); got != "Schach, Vier gewinnt, Codeknacker" {
		t.Fatalf("%q", got)
	}
}

func TestGuardianTogetherPage(t *testing.T) {
	pw := newPlayPagesWorld(t)
	if _, err := NewTogetherPages(testAuth{session: sessionA}, GameStores{}, pw.families, pw.looks); err == nil {
		t.Fatal("a page without any game store")
	}
	h, err := NewTogetherPages(testAuth{session: sessionA}, GameStores{Chess: pw.games}, pw.families, pw.looks)
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	w := get("/family/together/child-a")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `href="/family/play/child-a"`) || !strings.Contains(w.Body.String(), "<h1>Mit Alex spielen</h1>") {
		t.Fatalf("page: %d %s", w.Code, w.Body.String())
	}
	// Not for a child of another family, and not when nothing is allowed.
	if w := get("/family/together/child-b"); w.Code != http.StatusSeeOther {
		t.Fatalf("other family's child: %d", w.Code)
	}
	if err := pw.settings.SetEnabled("guardian-a", "tenant-a", "child-a", play.GameChess, false); err != nil {
		t.Fatal(err)
	}
	if w := get("/family/together/child-a"); w.Code != http.StatusSeeOther {
		t.Fatalf("nothing allowed: %d", w.Code)
	}
	anonymous, _ := NewTogetherPages(testAuth{}, GameStores{Chess: pw.games}, pw.families, pw.looks)
	w = httptest.NewRecorder()
	anonymous.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/family/together/child-a", nil))
	if w.Code == http.StatusOK {
		t.Fatal("signed out")
	}
}
