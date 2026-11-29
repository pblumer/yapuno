package guardianlogin

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLoginPageConfirmsSignOutWithFixedTextsOnly(t *testing.T) {
	h, _, _, _, _ := harness(t)
	page := func(query string) string {
		w := httptest.NewRecorder()
		h.Routes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "https://yapuno.example.org/login"+query, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("%q: %d", query, w.Code)
		}
		return w.Body.String()
	}
	if plain := page(""); strings.Contains(plain, `role="status"`) || !strings.Contains(plain, `action="/login"`) {
		t.Fatal("plain login page wrong")
	}
	one := page("?notice=signed-out")
	if !strings.Contains(one, `role="status"`) || !strings.Contains(one, "Du bist abgemeldet.") || !strings.Contains(one, `action="/login"`) {
		t.Fatal("sign-out not confirmed")
	}
	all := page("?notice=signed-out-everywhere")
	if !strings.Contains(all, `role="status"`) || !strings.Contains(all, "überall abgemeldet") || !strings.Contains(all, "Links zum Festlegen des Passworts") {
		t.Fatal("sign-out everywhere not confirmed")
	}
	for _, forged := range []string{"?notice=%3Cb%3Ehacked", "?notice=locked", "?notice=signed-out&notice=signed-out-everywhere", "?notice="} {
		if body := page(forged); strings.Contains(body, `role="status"`) || strings.Contains(body, "hacked") {
			t.Fatalf("%q rendered a notice", forged)
		}
	}
}

func TestLoginPageConfirmsADeletedFamily(t *testing.T) {
	h, _, _, _, _ := harness(t)
	page := func(query string) string {
		w := httptest.NewRecorder()
		h.Routes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "https://yapuno.example.org/login"+query, nil))
		return w.Body.String()
	}
	done := page("?notice=family-deleted")
	if !strings.Contains(done, `role="status"`) || !strings.Contains(done, "Familie ist gelöscht") || !strings.Contains(done, "abgemeldet") || strings.Contains(done, "Betreiber") {
		t.Fatalf("deleted: %s", done)
	}
	// If something could not be removed the guardian is told whom to ask.
	left := page("?notice=family-deleted-incomplete")
	if !strings.Contains(left, `role="status"`) || !strings.Contains(left, "Familie ist gelöscht") || !strings.Contains(left, "Betreiber") {
		t.Fatalf("leftovers: %s", left)
	}
}
