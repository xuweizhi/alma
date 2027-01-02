package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func onceConv(tab, core, term, under string) herdr.Conversation {
	return herdr.Conversation{Tab: herdr.Tab{ID: tab}, Under: under, Title: tab,
		Pane: herdr.Pane{ID: "hc:" + term, TabID: tab, MachineID: core, TerminalID: term}}
}

func onceIDs(lists [][]herdr.Conversation) []string {
	out := make([]string, len(lists))
	for i, list := range lists {
		var ids []string
		for _, cv := range list {
			ids = append(ids, cv.RowID())
		}
		out[i] = strings.Join(ids, " ")
	}
	return out
}

// A and B are two computers whose cores are connected, and each lists the
// other's terminals among its own.
func TestHdsListOnce(t *testing.T) {
	type convs = [][]herdr.Conversation
	both, neither := []bool{true, true}, []bool{false, false}
	for _, c := range []struct {
		name    string
		lists   convs
		answers []bool
		want    []string
		moved   map[hdsOnceRow]hdsOnceRow
	}{
		{"each keeps its own",
			convs{{onceConv("a1", "A", "t1", ""), onceConv("a2", "B", "b/t1", "")}, {onceConv("b1", "B", "t1", ""), onceConv("b2", "A", "a/t1", "")}},
			both, []string{"a1", "b1"}, map[hdsOnceRow]hdsOnceRow{{0, "a2"}: {1, "b1"}, {1, "b2"}: {0, "a1"}}},
		{"its computer doesn't answer: the copy shows",
			convs{{onceConv("a1", "A", "t1", ""), onceConv("a2", "B", "b/t1", "")}, {onceConv("b1", "B", "t1", "")}},
			[]bool{true, false}, []string{"a1 a2", "b1"}, nil},
		{"none answers", convs{{onceConv("a2", "B", "b/t1", "")}, {onceConv("b1", "B", "t1", "")}}, neither, []string{"a2", "b1"}, nil},
		{"a terminal of the same number elsewhere is another chat",
			convs{{onceConv("a1", "A", "t1", ""), onceConv("a3", "C", "c/t1", "")}, {onceConv("b1", "B", "t1", "")}}, both, []string{"a1 a3", "b1"}, nil},
		{"an Alma that doesn't say what runs where",
			convs{{onceConv("a2", "", "b/t1", "")}, {onceConv("b1", "", "t1", "")}}, both, []string{"a2", "b1"}, nil},
		{"closed there, still listed here", convs{{onceConv("a2", "B", "b/t1", "")}, {onceConv("b9", "B", "t9", "")}}, both, []string{"a2", "b9"}, nil},
		{"a worker started from here stays under its coordinator",
			convs{{onceConv("lead", "A", "t1", ""), onceConv("kid", "B", "b/t1", "lead")}, {onceConv("b1", "B", "t1", ""), onceConv("b2", "B", "t2", "")}},
			both, []string{"lead kid", "b2"}, map[hdsOnceRow]hdsOnceRow{{1, "b1"}: {0, "kid"}}},
		{"another computer's coordinator and its worker are listed there",
			convs{{onceConv("lead", "B", "b/t1", ""), onceConv("kid", "B", "b/t2", "lead")}, {onceConv("b1", "B", "t1", ""), onceConv("b2", "B", "t2", "b1")}},
			both, []string{"", "b1 b2"}, map[hdsOnceRow]hdsOnceRow{{0, "lead"}: {1, "b1"}, {0, "kid"}: {1, "b2"}}},
	} {
		before := slices.Clone(c.lists)
		for i := range before {
			before[i] = slices.Clone(before[i])
		}
		out, moved := hdsListOnce(c.lists, c.answers)
		if got := onceIDs(out); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		if len(moved)+len(c.moved) > 0 && !reflect.DeepEqual(moved, c.moved) {
			t.Errorf("%s: moved %v, want %v", c.name, moved, c.moved)
		}
		if !reflect.DeepEqual(c.lists, before) {
			t.Errorf("%s: the kept lists were changed", c.name)
		}
	}
}

// A link that drops and is back soon changes nothing; a computer that stays
// away has its chats shown from here, and nothing waits for one never heard.
func TestHdsOnceMemoGrace(t *testing.T) {
	lists := [][]herdr.Conversation{{onceConv("a2", "B", "b/t1", "")}, {onceConv("b1", "B", "t1", "")}}
	up := herdr.State{Available: herdr.AvailYes, Connected: true, Live: true, HerdrOnline: true}
	down := up
	down.Connected = false
	hss := func(b herdr.State) []hdsSel {
		return []hdsSel{{Host: &herdr.Host{ID: herdr.LocalHostID}, State: up}, {Host: &herdr.Host{ID: "b"}, State: b}}
	}
	var m hdsOnceMemo
	const s = int64(1000)
	for _, c := range []struct {
		what  string
		b     herdr.State
		now   int64
		want  string
		again time.Duration
	}{
		{"not heard yet", down, 0, "a2", 0},
		{"answers", up, 1 * s, "", 0},
		{"the link drops", down, 100 * s, "", 30 * time.Second},
		{"still down", down, 110 * s, "", 20 * time.Second},
		{"back", up, 115 * s, "", 0},
		{"drops again: the wait starts over", down, 120 * s, "", 30 * time.Second},
		{"away", down, 150 * s, "a2", 0},
		{"back after all", up, 200 * s, "", 0},
	} {
		out, again := m.of(hss(c.b), lists, c.now)
		if got := onceIDs(out)[0]; got != c.want || again != c.again {
			t.Errorf("%s: %q, again in %v; want %q, %v", c.what, got, again, c.want, c.again)
		}
		if at := m.at(hdsOnceRow{0, "a2"}); (at == hdsOnceRow{1, "b1"}) != (c.want == "") {
			t.Errorf("%s: the copy's row is at %v", c.what, at)
		}
		// Nothing changed: the same slices, so what is kept for them holds.
		if same, _ := m.of(hss(c.b), lists, c.now); !slices.EqualFunc(same, out, sameList[herdr.Conversation]) {
			t.Errorf("%s: worked out anew with nothing changed", c.what)
		}
	}
}

// onceRig is a whole window on the herdr page with All computers on, over
// this computer and Studio, each with two agents and the other one's two.
type onceRig struct {
	t  *testing.T
	a  *App
	tt *ui.Tester
	ch chan func()

	mu    sync.Mutex
	cut   bool // Studio doesn't answer
	links []*websocket.Conn
}

// onceT4 is how Studio's t4 stands, on both computers.
var onceT4 = "idle"

// onceMore adds to what a computer lists, when a test sets it.
var onceMore func(studio bool, snap map[string]any)

// A named chat is called so by its own computer only: the other one knows
// its terminal's title.
func onceSnapshot(studio bool) map[string]any {
	const here, there = "CORE-HERE", "CORE-STUDIO"
	var tabs, panes []any
	add := func(tab, ws, label, title, core, term, agent string) {
		status := "idle"
		if core == there && strings.HasSuffix(term, "t4") {
			status = onceT4
		}
		tabs = append(tabs, map[string]any{"tab_id": tab, "workspace_id": ws, "number": len(tabs) + 1, "label": label, "agent_status": "idle", "pane_count": 1})
		panes = append(panes, map[string]any{"pane_id": "hc:" + term, "terminal_id": term, "machine_id": core, "tab_id": tab, "workspace_id": ws,
			"agent": agent, "agent_status": status, "cwd": "/code/" + ws, "terminal_title_stripped": title,
			"last_active": time.Now().Add(-time.Duration(len(tabs)) * time.Minute).UnixMilli()})
	}
	if studio {
		add("t4", "site", "watch the feedback channels", "Logo for the site", there, "t4", "claude")
		add("t5", "site", "", "Tidy the build scripts", there, "t5", "codex")
		add("m1", "app", "", "Move the drafts into SQLite", here, "laptop/t1", "claude")
		add("m2", "app", "", "Port the store to Go", here, "laptop/t2", "codex")
	} else {
		add("t1", "app", "", "Move the drafts into SQLite", here, "t1", "claude")
		add("t2", "app", "", "Port the store to Go", here, "t2", "codex")
		add("m4", "site", "", "Logo for the site", there, "studio/t4", "claude")
		add("m5", "site", "", "Tidy the build scripts", there, "studio/t5", "codex")
	}
	space := func(id, machine string) map[string]any {
		w := map[string]any{"workspace_id": id, "label": id, "tab_count": 2, "folder": "/code/" + id}
		if machine != "" {
			w["machine"] = machine
		}
		return w
	}
	wss := []any{space("app", ""), space("site", "studio")}
	if studio {
		wss = []any{space("site", ""), space("app", "laptop")}
	}
	snap := map[string]any{"version": "1", "workspaces": wss, "tabs": tabs, "panes": panes}
	if onceMore != nil {
		onceMore(studio, snap)
	}
	return snap
}

func newOnceRig(t *testing.T, dark bool) *onceRig {
	t.Helper()
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	r := openOnceRig(t, dark, true, false)
	r.until("the chats of both computers", func() bool { return r.rows("Port the store to Go") > 0 && r.rows("watch the feedback channels") > 0 })
	return r
}

// openOnceRig is the rig's window, which has yet to hear from either; cut is
// with Studio out of reach.
func openOnceRig(t *testing.T, dark, all, cut bool) *onceRig {
	t.Helper()
	r := &onceRig{t: t, ch: make(chan func(), 4096), cut: cut}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		path, studio := strings.CutPrefix(q.URL.Path, "/api/herdr-remote/tok/studio")
		r.mu.Lock()
		cut := r.cut && studio
		r.mu.Unlock()
		if cut {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		js := func(v any) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(v)
		}
		switch {
		case path == "/ws/herdr":
			c, err := websocket.Accept(w, q, nil)
			if err != nil {
				return
			}
			defer c.CloseNow()
			if studio {
				r.mu.Lock()
				r.links = append(r.links, c)
				r.mu.Unlock()
			}
			for _, v := range []any{map[string]any{"type": "herdr", "online": true}, map[string]any{"type": "snapshot", "snapshot": onceSnapshot(studio)}} {
				b, _ := json.Marshal(v)
				_ = c.Write(q.Context(), websocket.MessageText, b)
			}
			for {
				if _, _, err := c.Read(q.Context()); err != nil {
					return
				}
			}
		case strings.HasSuffix(path, "/info"):
			js(map[string]any{"online": true})
		case strings.HasSuffix(path, "/mutes"):
			js(map[string]any{"workspaces": []any{}, "tabs": []any{}})
		case path == "/api/herdr/chat":
			js(map[string]any{"session_id": "s", "page": map[string]any{"start": 0, "end": 1, "items": []any{
				map[string]any{"id": "a1", "kind": "assistant", "text": "Done.", "time": time.Now().Add(-4 * time.Minute).Format(time.RFC3339)}}}})
		case path == "/api/threads":
			js([]any{})
		case strings.HasPrefix(path, "/api/"):
			js(map[string]any{})
		default:
			http.NotFound(w, q)
		}
	}))
	t.Cleanup(srv.Close)
	a := New()
	t.Cleanup(a.Close)
	a.post = func(fn func()) { r.ch <- fn }
	a.threadsReady, a.connected = true, true
	a.client = api.NewClient(srv.URL)
	a.cmpInit()
	mode := map[bool]string{true: "dark", false: "light"}[dark]
	a.settingsTree, a.themeSetting = map[string]any{"general": map[string]any{"theme": mode}}, mode
	a.hds.reg = herdr.NewRegistry(srv.URL, ibxStudio{}, hdsPrefs{})
	a.hds.watched = map[string]bool{}
	a.hds.reg.Subscribe(func() { a.update(func() {}) })
	t.Cleanup(a.hds.reg.Close)
	a.hds.reg.Refresh()
	a.hds.reg.TakeStatus("studio", herdr.TunnelStatus{State: herdr.TunnelReady})
	a.navigate("/agents")
	a.hdsSetAllHosts(all)
	r.a, r.tt = a, ui.NewTester(a.View, 1280, 800)
	r.tt.SetScale(2)
	r.tt.SetDark(dark)
	return r
}

func (r *onceRig) until(what string, ok func() bool) {
	r.t.Helper()
	for end := time.Now().Add(8 * time.Second); ; {
		posted := len(r.ch)
		for range posted {
			(<-r.ch)()
		}
		if posted > 0 {
			r.tt.Frame() // as the window's Update has it draw again
		}
		r.tt.Advance(16 * time.Millisecond)
		if ok() {
			return
		}
		if time.Now().After(end) {
			r.t.Fatalf("timed out: %s; on screen: %q", what, r.tt.Texts())
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func (r *onceRig) settle() {
	r.t.Helper()
	n := 0
	r.until("", func() bool { n++; return n > 60 })
}

// rows is how many rows of the sidebar say text.
func (r *onceRig) rows(text string) int {
	ys := map[int]bool{}
	for _, f := range r.tt.FindAll(text) {
		if f.X < 280 && f.H > 0 {
			ys[int(f.Y+f.H/2)/12] = true
		}
	}
	return len(ys)
}

func (r *onceRig) want(when string, rows map[string]int) {
	r.t.Helper()
	for text, n := range rows {
		if got := r.rows(text); got != n {
			r.t.Errorf("%s: %q is in %d rows, want %d; on screen: %q", when, text, got, n, r.tt.Texts())
		}
	}
}

// The user's report: a chat of another computer stood in All computers a
// second time under this one, by its terminal's title, and under that
// computer nobody could find a chat of that name.
func TestHdsAllComputersListAChatOnce(t *testing.T) {
	for _, dark := range []bool{false, true} {
		r := newOnceRig(t, dark)
		r.settle()
		r.want("both answer", map[string]int{"watch the feedback channels": 1, "Logo for the site": 0,
			"Tidy the build scripts": 1, "Move the drafts into SQLite": 1, "Port the store to Go": 1})
		artThumbShot(t, r.tt, map[bool]string{false: "all-once-light", true: "all-once-dark"}[dark])
	}
}

// The copy, open from before, is the other computer's row in the list.
func TestHdsAllComputersOpenCopyIsItsOwnersRow(t *testing.T) {
	r := newOnceRig(t, false)
	r.a.navigate(herdr.PaneRoute(herdr.LocalHostID, "hc:studio/t4"))
	r.tt.Frame()
	r.settle()
	hosts := r.a.hds.reg.State()
	hss := make([]hdsSel, len(hosts.Hosts))
	for i := range hosts.Hosts {
		st := r.a.hds.reg.Store(hosts.Hosts[i].ID)
		hss[i] = hdsSel{Hosts: hosts, Host: &hosts.Hosts[i], Store: st, State: st.State()}
	}
	if at := r.a.hds.lists.once.at(r.a.hdsAllOpen(hss)); at.host < 0 || hss[at.host].Host.ID != "studio" || at.row != "t4" {
		t.Fatalf("the open chat's row is %+v", at)
	}
	artThumbShot(t, r.tt, "all-once-open-copy")
}

// The palette names a chat once too, and finds it by either title.
func TestPalAgentsListAChatOnce(t *testing.T) {
	r := newOnceRig(t, false)
	for _, q := range []string{"watch the feedback", "logo for the site"} {
		named, _ := r.a.palAgentRows(q)
		if len(named) != 1 || named[0].agent.title != "watch the feedback channels" {
			t.Errorf("%q found %+v", q, named)
		}
	}
	n := 0
	for _, row := range r.a.palRecentAgents() {
		if row.agent != nil && row.agent.title == "Tidy the build scripts" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("a recent chat is listed %d times", n)
	}
}

// cutStudio has Studio stop answering, and the links to it drop.
func (r *onceRig) cutStudio() {
	r.t.Helper()
	r.mu.Lock()
	r.cut = true
	links := r.links
	r.mu.Unlock()
	for _, c := range links {
		_ = c.CloseNow()
	}
	r.until("the link to drop", func() bool { return !r.a.hds.reg.Store("studio").State().Connected })
	r.settle()
}

// Studio goes away for good: what this computer knows of its chats shows.
func TestHdsAllComputersOwnerGoesAway(t *testing.T) {
	r := newOnceRig(t, false)
	r.settle()
	r.cutStudio()
	r.want("just dropped", map[string]int{"Logo for the site": 0})
	r.tt.Advance(hdsOnceGrace + time.Second) // nothing else happens: the list asks to be drawn then
	r.settle()
	r.want("away", map[string]int{"Logo for the site": 1})
	artThumbShot(t, r.tt, "all-once-away")
}
