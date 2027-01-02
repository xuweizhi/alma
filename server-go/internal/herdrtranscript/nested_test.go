package herdrtranscript

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// nestRig is a session's subagents folder and a clock.
type nestRig struct {
	t       *testing.T
	session string
	dir     string
	now     time.Time
	n       *NestedReader
}

func newNestRig(t *testing.T) *nestRig {
	t.Helper()
	root, _ := filepath.EvalSymlinks(t.TempDir())
	g := &nestRig{t: t, session: filepath.Join(root, "s.jsonl"), dir: filepath.Join(root, "s", "subagents"),
		now: time.Date(2027, 1, 2, 9, 0, 0, 0, time.UTC), n: NewNestedReader()}
	if err := os.MkdirAll(g.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return g
}

// meta writes agent id's meta file; extra is more of its fields.
func (g *nestRig) meta(id, parent, extra string) {
	g.t.Helper()
	m := fmt.Sprintf(`{"toolUseId":"toolu_%s","agentType":"general-purpose","description":"job %s"`, id, id)
	if parent != "" {
		m += fmt.Sprintf(`,"parentAgentId":%q,"spawnDepth":2`, parent)
	}
	writeFile(g.t, filepath.Join(g.dir, "agent-"+id+".meta.json"), m+extra+"}")
}

// wrote has agent id's transcript start at started, last written at at.
func (g *nestRig) wrote(id string, started, at time.Time) {
	g.t.Helper()
	f := filepath.Join(g.dir, "agent-"+id+".jsonl")
	writeFile(g.t, f, `{"type":"queue"}`+"\n"+`{"type":"user","timestamp":"`+started.Format("2006-01-02T15:04:05.000Z")+`"}`+"\n")
	if err := os.Chtimes(f, at, at); err != nil {
		g.t.Fatal(err)
	}
}

// tree looks after d and is the rows as "depth id[*]@start", * for waiting.
func (g *nestRig) tree(d time.Duration) string {
	g.t.Helper()
	g.now = g.now.Add(d)
	rows, ok := g.n.Rows(g.session, g.now, 10*time.Second)
	if !ok {
		g.t.Fatal("not known")
	}
	depth := map[string]int{"": -1}
	var out []string
	for _, r := range rows {
		if _, ok := depth[r.Parent]; !ok {
			g.t.Fatalf("%s came before its parent %s", r.ID, r.Parent)
		}
		depth[r.ID] = depth[r.Parent] + 1
		s := strings.Repeat(">", depth[r.ID]) + strings.TrimPrefix(r.ID, "toolu_")
		if r.Waiting {
			s += "*"
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

func (g *nestRig) want(d time.Duration, want string) {
	g.t.Helper()
	if got := g.tree(d); got != want {
		g.t.Fatalf("tree %q, want %q", got, want)
	}
}

const nestStep = 3 * time.Second

func TestNestedSubagents(t *testing.T) {
	g := newNestRig(t)
	t0 := g.now
	// One the chat started itself is no tree: the chat has it already.
	g.meta("p", "", "")
	g.wrote("p", t0, t0)
	g.want(0, "")
	if g.n.Had(g.session) {
		t.Fatal("had some")
	}
	// It starts two; the later one's file comes first by name.
	g.meta("z", "p", "")
	g.wrote("z", t0.Add(time.Second), t0)
	g.meta("a", "p", "")
	g.wrote("a", t0.Add(2*time.Second), t0)
	g.want(nestStep, "p >z >a")
	// It stops to wait for them: still there, waiting.
	g.meta("p", "", `,"finished":true`)
	g.want(nestStep, "p* >z >a")
	if !g.n.Had(g.session) {
		t.Fatal("had none")
	}
	// One of them starts its own, and waits too.
	g.meta("k", "a", "")
	g.wrote("k", t0.Add(5*time.Second), t0)
	g.meta("a", "p", `,"finished":true`)
	g.want(nestStep, "p* >z >a* >>k")
	// One ends: gone, as the chat's own list drops a finished one.
	g.meta("z", "p", `,"finished":true`)
	g.want(nestStep, "p* >a* >>k")
	// The top one is awake again.
	g.meta("p", "", `,"finished":false`)
	g.want(nestStep, "p >a* >>k")
	g.meta("k", "a", `,"finished":true`)
	g.want(nestStep, "")
}

// One whose process died says nothing more: it is over after SubagentStale,
// and comes back should it write again.
func TestNestedSubagentsStale(t *testing.T) {
	g := newNestRig(t)
	t0 := g.now
	g.meta("p", "", `,"finished":true`)
	g.wrote("p", t0, t0)
	g.meta("a", "p", "")
	g.wrote("a", t0, t0)
	g.want(0, "p* >a")
	g.want(SubagentStale+time.Minute, "")
	g.wrote("a", t0, g.now)
	g.want(nestedColdEvery+time.Second, "p* >a")
	// A parent that never said it ended, silent for as long: it waits.
	g.meta("p", "", "")
	g.want(nestStep, "p* >a")
}

func TestNestedSubagentsOddFiles(t *testing.T) {
	g := newNestRig(t)
	t0 := g.now
	// Its parent's files are gone: it stands at the top.
	g.meta("a", "gone", "")
	g.wrote("a", t0, t0)
	// No transcript yet: not at work yet.
	g.meta("b", "a", "")
	// Half a meta file, one with no call, one naming a path as its parent.
	writeFile(t, filepath.Join(g.dir, "agent-c.meta.json"), `{"toolUseId":"toolu_c","parentAg`)
	g.wrote("c", t0, t0)
	writeFile(t, filepath.Join(g.dir, "agent-d.meta.json"), `{"parentAgentId":"a"}`)
	g.wrote("d", t0, t0)
	writeFile(t, filepath.Join(g.dir, "agent-e.meta.json"), `{"toolUseId":"toolu_e","parentAgentId":"../../x"}`)
	g.wrote("e", t0, t0)
	// Two that name each other.
	g.meta("x", "y", "")
	g.wrote("x", t0, t0)
	g.meta("y", "x", "")
	g.wrote("y", t0, t0)
	g.want(0, "a")
	// The half one is whole at the next look, though its name stood there.
	g.meta("c", "a", "")
	g.want(nestStep, "a >c")
}

func TestNestedSubagentsCached(t *testing.T) {
	g := newNestRig(t)
	t0 := g.now
	g.meta("p", "", "")
	g.wrote("p", t0, t0)
	g.meta("a", "p", "")
	g.wrote("a", t0, t0)
	g.want(0, "p >a")
	// Every reader within nestedEvery shares one look.
	g.meta("a", "p", `,"finished":true`)
	g.want(nestedEvery-time.Millisecond, "p >a")
	g.want(time.Millisecond, "")
	// A chat opened again after a while: the old look is not told.
	g.meta("a", "p", "")
	g.want(nestStep, "p >a")
	g.meta("a", "p", `,"finished":true`)
	g.now = g.now.Add(nestedGood)
	if rows, ok := g.n.Rows(g.session, g.now, 0); ok && len(rows) > 0 {
		t.Fatalf("an old look was told: %v", rows)
	}
	// No folder at all.
	rows, ok := g.n.Rows(filepath.Join(t.TempDir(), "x.jsonl"), g.now, time.Second)
	if !ok || rows != nil {
		t.Fatalf("no folder: %v %v", rows, ok)
	}
	for i := range nestedSessions + 5 {
		g.n.Rows(filepath.Join(g.dir, fmt.Sprint(i)+".jsonl"), g.now.Add(time.Duration(i)*time.Second), time.Second)
	}
	if len(g.n.dirs) > nestedSessions {
		t.Fatalf("%d sessions kept", len(g.n.dirs))
	}
}

// A fork's file opens with the history it was forked from: it started at the
// call that launched it.
func TestNestedSubagentForkStart(t *testing.T) {
	g := newNestRig(t)
	t0 := g.now
	g.meta("p", "", `,"finished":true`)
	g.wrote("p", t0.Add(-time.Minute), t0)
	g.meta("f", "p", `,"isFork":true`)
	f := filepath.Join(g.dir, "agent-f.jsonl")
	old := `{"type":"user","timestamp":"2027-01-01T00:00:00.000Z","message":{"content":"old"}}` + "\n"
	writeFile(t, f, strings.Repeat(old, 200))
	start := func() string {
		t.Helper()
		g.want(nestStep, "p* >f")
		rows, _ := g.n.Rows(g.session, g.now, 0)
		return rows[1].Started
	}
	// Its own beginning isn't written yet: no time rather than the history's.
	if got := start(); got != "" {
		t.Fatalf("started %q before its launch was written", got)
	}
	writeFile(t, f, strings.Repeat(old, 200)+`{"type":"assistant","timestamp":"2027-01-02T08:59:30.000Z","message":{"content":[{"type":"tool_use","id":"toolu_f"}]}}`+"\n")
	if got := start(); got != "2027-01-02T08:59:30.000Z" {
		t.Fatalf("started %q", got)
	}
}

func TestNestedJS(t *testing.T) {
	got := jsonx.MarshalString(NestedJS([]NestedSubagent{
		{ID: "toolu_p", AgentType: "Explore", Description: "look", Started: "2027-01-02T09:00:00.000Z", Waiting: true, Ended: time.Date(2027, 1, 2, 9, 0, 5, 250e6, time.UTC)},
		{ID: "toolu_a", Parent: "toolu_p", AgentType: undef, Description: undef},
	}))
	want := `[{"id":"toolu_p","kind":"tool","time":"2027-01-02T09:00:00.000Z","tool":{"id":"toolu_p","name":"Agent","input":{"subagent_type":"Explore","description":"look"},"done":true},"ended":"2027-01-02T09:00:05.250Z"},` +
		`{"id":"toolu_a","kind":"tool","tool":{"id":"toolu_a","name":"Agent","input":{},"done":false},"parent":"toolu_p"}]`
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}
