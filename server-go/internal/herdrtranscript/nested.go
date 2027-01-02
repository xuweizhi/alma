package herdrtranscript

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// A subagent can start subagents of its own. Claude Code writes their files
// beside their parent's, each naming it (`parentAgentId`), and the session's
// own transcript never mentions them: read from it alone, they are at work
// unseen, and the whole list goes the moment the one that started them stops
// to wait, for Claude Code marks that one finished until they report.

// NestedSubagent is one row of the tree of subagents at work: a subagent
// started by another one, or one those hang from.
type NestedSubagent struct {
	// ID is the tool call that started it, as the chat knows it; Parent the
	// one that started its parent, "" at the top of the tree.
	ID, Parent string
	// AgentType and Description are `meta.x || undefined`, as in Subagent.
	AgentType, Description any
	// Started is when it was launched, "" when its file doesn't say.
	Started string
	// Waiting: it stopped and waits for the ones it started, since Ended.
	Waiting bool
	Ended   time.Time
}

const (
	// nestedEvery is how old a look at a session's subagents may be before
	// the next one; every reader of the session shares it.
	nestedEvery = 2 * time.Second
	// nestedGood is how old a look may be and still be told: a chat opened
	// again after a while away is not shown the subagents of back then.
	nestedGood = 10 * time.Second
	// nestedColdEvery is how often a file that sat unchanged past
	// SubagentStale is looked at again: a long session keeps thousands.
	nestedColdEvery = time.Minute
	// nestedRacy is how long after its last change a folder's time may still
	// stand for one more change.
	nestedRacy = time.Second
	// nestedDepth bounds the walk from a subagent to the top.
	nestedDepth = 16
	// nestedSessions is how many sessions' looks are kept.
	nestedSessions = 32
)

// NestedReader finds the nested subagents at work, keeping what it read.
type NestedReader struct {
	mu   sync.Mutex
	dirs map[string]*nestedDir
}

// NewNestedReader makes one.
func NewNestedReader() *NestedReader { return &NestedReader{dirs: map[string]*nestedDir{}} }

// nestedDir is one session's subagents folder. look is held by the one look
// under way; the rest is under the reader's mu.
type nestedDir struct {
	asked time.Time // the last time anyone wanted it
	done  chan struct{}
	at    time.Time
	rows  []NestedSubagent
	had   bool // it had some, at one look or another

	// The look's own: only the goroutine that looks touches these.
	mod    time.Time
	agents map[string]*nestedAgent // by the file's name, "agent-<id>"
}

// nestedAgent is what one agent-<id>.meta.json says.
type nestedAgent struct {
	metaMod  time.Time
	metaSize int64
	ok       bool

	id, parent        string // tool call id; the parent's agent id
	kind, description any
	fork, finished    bool

	wrote   time.Time // the transcript's last write
	recheck time.Time // a cold one: not before this
	started string
	dated   bool
}

// Rows is the tree of sessionFile's subagents at work, parents before their
// children; nil when none of them was started by another. ok=false: not
// known yet. It never holds its caller up for longer than wait: a session
// with thousands of subagents takes a while the first time.
func (n *NestedReader) Rows(sessionFile string, now time.Time, wait time.Duration) (rows []NestedSubagent, ok bool) {
	dir := subagentsDir(sessionFile)
	n.mu.Lock()
	d := n.dirs[dir]
	if d == nil {
		n.forgetLocked()
		d = &nestedDir{}
		n.dirs[dir] = d
	}
	d.asked = now
	if d.done == nil && (d.at.IsZero() || now.Sub(d.at) >= nestedEvery || now.Before(d.at)) {
		done := make(chan struct{})
		d.done = done
		go func() {
			defer close(done)
			rows := d.look(dir, now)
			n.mu.Lock()
			d.rows, d.at, d.done, d.had = rows, now, nil, d.had || len(rows) > 0
			n.mu.Unlock()
		}()
	}
	done := d.done
	n.mu.Unlock()
	if done != nil && wait > 0 {
		t := time.NewTimer(wait)
		select {
		case <-done:
		case <-t.C:
		}
		t.Stop()
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if d.at.IsZero() || now.Sub(d.at) >= nestedGood {
		return nil, false
	}
	return d.rows, true
}

// Had is whether sessionFile had nested subagents at some look: a client may
// still hold them, and has to be told of none.
func (n *NestedReader) Had(sessionFile string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	d := n.dirs[subagentsDir(sessionFile)]
	return d != nil && d.had
}

// SubagentsTime is when sessionFile's folder of subagents last got one more,
// ok=false when it has none.
func SubagentsTime(sessionFile string) (at time.Time, ok bool) {
	st, err := os.Stat(subagentsDir(sessionFile))
	if err != nil {
		return time.Time{}, false
	}
	return st.ModTime(), true
}

// forgetLocked makes room for one more session.
func (n *NestedReader) forgetLocked() {
	for len(n.dirs) >= nestedSessions {
		oldest := ""
		for k, d := range n.dirs {
			if oldest == "" || d.asked.Before(n.dirs[oldest].asked) {
				oldest = k
			}
		}
		delete(n.dirs, oldest)
	}
}

// look reads what changed in dir since the last look and returns the tree.
func (d *nestedDir) look(dir string, now time.Time) (rows []NestedSubagent) {
	// A line that cannot be read as Node would (guard): no tree, this time.
	defer func() {
		if recover() != nil {
			rows = nil
		}
	}()
	st, err := os.Stat(dir)
	if err != nil {
		d.agents, d.mod = nil, time.Time{}
		return nil
	}
	if d.agents == nil || !st.ModTime().Equal(d.mod) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil
		}
		was := d.agents
		d.agents = make(map[string]*nestedAgent, len(entries)/2)
		for _, e := range entries {
			if name, ok := strings.CutSuffix(e.Name(), ".meta.json"); ok {
				a := was[name]
				if a == nil {
					a = &nestedAgent{}
				}
				d.agents[name] = a
			}
		}
		// A file added in the same tick of the disk's clock as this reading
		// leaves the folder's time as it is: one that just changed is read
		// again at the next look.
		if d.mod = st.ModTime(); time.Since(d.mod) < nestedRacy {
			d.mod = time.Time{}
		}
	}
	var working []string
	for name, a := range d.agents {
		if now.Before(a.recheck) {
			continue
		}
		st, err := os.Stat(filepath.Join(dir, name+".jsonl"))
		if err != nil {
			continue
		}
		a.wrote = st.ModTime()
		if now.Sub(a.wrote) > SubagentStale {
			a.recheck = now.Add(nestedColdEvery)
			continue
		}
		if a.read(dir, name); a.ok && !a.finished && a.parent != "" {
			working = append(working, name)
		}
	}
	if len(working) == 0 {
		return nil
	}
	// Each one at work, and those it hangs from.
	in := map[string]bool{}
	for _, name := range working {
		for range nestedDepth {
			a := d.agents[name]
			if a == nil || in[name] {
				break
			}
			if a.read(dir, name); !a.ok {
				break
			}
			in[name] = true
			if a.parent == "" {
				break
			}
			name = "agent-" + a.parent
		}
	}
	kids := map[string][]string{}
	for name := range in {
		a := d.agents[name]
		a.date(dir, name)
		up := "agent-" + a.parent
		if a.parent == "" || !in[up] {
			up = ""
		}
		kids[up] = append(kids[up], name)
	}
	for _, l := range kids {
		sort.Slice(l, func(i, j int) bool {
			a, b := d.agents[l[i]], d.agents[l[j]]
			if a.started != b.started {
				return a.started < b.started
			}
			return l[i] < l[j]
		})
	}
	var add func(up, parent string)
	add = func(up, parent string) {
		for _, name := range kids[up] {
			a := d.agents[name]
			row := NestedSubagent{ID: a.id, Parent: parent, AgentType: a.kind, Description: a.description, Started: a.started}
			// One that never marked itself finished but sat still too long
			// is over all the same.
			if a.finished || now.Sub(a.wrote) > SubagentStale {
				row.Waiting, row.Ended = true, a.wrote
			}
			rows = append(rows, row)
			add(name, a.id)
		}
	}
	add("", "")
	return rows
}

// read takes the meta file again when it changed.
func (a *nestedAgent) read(dir, name string) {
	file := filepath.Join(dir, name+".meta.json")
	st, err := os.Stat(file)
	if err != nil {
		a.ok = false
		return
	}
	if a.ok && st.ModTime().Equal(a.metaMod) && st.Size() == a.metaSize {
		return
	}
	m, ok := readMeta(file)
	if !ok {
		// Caught half written: what it said before stands until the next look.
		return
	}
	id, _ := get(m, "toolUseId").(string)
	if !reToolUse.MatchString(id) {
		a.ok = false
		return
	}
	a.metaMod, a.metaSize, a.ok = st.ModTime(), st.Size(), true
	a.id = id
	a.parent, _ = get(m, "parentAgentId").(string)
	if strings.ContainsAny(a.parent, `/\`) {
		a.parent = ""
	}
	a.kind, a.description = orFalsy(get(m, "agentType")), orFalsy(get(m, "description"))
	a.fork, a.finished = get(m, "isFork") == true, get(m, "finished") == true
	if a.wrote.IsZero() {
		if st, err := os.Stat(filepath.Join(dir, name+".jsonl")); err == nil {
			a.wrote = st.ModTime()
		}
	}
}

// date finds when it was launched, once.
func (a *nestedAgent) date(dir, name string) {
	if a.dated {
		return
	}
	a.started, a.dated = launchedAt(filepath.Join(dir, name+".jsonl"), a.id, a.fork)
}

// launchedAt is the time a subagent's transcript starts. A fork's opens with
// the history it was forked from, minutes or hours older: its own begins at
// the call that launched it, the first line that names it. known=false: the
// file has no such line yet.
func launchedAt(file, toolID string, fork bool) (at string, known bool) {
	f, err := os.Open(file)
	if err != nil {
		return "", false
	}
	defer f.Close()
	// How much of a file is read for it, and how many lines of one that is
	// no fork: its first says it.
	const most, lines = 256 << 20, 50
	r := bufio.NewReaderSize(io.LimitReader(f, most), 256<<10)
	id := []byte(toolID)
	for n := 0; fork || n < lines; n++ {
		line, err := r.ReadBytes('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", false
		}
		if (!fork || bytes.Contains(line, id)) && bytes.Contains(line, []byte(`"timestamp"`)) {
			if v, ok := parseJSON(line); ok {
				if s, _ := get(v, "timestamp").(string); s != "" {
					if _, err := time.Parse(time.RFC3339Nano, s); err == nil {
						return s, true
					}
				}
			}
		}
		if err != nil {
			return "", false
		}
	}
	return "", true
}

// NestedJS is the rows for a client: each in the shape of the tool call that
// started it, with its `parent` and, once it waits, `ended`.
func NestedJS(rows []NestedSubagent) []any {
	out := make([]any, 0, len(rows))
	for _, r := range rows {
		input := obj()
		if _, u := r.AgentType.(undefT); !u {
			input.Set("subagent_type", r.AgentType)
		}
		if _, u := r.Description.(undefT); !u {
			input.Set("description", r.Description)
		}
		o := obj("id", r.ID, "kind", "tool")
		if r.Started != "" {
			o.Set("time", r.Started)
		}
		o.Set("tool", obj("id", r.ID, "name", "Agent", "input", input, "done", r.Waiting))
		if r.Parent != "" {
			o.Set("parent", r.Parent)
		}
		if r.Waiting {
			o.Set("ended", r.Ended.UTC().Format("2006-01-02T15:04:05.000Z"))
		}
		out = append(out, o)
	}
	return out
}
