package app

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// theirs and ours are the sentences on the rig's chats, by computer.
func hereWant(there, here int) map[string]int {
	return map[string]int{"Logo for the site": there, "Tidy the build scripts": there, "Move the drafts into SQLite": here, "Port the store to Go": here}
}

// The user's report: with This Mac ticked in the computers' menu, its list
// was full of the chats of the other computer in that menu.
func TestHdsOneComputerListsItsOwnChats(t *testing.T) {
	for _, dark := range []bool{false, true} {
		r := newOnceRig(t, dark)
		a := r.a
		a.hdsShowHost(herdr.LocalHostID)
		r.tt.Frame()
		r.settle()
		r.want("this computer", hereWant(0, 1))
		if got := a.hdsHere(a.hdsSelected()).State.Snapshot.Workspaces; len(got) != 1 || got[0].ID != "app" {
			t.Errorf("its workspaces are %+v", got)
		}
		artThumbShot(t, r.tt, map[bool]string{false: "one-computer-light", true: "one-computer-dark"}[dark])

		// A chat opened from here starts in a workspace of this computer,
		// with one of the other's shown too.
		a.navigate(herdr.PaneRoute(herdr.LocalHostID, "hc:studio/t4"))
		r.tt.Frame()
		r.settle()
		r.want("a copy open", hereWant(0, 1))
		sel := a.hdsSelected()
		if sel.Pane == nil || sel.Pane.ID != "hc:studio/t4" {
			t.Errorf("the copy doesn't open: %+v", sel.Pane)
		}
		if ws := a.hdsNewTabWs(a.hdsHere(sel)); ws == nil || ws.ID != "app" {
			t.Errorf("a new chat starts in %+v", ws)
		}

		a.hdsShowHost("studio")
		r.tt.Frame()
		r.until("the Studio's chats", func() bool { return r.rows("watch the feedback channels") > 0 })
		r.settle()
		r.want("the Studio", map[string]int{"watch the feedback channels": 1, "Tidy the build scripts": 1,
			"Move the drafts into SQLite": 0, "Port the store to Go": 0})
	}
}

// The other computer being away, now or since before the app opened, doesn't
// make its chats this one's. One never heard of is not known to be there.
func TestHdsOneComputerWhileTheOtherIsAway(t *testing.T) {
	r := newOnceRig(t, false)
	r.a.hdsShowHost(herdr.LocalHostID)
	r.cutStudio()
	r.tt.Advance(2 * hdsOnceGrace)
	r.settle()
	r.want("away", hereWant(0, 1))

	again := openOnceRig(t, false, false, true)
	again.until("this computer's chats", func() bool { return again.rows("Port the store to Go") > 0 })
	again.settle()
	again.want("opened again", hereWant(0, 1))

	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	never := openOnceRig(t, false, false, true)
	never.until("this computer's chats", func() bool { return never.rows("Port the store to Go") > 0 })
	never.settle()
	never.want("never heard", hereWant(1, 1))
}

// What is listed nowhere else stays: a computer that isn't paired, and an
// agent one of this computer's chats started on the other.
func TestHdsOneComputerKeepsWhatIsOnlyHere(t *testing.T) {
	onceMore = func(studio bool, snap map[string]any) {
		if studio {
			return
		}
		add := func(tab, ws, title, core, term, parent string) {
			snap["tabs"] = append(snap["tabs"].([]any), map[string]any{"tab_id": tab, "workspace_id": ws, "number": 9, "agent_status": "idle", "pane_count": 1})
			p := map[string]any{"pane_id": "hc:" + term, "terminal_id": term, "machine_id": core, "tab_id": tab, "workspace_id": ws, "agent": "claude",
				"agent_status": "idle", "cwd": "/code/" + ws, "terminal_title_stripped": title, "last_active": time.Now().Add(-time.Minute).UnixMilli()}
			if parent != "" {
				p["parent_pane_id"] = parent
			}
			snap["panes"] = append(snap["panes"].([]any), p)
		}
		snap["workspaces"] = append(snap["workspaces"].([]any), map[string]any{"workspace_id": "lab", "label": "lab", "tab_count": 1, "machine": "attic"})
		add("x1", "lab", "Index the photo archive", "CORE-ATTIC", "attic/t1", "")
		add("m6", "site", "Check the links", "CORE-STUDIO", "studio/t6", "hc:t1")
	}
	t.Cleanup(func() { onceMore = nil })
	r := newOnceRig(t, false)
	a := r.a
	a.hdsShowHost(herdr.LocalHostID)
	r.tt.Frame()
	r.settle()
	r.want("this computer", hereWant(0, 1))
	r.want("this computer", map[string]int{"Index the photo archive": 1})
	sel := a.hdsHere(a.hdsSelected())
	act := sel.Activity.State()
	got := ""
	for _, cv := range a.hdsConversations(sel, &act, "") {
		got += cv.Tab.ID + "<" + cv.Under + " "
	}
	for _, id := range []string{"t1< ", "t2< ", "x1< ", "m6<t1 "} {
		if !strings.Contains(got, id) {
			t.Errorf("no %q in %q", id, got)
		}
	}
	if strings.Contains(got, "m4<") || strings.Contains(got, "m5<") {
		t.Errorf("the Studio's own are in %q", got)
	}
}

// The numbers go by the list: a chat waiting on the Studio is the Studio's.
func TestHdsOneComputerCounts(t *testing.T) {
	onceT4 = "blocked"
	t.Cleanup(func() { onceT4 = "idle" })
	r := newOnceRig(t, false)
	a := r.a
	for _, all := range []bool{false, true} {
		a.hdsSetAllHosts(all)
		f := a.hdsFootHost(a.hdsSelected())
		if here, there := f.count(herdr.LocalHostID), f.count("studio"); here != 0 || there != 1 {
			t.Errorf("all computers %v: %d wait here and %d on the Studio", all, here, there)
		}
	}
}

// Nothing changed: the same view and the same rows, so all that is kept for
// them holds.
func TestHdsHereIsKept(t *testing.T) {
	r := newOnceRig(t, false)
	a := r.a
	a.hdsSetAllHosts(false)
	act := a.hdsSelected().Activity.State()
	one := a.hdsHere(a.hdsSelected())
	if one.here == nil {
		t.Fatal("nothing was left out")
	}
	rows, whole := a.hdsConversations(one, &act, ""), a.hdsConversations(one.whole(), &act, "")
	if len(rows) != 2 || len(whole) != 4 {
		t.Fatalf("%d rows of %d", len(rows), len(whole))
	}
	two := a.hdsHere(a.hdsSelected())
	if two.here != one.here || !sameList(rows, a.hdsConversations(two, &act, "")) || !sameList(whole, a.hdsConversations(two.whole(), &act, "")) {
		t.Error("worked out anew with nothing changed")
	}
	if again := a.hdsHere(two); again.here != two.here {
		t.Error("left out twice")
	}
	a.hdsSetAllHosts(true)
	if all := a.hdsHere(a.hdsSelected()); all.here != nil {
		t.Error("All computers has a rule of its own")
	}
}

func BenchmarkHdsHere(b *testing.B) {
	var snap herdr.Snapshot
	for i := range 480 {
		tab, core, term := fmt.Sprintf("tab%d", i), "A", fmt.Sprintf("t%d", i)
		if i%2 == 1 {
			core, term = "B", "studio/"+term
		}
		ws := fmt.Sprintf("w%d", i%40)
		snap.Tabs = append(snap.Tabs, herdr.Tab{ID: tab, WorkspaceID: ws})
		snap.Panes = append(snap.Panes, herdr.Pane{ID: "hc:" + term, TabID: tab, WorkspaceID: ws, MachineID: core, TerminalID: term, Agent: "claude"})
	}
	for i := range 40 {
		snap.Workspaces = append(snap.Workspaces, herdr.Workspace{ID: fmt.Sprintf("w%d", i), Machine: []string{"", "studio"}[i%2]})
	}
	cores := []string{"B"}
	for b.Loop() {
		if out, ok := snap.WithoutCores(cores, hdsNestedHere(nil)); !ok || len(out.Tabs) != 240 || len(out.Workspaces) != 20 {
			b.Fatal(len(out.Tabs), len(out.Workspaces))
		}
	}
}
