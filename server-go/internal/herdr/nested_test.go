package herdr

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// nestedFiles writes a parent subagent (its meta's extra) and the child it
// started into session's folder; the files move at at.
func nestedFiles(t *testing.T, session string, at time.Time, parent, child string) {
	t.Helper()
	dir := filepath.Join(strings.TrimSuffix(session, ".jsonl"), "subagents")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, a := range []struct{ id, meta string }{
		{"p1", `{"toolUseId":"tu1","description":"Work"` + parent + `}`},
		{"c1", `{"toolUseId":"tu2","description":"Part","parentAgentId":"p1"` + child + `}`},
	} {
		line := fmt.Sprintf(`{"type":"user","timestamp":%q}`+"\n", at.UTC().Format("2006-01-02T15:04:05.000Z"))
		for name, body := range map[string]string{a.id + ".meta.json": a.meta, a.id + ".jsonl": line} {
			f := filepath.Join(dir, "agent-"+name)
			if err := os.WriteFile(f, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(f, at, at); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.Chtimes(dir, at, at); err != nil {
		t.Fatal(err)
	}
}

const nestedFinished = `,"finished":true`

// The chat's stream tells of the subagents its subagents started, and of none
// once they are through.
func TestChatStreamNestedSubagents(t *testing.T) {
	home := t.TempDir()
	conf := filepath.Join(home, ".claude")
	file := filepath.Join(conf, "projects", "-x", rtSession+".jsonl")
	writeRows(t, file, rewindClaudeRows[:4]...)
	g := newChatRig(t, home, []string{conf}, jobj(t, `{"panes":[{"pane_id":"w1:p1","tab_id":"w1:t1","workspace_id":"w1","agent":"claude","agent_status":"working","cwd":"/w","agent_session":{"agent":"claude","kind":"id","value":"`+rtSession+`"}}]}`))
	at := time.UnixMilli(int64(g.nowMs()))
	nestedFiles(t, file, at, nestedFinished, "")
	c := g.open("w1:p1", sizeOf(t, file))
	// next is the first `subagents` message within a few looks.
	next := func() string {
		t.Helper()
		for range 40 {
			if closed := c.Tick(); closed != nil {
				t.Fatalf("closed %+v", closed)
			}
			g.advance(streamPollMS)
			time.Sleep(5 * time.Millisecond)
			for _, m := range g.take() {
				if strings.HasPrefix(m, `{"type":"subagents"`) {
					return m
				}
			}
		}
		return ""
	}
	stamp := at.UTC().Format("2006-01-02T15:04:05.000Z")
	if got, want := next(), `{"type":"subagents","subagents":[`+
		`{"id":"tu1","kind":"tool","time":"`+stamp+`","tool":{"id":"tu1","name":"Agent","input":{"description":"Work"},"done":true},"ended":"`+stamp+`"},`+
		`{"id":"tu2","kind":"tool","time":"`+stamp+`","tool":{"id":"tu2","name":"Agent","input":{"description":"Part"},"done":false},"parent":"tu1"}]}`; got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	if got := next(); got != "" {
		t.Fatalf("said again: %s", got)
	}
	nestedFiles(t, file, at, nestedFinished, nestedFinished)
	if got := next(); got != `{"type":"subagents","subagents":[]}` {
		t.Fatalf("got %s", got)
	}
	// A client that comes now may still hold them: it is told of none.
	c.Stop()
	c = g.open("w1:p1", sizeOf(t, file))
	if got := next(); got != `{"type":"subagents","subagents":[]}` {
		t.Fatalf("the next one got %q", got)
	}
}

// A chat whose own subagent reported is not done while the ones that
// subagent started still work.
func TestPaneWorksWhileNestedSubagentsDo(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	clock := float64(now.UnixMilli())
	const sess = "aaaa1111-1111-4111-8111-111111111111"
	file := filepath.Join(home, ".claude", "projects", "-repo", sess+".jsonl")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	// Claude Code says a parent is finished the moment it stops to wait.
	ts := now.Add(-5 * time.Second).Format(time.RFC3339Nano)
	rows := []string{
		`{"type":"assistant","uuid":"a1","timestamp":"` + ts + `","message":{"role":"assistant","content":[{"type":"tool_use","id":"tu1","name":"Agent","input":{"description":"Work","prompt":"p","run_in_background":true}}]}}`,
		`{"type":"user","uuid":"u1","timestamp":"` + ts + `","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"tu1","content":"Async agent launched"}]},"toolUseResult":{"isAsync":true,"status":"async_launched","agentId":"p1"}}`,
		`{"type":"user","uuid":"u2","timestamp":"` + ts + `","message":{"role":"user","content":"<task-notification><task-id>p1</task-id><tool-use-id>tu1</tool-use-id><status>completed</status><summary>Agent \"Work\" finished</summary></task-notification>"}}`,
		`{"type":"assistant","uuid":"a2","timestamp":"` + ts + `","message":{"role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"Its parts are still going."}]}}`,
	}
	touch := func(ago time.Duration) {
		t.Helper()
		if err := os.WriteFile(file, []byte(strings.Join(rows, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(file, now.Add(-ago), now.Add(-ago)); err != nil {
			t.Fatal(err)
		}
	}
	touch(4 * time.Second)
	nestedFiles(t, file, now.Add(-4*time.Second), nestedFinished, "")
	var after []func()
	r := &PaneReaders{
		Home:       home,
		Getenv:     func(string) string { return "" },
		Now:        func() float64 { return clock },
		Redecorate: func() {},
		After:      func(_ float64, f func()) { after = append(after, f) },
	}
	pane := obj("pane_id", "hc:t1", "cwd", "/repo", "agent", "claude", "agent_status", "done")
	// runs asks until the state is want for good, and how often it took: a
	// look under way may still say what was before the files changed, and
	// arms a timer for the next.
	runs := func(want bool) (got bool, asks int) {
		t.Helper()
		for asks = 1; asks < 20; asks++ {
			got = r.SubagentsRunning("hc:t1", pane, sess)
			if got == want && (got || len(after) == 0) || len(after) == 0 {
				return got, asks
			}
			time.Sleep(20 * time.Millisecond)
			clock += 3_000
			for _, f := range after {
				f()
			}
			after = nil
		}
		t.Fatal("never settled")
		return
	}
	if got, _ := runs(true); !got {
		t.Fatal("done while a nested subagent works")
	}
	if len(after) == 0 {
		t.Fatal("nobody looks again while it works")
	}
	nestedFiles(t, file, now.Add(-4*time.Second), nestedFinished, nestedFinished)
	clock += 3_000
	for _, f := range after {
		f()
	}
	after = nil
	if got, _ := runs(false); got {
		t.Fatal("still working with every subagent finished")
	}
	// Nothing moved: not one more look at the folder.
	nestedFiles(t, file, now.Add(-4*time.Second), nestedFinished, "")
	clock += 60_000
	if got, asks := runs(false); got || asks != 1 {
		t.Fatalf("a folder that hadn't changed was read again: %v, %d", got, asks)
	}
	// The next turn launches more: known at once, never done in between.
	touch(-62 * time.Second)
	if got, asks := runs(true); !got || asks != 1 {
		t.Fatalf("said done first: %v after %d", got, asks)
	}
	if s := jsonx.MarshalString(pane.Val("agent_status")); s != `"done"` {
		t.Fatalf("the pane itself changed: %s", s)
	}
}

// A chat's page has them too, for the first picture.
func TestChatPageNestedSubagents(t *testing.T) {
	reg, file, _, _ := b83Setup(t)
	nestedFiles(t, file, time.Now(), nestedFinished, "")
	got := ""
	for range 40 {
		if got = b83Get(t, reg, "/api/herdr/chat?pane=p1"); strings.Contains(got, `"subagents":`) {
			break
		}
		time.Sleep(50 * time.Millisecond) // A slow disk: the look outlasted the page.
	}
	if !strings.Contains(got, `"subagents":[{"id":"tu1"`) || !strings.Contains(got, `"done":false},"parent":"tu1"}]}`) {
		t.Fatalf("no nested subagents: %s", got)
	}
}
