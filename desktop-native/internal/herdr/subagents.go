package herdr

// The subagents at work as a tree. The chat's transcript holds only the ones
// the agent itself started; those started by a subagent come beside it
// ("subagents", from a host new enough to read them), each with the one it
// hangs under (postmortem/906).

import (
	"slices"
	"time"
)

// SubagentDepth is how many steps in a subagent is shown at most: one
// further down stands beside the one that started it.
const SubagentDepth = 3

// NestedSubagent is a row of the host's "subagents": the call that started
// it, as a chat item, and where it hangs. A subagent that has finished but
// whose own are still at work is in it too, done, with when it stopped.
type NestedSubagent struct {
	ChatItem
	Parent string // the tool call id of the one that started it, "" for the agent's own
	Ended  time.Time
}

// SubagentRow is a row of the list over the composer.
type SubagentRow struct {
	ChatItem
	Ended time.Time // when it stopped, waiting on its own; zero while at work
	Depth int       // steps in, up to SubagentDepth
	Last  bool      // the last under it
	Past  uint8     // bit d: the line of step d runs on past this row
}

// Waiting reports whether it has finished, its own subagents still at work.
func (r *SubagentRow) Waiting() bool { return r.Tool != nil && r.Tool.Done }

// Elapsed is how long it has been at it, or was.
func (r *SubagentRow) Elapsed(now time.Time) time.Duration {
	if r.Waiting() && r.Ended.After(r.Time) {
		return r.Ended.Sub(r.Time)
	}
	return now.Sub(r.Time)
}

// ParseSubagents reads the host's "subagents"; nil from an older host.
func ParseSubagents(v any) []NestedSubagent {
	list, _ := v.([]any)
	var out []NestedSubagent
	for _, x := range list {
		it, ok := ParseChatItem(x)
		if !ok || it.Tool == nil {
			continue
		}
		j := x.(map[string]any)
		n := NestedSubagent{ChatItem: it}
		n.Parent, _ = chatJstr(j["parent"])
		if ts, _ := chatJstr(j["ended"]); ts != "" {
			n.Ended, _ = time.Parse(time.RFC3339Nano, ts)
		}
		out = append(out, n)
	}
	return out
}

// SubagentRows puts the chat's own running subagents and the host's tree
// together: each followed by those it started, in the order they started.
func SubagentRows(own []ChatItem, nested []NestedSubagent) []SubagentRow {
	if len(own) == 0 && len(nested) == 0 {
		return nil
	}
	at := make(map[string]int, len(nested))
	for i := range nested {
		at[nested[i].Tool.ID] = i
	}
	seen := make(map[string]bool, len(own)+len(nested))
	var tops []SubagentRow
	for _, it := range own {
		if seen[it.Tool.ID] {
			continue
		}
		seen[it.Tool.ID] = true
		r := SubagentRow{ChatItem: it}
		if i, ok := at[it.Tool.ID]; ok && nested[i].Tool.Done {
			r.Tool, r.Ended = nested[i].Tool, nested[i].Ended
		}
		tops = append(tops, r)
	}
	// The host gives one that started others before them: what hangs on
	// none seen yet stands at the top, among the chat's own by its start.
	kids := map[string][]SubagentRow{}
	for i := range nested {
		n := &nested[i]
		id := n.Tool.ID
		if seen[id] {
			continue
		}
		under := seen[n.Parent]
		seen[id] = true
		r := SubagentRow{ChatItem: n.ChatItem, Ended: n.Ended}
		if under {
			kids[n.Parent] = append(kids[n.Parent], r)
			continue
		}
		to := slices.IndexFunc(tops, func(t SubagentRow) bool { return t.Time.After(r.Time) })
		if to < 0 {
			to = len(tops)
		}
		tops = slices.Insert(tops, to, r)
	}
	rows := make([]SubagentRow, 0, len(seen))
	var walk func(list []SubagentRow, depth int)
	walk = func(list []SubagentRow, depth int) {
		for _, r := range list {
			r.Depth = min(depth, SubagentDepth)
			rows = append(rows, r)
			walk(kids[r.Tool.ID], depth+1)
		}
	}
	walk(tops, 0)
	later := uint8(0) // the steps with a row further down
	for i := len(rows) - 1; i >= 0; i-- {
		r := &rows[i]
		own := uint8(1) << r.Depth
		r.Last = later&own == 0
		r.Past = later & (own - 1) &^ 1 // the topmost hang on nothing
		later = later&(own-1) | own
	}
	return rows
}
