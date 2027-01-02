package app

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// A link an agent wrote keeps its words as they are, a file's name too.
// "[`IchorCast.dmg`](https://github.com/…)" showed as plain brackets round a
// link to a file that wasn't there.
func TestHdcLinkWithCodeInItIsOneLink(t *testing.T) {
	hdcResetLinkedCache()
	old := hdcIsFile
	hdcIsFile = func(string) bool { return true } // here every name has a file
	t.Cleanup(func() { hdcIsFile = old; hdcResetLinkedCache() })
	name := func(s string) string { return "[`" + s + "`](<" + hdcFileScheme + url.PathEscape(s) + ">)" }
	for in, want := range map[string]string{
		"- DMG：[`Cast-0.1.dmg`](https://github.com/a/b/Cast-0.1.dmg) ok": "- DMG：[`Cast-0.1.dmg`](https://github.com/a/b/Cast-0.1.dmg) ok",
		"[`Chat.tsx`](src/Chat.tsx#L42) and `main.go`":                   "[`Chat.tsx`](src/Chat.tsx#L42) and " + name("main.go"),
		"[the `a.go` [1] one](<src/a b.go>), `b.go`":                     "[the " + name("a.go") + " [1] one](<src/a b.go>), " + name("b.go"),
		"[see `x[0].go` and `c.go`](https://x.y/z)":                      "[see `x[0].go` and `c.go`](https://x.y/z)",
		"a[0] is in `a.go` (see [b](https://b.c))":                       "a[0] is in " + name("a.go") + " (see [b](https://b.c))",
		"[ ] `a.go` then [b](https://b.c)":                               "[ ] " + name("a.go") + " then [b](https://b.c)",
		"[`a.go` [b](https://b.c)":                                       "[" + name("a.go") + " [b](https://b.c)",
	} {
		if got := hdcRemoteReplyLinked(in); got != want {
			t.Errorf("far %q:\n got %q\nwant %q", in, got, want)
		}
		if got := hdcReplyLinked(in, "/w", "/h"); got != want {
			t.Errorf("here %q:\n got %q\nwant %q", in, got, want)
		}
	}
}

// A name in a reply from another computer is a link only while that computer
// doesn't say there is no such file: a click on it could only say "alma api
// 404: File not found".
func TestHdcFarNamesWithNoFile(t *testing.T) {
	i18n.SetLanguage("en")
	const host = "0123456789abcdef"
	rh := herdr.NewRemoteHosts(herdr.RemoteHostsConfig{})
	token, _, _, _ := rh.Info()
	var mu sync.Mutex
	have, asked, answer := map[string]bool{}, map[string]int{}, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, rest, ok := rh.ParsePath(r.URL.RequestURI())
		if !ok || h != host {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		path, query, _ := strings.Cut(rest, "?")
		q, _ := url.ParseQuery(query)
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if path != "/api/files-abs" {
			hdFarAlma(t, w, path, query)
			return
		}
		p := q.Get("path")
		asked[p]++
		switch {
		case answer != "":
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"`+answer+`"}`)
		case have[p]:
			_, _ = io.WriteString(w, `{"content":"x","size":9}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"File not found"}`)
		}
	}))
	defer srv.Close()
	oldBase := bdRemoteBase
	bdRemoteBase = func(h string) string { return srv.URL + herdr.ChatPrefix + token + "/" + h }
	t.Cleanup(func() { bdRemoteBase = oldBase })
	rig := newHdFarRig(t)
	sel := &hdcSel{HostID: host, HostName: "hq", Remote: true, Pane: herdr.ChatPane{ID: "p1", Cwd: hdFarTestDir},
		Backend: herdr.NewChatBackend(host, srv.URL+herdr.RemotePrefix+token+"/"+host)}

	const text = "Running: `Cast-0.1.dmg` makes `film.mp4`, see `src/main.go:12` and /Users/me/out/old.log now"
	link := func(s string) string { return hdcFileScheme + url.PathEscape(s) + ">)" }
	setup := func(t *testing.T) (*App, func(func(string) bool) string) {
		hdcResetLinkedCache()
		a, _, pump := hdFarApp(t, rig.URL, sel)
		t.Cleanup(a.Close)
		ps := &hdcPaneSt{key: host + ":p1", sel: sel}
		a.hdcSt().panes = map[string]*hdcPaneSt{ps.key: ps}
		p := paletteSoftDark
		shown := ""
		tt := ui.NewTester(func(c *ui.Context) {
			shown = a.hdcFarReplyLinked(ps, text, false)
			ui.Column(c).Fill().Padding(20).Background(p.Background).Children(func() { a.hdcAssistant(c, p, ps, "r1", text, false) })
		}, 700, 400)
		return a, func(ok func(string) bool) string {
			for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(4 * time.Millisecond) {
				pump()
				tt.Advance(16 * time.Millisecond)
				tt.Frame()
				if ok(shown) {
					break
				}
			}
			return shown
		}
	}

	t.Run("gone", func(t *testing.T) {
		mu.Lock()
		have[hdFarTestDir+"/src/main.go"] = true
		mu.Unlock()
		_, until := setup(t)
		got := until(func(s string) bool { return !strings.Contains(s, "Cast-0.1.dmg") || strings.Count(s, "](<") == 1 })
		if want := "Running: `Cast-0.1.dmg` makes `film.mp4`, see [`src/main.go:12`](<" + link("src/main.go:12") + " and /Users/me/out/old.log now"; got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
		// A frame more asks nothing more, until it is time to look again;
		// then the film is done and its name is a link.
		until(func() func(string) bool { n := 0; return func(string) bool { n++; return n > 20 } }())
		mu.Lock()
		film := hdFarTestDir + "/film.mp4"
		for p, n := range asked {
			if n > 1 && p != film && !strings.HasSuffix(p, ".dmg") { // the cards look at those themselves
				t.Errorf("asked %d times for %s", n, p)
			}
		}
		have[film] = true
		mu.Unlock()
		later := time.Now().Add(31 * time.Second)
		outThereNow = func() time.Time { return later }
		defer func() { outThereNow = time.Now }()
		if got = until(func(s string) bool { return strings.Contains(s, link("film.mp4")) }); !strings.Contains(got, link("film.mp4")) || strings.Contains(got, link("Cast-0.1.dmg")) {
			t.Fatalf("the film is there now: %q", got)
		}
	})
	t.Run("no word of it", func(t *testing.T) {
		mu.Lock()
		answer = "Route not found" // a server without the route
		clear(asked)
		mu.Unlock()
		a, until := setup(t)
		got := until(func(string) bool {
			for _, e := range a.outThere.m {
				if !e.known {
					return false
				}
			}
			return len(a.outThere.m) > 0
		})
		mu.Lock()
		defer mu.Unlock()
		if got != hdcRemoteReplyLinked(text) || strings.Count(got, "](<") != 4 || len(asked) == 0 {
			t.Fatalf("asked %v, shows %q", asked, got)
		}
	})
}
