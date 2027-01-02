package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// beApp is the sidebar of someone with no bot but Alma, whose card leads
// the list: Bots has none to list.
func beApp(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	a := shgApp(t, "project")
	a.sb.pers.id = "t1"
	a.bots.rooms = nil
	a.rcRoot().settingsTree = map[string]any{}
	if !a.sbBotsUnderCard() {
		t.Fatal("Alma's card is not drawn")
	}
	if n := len(a.sbBotsListed()); n != 0 {
		t.Fatalf("%d bots listed, want none", n)
	}
	a.sbTouch()
	tt := ui.NewTester(a.View, 1200, 800)
	mvFrames(tt, 10)
	return a, tt
}

// A click on a group's header folds it, whatever the group holds. Bots with
// no bot to list opened the Settings window instead, under an arrow that
// said it unfolds.
func TestBotsHeaderFoldsWithNoBots(t *testing.T) {
	a, tt := beApp(t)
	click := func(s string) {
		t.Helper()
		if err := tt.Click(s); err != nil {
			t.Fatal(err)
		}
		mvFrames(tt, 80)
	}
	// "New bot or room" is the + in the header.
	hasNew := func() bool { return slices.Contains(tt.Texts(), "New bot") }
	// The way to a first bot is in view before anyone looked for it.
	if !hasNew() {
		t.Fatalf("no way to a first bot: %q", tt.Texts())
	}
	mvShot(t, tt, "bots-empty-open")
	click("Bots")
	if a.settingsOpen || hasNew() || a.sbBotsOpen("bots") {
		t.Fatalf("a click did not fold Bots (settings open %v): %q", a.settingsOpen, tt.Texts())
	}
	mvShot(t, tt, "bots-empty-shut")
	click("Bots")
	if a.settingsOpen {
		t.Fatal("a click on Bots opened Settings")
	}
	if !hasNew() || !a.sbBotsOpen("bots") {
		t.Fatalf("Bots did not unfold: %q", tt.Texts())
	}

	// New bot opens its form, here.
	click("New bot")
	if a.settingsOpen || !a.bots.create.open {
		t.Fatalf("New bot: settings open %v, form open %v", a.settingsOpen, a.bots.create.open)
	}
}

// The bots waiting for a yes are what "(1 new)" counts: unfolded, each is
// there, and a click opens what it asks.
func TestBotsEmptyShowsApplicants(t *testing.T) {
	a, tt := beApp(t)
	const row = "Designer for Magpie"
	prop := api.BotProposal{ID: "p1", Status: "pending", Application: &api.BotApplication{Project: "Magpie", Title: "Designer"}}
	prop.Input.Name = "Mira"
	a.bots.proposals = []api.BotProposal{prop}
	a.sbBotsSetOpen("bots", false)
	mvFrames(tt, 80)
	if !tt.HasText("Bots (1 new)") || tt.HasText(row) {
		t.Fatalf("folded: %q", tt.Texts())
	}
	if err := tt.Click("Bots (1 new)"); err != nil {
		t.Fatal(err)
	}
	mvFrames(tt, 80)
	mvShot(t, tt, "bots-empty-proposed")
	if err := tt.Click(row); err != nil {
		t.Fatal(err)
	}
	mvFrames(tt, 2)
	if a.settingsOpen || a.bots.apply.id != "p1" {
		t.Fatalf("applicant: settings open %v, sheet of %q", a.settingsOpen, a.bots.apply.id)
	}
}
