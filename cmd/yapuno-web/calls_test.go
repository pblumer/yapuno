package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/pblumer/yapuno/internal/calls"
)

func zurich(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Zurich")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestCallSettingsThroughTheServer(t *testing.T) {
	s := newChatServer(t, false)
	s.calls = true
	s.start(false)
	anna := s.issue("guardian-a", "tenant-a")
	bea := s.issue("guardian-b", "tenant-b")
	if !strings.Contains(s.do(http.MethodGet, "/family", anna, nil).Body.String(), `href="/family/calls?child_id=child-a"`) {
		t.Fatal("overview does not link to calls")
	}
	page := s.do(http.MethodGet, "/family/calls?child_id=child-a", anna, nil)
	m := csrfField.FindStringSubmatch(page.Body.String())
	if page.Code != http.StatusOK || m == nil || !strings.Contains(page.Body.String(), "Europe/Zurich") {
		t.Fatalf("calls page: %d", page.Code)
	}
	form := url.Values{"csrf_token": {m[1]}, "child_id": {"child-a"}, "action": {"quiet"}, "mode": {"window"}, "start": {"19:00"}, "end": {"06:30"}}
	if w := s.do(http.MethodPost, "/family/calls", anna, form); w.Code != http.StatusSeeOther {
		t.Fatalf("save: %d", w.Code)
	}
	if q := s.callSettings.Child("tenant-a", "child-a").Quiet; q != (calls.QuietTime{Start: 19 * 60, End: 6*60 + 30}) {
		t.Fatalf("stored %+v", q)
	}
	// The other family's guardian cannot open or change Alex's settings.
	if w := s.do(http.MethodGet, "/family/calls?child_id=child-a", bea, nil); w.Code != http.StatusForbidden {
		t.Fatalf("other guardian viewed: %d", w.Code)
	}
	// Restart: the setting survives.
	s.start(false)
	if q := s.callSettings.Child("tenant-a", "child-a").Quiet; q.Start != 19*60 {
		t.Fatal("setting lost on restart")
	}
}

func TestCallSettingsNeedTheChildrensChat(t *testing.T) {
	s := newSecurityServer(t, false)
	settings, err := calls.OpenSettings(s.root+"/calls.json", s.families, zurich(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := newHandler("https://app.example.org", s.families, s.guardians, &fakeMailer{}, s.sessions, optionalStores{pairing: s.pairing, callSettings: settings}); err == nil {
		t.Fatal("calls without chat accepted")
	}
}
