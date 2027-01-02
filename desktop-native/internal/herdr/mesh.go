package herdr

import "strings"

// One chat, told once. Computers whose cores are connected (`hc machine
// add`) each list the other's terminals among their own, so with such a
// computer paired to this app as well, an agent's change came from both:
// two alerts, and two on the Dock. Rows are the same terminal when MeshKey
// says so, never by title. The sidebar's rule is app/hds_once.go.

// MeshHost is one of the computers followed and what it says it runs.
type MeshHost struct {
	ID    string
	State *State
}

// MeshPane is a pane on one of them.
type MeshPane struct{ Host, Pane string }

// MeshTellers is, for every terminal of hosts, the place in hosts of the one
// that speaks for it: its own computer while that one answers, else the
// first that answers and reaches it, else its own again, as last seen. nil
// when none of hosts lists another computer's terminals.
type MeshTellers map[MeshKey]int

func MeshTellersOf(hosts []MeshHost) MeshTellers {
	if len(hosts) < 2 || !meshReaches(hosts) {
		return nil
	}
	type pick struct{ host, rank int }
	best := map[MeshKey]pick{}
	for i, h := range hosts {
		s := h.State
		answers := s.Available == AvailYes && s.Connected && s.Live && s.HerdrOnline
		for j := range s.Snapshot.Panes {
			k, own, ok := s.Snapshot.Panes[j].MeshKey()
			if !ok {
				continue
			}
			rank := 1
			switch {
			case own && answers:
				rank = 4
			case answers:
				rank = 3
			case own:
				rank = 2
			}
			if rank > best[k].rank {
				best[k] = pick{i, rank}
			}
		}
	}
	out := make(MeshTellers, len(best))
	for k, b := range best {
		out[k] = b.host
	}
	return out
}

func meshReaches(hosts []MeshHost) bool {
	for _, h := range hosts {
		for j := range h.State.Snapshot.Panes {
			if _, own, ok := h.State.Snapshot.Panes[j].MeshKey(); ok && !own {
				return true
			}
		}
	}
	return false
}

// Elsewhere is whether another computer than hosts[i], which lists p, speaks
// for it.
func (m MeshTellers) Elsewhere(i int, p *Pane) bool {
	if len(m) == 0 {
		return false
	}
	k, _, ok := p.MeshKey()
	if !ok {
		return false
	}
	at, ok := m[k]
	return ok && at != i
}

// MeshTwins is where else hosts list the terminal that pane runs in on host.
func MeshTwins(hosts []MeshHost, host, pane string) []MeshPane {
	var key MeshKey
	known := false
	for _, h := range hosts {
		if h.ID == host {
			if p := h.State.Snapshot.FindPane(pane); p != nil {
				key, _, known = p.MeshKey()
			}
		}
	}
	if !known {
		return nil
	}
	var out []MeshPane
	for _, h := range hosts {
		if h.ID == host {
			continue
		}
		for j := range h.State.Snapshot.Panes {
			p := &h.State.Snapshot.Panes[j]
			if k, _, ok := p.MeshKey(); ok && k == key {
				out = append(out, MeshPane{h.ID, p.ID})
			}
		}
	}
	return out
}

// MeshCore is the id of the core the computer that lists s runs, "" while
// none of its panes says.
func (s Snapshot) MeshCore() string {
	for i := range s.Panes {
		if k, own, ok := s.Panes[i].MeshKey(); ok && own {
			return k.Core
		}
	}
	return ""
}

// MeshFar is whether s lists a terminal of another computer.
func (s Snapshot) MeshFar() bool {
	for i := range s.Panes {
		if _, own, ok := s.Panes[i].MeshKey(); ok && !own {
			return true
		}
	}
	return false
}

// WithoutCores is s as the chats of the computers that run cores weren't in
// it. A tab is theirs when every pane of it runs there; keep has the last
// word, for the ones to leave in. A workspace on one of their machines goes
// with the last chat in it. s itself is never touched, and changed is false
// when it is the answer.
func (s Snapshot) WithoutCores(cores []string, keep func(theirs func(tab string) bool, tab string) bool) (out Snapshot, changed bool) {
	theirs := map[string]bool{}   // tab → every pane so far is theirs
	machines := map[string]bool{} // what s calls their computers
	for i := range s.Panes {
		p := &s.Panes[i]
		k, own, ok := p.MeshKey()
		is := ok && !own && contains(cores, k.Core)
		if is {
			name, _, _ := strings.Cut(p.TerminalID, "/")
			machines[name] = true
		}
		was, seen := theirs[p.TabID]
		theirs[p.TabID] = is && (was || !seen)
	}
	if len(machines) == 0 {
		return s, false
	}
	isTheirs := func(tab string) bool { return theirs[tab] }
	gone := map[string]bool{}
	for tab, is := range theirs {
		if is && !keep(isTheirs, tab) {
			gone[tab] = true
		}
	}
	has, lost := map[string]bool{}, map[string]int{} // by workspace: a chat is left, tabs that went
	for _, t := range s.Tabs {
		if gone[t.ID] {
			lost[t.WorkspaceID]++
		} else if _, paned := theirs[t.ID]; paned {
			has[t.WorkspaceID] = true
		}
	}
	out = Snapshot{Version: s.Version}
	left := map[string]bool{}
	for _, w := range s.Workspaces {
		keeps := has[w.ID]
		w.TabCount -= lost[w.ID]
		for _, id := range w.Also {
			keeps = keeps || has[id]
			w.TabCount -= lost[id]
		}
		if !keeps && machines[w.Machine] {
			left[w.ID] = true
			for _, id := range w.Also {
				left[id] = true
			}
			continue
		}
		out.Workspaces = append(out.Workspaces, w)
	}
	for _, t := range s.Tabs {
		if !gone[t.ID] && !left[t.WorkspaceID] {
			out.Tabs = append(out.Tabs, t)
		}
	}
	for _, p := range s.Panes {
		if !gone[p.TabID] {
			out.Panes = append(out.Panes, p)
		}
	}
	return out, len(gone) > 0 || len(left) > 0
}
