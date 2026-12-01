package familyweb

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/pblumer/yapuno/internal/authz"
	"github.com/pblumer/yapuno/internal/calls"
	"github.com/pblumer/yapuno/internal/familydashboard"
)

func callPages(t *testing.T, auth testAuth) (http.Handler, *calls.Settings) {
	t.Helper()
	cw := newContactWorld(t)
	limited := authz.GuardianGrant{GuardianID: "guardian-a", ChildID: "child-d", TenantID: "tenant-a", Active: true, CanManageDevices: true}
	if err := cw.families.Bootstrap(familydashboard.Child{ID: "child-d", TenantID: "tenant-a", DisplayName: "Dana"}, limited); err != nil {
		t.Fatal(err)
	}
	loc, err := time.LoadLocation("Europe/Zurich")
	if err != nil {
		t.Fatal(err)
	}
	settings, err := calls.OpenSettings(filepath.Join(t.TempDir(), "calls.json"), cw.families, loc)
	if err != nil {
		t.Fatal(err)
	}
	h, err := NewCallPages(auth, settings, cw.families, cw.looks)
	if err != nil {
		t.Fatal(err)
	}
	return h, settings
}

func callPost(h http.Handler, form url.Values) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/family/calls", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func callGet(h http.Handler, target string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, target, nil))
	return w
}

func TestCallPagesShowDefaultsAndSwitchCalls(t *testing.T) {
	h, settings := callPages(t, testAuth{session: sessionA})
	w := callGet(h, "/family/calls?child_id=child-a")
	body := w.Body.String()
	for _, want := range []string{"Telefonieren von Alex", ">Erlaubt<", `name="enabled" value="no"`, `type="time"`, `name="start" value="20:00"`,
		`name="end" value="07:00"`, `step="900"`, "Europe/Zurich", "nichts aufgezeichnet", "eigenen Eltern"} {
		if !strings.Contains(body, want) {
			t.Errorf("view lacks %q", want)
		}
	}
	if w.Code != http.StatusOK {
		t.Fatalf("view: %d", w.Code)
	}
	if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") || strings.Contains(csp, "script-src") {
		t.Fatalf("CSP: %s", csp)
	}
	base := url.Values{"csrf_token": {sessionA.CSRFToken}, "child_id": {"child-a"}, "action": {"switch"}, "enabled": {"no"}}
	if w := callPost(h, base); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/family/calls?child_id=child-a&done=off" {
		t.Fatalf("switch off: %d %s", w.Code, w.Header().Get("Location"))
	}
	if settings.Child("tenant-a", "child-a").Enabled {
		t.Fatal("still enabled")
	}
	if body := callGet(h, "/family/calls?child_id=child-a&done=off").Body.String(); !strings.Contains(body, "Nicht erlaubt") || !strings.Contains(body, "Anrufe von anderen Kindern sind jetzt nicht mehr erlaubt.") {
		t.Fatalf("after switching off: %s", body)
	}
	base.Set("enabled", "yes")
	if w := callPost(h, base); w.Code != http.StatusSeeOther || !settings.Child("tenant-a", "child-a").Enabled {
		t.Fatalf("switch on: %d", w.Code)
	}
	if strings.Contains(callGet(h, "/family/calls?child_id=child-a&done=%3Cscript%3E").Body.String(), "<script>") {
		t.Fatal("query text rendered")
	}
}

func TestCallPagesSetQuietTime(t *testing.T) {
	h, settings := callPages(t, testAuth{session: sessionA})
	form := url.Values{"csrf_token": {sessionA.CSRFToken}, "child_id": {"child-a"}, "action": {"quiet"}, "mode": {"window"}, "start": {"19:30"}, "end": {"07:15"}}
	if w := callPost(h, form); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/family/calls?child_id=child-a&done=quiet" {
		t.Fatalf("set: %d %s", w.Code, w.Header().Get("Location"))
	}
	if q := settings.Child("tenant-a", "child-a").Quiet; q != (calls.QuietTime{Start: 19*60 + 30, End: 7*60 + 15}) {
		t.Fatalf("stored %+v", q)
	}
	if body := callGet(h, "/family/calls?child_id=child-a").Body.String(); !strings.Contains(body, `value="19:30"`) || !strings.Contains(body, "19:30 bis 07:15") {
		t.Fatalf("view after set: %s", body)
	}
	form.Set("mode", "off")
	if w := callPost(h, form); w.Code != http.StatusSeeOther || !settings.Child("tenant-a", "child-a").Quiet.Off {
		t.Fatalf("off: %d", w.Code)
	}
	if body := callGet(h, "/family/calls?child_id=child-a").Body.String(); !strings.Contains(body, "Keine Ruhezeit") || !strings.Contains(body, `value="off" checked`) {
		t.Fatalf("view after off: %s", body)
	}
	// Refused: not a quarter hour, empty window, garbage, unknown mode.
	for _, c := range []struct{ mode, start, end string }{{"window", "19:10", "07:00"}, {"window", "07:00", "07:00"}, {"window", "x", "07:00"}, {"later", "20:00", "07:00"}} {
		f := url.Values{"csrf_token": {sessionA.CSRFToken}, "child_id": {"child-a"}, "action": {"quiet"}, "mode": {c.mode}, "start": {c.start}, "end": {c.end}}
		if w := callPost(h, f); w.Code != http.StatusBadRequest {
			t.Errorf("%+v: %d", c, w.Code)
		}
	}
	if !settings.Child("tenant-a", "child-a").Quiet.Off {
		t.Fatal("a refused change was stored")
	}
}

func TestCallPagesDenyOtherChildrenAndBadForms(t *testing.T) {
	h, settings := callPages(t, testAuth{session: sessionA})
	for _, target := range []string{"/family/calls?child_id=child-b", "/family/calls?child_id=child-d"} {
		if w := callGet(h, target); w.Code != http.StatusForbidden {
			t.Errorf("%s: %d", target, w.Code)
		}
	}
	if w := callGet(h, "/family/calls"); w.Code != http.StatusBadRequest {
		t.Errorf("no child: %d", w.Code)
	}
	for _, child := range []string{"child-b", "child-d"} {
		f := url.Values{"csrf_token": {sessionA.CSRFToken}, "child_id": {child}, "action": {"switch"}, "enabled": {"no"}}
		if w := callPost(h, f); w.Code != http.StatusForbidden {
			t.Errorf("switch %s: %d", child, w.Code)
		}
	}
	if !settings.Child("tenant-b", "child-b").Enabled || !settings.Child("tenant-a", "child-d").Enabled {
		t.Fatal("another child changed")
	}
	bad := url.Values{"csrf_token": {"wrong"}, "child_id": {"child-a"}, "action": {"switch"}, "enabled": {"no"}}
	if w := callPost(h, bad); w.Code != http.StatusForbidden || !settings.Child("tenant-a", "child-a").Enabled {
		t.Fatalf("bad CSRF: %d", w.Code)
	}
	for _, f := range []url.Values{
		{"csrf_token": {sessionA.CSRFToken}, "child_id": {"child-a"}, "action": {"switch"}, "enabled": {"maybe"}},
		{"csrf_token": {sessionA.CSRFToken}, "child_id": {"child-a"}, "action": {"other"}},
		{"csrf_token": {sessionA.CSRFToken}, "child_id": {"child-a"}, "action": {"switch"}},
	} {
		if w := callPost(h, f); w.Code != http.StatusBadRequest {
			t.Errorf("%v: %d", f, w.Code)
		}
	}
	if w := callGet(&struct{ http.Handler }{h}, "/family/calls?child_id=child-a"); w.Code != http.StatusOK {
		t.Fatal("sanity")
	}
	noSession, _ := callPages(t, testAuth{})
	if w := callGet(noSession, "/family/calls?child_id=child-a"); w.Code == http.StatusOK {
		t.Fatal("page without session")
	}
}

func TestFamilyOverviewLinksToCallsOnlyWhenOn(t *testing.T) {
	cw := newContactWorld(t)
	for _, on := range []bool{false, true} {
		h, err := NewWithOptions(testAuth{session: sessionA}, cw.families, Options{CallPages: on})
		if err != nil {
			t.Fatal(err)
		}
		body := callGet(h, "/family").Body.String()
		if got := strings.Contains(body, `href="/family/calls?child_id=child-a"`); got != on {
			t.Errorf("CallPages %v: link shown %v", on, got)
		}
		if strings.Contains(body, "child-b") {
			t.Error("another family's child linked")
		}
	}
}
