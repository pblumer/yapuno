package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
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
	relay, err := calls.NewRelay([]string{"turn:relay.example.org:3478"}, []byte(strings.Repeat("s", 32)), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := newHandler("https://app.example.org", s.families, s.guardians, &fakeMailer{}, s.sessions, optionalStores{pairing: s.pairing, callSettings: settings, relay: relay}); err == nil {
		t.Fatal("calls without chat accepted")
	}
	if _, err := newHandler("https://app.example.org", s.families, s.guardians, &fakeMailer{}, s.sessions, optionalStores{pairing: s.pairing, callSettings: settings}); err == nil {
		t.Fatal("call settings without a relay accepted")
	}
}

const testOffer = "v=0\r\no=- 1 2 IN IP4 127.0.0.1\r\ns=-\r\nt=0 0\r\nm=audio 9 UDP/TLS/RTP/SAVPF 111\r\nc=IN IP4 0.0.0.0\r\na=mid:0\r\na=rtpmap:111 opus/48000/2\r\na=candidate:1 1 udp 41885439 198.51.100.4 49152 typ relay raddr 0.0.0.0 rport 0\r\n"

type callReply struct {
	CanCall bool `json:"can_call"`
	Call    *struct {
		ID, State, Offer, Answer, Reason string
		Mine                             bool
	} `json:"call"`
	Relay *struct {
		URLs                 []string
		Username, Credential string
	} `json:"relay"`
}

var dataCSRF = regexp.MustCompile(`data-csrf="([^"]+)"`)

func TestCallBetweenTwoChildrenThroughTheServer(t *testing.T) {
	loc := zurich(t)
	now := time.Date(2026, 12, 1, 15, 0, 0, 0, loc)
	s := newChatServer(t, false)
	s.calls = true
	s.clock = func() time.Time { return now }
	s.start(false)
	_, alex := s.device("guardian-a", alexParty)
	_, bea := s.device("guardian-b", beaParty)
	chat := "/child/chat/" + s.link
	page := s.do(http.MethodGet, chat, alex, nil)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), `data-call="`+chat+`/call"`) {
		t.Fatalf("chat page without calls: %d", page.Code)
	}
	if pp := page.Header().Get("Permissions-Policy"); !strings.Contains(pp, "microphone=(self)") {
		t.Fatalf("chat page may not use the microphone: %q", pp)
	}
	if pp := s.do(http.MethodGet, "/child", alex, nil).Header().Get("Permissions-Policy"); !strings.Contains(pp, "microphone=()") {
		t.Fatalf("home page may use the microphone: %q", pp)
	}
	token := func(cookie *http.Cookie) string {
		m := dataCSRF.FindStringSubmatch(s.do(http.MethodGet, chat, cookie, nil).Body.String())
		if m == nil {
			t.Fatal("no CSRF token")
		}
		return m[1]
	}
	alexToken, beaToken := token(alex), token(bea)
	send := func(cookie *http.Cookie, csrf, origin string, body any) *httptest.ResponseRecorder {
		b, _ := json.Marshal(body)
		r := httptest.NewRequest(http.MethodPost, "https://app.example.org"+chat+"/call", bytes.NewReader(b))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", origin)
		r.Header.Set("X-CSRF-Token", csrf)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		s.handler.ServeHTTP(w, r)
		return w
	}
	read := func(w *httptest.ResponseRecorder) callReply {
		t.Helper()
		var out callReply
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("call answer %d %s", w.Code, w.Body.String())
		}
		return out
	}
	state := func(cookie *http.Cookie) callReply { return read(s.do(http.MethodGet, chat+"/call", cookie, nil)) }
	const origin = "https://app.example.org"
	if v := state(alex); !v.CanCall || v.Call != nil || v.Relay != nil {
		t.Fatalf("idle: %+v", v)
	}
	// Refused without the CSRF token, from another origin, as plain form, or for a guardian.
	if w := send(alex, "wrong", origin, map[string]string{"action": "request"}); w.Code != http.StatusForbidden {
		t.Fatalf("no CSRF: %d", w.Code)
	}
	if w := send(alex, alexToken, "https://evil.example", map[string]string{"action": "request"}); w.Code != http.StatusForbidden {
		t.Fatalf("other origin: %d", w.Code)
	}
	if w := s.do(http.MethodPost, chat+"/call", alex, url.Values{"action": {"request"}}); w.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("form post: %d", w.Code)
	}
	anna := s.issue("guardian-a", "tenant-a")
	if w := s.do(http.MethodGet, chat+"/call", anna, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("guardian session: %d", w.Code)
	}
	if w := send(alex, alexToken, origin, map[string]string{"action": "request", "extra": "x"}); w.Code != http.StatusBadRequest {
		t.Fatalf("unknown field: %d", w.Code)
	}
	v := read(send(alex, alexToken, origin, map[string]string{"action": "request"}))
	if v.Call == nil || v.Call.State != "ringing" || !v.Call.Mine || v.Relay == nil || !strings.HasPrefix(v.Relay.URLs[0], "turn:") {
		t.Fatalf("request: %+v", v)
	}
	if strings.Contains(v.Relay.Username, "child") || strings.Contains(v.Relay.Username, "tenant") {
		t.Fatal("relay username names a person")
	}
	id := v.Call.ID
	if v := state(bea); v.Call == nil || v.Call.State != "ringing" || v.Call.Mine || v.Relay != nil {
		t.Fatalf("ringing at Bea: %+v", v)
	}
	if v := read(send(bea, beaToken, origin, map[string]string{"action": "accept", "call": id})); v.Call.State != "accepted" || v.Relay == nil {
		t.Fatalf("accept: %+v", v)
	}
	video := testOffer + "m=video 9 UDP/TLS/RTP/SAVPF 96\r\n"
	if w := send(alex, alexToken, origin, map[string]string{"action": "offer", "call": id, "sdp": video}); w.Code != http.StatusBadRequest {
		t.Fatalf("video offer: %d", w.Code)
	}
	read(send(alex, alexToken, origin, map[string]string{"action": "offer", "call": id, "sdp": testOffer}))
	if v := state(bea); v.Call.Offer != testOffer {
		t.Fatalf("Bea gets the offer: %+v", v.Call)
	}
	read(send(bea, beaToken, origin, map[string]string{"action": "answer", "call": id, "sdp": testOffer}))
	if v := state(alex); v.Call.State != "active" || v.Call.Answer != testOffer {
		t.Fatalf("Alex gets the answer: %+v", v.Call)
	}
	// Bea's guardian switches calls off: the call ends for both at once.
	beaParent := s.issue("guardian-b", "tenant-b")
	m := csrfField.FindStringSubmatch(s.do(http.MethodGet, "/family/calls?child_id=child-b", beaParent, nil).Body.String())
	if m == nil {
		t.Fatal("no CSRF on the guardian page")
	}
	if w := s.do(http.MethodPost, "/family/calls", beaParent, url.Values{"csrf_token": {m[1]}, "child_id": {"child-b"}, "action": {"switch"}, "enabled": {"no"}}); w.Code != http.StatusSeeOther {
		t.Fatalf("switch off: %d", w.Code)
	}
	if w := s.do(http.MethodGet, chat+"/call", alex, nil); w.Code != http.StatusForbidden {
		t.Fatalf("call goes on after the guardian switched calls off: %d", w.Code)
	}
	if w := send(bea, beaToken, origin, map[string]string{"action": "hangup", "call": id}); w.Code != http.StatusForbidden {
		t.Fatalf("Bea still acts: %d", w.Code)
	}
	m = csrfField.FindStringSubmatch(s.do(http.MethodGet, "/family/calls?child_id=child-b", beaParent, nil).Body.String())
	if w := s.do(http.MethodPost, "/family/calls", beaParent, url.Values{"csrf_token": {m[1]}, "child_id": {"child-b"}, "action": {"switch"}, "enabled": {"yes"}}); w.Code != http.StatusSeeOther {
		t.Fatalf("switch on: %d", w.Code)
	}
	if v := state(bea); v.Call == nil || v.Call.State != "ended" || v.Call.Reason != "ended" || v.Call.Offer != "" || v.Relay != nil {
		t.Fatalf("after the switch: %+v", v.Call)
	}
	// Quiet time: from 20:00 nobody can call, and no state is given.
	now = time.Date(2026, 12, 1, 20, 30, 0, 0, loc)
	if w := send(alex, alexToken, origin, map[string]string{"action": "request"}); w.Code != http.StatusForbidden {
		t.Fatalf("request in the quiet time: %d", w.Code)
	}
	// The other family's guardian page lists Bea only for Bea's guardian.
	if w := s.do(http.MethodGet, "/family/calls?child_id=child-b", anna, nil); w.Code != http.StatusForbidden {
		t.Fatalf("Alex's guardian opened Bea's settings: %d", w.Code)
	}
}
