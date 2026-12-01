// Package chatpage is the chat page shared by the child and the guardian
// area: markup, styles and the progressive-enhancement script. It knows no
// session, store or authorization; callers authorize and pass what to show.
package chatpage

import (
	"bytes"
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"html/template"
	"net/http"
	"strings"
	"time"

	"github.com/pblumer/yapuno/internal/fontassets"
	"github.com/pblumer/yapuno/internal/skin"
)

// JS and UtilsJS are served by each area under its own path.
//
//go:embed chat.js
var JS []byte

//go:embed chat-utils.js
var UtilsJS []byte

// CallJS and CallUtilsJS are the voice call script and its pure helpers,
// served under Assets as call.js and call-utils.js where calls are on.
//
//go:embed call.js
var CallJS []byte

//go:embed call-utils.js
var CallUtilsJS []byte

const pageCSS = `body{margin:0}
.yp-chat{--yp-chat-side:calc(50% - 20rem);box-sizing:border-box;background-color:var(--yp-bg);background-image:var(--yp-wallpaper);background-size:var(--yp-wallpaper-size);color:var(--yp-text);font-family:var(--yp-font-body);font-size:var(--yp-font-size);line-height:1.4}
.yp-chat *{box-sizing:border-box}
.yp-pane{min-height:100vh;min-height:100dvh;padding-bottom:var(--yp-keyboard,0px);display:flex;flex-direction:column}
.yp-side{display:none}
.yp-sr{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0);white-space:nowrap}
.yp-top{position:sticky;top:0;z-index:2}
.yp-head,.yp-compose{background:var(--yp-surface)}
@supports ((backdrop-filter:blur(1px)) or (-webkit-backdrop-filter:blur(1px))) and (background:color-mix(in srgb,red 50%,transparent)){.yp-head,.yp-compose{background:color-mix(in srgb,var(--yp-surface) 86%,transparent);-webkit-backdrop-filter:saturate(180%) blur(18px);backdrop-filter:saturate(180%) blur(18px)}}
@media (prefers-reduced-transparency:reduce){.yp-head,.yp-compose{background:var(--yp-surface);-webkit-backdrop-filter:none;backdrop-filter:none}}
.yp-head{display:flex;align-items:center;gap:.35rem;padding:.3rem max(.5rem,env(safe-area-inset-right),var(--yp-chat-side)) .3rem max(.25rem,env(safe-area-inset-left),var(--yp-chat-side));padding-top:max(.3rem,env(safe-area-inset-top));border-bottom:1px solid var(--yp-line)}
.yp-head>svg{flex:none;width:40px;height:40px;border-radius:50%}
.yp-peer{flex:1;min-width:0;padding-left:.15rem}
.yp-peer h1{font-family:var(--yp-font-heading);font-size:1.05rem;line-height:1.25;margin:0;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.yp-peer p{margin:0;font-size:.78rem;line-height:1.3;color:var(--yp-text-muted);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.yp-back,.yp-icon,.yp-help,.yp-send,.yp-jump,.yp-retry{-webkit-tap-highlight-color:transparent;transition:background-color .15s,transform .1s}
.yp-back{flex:none;display:grid;place-items:center;width:44px;height:44px;border-radius:50%;color:var(--yp-accent-text);text-decoration:none}
.yp-back svg{width:26px;height:26px}
.yp-icon,.yp-help{flex:none;display:inline-flex;align-items:center;justify-content:center;gap:.35rem;min-width:44px;min-height:44px;padding:0 .7rem;border:0;border-radius:999px;background:var(--yp-bg);color:var(--yp-accent-text);font:inherit;font-size:.9rem;font-weight:700;text-decoration:none}
@supports (background:color-mix(in srgb,red 50%,transparent)){.yp-icon,.yp-help{background:color-mix(in srgb,var(--yp-accent) 13%,var(--yp-surface))}.yp-back:hover,.yp-back:active{background:color-mix(in srgb,var(--yp-accent) 13%,transparent)}.yp-icon:hover,.yp-help:hover,.yp-icon:active,.yp-help:active{background:color-mix(in srgb,var(--yp-accent) 22%,var(--yp-surface))}}
.yp-icon{padding:0}
.yp-icon svg,.yp-help svg{flex:none;width:20px;height:20px}
.yp-icon .yp-label{display:none}
@media (max-width:359px){.yp-help{padding:0}.yp-help .yp-label{display:none}}
.yp-glyph{font-size:1.35rem;line-height:1}
.yp-back:active,.yp-icon:active,.yp-help:active,.yp-send:active,.yp-jump:active{transform:scale(.94)}
@media (min-width:480px){.yp-icon{padding:0 .8rem 0 .6rem}.yp-icon .yp-label{display:inline}}
.yp-callbar{margin:0;padding:.55rem .9rem;padding-inline:max(.9rem,var(--yp-chat-side));background:var(--yp-surface);border-bottom:2px solid var(--yp-accent)}
.yp-callbar[hidden]{display:none}
.yp-call-status{margin:0 0 .4rem;font-weight:700;overflow-wrap:anywhere}
.yp-call-actions{display:flex;flex-wrap:wrap;gap:.5rem}
.yp-call-actions button{min-height:44px;min-width:44px;padding:.45rem 1rem;border:2px solid var(--yp-text-muted);border-radius:999px;background:var(--yp-bg);color:var(--yp-text);font:inherit;font-weight:700;cursor:pointer}
.yp-call-actions button[hidden]{display:none}
.yp-call-actions .yp-call-go{border-color:var(--yp-accent);background:var(--yp-accent);color:var(--yp-on-accent)}
.yp-call-actions .yp-call-stop{border-color:var(--yp-danger-text);color:var(--yp-danger-text)}
.yp-call-actions [aria-pressed="true"]{border-color:var(--yp-accent);box-shadow:inset 0 0 0 2px var(--yp-accent)}
.yp-call-actions button:focus-visible{outline:3px solid var(--yp-focus);outline-offset:2px}
.yp-call-note{margin:.35rem 0 0;font-size:.78rem;color:var(--yp-text-muted)}
.yp-callbtn[hidden]{display:none}
.yp-banner{margin:0;padding:.6rem .9rem;padding-inline:max(.9rem,var(--yp-chat-side));background:var(--yp-surface);border-bottom:2px solid var(--yp-danger-text);font-weight:700}
.yp-list{flex:1;list-style:none;margin:0;padding:.75rem max(.6rem,env(safe-area-inset-right),var(--yp-chat-side)) 1rem max(.6rem,env(safe-area-inset-left),var(--yp-chat-side));display:flex;flex-direction:column;gap:.45rem}
.yp-msg{position:relative;max-width:min(82%,36rem);padding:.4rem .6rem .35rem .7rem;border-radius:min(var(--yp-bubble-radius),18px);border:var(--yp-bubble-border);box-shadow:var(--yp-bubble-shadow);overflow-wrap:anywhere}
.yp-mine{align-self:flex-end;background:var(--yp-own-bubble);color:var(--yp-on-own-bubble);border-top-right-radius:4px}
.yp-theirs{align-self:flex-start;background:var(--yp-other-bubble);color:var(--yp-on-other-bubble);border-top-left-radius:4px}
.yp-mine+.yp-mine{margin-top:-.25rem;border-top-right-radius:min(var(--yp-bubble-radius),18px)}
.yp-theirs+.yp-theirs{margin-top:-.25rem;border-top-left-radius:min(var(--yp-bubble-radius),18px)}
.yp-text{display:inline;margin:0;white-space:pre-wrap}
.yp-meta{float:right;display:inline-flex;align-items:center;gap:.2rem;margin:.45rem 0 -.1rem .75rem;font-size:.72rem;line-height:1;font-weight:600}
.yp-tick{font-size:.85rem;font-weight:800}
.yp-day{align-self:center;margin:.6rem 0 .3rem;padding:.3rem .8rem;border-radius:999px;background:var(--yp-surface);border:1px solid var(--yp-line);color:var(--yp-text);font-size:.78rem;font-weight:700}
.yp-empty{align-self:center;margin:auto 0;color:var(--yp-text-muted);text-align:center}
.yp-retry{display:block;clear:both;margin:.45rem 0 .1rem auto;min-height:44px;padding:.4rem 1rem;border:0;border-radius:999px;background:var(--yp-bg);color:var(--yp-text);font:inherit;font-size:.9rem;font-weight:700;cursor:pointer}
.yp-compose{position:sticky;bottom:var(--yp-keyboard,0px);z-index:2;display:flex;gap:.5rem;align-items:flex-end;padding:.45rem max(.6rem,env(safe-area-inset-right),var(--yp-chat-side)) max(.45rem,env(safe-area-inset-bottom)) max(.6rem,env(safe-area-inset-left),var(--yp-chat-side));border-top:1px solid var(--yp-line)}
.yp-compose textarea{flex:1;min-width:0;min-height:48px;max-height:9rem;padding:.7rem 1.05rem;border:1px solid var(--yp-text-muted);border-radius:24px;background:var(--yp-bg);color:var(--yp-text);font:inherit;line-height:1.35;resize:none;field-sizing:content}
.yp-send{flex:none;display:grid;place-items:center;width:48px;height:48px;padding:0;border:0;border-radius:50%;background:var(--yp-accent);color:var(--yp-on-accent);cursor:pointer}
.yp-send svg{width:22px;height:22px;margin-left:3px}
.yp-jump{position:absolute;right:max(.75rem,env(safe-area-inset-right),var(--yp-chat-side));bottom:calc(100% + .75rem);display:grid;place-items:center;width:44px;height:44px;padding:0;border:1px solid var(--yp-line);border-radius:50%;background:var(--yp-surface);color:var(--yp-text);box-shadow:0 2px 8px rgb(0 0 0 / .18);cursor:pointer}
.yp-jump[hidden]{display:none}
.yp-jump svg{width:22px;height:22px}
.yp-unread{position:absolute;top:-7px;right:-5px;min-width:22px;height:22px;padding:0 6px;border-radius:11px;background:var(--yp-badge);color:var(--yp-on-badge);font-size:.72rem;font-weight:800;line-height:22px;text-align:center}
.yp-chat :disabled{opacity:.55;cursor:not-allowed}
.yp-help:focus-visible,.yp-icon:focus-visible,.yp-back:focus-visible,.yp-send:focus-visible,.yp-jump:focus-visible,.yp-retry:focus-visible,.yp-compose textarea:focus-visible{outline:3px solid var(--yp-focus);outline-offset:2px}
@media (min-width:60rem){
.yp-split{display:grid;grid-template-columns:18rem minmax(0,1fr)}
.yp-split .yp-side{display:block;position:sticky;top:0;align-self:start;height:100vh;height:100dvh;overflow-y:auto;padding:1rem .75rem;background:var(--yp-surface);border-right:1px solid var(--yp-line)}
.yp-group{margin:1.2rem 0 .4rem;padding:0 .6rem;font-size:.8rem;font-weight:700;color:var(--yp-text-muted)}
.yp-group:first-child{margin-top:0}
.yp-side ul{list-style:none;margin:0;padding:0;display:flex;flex-direction:column;gap:.25rem}
.yp-side a{display:flex;align-items:center;gap:.6rem;min-height:48px;padding:.35rem .6rem;border:2px solid transparent;border-radius:var(--yp-radius);color:var(--yp-text);font-weight:600;text-decoration:none;overflow-wrap:anywhere}
.yp-side a[aria-current]{border-color:var(--yp-accent-text);background:var(--yp-bg);font-weight:800}
.yp-side svg{flex:none;width:36px;height:36px}
.yp-side span{min-width:0}
.yp-side small{display:block;font-size:.8rem;font-weight:400;color:var(--yp-text-muted)}
.yp-side a:focus-visible{outline:3px solid var(--yp-focus);outline-offset:2px}
}
@media (prefers-reduced-motion:reduce){.yp-back,.yp-icon,.yp-help,.yp-send,.yp-jump,.yp-retry{transition:none}.yp-back:active,.yp-icon:active,.yp-help:active,.yp-send:active,.yp-jump:active{transform:none}}
`

// Icons are fixed first-party markup; they inherit the button's colour.
// IconFours is the symbol of four in a row: two filled and two open discs
// in the current text colour.
const IconFours template.HTML = `<svg viewBox="0 0 24 24" aria-hidden="true" focusable="false"><circle cx="7" cy="7" r="4.2" fill="currentColor"/><circle cx="17" cy="7" r="3.6" fill="none" stroke="currentColor" stroke-width="2"/><circle cx="7" cy="17" r="3.6" fill="none" stroke="currentColor" stroke-width="2"/><circle cx="17" cy="17" r="4.2" fill="currentColor"/></svg>`

// IconPlay is the symbol of playing together: a die in the current text
// colour.
const IconPlay template.HTML = `<svg viewBox="0 0 24 24" aria-hidden="true" focusable="false"><rect x="3.5" y="3.5" width="17" height="17" rx="4" fill="none" stroke="currentColor" stroke-width="2"/><circle cx="8.5" cy="8.5" r="1.7" fill="currentColor"/><circle cx="12" cy="12" r="1.7" fill="currentColor"/><circle cx="15.5" cy="15.5" r="1.7" fill="currentColor"/></svg>`

// IconCode is the symbol of the code-breaking game: a padlock in the
// current text colour.
const IconCode template.HTML = `<svg viewBox="0 0 24 24" aria-hidden="true" focusable="false"><rect x="4.5" y="10.5" width="15" height="10" rx="2.2" fill="none" stroke="currentColor" stroke-width="2"/><path d="M8 10.5V7.5a4 4 0 018 0v3" fill="none" stroke="currentColor" stroke-width="2"/><circle cx="12" cy="15.2" r="1.7" fill="currentColor"/></svg>`

const (
	iconBack  = `<svg viewBox="0 0 24 24" aria-hidden="true" focusable="false"><path d="M15 5l-7 7 7 7" fill="none" stroke="currentColor" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round"/></svg>`
	iconFlag  = `<svg viewBox="0 0 24 24" aria-hidden="true" focusable="false"><path d="M5 21V4m0 0h11l-2 4 2 4H5" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"/></svg>`
	iconSend  = `<svg viewBox="0 0 24 24" aria-hidden="true" focusable="false"><path d="M3.4 20.4l17.45-7.48a1 1 0 000-1.84L3.4 3.6a.99.99 0 00-1.39.91L2 9.12c0 .5.37.93.87.99L17 12 2.87 13.88c-.5.07-.87.5-.87 1l.01 4.61c0 .71.73 1.2 1.39.91z" fill="currentColor"/></svg>`
	iconPhone = `<svg viewBox="0 0 24 24" aria-hidden="true" focusable="false"><path d="M6.6 10.8a15.1 15.1 0 006.6 6.6l2.2-2.2a1 1 0 011-.25 11.4 11.4 0 003.6.57 1 1 0 011 1V20a1 1 0 01-1 1A17 17 0 013 4a1 1 0 011-1h3.5a1 1 0 011 1c0 1.25.2 2.45.57 3.57a1 1 0 01-.25 1z" fill="currentColor"/></svg>`
	iconDown  = `<svg viewBox="0 0 24 24" aria-hidden="true" focusable="false"><path d="M6 9l6 6 6-6" fill="none" stroke="currentColor" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round"/></svg>`
)

var page = template.Must(template.New("chat").Funcs(template.FuncMap{
	"icon": func(name string) template.HTML {
		return map[string]template.HTML{"back": iconBack, "flag": iconFlag, "send": iconSend, "down": iconDown, "play": IconPlay, "phone": iconPhone}[name]
	},
}).Parse(`<!doctype html><html lang="de"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover"><meta name="referrer" content="no-referrer"><title>Yapuno – {{.Peer}}</title><style>{{.CSS}}</style></head><body>
<div class="yp-chat{{if .Threads}} yp-split{{end}}" id="yp-chat" data-yp-skin="{{.Skin}}" data-conversation="{{.Conversation}}" data-csrf="{{.CSRF}}" data-last-seq="{{.LastSeq}}" data-base="{{.Path}}/messages" data-home="{{.Home}}"{{if .CallPath}} data-call="{{.CallPath}}" data-peer="{{.Peer}}"{{end}}>
{{if .Threads}}<nav class="yp-side" aria-label="Chats">{{range $i, $g := .Threads}}<p class="yp-group" id="yp-group-{{$i}}">{{$g.Title}}</p><ul aria-labelledby="yp-group-{{$i}}">{{range $g.Threads}}<li><a href="{{.Href}}"{{if .Current}} aria-current="page"{{end}}>{{.Figure}}<span>{{.Name}}{{if .Detail}}<small>{{.Detail}}</small>{{end}}</span></a></li>{{end}}</ul>{{end}}</nav>
{{end}}<main class="yp-pane">
<div class="yp-top"><header class="yp-head"><a class="yp-back" href="{{.Home}}" aria-label="{{.HomeLabel}}">{{icon "back"}}</a>{{.PeerFigure}}<div class="yp-peer"><h1>{{.Peer}}</h1><p>{{.Subtitle}}</p></div>{{if .CallPath}}<button type="button" class="yp-icon yp-callbtn" id="yp-call" hidden aria-label="{{.Peer}} anrufen">{{icon "phone"}}<span class="yp-label">Anrufen</span></button>{{end}}{{if .PlayHref}}<a class="yp-icon" href="{{.PlayHref}}" aria-label="{{.PlayLabel}}">{{icon "play"}}<span class="yp-label">Spielen</span></a>{{end}}{{if .SafetyHref}}<a class="yp-help" href="{{.SafetyHref}}" aria-label="{{.SafetyLabel}}">{{icon "flag"}}<span class="yp-label">{{.SafetyText}}</span></a>{{end}}</header>
{{if .CallPath}}<section class="yp-callbar" id="yp-callbar" hidden aria-label="Anruf"><p class="yp-call-status" id="yp-call-status" role="status"></p><div class="yp-call-actions"><button type="button" class="yp-call-go" id="yp-call-accept" hidden>Annehmen</button><button type="button" id="yp-call-decline" hidden>Ablehnen</button><button type="button" id="yp-call-mute" aria-pressed="false" hidden>Stumm</button><button type="button" class="yp-call-stop" id="yp-call-hangup" hidden>Auflegen</button></div><p class="yp-call-note">Es wird nichts aufgezeichnet.</p><audio id="yp-call-audio" autoplay></audio></section>{{end}}
<p class="yp-banner" id="yp-banner" role="{{if .Alert}}alert{{else}}status{{end}}"{{if not .Alert}} hidden{{end}}>{{.Alert}}</p></div>
<ol class="yp-list" id="yp-messages" aria-label="Nachrichten">{{range .Entries}}{{if .NewDay}}<li class="yp-day" data-day="{{.Day}}"><span>{{.DayLabel}}</span></li>{{end}}<li class="yp-msg {{if .Mine}}yp-mine{{else}}yp-theirs{{end}}" data-seq="{{.Seq}}"><p class="yp-text">{{.Body}}</p><p class="yp-meta"><time datetime="{{.ISO}}">{{.Clock}}</time>{{if .Mine}}<span class="yp-tick" aria-hidden="true">✓</span><span class="yp-sr">Gesendet</span>{{end}}</p></li>{{else}}<li class="yp-empty">Noch keine Nachrichten. Schreib die erste!</li>{{end}}</ol>
<form class="yp-compose" id="yp-compose" method="post" action="{{.Path}}/send"><input type="hidden" name="csrf_token" value="{{.CSRF}}"><input type="hidden" name="client_id" value="{{.ClientID}}"><label class="yp-sr" for="yp-body">Nachricht an {{.Peer}}</label><textarea id="yp-body" name="body" rows="1" required maxlength="1000" autocomplete="off" enterkeyhint="send" placeholder="Nachricht">{{.Draft}}</textarea><button class="yp-send" type="submit">{{icon "send"}}<span class="yp-sr">Senden</span></button><button class="yp-jump" id="yp-jump" type="button" hidden aria-label="Zu den neusten Nachrichten">{{icon "down"}}<span class="yp-unread" id="yp-unread" hidden></span></button></form>
</main></div>
<script src="{{.Assets}}/chat-utils.js" defer></script>
<script src="{{.Assets}}/chat.js" defer></script>
{{if .CallPath}}<script src="{{.Assets}}/call-utils.js" defer></script>
<script src="{{.Assets}}/call.js" defer></script>{{end}}
</body></html>`))

// Message is one message as the reader sees it.
type Message struct {
	Seq   uint64
	Mine  bool
	Body  string
	ISO   string
	Clock string
	// Day is the calendar day in the server's zone ("2006-01-02") and
	// DayLabel its readable form; the script relabels both for the reader.
	Day, DayLabel string
}

// NewMessage formats one message for the page.
func NewMessage(seq uint64, mine bool, body string, at time.Time) Message {
	local := at.Local()
	return Message{Seq: seq, Mine: mine, Body: body, ISO: at.UTC().Format(time.RFC3339), Clock: local.Format("15:04"),
		Day: local.Format("2006-01-02"), DayLabel: local.Format("02.01.2006")}
}

// entry is a message plus whether it opens a new day in the list.
type entry struct {
	Message
	NewDay bool
}

func entries(messages []Message) []entry {
	out := make([]entry, 0, len(messages))
	prev := ""
	for _, m := range messages {
		out = append(out, entry{Message: m, NewDay: m.Day != "" && m.Day != prev})
		prev = m.Day
	}
	return out
}

// Thread is one of the reader's conversations in the list that a wide
// screen shows beside the open one. Figure MUST be trusted markup from
// appearance.FigureSVG or empty.
type Thread struct {
	// Name is who the conversation is with; Detail may say more about them.
	Name, Detail string
	// Href is that conversation's page.
	Href   string
	Figure template.HTML
	// Current marks the conversation this page shows.
	Current bool
}

// ThreadGroup is a titled part of that list. Empty groups are not shown.
type ThreadGroup struct {
	Title   string
	Threads []Thread
}

// Page is everything one conversation page shows. All text is escaped by
// the template; PeerFigure MUST be trusted markup from appearance.FigureSVG.
type Page struct {
	// Skin is the reader's skin id; unknown ids fall back to classic.
	Skin string
	// Peer names the other participant; Subtitle says why they may talk.
	Peer, Subtitle string
	PeerFigure     template.HTML
	// Home is where the back link leads and where the script sends a reader
	// who is signed out; HomeLabel is the back link's accessible name.
	Home, HomeLabel string
	// Path is the conversation's own path, for example "/child/chat/<id>".
	// The form posts to Path+"/send"; the script uses Path+"/messages".
	Path string
	// Assets is the path prefix under which JS and UtilsJS are served.
	Assets                                     string
	Conversation, CSRF, ClientID, Alert, Draft string
	// SafetyHref adds a link to block or report; empty means none.
	SafetyHref, SafetyLabel, SafetyText string
	// PlayHref adds a link to the games with the other participant; empty
	// means none. Callers set it only while the two may play right now.
	PlayHref, PlayLabel string
	// CallPath switches voice calls on for this conversation: the script
	// polls and posts there. Callers set it only where calls are possible
	// at all; every request is authorized again.
	CallPath string
	LastSeq  uint64
	Messages []Message
	// Threads are the reader's own conversations, including this one. The
	// caller lists only what it would show the reader on its overview. They
	// are displayed on wide screens only; empty means no list.
	Threads []ThreadGroup
}

// Render writes the page. It writes nothing when it returns an error.
func Render(w http.ResponseWriter, status int, p Page) error {
	catalog := skin.Catalog()
	def := skin.Resolve(p.Skin, catalog, catalog["classic"])
	tokens, err := skin.CSSVariables(def)
	if err != nil {
		return err
	}
	decls := strings.TrimSuffix(strings.TrimPrefix(tokens, ":root{"), "}")
	var threads []ThreadGroup
	for _, g := range p.Threads {
		if len(g.Threads) > 0 {
			threads = append(threads, g)
		}
	}
	var out bytes.Buffer
	if err := page.Execute(&out, struct {
		Page
		Skin    string
		Entries []entry
		Threads []ThreadGroup
		// Validated first-party skin tokens and fixed component rules only.
		CSS template.CSS
	}{Page: p, Skin: def.ID, Entries: entries(p.Messages), Threads: threads, CSS: template.CSS(fontassets.FaceCSS(def.Typography.Heading, def.Typography.Body) + ".yp-chat{" + decls + "}\n" + pageCSS)}); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(out.Bytes())
	return nil
}

// NewClientID returns a fresh idempotency key for the no-script form.
func NewClientID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// WireMessage is one message of the scripted history response. It says only
// whether a message is the reader's own; it carries no identifiers.
type WireMessage struct {
	Seq  uint64 `json:"seq"`
	Mine bool   `json:"mine"`
	Body string `json:"body"`
	At   string `json:"at"`
}

// NewWireMessage formats one message for the scripted history response.
func NewWireMessage(seq uint64, mine bool, body string, at time.Time) WireMessage {
	return WireMessage{Seq: seq, Mine: mine, Body: body, At: at.UTC().Format(time.RFC3339Nano)}
}

// WriteJSON writes a complete JSON response or an error, never half of one.
func WriteJSON(w http.ResponseWriter, status int, value any) {
	var b bytes.Buffer
	if err := json.NewEncoder(&b).Encode(value); err != nil {
		http.Error(w, "Unable to encode response", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(b.Bytes())
}

// JSONError writes the error shape the script understands.
func JSONError(w http.ResponseWriter, status int, code string) {
	WriteJSON(w, status, map[string]string{"error": code})
}
