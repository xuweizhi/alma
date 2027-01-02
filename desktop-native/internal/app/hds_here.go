package app

// One computer picked at the sidebar's foot lists that computer's chats.
// Computers whose Herdr Cores are connected (`hc machine add`) each list
// every terminal of the others among their own, so with such a computer
// paired to this app as well, "This Mac" was full of the other one's chats,
// which has an entry of its own in the same menu. All computers drops them
// by hds_once.go's rule; this is the one for a single computer.
//
// What stays: a chat of a computer that isn't paired, which is listed
// nowhere else; one whose Alma doesn't say where it runs; and an agent that
// one of this computer's own chats started there, under that chat.
//
// Only the lists read through hdsHere. hdsSelected stays the whole of it, so
// a chat opened from a link or an alert shows whichever way it came.

import (
	"maps"
	"slices"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// hdsHereView is a snapshot as the lists show it. It is the same one while
// nothing changed, so what is worked out of it can be kept with it.
type hdsHereView struct{ whole, snap herdr.Snapshot }

// hdsHereEnt is one computer's.
type hdsHereEnt struct {
	store *herdr.Store
	seq   uint64
	far   bool              // it lists another computer's terminals
	under map[string]string // hdsParentUnder of it

	ok    bool // view is worked out, from these two
	cores []string
	nests map[string]string
	view  *hdsHereView // nil: as it is
}

// hdsCoreEnt is the core one computer runs, as last seen in its list.
type hdsCoreEnt struct {
	store *herdr.Store
	seq   uint64
	core  string
}

// hdsCorePref keeps a computer's core over a restart: until that computer
// answered again, all of its chats would stand under the one that is here.
func hdsCorePref(host string) string { return "alma.herdr.core." + host }

// hdsCoreOf is the id of host's core, "" before it was ever heard of.
func (a *App) hdsCoreOf(host string) string {
	s := &a.hds
	e := s.cores[host]
	if e == nil {
		e = &hdsCoreEnt{}
		artPrefGet(hdsCorePref(host), &e.core)
		if s.cores == nil {
			s.cores = map[string]*hdsCoreEnt{}
		}
		s.cores[host] = e
	}
	st := s.reg.Running(host)
	if st == nil {
		return e.core
	}
	if state := st.State(); e.store != st || e.seq != state.Seq {
		e.store, e.seq = st, state.Seq
		if core := state.Snapshot.MeshCore(); core != "" && core != e.core {
			e.core = core
			artPrefSet(hdsCorePref(host), core)
		}
	}
	return e.core
}

// hdsHere is sel as the sidebar lists it: one computer picked is that
// computer's alone. With All computers on it is sel itself.
func (a *App) hdsHere(sel hdsSel) hdsSel {
	if a.hdsAllHostsOn(sel) {
		return sel
	}
	return a.hdsAlone(sel)
}

// hdsAlone is sel with the chats of the other computers in the menu left out
// of its snapshot.
func (a *App) hdsAlone(sel hdsSel) hdsSel {
	if sel.Host == nil || sel.Store == nil || sel.here != nil || len(sel.Hosts.Hosts) < 2 {
		return sel
	}
	s := &a.hds
	e := s.here[sel.Host.ID]
	if e == nil {
		e = &hdsHereEnt{}
		if s.here == nil {
			s.here = map[string]*hdsHereEnt{}
		}
		s.here[sel.Host.ID] = e
	}
	snap := sel.State.Snapshot
	if e.store != sel.Store || e.seq != sel.State.Seq {
		*e = hdsHereEnt{store: sel.Store, seq: sel.State.Seq, far: snap.MeshFar()}
		if e.far {
			e.under = hdsParentUnder(snap)
		}
	}
	if !e.far {
		return sel
	}
	var cores []string
	for i := range sel.Hosts.Hosts {
		id := sel.Hosts.Hosts[i].ID
		if id == sel.Host.ID {
			continue
		}
		core := a.hdsCoreOf(id)
		if core == "" {
			a.hdsWatch(id) // it says once it answers
		} else if !slices.Contains(cores, core) {
			cores = append(cores, core)
		}
	}
	nests := a.hdsUnder(sel, e.under)
	if !e.ok || !slices.Equal(e.cores, cores) || !maps.Equal(e.nests, nests) {
		e.ok, e.cores, e.nests, e.view = true, cores, nests, nil
		if out, changed := snap.WithoutCores(cores, hdsNestedHere(nests)); changed {
			e.view = &hdsHereView{whole: snap, snap: out}
		}
	}
	if e.view == nil {
		return sel
	}
	sel.here, sel.State.Snapshot = e.view, e.view.snap
	return sel
}

// hdsNestedHere is whether a tab of theirs is, by way of any between, under
// one that isn't.
func hdsNestedHere(under map[string]string) func(theirs func(tab string) bool, tab string) bool {
	return func(theirs func(string) bool, tab string) bool {
		for range 8 { // hdsHomes
			if tab = under[tab]; tab == "" {
				return false
			}
			if !theirs(tab) {
				return true
			}
		}
		return false
	}
}

// whole is sel with its computer's snapshot as it came.
func (s hdsSel) whole() hdsSel {
	if s.here != nil {
		s.State.Snapshot, s.here = s.here.whole, nil
	}
	return s
}
