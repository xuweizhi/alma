package app

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// The tool row's /model and /compact shortcuts are there only for an agent
// whose "/" list has them, and not while it works or asks (Discord: -。-).
func TestHdcQuickCommandsGate(t *testing.T) {
	a := New()
	defer a.Close()
	ps := &hdcPaneSt{sel: &hdcSel{HostID: "local", Backend: herdr.NewChatBackend("local", "http://127.0.0.1:1")}}
	for _, tc := range []struct {
		agent, status  string
		model, compact bool
	}{
		{"claude", "idle", true, true},
		{"codex", "done", true, true},
		{"pi", "idle", true, true},
		{"claude", "working", false, false},
		{"claude", "blocked", false, false},
		{"", "idle", false, false},
	} {
		pane := herdr.ChatPane{ID: "p", Agent: tc.agent, AgentStatus: tc.status}
		ps.sel.Pane = pane
		m, c := a.hdcQuickCommands(ps, pane, herdr.BuiltinSlashCommands(herdr.SlashAgent(pane.Agent, pane.SessionAgent)), func(string) {})
		if (m != nil) != tc.model || (c != nil) != tc.compact {
			t.Errorf("%s/%s: model %v compact %v, want %v %v", tc.agent, tc.status, m != nil, c != nil, tc.model, tc.compact)
		}
	}
	ps.sel.Backend = nil
	if m, c := a.hdcQuickCommands(ps, herdr.ChatPane{Agent: "claude"}, herdr.BuiltinSlashCommands("claude"), nil); m != nil || c != nil {
		t.Error("no backend, yet a shortcut")
	}
}

// Two clicks on Compact context typed "/compact/compact" into the agent
// (GitHub: #1791): the second goes nowhere while the first is on its way.
func TestHdcQuickCommandOnceAtATime(t *testing.T) {
	var sent atomic.Int32
	hold := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if body, _ := io.ReadAll(r.Body); strings.Contains(string(body), "agent.prompt") {
			sent.Add(1)
			<-hold
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	a := New()
	defer a.Close()
	posted := make(chan func(), 8)
	a.post = func(fn func()) { posted <- fn }
	pane := herdr.ChatPane{ID: "p", Agent: "agy", AgentStatus: "idle"}
	ps := &hdcPaneSt{sel: &hdcSel{HostID: "local", Backend: herdr.NewChatBackend("local", srv.URL), Pane: pane}}
	done := make(chan string, 4)
	_, compact := a.hdcQuickCommands(ps, pane, herdr.BuiltinSlashCommands("agy"), func(cmd string) { done <- cmd })
	compact()
	compact()
	for i := 0; i < 200 && sent.Load() == 0; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	compact()
	close(hold)
	for len(done) == 0 {
		select {
		case fn := <-posted:
			fn()
		case <-time.After(10 * time.Second):
			t.Fatal("no answer")
		}
	}
	if n := sent.Load(); n != 1 || ps.quickSending {
		t.Fatalf("sent %d times, still sending %v", n, ps.quickSending)
	}
}
