package lead

import (
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// A herdr chat is named by its terminal's number, and numbers come round
// again: a closed chat's number went to an agent of another project, and
// the lead was told what that one did, as if its own thread had (GitHub:
// #1804). So Lead keeps who sat in the terminal, and one that now runs
// another conversation is a closed chat.

// seat is who was last seen in a herdr terminal: the agent, its session
// and its folder.
type seat struct{ Agent, Session, Cwd string }

// strangeMs is how long another agent has to be seen before the chat counts
// as closed: an agent that runs another one is, for a moment, named as it.
const strangeMs = 20_000

// elsewhere is what a thread is refused with when its terminal runs
// another conversation.
const elsewhere = "that chat is closed; another conversation runs in its terminal now"

type holder int

const (
	holdsIt    holder = iota
	holdsMaybe        // somebody else, seen a moment ago
	holdsNot
)

// herdrSeat is ref's place when Lead follows it: a lead or a thread of one,
// with the agent the thread was started as; s.mu held.
func (s *Service) herdrSeat(ref string) (agent string, followed bool) {
	if s.leads[ref] != nil {
		followed = true
	}
	for _, k := range s.order {
		for _, c := range s.leads[k].Children {
			if c.Ref == ref {
				return c.Agent, true
			}
		}
	}
	return "", followed
}

// holds is whether the terminal still runs the conversation ref stands for,
// and keeps what it runs now; s.mu held.
//
// Another agent is another conversation. The same agent is one when both
// its session and its folder are others: a session alone changes with
// /clear, a folder alone when an agent moves into a worktree. A terminal
// that was away needs only another session.
func (s *Service) holds(ref, agent, session, cwd string) holder {
	startedAs, followed := s.herdrSeat(ref)
	if !followed || !IsAgent(agent) { // at its shell: stopped, as before
		delete(s.strangeAt, ref)
		return holdsIt
	}
	k := s.seats[ref]
	was := k.Agent
	if was == "" {
		was = startedAs
	}
	other := was != "" && was != agent
	if !other && k.Session != "" && session != "" && session != k.Session {
		moved := k.Cwd != "" && cwd != "" && cwd != k.Cwd
		away := s.live[ref] != nil && s.live[ref].State == "missing"
		other = moved || away
	}
	if !other {
		delete(s.strangeAt, ref)
		if now := (seat{agent, session, cwd}); session != "" && now != k {
			s.seats[ref] = now
			s.seatsNew = true
		}
		return holdsIt
	}
	at, seen := s.strangeAt[ref]
	if !seen {
		at = s.now()
		s.strangeAt[ref] = at
	}
	if s.now()-at < strangeMs {
		return holdsMaybe
	}
	return holdsNot
}

// holdsPane is holds for a local chat; s.mu held.
func (s *Service) holdsPane(ref string, pane *Pane) holder {
	if pane == nil {
		return holdsIt
	}
	return s.holds(ref, pane.Agent, pane.Session, pane.Cwd)
}

// newSeat forgets who sat at ref: a chat was just opened or taken there;
// s.mu held.
func (s *Service) newSeat(ref string) {
	delete(s.seats, ref)
	delete(s.strangeAt, ref)
}

// takenOver is whether ref's terminal was given to another conversation, as
// last seen; s.mu held.
func (s *Service) takenOver(ref string) bool {
	at, seen := s.strangeAt[ref]
	return seen && s.now()-at >= strangeMs
}

// seatsJSON is the seats of the conversations Lead still follows, nil when
// there is none; s.mu held.
func (s *Service) seatsJSON() *jsonx.Object {
	out := jsonx.NewObject()
	add := func(ref string) {
		k, ok := s.seats[ref]
		if !ok || out.Has(ref) {
			return
		}
		o := jsonx.NewObject()
		o.Set("agent", k.Agent)
		o.Set("session", k.Session)
		o.Set("cwd", k.Cwd)
		out.Set(ref, o)
	}
	for _, k := range s.order {
		add(k)
		for _, c := range s.leads[k].Children {
			add(c.Ref)
		}
	}
	if len(out.Keys()) == 0 {
		return nil
	}
	return out
}

func seatsFrom(v any) map[string]seat {
	out := map[string]seat{}
	o, _ := v.(*jsonx.Object)
	if o == nil {
		return out
	}
	for _, ref := range o.Keys() {
		if k, ok := o.Val(ref).(*jsonx.Object); ok {
			out[ref] = seat{str(k.Val("agent")), str(k.Val("session")), str(k.Val("cwd"))}
		}
	}
	return out
}

// othersNow is whether ref's terminal runs another conversation than the
// one Lead follows there; s.mu must not be held.
func (s *Service) othersNow(ref string, p *Ref) bool {
	if p == nil || p.Kind != "herdr" {
		return false
	}
	if p.ComputerID != "" {
		s.lock()
		defer s.mu.Unlock()
		c := s.remote[p.ComputerID] // as last read: the other computer is not waited for
		if c == nil {
			return false
		}
		chat, ok := c.chats[p.Pane]
		return ok && s.holds(ref, chat.agent, "", chat.cwd) != holdsIt
	}
	pane := s.snapPanes()[p.Pane]
	s.lock()
	defer s.mu.Unlock()
	return s.holdsPane(ref, pane) != holdsIt
}

// seeLeads looks who sits in the terminals of the leads that are herdr
// chats themselves; s.mu held.
func (s *Service) seeLeads(panes map[string]*Pane) {
	for _, k := range s.order {
		if p := ParseRef(k); p != nil && p.Kind == "herdr" && p.ComputerID == "" {
			s.holdsPane(k, panes[p.Pane])
		}
	}
}
