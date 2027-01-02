package herdr

import (
	"fmt"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"
)

// meshState is a computer that answers, with an agent for each
// {pane, terminal, core, status}.
func meshState(panes ...[4]string) *State {
	var tabs, list []any
	for _, p := range panes {
		tabs = append(tabs, map[string]any{"tab_id": "tab:" + p[0], "workspace_id": "w"})
		list = append(list, map[string]any{"pane_id": p[0], "workspace_id": "w", "tab_id": "tab:" + p[0], "agent": "codex",
			"terminal_id": p[1], "machine_id": p[2], "agent_status": p[3], "terminal_title_stripped": "Fix the build"})
	}
	return &State{Available: AvailYes, HerdrOnline: true, Connected: true, Live: true, Snapshot: ParseSnapshot(map[string]any{"tabs": tabs, "panes": list})}
}

// Who speaks for a terminal two computers list: its own one while it
// answers, and always somebody.
func TestMeshTellers(t *testing.T) {
	down := func(s *State) *State { s.Connected = false; return s }
	mac := func() *State {
		return meshState([4]string{"hc:t3", "t3", "A", "idle"}, [4]string{"hc:box/t7", "box/t7", "B", "done"})
	}
	studio := func() *State {
		return meshState([4]string{"hc:t7", "t7", "B", "done"}, [4]string{"hc:t3", "t3", "B", "idle"})
	}
	for _, c := range []struct {
		name  string
		hosts []*State
		want  string // the panes another computer speaks for
	}{
		{"both answer", []*State{mac(), studio()}, "0:hc:box/t7"},
		{"the Studio is away", []*State{mac(), down(studio())}, "1:hc:t7"},
		{"neither answers", []*State{down(mac()), down(studio())}, "0:hc:box/t7"},
		{"a third computer two others reach", []*State{meshState([4]string{"hc:box/t7", "box/t7", "C", "idle"}), meshState([4]string{"hc:lab/t7", "lab/t7", "C", "idle"})}, "1:hc:lab/t7"},
		{"an older Alma says no core", []*State{meshState([4]string{"hc:box/t7", "box/t7", "", "done"}), studio()}, ""},
		{"another computer's t7", []*State{meshState([4]string{"hc:pc/t7", "pc/t7", "C", "done"}), studio()}, ""},
		{"each has a t7", []*State{meshState([4]string{"hc:t7", "t7", "A", "done"}), studio()}, ""},
		{"one computer", []*State{mac()}, ""},
	} {
		var hosts []MeshHost
		for i, s := range c.hosts {
			hosts = append(hosts, MeshHost{string(rune('0' + i)), s})
		}
		tellers, got := MeshTellersOf(hosts), ""
		for i, h := range hosts {
			for j := range h.State.Snapshot.Panes {
				if p := &h.State.Snapshot.Panes[j]; tellers.Elsewhere(i, p) {
					got += h.ID + ":" + p.ID
				}
			}
		}
		if got != c.want {
			t.Errorf("%s: %q is another's to tell, want %q", c.name, got, c.want)
		}
	}

	hosts := []MeshHost{{"local", mac()}, {"studio", studio()}}
	if got := MeshTwins(hosts, "local", "hc:box/t7"); !slices.Equal(got, []MeshPane{{"studio", "hc:t7"}}) {
		t.Errorf("the copy's twin: %v", got)
	}
	if got := MeshTwins(hosts, "studio", "hc:t7"); !slices.Equal(got, []MeshPane{{"local", "hc:box/t7"}}) {
		t.Errorf("the owner's twin: %v", got)
	}
	if got := MeshTwins(hosts, "local", "hc:t3"); got != nil {
		t.Errorf("this Mac's t3 and the Studio's: %v", got)
	}
}

// The Dock counts a question once and it is told once, by the computer it
// was asked on; once that one is away, by the one that still reaches it.
func TestNotifierTellsAMeshChatOnce(t *testing.T) {
	var mu sync.Mutex
	var moves, alerts []string
	badge := -1
	n := &Notifier{reg: NewRegistry("http://127.0.0.1:1", nil, nil), watched: map[string]func(){}, stores: map[string]*Store{}, last: -1}
	n.badge = func(c int) { mu.Lock(); badge = c; mu.Unlock() }
	n.alert = func(a Alert) { mu.Lock(); alerts = append(alerts, a.HostID+" "+a.PaneID); mu.Unlock() }
	n.OnMove(func(m Move) { mu.Lock(); moves = append(moves, m.HostID+" "+m.PaneID+" "+string(m.Now)); mu.Unlock() })
	for _, id := range []string{LocalHostID, "studio"} {
		n.stores[id] = NewStore(&Backend{HostID: id, Base: "http://127.0.0.1:1", HTTP: &http.Client{Timeout: 200 * time.Millisecond}})
	}
	for id, s := range n.stores {
		defer n.watch(id, s)()
	}
	set := func(id, status string) {
		p := [4]string{"hc:t9", "t9", "B", status}
		if id == LocalHostID {
			p = [4]string{"hc:box/t9", "box/t9", "B", status}
		}
		n.stores[id].update(func(s *State) {
			seq := s.Seq
			*s = *meshState(p)
			s.Seq = seq + 1
		})
	}
	want := func(step string, count int, move, alert []string) {
		t.Helper()
		for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			mu.Lock()
			ok := len(alerts) >= len(alert)
			mu.Unlock()
			if ok {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
		mu.Lock()
		defer mu.Unlock()
		if badge != count || !slices.Equal(moves, move) || !slices.Equal(alerts, alert) {
			t.Fatalf("%s: the badge says %d, moves %q, alerts %q; want %d, %q, %q", step, badge, moves, alerts, count, move, alert)
		}
		moves, alerts = nil, nil
	}
	set(LocalHostID, "idle")
	set("studio", "idle")
	want("the first look", 0, nil, nil)
	// Whichever of the two hears of it first.
	set(LocalHostID, "blocked")
	set("studio", "blocked")
	want("a question", 1, []string{"studio hc:t9 blocked"}, []string{"studio hc:t9"})
	set("studio", "idle")
	set(LocalHostID, "idle")
	want("answered", 0, nil, nil)
	set("studio", "blocked")
	set(LocalHostID, "blocked")
	want("asked again", 1, []string{"studio hc:t9 blocked"}, []string{"studio hc:t9"})
	set("studio", "idle")
	set(LocalHostID, "idle")
	n.stores["studio"].update(func(s *State) { s.Connected = false })
	set(LocalHostID, "blocked")
	want("the Studio is away", 1, []string{LocalHostID + " hc:box/t9 blocked"}, []string{LocalHostID + " hc:box/t9"})
}

// One computer alone: whose chats go, what goes with them, and what stays.
func TestSnapshotWithoutCores(t *testing.T) {
	snap := Snapshot{Version: "1",
		Workspaces: []Workspace{{ID: "app", TabCount: 3}, {ID: "site", Machine: "box", TabCount: 2, Also: []string{"site2"}},
			{ID: "docs", Machine: "box", TabCount: 2}, {ID: "idle", Machine: "box"}, {ID: "lab", Machine: "pc", TabCount: 1}, {ID: "empty"}},
		Tabs: []Tab{{ID: "own", WorkspaceID: "app"}, {ID: "mixed", WorkspaceID: "app"}, {ID: "moved", WorkspaceID: "app"},
			{ID: "s1", WorkspaceID: "site"}, {ID: "s2", WorkspaceID: "site2"}, {ID: "bare", WorkspaceID: "site"},
			{ID: "kid", WorkspaceID: "docs"}, {ID: "d1", WorkspaceID: "docs"}, {ID: "pc", WorkspaceID: "lab"}},
		Panes: []Pane{{ID: "1", TabID: "own", MachineID: "A", TerminalID: "t1"},
			{ID: "2", TabID: "mixed", MachineID: "B", TerminalID: "box/t1"}, {ID: "3", TabID: "mixed", MachineID: "A", TerminalID: "t2"},
			{ID: "4", TabID: "moved", MachineID: "B", TerminalID: "box/t2"},
			{ID: "5", TabID: "s1", MachineID: "B", TerminalID: "box/t3"}, {ID: "6", TabID: "s1", MachineID: "B", TerminalID: "box/t4"},
			{ID: "7", TabID: "s2", MachineID: "B", TerminalID: "box/t5"},
			{ID: "8", TabID: "kid", MachineID: "B", TerminalID: "box/t6"}, {ID: "9", TabID: "d1", MachineID: "B", TerminalID: "box/t7"},
			{ID: "10", TabID: "pc", MachineID: "C", TerminalID: "pc/t1"}}}
	before := fmt.Sprintf("%+v", snap)
	say := func(s Snapshot) (out string) {
		for _, w := range s.Workspaces {
			out += fmt.Sprintf("%s:%d ", w.ID, w.TabCount)
		}
		out += "|"
		for _, t := range s.Tabs {
			out += " " + t.ID
		}
		out += " |"
		for _, p := range s.Panes {
			out += " " + p.ID
		}
		return out
	}
	kid := func(theirs func(string) bool, tab string) bool {
		return tab == "kid" && theirs(tab) && !theirs("own") && !theirs("mixed")
	}
	out, changed := snap.WithoutCores([]string{"B"}, kid)
	if got, want := say(out), "app:2 docs:1 lab:1 empty:0 | own mixed kid pc | 1 2 3 8 10"; got != want || !changed {
		t.Errorf("without B:\n%s, want\n%s", got, want)
	}
	if got := fmt.Sprintf("%+v", snap); got != before {
		t.Error("the snapshot was changed")
	}
	for _, cores := range [][]string{nil, {"Z"}} {
		if out, changed := snap.WithoutCores(cores, kid); changed || say(out) != say(snap) {
			t.Errorf("without %v: %s", cores, say(out))
		}
	}
	if got := snap.MeshCore(); got != "A" || !snap.MeshFar() {
		t.Errorf("the core is %q", got)
	}
	if old := (Snapshot{Panes: []Pane{{ID: "1", TerminalID: "box/t1"}}}); old.MeshCore() != "" || old.MeshFar() {
		t.Error("an Alma that doesn't say has a core")
	}
}
