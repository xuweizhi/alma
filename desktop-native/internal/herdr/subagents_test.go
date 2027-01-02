package herdr

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func subagentsOf(t *testing.T, js string) []NestedSubagent {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(js), &v); err != nil {
		t.Fatal(err)
	}
	return ParseSubagents(v)
}

func nestedJS(id, parent string, sec int, ended string) string {
	s := fmt.Sprintf(`{"id":%q,"kind":"tool","time":"2027-01-02T10:00:%02d.000Z","tool":{"id":%q,"name":"Agent","input":{"description":"do %s","subagent_type":"Explore"},"done":%v}`,
		id, sec, id, id, ended != "")
	if parent != "" {
		s += fmt.Sprintf(`,"parent":%q`, parent)
	}
	if ended != "" {
		s += fmt.Sprintf(`,"ended":%q`, ended)
	}
	return s + "}"
}

func ownSubagent(id string, sec int) ChatItem {
	return ChatItem{ID: "item-" + id, Kind: KindTool, Time: time.Date(2027, 1, 2, 10, 0, sec, 0, time.UTC),
		Tool: &ToolCall{ID: id, Name: "Agent", Input: map[string]any{"description": "own " + id}}}
}

// subagentTree draws rows as the list does: │ for a line on its way past,
// ├ and ╰ for the row's own, ~ after one that waits.
func subagentTree(rows []SubagentRow) string {
	var b strings.Builder
	for i := range rows {
		r := &rows[i]
		for d := 1; d < r.Depth; d++ {
			if r.Past&(1<<d) != 0 {
				b.WriteString("│")
			} else {
				b.WriteString(" ")
			}
		}
		if r.Depth > 0 {
			b.WriteString(map[bool]string{true: "╰", false: "├"}[r.Last])
		}
		b.WriteString(r.Tool.ID)
		if r.Waiting() {
			b.WriteString("~")
		}
		b.WriteString("\n")
	}
	return b.String()
}

func TestSubagentRows(t *testing.T) {
	const ended = "2027-01-02T10:00:50.000Z"
	for _, c := range []struct {
		name   string
		own    []ChatItem
		nested string
		want   string
	}{
		{"none", nil, `[]`, ""},
		{"an older host", []ChatItem{ownSubagent("a", 1), ownSubagent("b", 2)}, `null`, "a\nb\n"},
		// The picture: a subagent done, its two at work, another beside it.
		{"one waits on its own", []ChatItem{ownSubagent("b", 9)},
			"[" + nestedJS("a", "", 1, ended) + "," + nestedJS("a1", "a", 3, "") + "," + nestedJS("a2", "a", 4, "") + "]",
			"a~\n├a1\n╰a2\nb\n"},
		{"one at work with its own", []ChatItem{ownSubagent("a", 1), ownSubagent("b", 9)},
			"[" + nestedJS("a", "", 1, "") + "," + nestedJS("a1", "a", 3, "") + "]",
			"a\n╰a1\nb\n"},
		{"the chat doesn't know it is done yet", []ChatItem{ownSubagent("a", 1)},
			"[" + nestedJS("a", "", 1, ended) + "," + nestedJS("a1", "a", 3, "") + "]",
			"a~\n╰a1\n"},
		{"steps past one another", nil,
			"[" + nestedJS("a", "", 1, ended) + "," + nestedJS("b", "a", 2, "") + "," + nestedJS("c", "b", 3, "") + "," +
				nestedJS("d", "b", 4, "") + "," + nestedJS("e", "a", 5, "") + "]",
			"a~\n├b\n│├c\n│╰d\n╰e\n"},
		{"no deeper than three steps", nil,
			"[" + nestedJS("a", "", 1, "") + "," + nestedJS("b", "a", 2, "") + "," + nestedJS("c", "b", 3, "") + "," +
				nestedJS("d", "c", 4, "") + "," + nestedJS("e", "d", 5, "") + "]",
			"a\n╰b\n ╰c\n  ├d\n  ╰e\n"},
		{"one that hangs on none in sight", []ChatItem{ownSubagent("a", 1), ownSubagent("b", 9)},
			"[" + nestedJS("x", "gone", 4, "") + "]", "a\nx\nb\n"},
		{"two that say they hang on each other", nil,
			"[" + nestedJS("x", "y", 1, "") + "," + nestedJS("y", "x", 2, "") + "]", "x\n╰y\n"},
		{"the same call twice", []ChatItem{ownSubagent("a", 1), ownSubagent("a", 1)}, `null`, "a\n"},
	} {
		rows := SubagentRows(c.own, subagentsOf(t, c.nested))
		if got := subagentTree(rows); got != c.want {
			t.Errorf("%s:\n%swant\n%s", c.name, got, c.want)
		}
	}
	// The clock of one that waits stopped when it did.
	rows := SubagentRows([]ChatItem{ownSubagent("a", 1)}, subagentsOf(t, "["+nestedJS("a", "", 1, ended)+","+nestedJS("a1", "a", 3, "")+"]"))
	now := time.Date(2027, 1, 2, 10, 5, 3, 0, time.UTC)
	if d := rows[0].Elapsed(now); d != 49*time.Second {
		t.Errorf("the one that waits: %v, want 49s", d)
	}
	if d := rows[1].Elapsed(now); d != 5*time.Minute {
		t.Errorf("the one at work: %v, want 5m", d)
	}
	if got := rows[0].Tool.Input["description"]; got != "do a" {
		t.Errorf("waits as %v", got)
	}
	for _, js := range []string{`null`, `{}`, `[1,{"id":"a"},{"id":"a","kind":"user","text":"x"}]`} {
		if got := subagentsOf(t, js); len(got) != 0 {
			t.Errorf("%s: %d rows", js, len(got))
		}
	}
}

// TestChatStoreSubagents: the rows come with the chat's page and change as
// its stream says; a page without them (an older host, or none left) clears
// them.
func TestChatStoreSubagents(t *testing.T) {
	feed := make(chan string, 4)
	page := "[" + nestedJS("a", "", 1, "") + "," + nestedJS("a1", "a", 3, "") + "]"
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ws/herdr/chat" {
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer conn.CloseNow()
			for {
				select {
				case m := <-feed:
					_ = conn.Write(r.Context(), websocket.MessageText, []byte(m))
				case <-r.Context().Done():
					return
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		subs := ""
		if page != "" {
			subs = `,"subagents":` + page
		}
		fmt.Fprint(w, `{"session_id":"s1","page":{"start":50,"end":100,"items":[{"id":"m1","kind":"assistant","text":"working"}]}`+subs+`}`)
	}))
	defer srv.Close()
	s := NewChatStore(NewChatBackend("local", srv.URL), "p1")
	tree := func() string { return subagentTree(SubagentRows(nil, s.State().Subagents)) }
	s.loadLatest(context.Background())
	if got := tree(); got != "a\n╰a1\n" {
		t.Fatalf("the page's:\n%s", got)
	}
	changed := make(chan struct{}, 64)
	s.OnChange = func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.follow(ctx)
	until := func(want string) {
		t.Helper()
		for deadline := time.After(5 * time.Second); tree() != want; {
			select {
			case <-changed:
			case <-deadline:
				t.Fatalf("the stream's:\n%swant\n%s", tree(), want)
			}
		}
	}
	feed <- `{"type":"subagents","subagents":[` + nestedJS("a", "", 1, "2027-01-02T10:00:50.000Z") + "," + nestedJS("a1", "a", 3, "") + "," + nestedJS("a2", "a", 4, "") + "]}"
	until("a~\n├a1\n╰a2\n")
	feed <- `{"type":"subagents","subagents":[]}`
	until("")
	feed <- `{"type":"subagents","subagents":` + page + `}`
	until("a\n╰a1\n")
	mu.Lock()
	page = ""
	mu.Unlock()
	s.loadLatest(context.Background())
	if got := tree(); got != "" {
		t.Errorf("a page without them leaves:\n%s", got)
	}
}
