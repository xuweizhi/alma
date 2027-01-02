package app

// A chat is listed once. Computers whose Herdr Cores are connected (`hc
// machine add`) each list every terminal of the others among their own, so
// with All computers on a chat of the other one's stood there twice: under
// its own computer, and under this one, by another title and with other
// pins. The phones drop the copy (AgentFleet.swift and AgentFleet.kt,
// mirrored); this is their rule. Two rows are the same terminal when their
// core and its address there agree (herdr.Pane.MeshKey), never by title.
// The row of its own computer stays, and a copy shows while that computer
// isn't answering.
//
// The desktop nests, so there is one exception: an agent that one of this
// computer's own chats started on another computer stays under that chat.

import (
	"slices"
	"time"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// hdsOnceGrace is how long a computer that stopped answering still counts:
// its rows stay on screen meanwhile, and a tunnel that is back after the
// Mac woke must not bring every copy in and out again.
const hdsOnceGrace = 30 * time.Second

// hdsOnceRow is a row of one of the lists: the list's place and its RowID.
type hdsOnceRow struct {
	host int
	row  string
}

// hdsOnceMemo keeps the outcome for the lists it was worked out from, which
// are the same slices while nothing changed (hds_convmemo.go).
type hdsOnceMemo struct {
	ok      bool
	in, out [][]herdr.Conversation
	answers []bool
	moved   map[hdsOnceRow]hdsOnceRow
	// gone is when a computer that had answered was first seen not to, 0
	// while it does.
	gone map[string]int64
}

// of is lists, one for each of hss, without the rows listed elsewhere among
// them: to read and never change. again is when to ask anew, 0 for never.
func (m *hdsOnceMemo) of(hss []hdsSel, lists [][]herdr.Conversation, now int64) (out [][]herdr.Conversation, again time.Duration) {
	if m.gone == nil {
		m.gone = map[string]int64{}
	}
	answers := make([]bool, len(hss))
	for i := range hss {
		st, id := &hss[i].State, hss[i].Host.ID
		if st.Available == herdr.AvailYes && st.Connected && st.Live && st.HerdrOnline {
			answers[i], m.gone[id] = true, 0
			continue
		}
		since, had := m.gone[id]
		if !had {
			continue
		}
		if since == 0 {
			since = now
			m.gone[id] = now
		}
		if left := hdsOnceGrace - time.Duration(now-since)*time.Millisecond; left > 0 {
			answers[i] = true
			if again == 0 || left < again {
				again = left
			}
		}
	}
	if m.ok && slices.Equal(m.answers, answers) && slices.EqualFunc(m.in, lists, sameList[herdr.Conversation]) {
		return m.out, again
	}
	m.ok, m.in, m.answers = true, slices.Clone(lists), answers
	m.out, m.moved = hdsListOnce(lists, answers)
	return m.out, again
}

// at is where the row is listed: itself, or the row that stands for it.
func (m *hdsOnceMemo) at(r hdsOnceRow) hdsOnceRow {
	for range 3 { // a copy of a row that is itself under a chat elsewhere
		to, ok := m.moved[r]
		if !ok {
			break
		}
		r = to
	}
	return r
}

// hdsListOnce is lists without the rows that another list has; moved is
// each of those with the one that stands for it. answers: the computers
// whose own rows count.
func hdsListOnce(lists [][]herdr.Conversation, answers []bool) (out [][]herdr.Conversation, moved map[hdsOnceRow]hdsOnceRow) {
	own := map[herdr.MeshKey]hdsOnceRow{}
	copies := false
	for i, list := range lists {
		for j := range list {
			k, mine, ok := list[j].Pane.MeshKey()
			if ok && mine && answers[i] {
				own[k] = hdsOnceRow{i, list[j].RowID()}
			}
			copies = copies || ok && !mine
		}
	}
	if !copies || len(own) == 0 {
		return lists, nil
	}
	moved = map[hdsOnceRow]hdsOnceRow{}
	for i, list := range lists {
		owner := func(cv *herdr.Conversation) (hdsOnceRow, bool) {
			k, mine, ok := cv.Pane.MeshKey()
			if !ok || mine {
				return hdsOnceRow{}, false
			}
			o, ok := own[k]
			return o, ok && o.host != i
		}
		away := map[string]bool{} // tabs led by another computer's agent
		for j := range list {
			if _, ok := owner(&list[j]); ok && hdsIsLead(list[j]) {
				away[list[j].Tab.ID] = true
			}
		}
		home := hdsHomes(list)
		for j := range list {
			o, ok := owner(&list[j])
			if !ok {
				continue
			}
			here := hdsOnceRow{i, list[j].RowID()}
			if top := home(list[j]); answers[i] && top != list[j].Tab.ID && !away[top] {
				moved[o] = here
			} else {
				moved[here] = o
			}
		}
	}
	out = slices.Clone(lists)
	for i, list := range lists {
		gone := func(cv herdr.Conversation) bool {
			_, ok := moved[hdsOnceRow{i, cv.RowID()}]
			return ok
		}
		if slices.ContainsFunc(list, gone) {
			out[i] = slices.DeleteFunc(slices.Clone(list), gone)
		}
	}
	return out, moved
}
