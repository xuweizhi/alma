package lead

import (
	"strings"
	"testing"
)

func (f *fake) putPane(id string, set func(*Pane)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.panes {
		if f.panes[i].ID == id {
			set(&f.panes[i])
			return
		}
	}
	p := Pane{ID: id}
	set(&p)
	f.panes = append(f.panes, p)
}

// seatRig is a lead with a Codex thread that finished and was reported.
func seatRig(t *testing.T) (r *rig, pane string) {
	r = newRig(t)
	must(r.svc.StartLead(r.ctx, obj(t, `{"ref":"alma:lead1"}`)))
	child := must(r.svc.Spawn(r.ctx, obj(t, `{"lead":"alma:lead1","title":"Build","brief":"Build it","agent":"codex"}`)))
	pane = strings.TrimPrefix(str(child.Val("ref")), "herdr:")
	r.f.putPane(pane, func(p *Pane) { p.Session, p.Cwd, p.AgentStatus = "S1", "/code/app", "working" })
	r.step(1)
	r.f.putPane(pane, func(p *Pane) { p.AgentStatus = "done" })
	r.step(3)
	if n := len(r.f.turns()); n != 1 {
		t.Fatalf("the thread's own end was told %d times", n)
	}
	return r, pane
}

func (r *rig) step(n int) {
	for range n {
		r.now.Add(11_000)
		r.svc.Sweep(r.ctx)
	}
}

func (r *rig) childState(t *testing.T) string {
	t.Helper()
	return str(at(must(r.svc.Status(r.ctx, obj(t, `{"lead":"alma:lead1"}`))), "children.0.state"))
}

// A closed thread's terminal number came round again with another project's
// agent in it, and the lead got that one's ends as its own thread's
// (GitHub: #1804).
func TestAnothersTerminalIsNotTheThread(t *testing.T) {
	for name, who := range map[string]Pane{
		"another agent":                 {Agent: "pi", Session: "X", Cwd: "/other", TurnTitle: "Other project"},
		"the same agent, another place": {Agent: "codex", Session: "X", Cwd: "/other", TurnTitle: "Other project"},
	} {
		t.Run(name, func(t *testing.T) {
			r, pane := seatRig(t)
			for _, status := range []string{"working", "done", "working", "blocked", "working", "done"} {
				r.f.putPane(pane, func(p *Pane) {
					id := p.ID
					*p = who
					p.ID, p.AgentStatus = id, status
				})
				r.step(3)
			}
			if turns := r.f.turns(); len(turns) != 1 {
				t.Fatalf("the lead heard of another conversation: %+v", turns[1:])
			}
			if st := r.childState(t); st != "missing" {
				t.Fatalf("the thread is %q, want missing", st)
			}
			if _, err := r.svc.Read(r.ctx, obj(t, `{"lead":"alma:lead1","child":"1"}`)); err == nil || err.Error() != elsewhere {
				t.Fatalf("read: %v", err)
			}
			starts := len(r.f.starts())
			if _, err := r.svc.Send(r.ctx, obj(t, `{"lead":"alma:lead1","child":"1","text":"go on"}`)); err == nil || err.Error() != elsewhere {
				t.Fatalf("send: %v", err)
			}
			if len(r.f.starts()) != starts {
				t.Fatal("the lead's words went to another conversation")
			}
			// Kept over a restart.
			r.svc.Stop()
			r.svc = r.open(Options{})
			r.step(3)
			if st := r.childState(t); st != "missing" || len(r.f.turns()) != 1 {
				t.Fatalf("after a restart: %q, %d turns", st, len(r.f.turns()))
			}
		})
	}
}

// What a person does in the thread itself keeps it the lead's: /clear, a
// move into a worktree, an agent that runs another one for a moment.
func TestTheThreadStaysTheLeads(t *testing.T) {
	r, pane := seatRig(t)
	again := func(what string, want int) {
		t.Helper()
		r.f.putPane(pane, func(p *Pane) { p.AgentStatus = "working" })
		r.step(1)
		r.f.putPane(pane, func(p *Pane) { p.AgentStatus = "done" })
		r.step(3)
		if n := len(r.f.turns()); n != want {
			t.Fatalf("after %s the lead heard %d ends, want %d", what, n, want)
		}
	}
	r.f.putPane(pane, func(p *Pane) { p.Session = "S2" })
	again("/clear", 2)
	r.f.putPane(pane, func(p *Pane) { p.Cwd = "/code/app-wt" })
	again("a move to a worktree", 3)
	r.f.putPane(pane, func(p *Pane) { p.Agent, p.AgentStatus = "claude", "working" })
	r.step(1)
	if st := r.childState(t); st != "done" {
		t.Fatalf("a moment of another agent made it %q", st)
	}
	r.f.putPane(pane, func(p *Pane) { p.Agent = "codex" })
	again("a moment of another agent", 4)
}

// A lead that is a herdr chat and whose terminal went to another agent
// tells that one nothing.
func TestReportsStayOutOfAnothersTerminal(t *testing.T) {
	r := newRig(t)
	r.f.putPane("w1:p1", func(p *Pane) { p.Agent, p.AgentStatus, p.Session, p.Cwd = "claude", "idle", "L1", "/code/app" })
	must(r.svc.StartLead(r.ctx, obj(t, `{"ref":"herdr:w1:p1"}`)))
	must(r.svc.Spawn(r.ctx, obj(t, `{"lead":"herdr:w1:p1","title":"Build","brief":"Build it","agent":"codex"}`)))
	r.step(1)
	r.f.putPane("w1:p1", func(p *Pane) { p.Agent, p.Session, p.Cwd = "pi", "X", "/other" })
	r.step(3)
	before := len(r.f.starts())
	child := strings.TrimPrefix(str(at(must(r.svc.Status(r.ctx, obj(t, `{"lead":"herdr:w1:p1"}`))), "children.0.ref")), "herdr:")
	r.f.putPane(child, func(p *Pane) { p.AgentStatus = "working" })
	r.step(1)
	r.f.putPane(child, func(p *Pane) { p.AgentStatus = "done" })
	r.step(4)
	if got := r.f.starts(); len(got) != before {
		t.Fatalf("another conversation was told: %v", got[before:])
	}
}

// A new thread in an old one's terminal is a new thread, not the old one
// under its old name.
func TestSpawnIntoAnOldNumber(t *testing.T) {
	r, pane := seatRig(t)
	r.f.mu.Lock()
	r.f.nextID-- // the number comes round again
	r.f.panes = nil
	r.f.mu.Unlock()
	child := must(r.svc.Spawn(r.ctx, obj(t, `{"lead":"alma:lead1","title":"Docs","brief":"Write them","agent":"claude"}`)))
	if got := str(child.Val("ref")); got != "herdr:"+pane {
		t.Fatalf("ref %q", got)
	}
	expectAt(t, child, map[string]any{"n": 2, "title": "Docs", "agent": "claude"})
	r.f.putPane(pane, func(p *Pane) { p.AgentStatus = "working" })
	r.step(1)
	r.f.putPane(pane, func(p *Pane) { p.AgentStatus = "done" })
	r.step(3)
	if n := len(r.f.turns()); n != 2 {
		t.Fatalf("the new thread's end was told %d times", n-1)
	}
}
