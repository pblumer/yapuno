package familyweb

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pblumer/yapuno/internal/authz"
	"github.com/pblumer/yapuno/internal/calls"
	"github.com/pblumer/yapuno/internal/chatpage"
	"github.com/pblumer/yapuno/internal/guardianchat"
)

// callPagesFor builds the guardian chat with calls whose gate is the
// guardians' chat itself, as the server wires it.
func (cw *chatWorld) callPagesFor(t *testing.T, s Session) http.Handler {
	t.Helper()
	gate := calls.ThreadGate{Lookup: func(p calls.Principal, scope string) (authz.Participant, bool) {
		for _, th := range cw.chat.Threads(guardianchat.Actor{Participant: p.Who}) {
			if th.ID == scope {
				return th.Peer, true
			}
		}
		return authz.Participant{}, false
	}}
	board, err := calls.NewSwitchboard(gate, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	cw.board = board
	relay, err := calls.NewRelay([]string{"turn:turn.example.org:3478"}, []byte(strings.Repeat("k", 32)), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	h, err := NewChatPagesWithCalls(testAuth{session: s}, cw.chat, cw.families, nil, cw.looks, nil, nil, nil, chatpage.CallAPI{Board: board, Relay: relay, Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func callAPI(h http.Handler, id, csrf, origin string, payload any) *httptest.ResponseRecorder {
	body, _ := json.Marshal(payload)
	r := httptest.NewRequest(http.MethodPost, chatOrigin+"/family/chat/"+id+"/call", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", origin)
	if csrf != "" {
		r.Header.Set("X-CSRF-Token", csrf)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestGuardiansCallEachOtherFromTheirChat(t *testing.T) {
	cw := newChatWorld(t)
	parents := cw.thread(t, sessionA, guardianchat.Parents)
	annaPages := cw.callPagesFor(t, sessionA)
	page := chatGet(annaPages, "/"+parents)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), `data-call="/family/chat/`+parents+`/call"`) ||
		!strings.Contains(page.Body.String(), `<script src="/family/call.js" defer></script>`) {
		t.Fatalf("chat page without calls: %d", page.Code)
	}
	if pp := page.Header().Get("Permissions-Policy"); !strings.Contains(pp, "microphone=(self)") {
		t.Fatalf("chat page may not use the microphone: %q", pp)
	}
	if pp := chatGet(annaPages, "").Header().Get("Permissions-Policy"); !strings.Contains(pp, "microphone=()") {
		t.Fatalf("inbox may use the microphone: %q", pp)
	}
	if w := chatGet(annaPages, ".js"); w.Code != http.StatusOK {
		t.Fatal("chat script")
	}
	w := httptest.NewRecorder()
	annaPages.ServeHTTP(w, httptest.NewRequest(http.MethodGet, chatOrigin+"/family/call.js", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "iceTransportPolicy") {
		t.Fatalf("call script: %d", w.Code)
	}
	// Refused: wrong token, other origin.
	if w := callAPI(annaPages, parents, "wrong", chatOrigin, map[string]string{"action": "request"}); w.Code != http.StatusForbidden {
		t.Fatalf("CSRF: %d", w.Code)
	}
	if w := callAPI(annaPages, parents, sessionA.CSRFToken, "https://evil.example", map[string]string{"action": "request"}); w.Code != http.StatusForbidden {
		t.Fatalf("origin: %d", w.Code)
	}
	w = callAPI(annaPages, parents, sessionA.CSRFToken, chatOrigin, map[string]string{"action": "request"})
	var v struct {
		Call  *calls.CallView    `json:"call"`
		Relay *calls.Credentials `json:"relay"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &v) != nil || v.Call == nil || v.Call.State != calls.Ringing || v.Relay == nil {
		t.Fatalf("request: %d %s", w.Code, w.Body.String())
	}
	// Bruno sees the call in the same conversation, on the same board.
	brunoPages, err := NewChatPagesWithCalls(testAuth{session: sessionB}, cw.chat, cw.families, nil, cw.looks, nil, nil, nil,
		chatpage.CallAPI{Board: cw.board, Relay: mustRelay(t), Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	if body := chatGet(brunoPages, "/"+parents+"/call").Body.String(); !strings.Contains(body, `"state":"ringing"`) || strings.Contains(body, `"relay"`) {
		t.Fatalf("Bruno: %s", body)
	}
	// Family c has no conversation with either: nothing, also not the call.
	cemPages := cw.callPagesFor(t, sessionC)
	if w := chatGet(cemPages, "/"+parents+"/call"); w.Code != http.StatusForbidden {
		t.Fatalf("outsider: %d", w.Code)
	}
}

func TestGuardianCallsWithTheOwnChildAndNoCallsWhenOff(t *testing.T) {
	cw := newChatWorld(t)
	family := cw.thread(t, sessionA, guardianchat.Family)
	h := cw.callPagesFor(t, sessionA)
	if body := chatGet(h, "/"+family+"/call").Body.String(); !strings.Contains(body, `"can_call":true`) {
		t.Fatalf("own child: %s", body)
	}
	off := cw.pages(t, testAuth{session: sessionA})
	if body := chatGet(off, "/"+family).Body.String(); strings.Contains(body, "data-call=") || strings.Contains(body, "call.js") {
		t.Fatal("calls offered although off")
	}
	if w := chatGet(off, "/"+family+"/call"); w.Code != http.StatusNotFound {
		t.Fatalf("call route without calls: %d", w.Code)
	}
}

func mustRelay(t *testing.T) *calls.Relay {
	t.Helper()
	r, err := calls.NewRelay([]string{"turn:turn.example.org:3478"}, []byte(strings.Repeat("k", 32)), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
