package app

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// hdcWidgetHost is another computer's server as the herdr chat reaches it:
// /api/herdr/sent answers with what pages has for the pane.
type hdcWidgetHost struct {
	srv   *httptest.Server
	hits  atomic.Int32
	cond  atomic.Int32 // requests that came with If-Modified-Since
	pages map[string]string
	code  atomic.Int32 // when set, every answer has this status
}

func newHdcWidgetHost(t *testing.T, pages map[string]string) *hdcWidgetHost {
	t.Helper()
	h := &hdcWidgetHost{pages: pages}
	mod := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	h.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.hits.Add(1)
		if r.Header.Get("If-Modified-Since") != "" {
			h.cond.Add(1)
		}
		if code := int(h.code.Load()); code != 0 {
			w.WriteHeader(code)
			return
		}
		var key string
		switch r.URL.Path {
		case "/api/herdr/sent":
			key = r.URL.Query().Get("pane") + "|" + r.URL.Query().Get("path")
		case "/api/herdr/machine/read":
			key = "machine:" + r.URL.Query().Get("machine") + "|" + r.URL.Query().Get("path")
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(404)
			w.Write([]byte(`{"error":"Route not found"}`))
			return
		}
		page, ok := h.pages[key]
		switch {
		case !ok:
			http.Error(w, `{"error":"not found"}`, 404)
		case len(page) > hdcWidgetLimit && strings.HasPrefix(page, "chunked"):
			w.Write([]byte(page)) // no Content-Length known up front
		default:
			http.ServeContent(w, r, "page.html", mod, strings.NewReader(page))
		}
	}))
	t.Cleanup(h.srv.Close)
	return h
}

func (h *hdcWidgetHost) src(host, pane, path string) hdcWidgetSrc {
	return hdcWidgetSrc{host: host, pane: pane, path: path, far: true,
		b: &herdr.ChatBackend{HostID: host, Base: h.srv.URL, HTTP: h.srv.Client()}}
}

// hdcWidgetGet asks for src's page and waits for any request that sent
// out, then reads what the cache holds.
func hdcWidgetGet(t *testing.T, src hdcWidgetSrc) (string, int) {
	t.Helper()
	hdcWidgetPage(src, func() {})
	for end := time.Now().Add(10 * time.Second); hdcWidgetBusy(src); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the page never came")
		}
	}
	hdcWidgetFilesMu.Lock()
	defer hdcWidgetFilesMu.Unlock()
	f := hdcWidgetFiles[src.key()]
	return f.html, f.state
}

func hdcWidgetBusy(src hdcWidgetSrc) bool {
	hdcWidgetFilesMu.Lock()
	defer hdcWidgetFilesMu.Unlock()
	f := hdcWidgetFiles[src.key()]
	return f != nil && f.busy
}

// hdcWidgetStale makes src's page due for another look.
func hdcWidgetStale(src hdcWidgetSrc) {
	hdcWidgetFilesMu.Lock()
	defer hdcWidgetFilesMu.Unlock()
	if f := hdcWidgetFiles[src.key()]; f != nil {
		f.checked = time.Time{}
	}
}

func hdcWidgetReset(t *testing.T) {
	hdcWidgetFilesMu.Lock()
	hdcWidgetFiles = map[string]*hdcWidgetFile{}
	hdcWidgetFilesMu.Unlock()
	t.Cleanup(func() {
		hdcWidgetFilesMu.Lock()
		hdcWidgetFiles = map[string]*hdcWidgetFile{}
		hdcWidgetFilesMu.Unlock()
	})
}

// TestHdcWidgetRemotePage: another computer's page comes from that
// computer's server, for the pane that sent it, and is never looked for
// on this one (email: a MacBook driving a Mac mini's herdr saw nothing).
func TestHdcWidgetRemotePage(t *testing.T) {
	hdcWidgetReset(t)
	const path = "/Users/mini-user/demo.html"
	h := newHdcWidgetHost(t, map[string]string{"p7|" + path: "<h1>Demo from the mini</h1>"})
	src := h.src("mini", "p7", path)
	if _, st := hdcWidgetPage(src, func() {}); st != hdcWidgetLoading {
		t.Fatalf("first frame: state %d, want loading", st)
	}
	html, st := hdcWidgetGet(t, src)
	if st != hdcWidgetReady || html != "<h1>Demo from the mini</h1>" {
		t.Fatalf("got %q state %d", html, st)
	}
	// Frames in between ask nothing.
	n := h.hits.Load()
	for i := 0; i < 50; i++ {
		hdcWidgetPage(src, nil)
	}
	if h.hits.Load() != n {
		t.Fatalf("%d requests from redrawing", h.hits.Load()-n)
	}
	// The next look sends If-Modified-Since; a 304 keeps the page.
	hdcWidgetStale(src)
	html, st = hdcWidgetGet(t, src)
	if st != hdcWidgetReady || html != "<h1>Demo from the mini</h1>" || h.cond.Load() != 1 {
		t.Fatalf("after 304: %q state %d, conditional requests %d", html, st, h.cond.Load())
	}
}

// TestHdcWidgetCacheByComputer: the same path on this computer and on two
// others is three pages, each from its own computer.
func TestHdcWidgetCacheByComputer(t *testing.T) {
	hdcWidgetReset(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "demo.html")
	os.WriteFile(path, []byte("here"), 0o644)
	mini := newHdcWidgetHost(t, map[string]string{"p1|" + path: "on the mini"})
	studio := newHdcWidgetHost(t, map[string]string{"p1|" + path: "on the studio"})

	a, _ := hdcWidgetGet(t, mini.src("mini", "p1", path))
	b, _ := hdcWidgetGet(t, studio.src("studio", "p1", path))
	l, st := hdcWidgetPage(hdcWidgetSrc{host: herdr.LocalHostID, path: path}, nil)
	if a != "on the mini" || b != "on the studio" || l != "here" || st != hdcWidgetReady {
		t.Fatalf("mini %q, studio %q, here %q (%d)", a, b, l, st)
	}
	// And the same path on one of hc's machines is a fourth.
	m := newHdcWidgetHost(t, map[string]string{"machine:gpu-box|" + path: "on gpu-box"})
	msrc := m.src("mini", "p1", path)
	msrc.machine = "gpu-box"
	if got, _ := hdcWidgetGet(t, msrc); got != "on gpu-box" {
		t.Fatalf("machine page %q", got)
	}
	if got, _ := hdcWidgetPage(mini.src("mini", "p1", path), nil); got != "on the mini" {
		t.Fatalf("the mini's page became %q", got)
	}
}

// TestHdcWidgetSrcOf: a pane of another computer, or of an hc machine,
// is read through its backend; this computer's own pane reads the file.
func TestHdcWidgetSrcOf(t *testing.T) {
	b := &herdr.ChatBackend{HostID: "mini", Base: "http://127.0.0.1:1"}
	for _, tc := range []struct {
		sel       *hdcSel
		host, mac string
		far       bool
	}{
		{&hdcSel{HostID: "local", Backend: b, Pane: herdr.ChatPane{ID: "p1"}}, "local", "", false},
		{&hdcSel{HostID: "mini", Remote: true, Backend: b, Pane: herdr.ChatPane{ID: "p1"}}, "mini", "", true},
		{&hdcSel{HostID: "local", Machine: "gpu-box", Backend: b, Pane: herdr.ChatPane{ID: "p1"}}, "local", "gpu-box", true},
		{&hdcSel{Pane: herdr.ChatPane{ID: "p1"}}, herdr.LocalHostID, "", false},
	} {
		s := hdcWidgetSrcOf(tc.sel, "/x/demo.html")
		if s.host != tc.host || s.machine != tc.mac || s.far != tc.far || (s.far && s.b != b) || s.pane != "p1" {
			t.Errorf("%+v → %+v", tc.sel, s)
		}
	}
}

// TestHdcWidgetRemoteStates: what the other computer says becomes the
// note in the page's place, and a blip after a page came keeps the page.
func TestHdcWidgetRemoteStates(t *testing.T) {
	hdcWidgetReset(t)
	big := strings.Repeat("x", hdcWidgetLimit+hdcWidgetLimit/2)
	h := newHdcWidgetHost(t, map[string]string{
		"p1|/r/ok.html":      "<p>ok</p>",
		"p1|/r/big.html":     big,
		"p1|/r/chunked.html": "chunked" + big,
		"p1|/r/edge.html":    strings.Repeat("y", hdcWidgetLimit),
	})
	for _, tc := range []struct {
		path string
		want int
	}{
		{"/r/gone.html", hdcWidgetMissing},
		{"/r/big.html", hdcWidgetTooBig},
		{"/r/chunked.html", hdcWidgetTooBig},
		{"/r/edge.html", hdcWidgetReady}, // 1 MB exactly is allowed
	} {
		if html, st := hdcWidgetGet(t, h.src("mini", "p1", tc.path)); st != tc.want || (st != hdcWidgetReady && html != "") {
			t.Errorf("%s: state %d (%d bytes), want %d", tc.path, st, len(html), tc.want)
		}
	}
	h.code.Store(http.StatusRequestEntityTooLarge)
	if _, st := hdcWidgetGet(t, h.src("mini", "p1", "/r/413.html")); st != hdcWidgetTooBig {
		t.Errorf("413: state %d", st)
	}
	h.code.Store(0)

	// An Alma there from before /api/herdr/sent: it cannot be asked.
	old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(404)
		w.Write([]byte(`{"error":"Route not found"}`))
	}))
	t.Cleanup(old.Close)
	osrc := hdcWidgetSrc{host: "old", pane: "p1", path: "/r/ok.html", far: true,
		b: &herdr.ChatBackend{HostID: "old", Base: old.URL, HTTP: old.Client()}}
	if _, st := hdcWidgetGet(t, osrc); st != hdcWidgetFailed {
		t.Errorf("old host: state %d, want failed", st)
	}
	// No way to the computer at all.
	if _, st := hdcWidgetGet(t, hdcWidgetSrc{host: "gone", pane: "p1", path: "/r/ok.html", far: true}); st != hdcWidgetFailed {
		t.Errorf("no backend: state %d, want failed (never this computer's file)", st)
	}
	dead := hdcWidgetSrc{host: "dead", pane: "p1", path: "/r/ok.html", far: true,
		b: &herdr.ChatBackend{HostID: "dead", Base: "http://127.0.0.1:1", HTTP: &http.Client{Timeout: time.Second}}}
	if _, st := hdcWidgetGet(t, dead); st != hdcWidgetFailed {
		t.Errorf("unreachable: state %d, want failed", st)
	}

	// The page came, then the computer blipped: the page stays.
	src := h.src("mini", "p1", "/r/ok.html")
	if html, st := hdcWidgetGet(t, src); st != hdcWidgetReady || html != "<p>ok</p>" {
		t.Fatalf("ok page: %q %d", html, st)
	}
	h.code.Store(http.StatusBadGateway)
	hdcWidgetStale(src)
	if html, st := hdcWidgetGet(t, src); st != hdcWidgetReady || html != "<p>ok</p>" {
		t.Fatalf("after a 502: %q %d, want the page kept", html, st)
	}
	// It was deleted: the note says so.
	h.code.Store(0)
	delete(h.pages, "p1|/r/ok.html")
	hdcWidgetStale(src)
	if html, st := hdcWidgetGet(t, src); st != hdcWidgetMissing || html != "" {
		t.Fatalf("deleted: %q %d, want missing", html, st)
	}
}

// TestHdcWidgetLocalStates: this computer's file, gone or too big.
func TestHdcWidgetLocalStates(t *testing.T) {
	hdcWidgetReset(t)
	dir := t.TempDir()
	ok := filepath.Join(dir, "ok.html")
	big := filepath.Join(dir, "big.html")
	os.WriteFile(ok, []byte("<p>v1</p>"), 0o644)
	os.WriteFile(big, make([]byte, hdcWidgetLimit+1), 0o644)
	local := func(p string) hdcWidgetSrc { return hdcWidgetSrc{host: herdr.LocalHostID, path: p} }
	for _, tc := range []struct {
		path string
		want int
	}{
		{ok, hdcWidgetReady},
		{big, hdcWidgetTooBig},
		{filepath.Join(dir, "gone.html"), hdcWidgetMissing},
		{dir, hdcWidgetMissing}, // a folder
	} {
		if _, st := hdcWidgetPage(local(tc.path), nil); st != tc.want {
			t.Errorf("%s: state %d, want %d", filepath.Base(tc.path), st, tc.want)
		}
	}
	// Edited, then deleted, it follows the file.
	os.WriteFile(ok, []byte("<p>v2</p>"), 0o644)
	os.Chtimes(ok, time.Now().Add(time.Minute), time.Now().Add(time.Minute))
	hdcWidgetStale(local(ok))
	if html, _ := hdcWidgetPage(local(ok), nil); html != "<p>v2</p>" {
		t.Fatalf("edited: %q", html)
	}
	os.Remove(ok)
	hdcWidgetStale(local(ok))
	if html, st := hdcWidgetPage(local(ok), nil); st != hdcWidgetMissing || html != "" {
		t.Fatalf("deleted: %q %d", html, st)
	}
}

// TestHdcWidgetRoute: the sent route names the pane, the machine route the
// machine, both with the path escaped.
func TestHdcWidgetRoute(t *testing.T) {
	got := hdcWidgetRoute(hdcWidgetSrc{pane: "w1:p 2", path: "/Users/a b/de&mo.html"})
	if got != "/api/herdr/sent?pane=w1%3Ap%202&path=%2FUsers%2Fa%20b%2Fde%26mo.html" {
		t.Errorf("sent route %s", got)
	}
	got = hdcWidgetRoute(hdcWidgetSrc{machine: "gpu box", pane: "p1", path: "/home/x/a&b.html"})
	if got != "/api/herdr/machine/read?machine=gpu+box&path=%2Fhome%2Fx%2Fa%26b.html" {
		t.Errorf("machine route %s", got)
	}
}

// A page's pictures come from the computer the page is on, by the way the
// page itself comes, and the page is not told how to reach more of it.
func TestHdcWidgetPicturesOfAnotherComputer(t *testing.T) {
	const page = "/Users/me/out/card.html"
	const in = `<img src="./a b.png"><img src='file:///tmp/c.jpg'><video poster="/Users/me/out/sub/d.webp"></video>` +
		`<img src="https://cdn.example/x.png"><img src="/Users/me/.ssh/e.png"><img src="../f.png">`
	srcs := func(html string) (out []string) {
		for _, m := range hdcAssetAttrRe.FindAllStringSubmatch(html, -1) {
			out = append(out, m[2]+m[3])
		}
		return out
	}
	here := &App{client: api.NewClient("http://127.0.0.1:23001")}

	got := srcs(here.hdcRewriteLocalAssets(in, hdcWidgetSrc{machine: "mac2", pane: "hc:mac2/t1", path: page, far: true, cl: here.client}))
	file := func(p string) string { return hdMachFileURL(here.client, "mac2", p) }
	want := []string{file("/Users/me/out/a b.png"), file("/tmp/c.jpg"), file("/Users/me/out/sub/d.webp"),
		"https://cdn.example/x.png", "/Users/me/.ssh/e.png", "../f.png"}
	if !slices.Equal(got, want) {
		t.Errorf("a machine's:\n%q\nwant\n%q", got, want)
	}

	rh := herdr.NewRemoteHosts(herdr.RemoteHostsConfig{})
	token, _, _, _ := rh.Info()
	prev := fxRemoteHot.Swap(rh)
	t.Cleanup(func() { fxRemoteHot.Store(prev) })
	const host = "0123456789abcdef"
	cl := api.NewClient(rh.Base() + herdr.ChatPrefix + token + "/" + host)
	src := hdcWidgetSrc{host: host, pane: "hc:t1", path: page, far: true, cl: cl}
	html := here.hdcRewriteLocalAssets(in, src)
	if strings.Contains(html, token) || html != here.hdcRewriteLocalAssets(in, src) {
		t.Errorf("a paired computer's page has its token, or changes between frames: %s", html)
	}
	got = srcs(html)
	for i, ref := range []string{"/Users/me/out/a b.png", "/tmp/c.jpg", "/Users/me/out/sub/d.webp"} {
		_, q, _ := strings.Cut(got[i], "?")
		v, _ := url.ParseQuery(q)
		if !strings.HasPrefix(got[i], rh.Base()+herdr.PagePrefix) || !strings.Contains(got[i], "/"+host+"/api/cards/herdr/asset?") ||
			path.Clean(v.Get("ref")) != ref || v.Get("pane") != "hc:t1" || v.Get("path") != page {
			t.Errorf("a paired computer's %s: %s", ref, got[i])
		}
	}
	src.path = `C:\out\card.html`
	if h := here.hdcRewriteLocalAssets(`<img src="a.png">`, src); !strings.Contains(h, "ref="+url.QueryEscape(`C:\out\a.png`)) {
		t.Errorf("a Windows one's: %s", h)
	}
	src.cl = nil
	if h := here.hdcRewriteLocalAssets(in, src); h != in {
		t.Errorf("with no way there: %s", h)
	}
}
