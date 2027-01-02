package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// A chat two computers list is read on both, and counted once.
func TestHdsTwinsReadAndCountedOnce(t *testing.T) {
	onceT4 = "done"
	t.Cleanup(func() { onceT4 = "idle" })
	r := newOnceRig(t, false)
	a := r.a
	rows := []herdr.MeshPane{{Host: herdr.LocalHostID, Pane: "hc:studio/t4"}, {Host: "studio", Pane: "hc:t4"}}
	unread := func(at herdr.MeshPane) bool {
		st := a.hds.reg.Activity(at.Host).State()
		p := a.hds.reg.Store(at.Host).State().Snapshot.FindPane(at.Pane)
		return p != nil && herdr.IsUnread(&st, *p)
	}
	for i, open := range rows {
		for _, at := range rows {
			a.hds.reg.Activity(at.Host).MarkUnread(at.Pane)
		}
		if !unread(rows[0]) || !unread(rows[1]) {
			t.Fatal("the two rows aren't unread to begin with")
		}
		if got := a.qq2006Count().unread; got != 1 {
			t.Errorf("one unread chat counts as %d", got)
		}
		a.hdsMarkSeen(open.Host, open.Pane)
		if unread(rows[0]) || unread(rows[1]) {
			t.Errorf("read on %s: unread here %v, on the Studio %v", open.Host, unread(rows[0]), unread(rows[1]))
		}
		if got := a.hdsTwins(open.Host, open.Pane); len(got) != 1 || got[0] != rows[1-i] {
			t.Errorf("the twin of %v is %v", open, got)
		}
	}
	if got := a.hdsTwins(herdr.LocalHostID, "hc:none"); got != nil {
		t.Errorf("a pane nobody lists has twins: %v", got)
	}

	// A lead here whose child runs on the Studio: the Studio tells of it.
	if a.leadMutesHerdr("studio", "hc:t4", false) {
		t.Error("muted with no lead")
	}
	h := a.leadHub()
	h.all["alma:lead"] = api.LeadSummary{Ref: "alma:lead", Children: []string{"herdr:hc:studio/t4"}}
	h.allVer++
	if !a.leadMutesHerdr("studio", "hc:t4", false) || a.leadMutesHerdr("studio", "hc:t5", false) {
		t.Error("only the lead's child is muted")
	}
}
