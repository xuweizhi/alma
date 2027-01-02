package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestFrQsBases(t *testing.T) {
	for in, want := range map[string][]string{
		"https://api.example.com":                       {"https://api.example.com/v1", "https://api.example.com"},
		" https://api.example.com/ ":                    {"https://api.example.com/v1", "https://api.example.com"},
		"https://api.example.com/v1/":                   {"https://api.example.com/v1"},
		"https://api.example.com/v1/chat/completions":   {"https://api.example.com/v1"},
		"https://api.example.com/chat/completions?x=1":  {"https://api.example.com/v1", "https://api.example.com"},
		"https://open.bigmodel.cn/api/paas/v4":          {"https://open.bigmodel.cn/api/paas/v4"},
		"https://example.com/api/coding/paas":           {"https://example.com/api/coding/paas", "https://example.com/api/coding/paas/v1"},
		"https://api.example.com/anthropic/v1/messages": {"https://api.example.com/anthropic/v1"},
		"api.example.com":                               {"https://api.example.com/v1", "https://api.example.com"},
		"localhost:1234":                                {"http://localhost:1234/v1", "http://localhost:1234"},
		"192.168.1.9:8000/v1":                           {"http://192.168.1.9:8000/v1"},
		"":                                              nil,
		"https://":                                      nil,
	} {
		if got := frQsBases(in); !reflect.DeepEqual(got, want) {
			t.Errorf("frQsBases(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"https://api.example.com/v1": "example.com", "https://www.example.com": "example.com",
		"http://localhost:1234/v1": "localhost:1234", "https://api.dev/v1": "api.dev",
	} {
		if got := frQsHostName(in); got != want {
			t.Errorf("frQsHostName(%q) = %q, want %q", in, got, want)
		}
	}
}

// The default is the first: the latest version's plain model, not the one
// that sorts last ("gpt-5.2-pro" costs ten times as much).
func TestFrQsPickLeads(t *testing.T) {
	for _, tc := range []struct {
		name, provider string
		ids, want      []string
	}{
		{"openai", "openai",
			[]string{"gpt-4o", "gpt-5.2-pro-2025-12-11", "gpt-5-pro", "gpt-5.2-pro", "gpt-5.2-chat-latest", "gpt-5.1", "gpt-5.2-2025-12-11", "gpt-5.2", "gpt-5.2-codex", "gpt-4-0613", "gpt-3.5-turbo"},
			[]string{"gpt-5.2", "gpt-5.2-2025-12-11", "gpt-5.2-codex", "gpt-5.2-chat-latest", "gpt-5.2-pro", "gpt-5.2-pro-2025-12-11"}},
		{"anthropic", "anthropic",
			[]string{"claude-3-7-sonnet-20250219", "claude-opus-4-5-20251101", "claude-sonnet-4-20250514", "claude-sonnet-4-5-20250929", "claude-haiku-4-5-20251001"},
			[]string{"claude-sonnet-4-5-20250929", "claude-sonnet-4-20250514", "claude-3-7-sonnet-20250219", "claude-opus-4-5-20251101", "claude-haiku-4-5-20251001"}},
		{"gemini", "gemini",
			[]string{"gemini-2.5-flash", "gemini-2.5-pro", "gemini-3-flash-preview", "gemini-3-pro-preview", "gemini-3-pro-image-preview", "gemini-embedding-001"},
			[]string{"gemini-3-pro-preview", "gemini-3-flash-preview", "gemini-2.5-pro", "gemini-2.5-flash"}},
	} {
		if got := frQsPickModels(tc.provider, tc.ids); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
	// A service with everyone's models: the best of each maker's.
	got := frQsPickEach("", []string{
		"llama-3.3-70b", "gpt-4o", "gpt-5.2", "gpt-5.2-mini", "claude-opus-4-5-20251101", "claude-sonnet-4-5", "gemini-3-pro-preview",
		"deepseek-v3.2", "flux-1", "glm-4.7", "kimi-k2-thinking", "qwen3-max",
	})
	if want := []string{"gpt-5.2", "claude-sonnet-4-5", "gemini-3-pro-preview", "deepseek-v3.2", "glm-4.7", "kimi-k2-thinking"}; !reflect.DeepEqual(got, want) {
		t.Errorf("each: got %v, want %v", got, want)
	}
	if got, want := frQsPickEach("", []string{"house-model", "other"}), []string{"house-model", "other"}; !reflect.DeepEqual(got, want) {
		t.Errorf("no known line: got %v, want %v", got, want)
	}
}

// qsRelay is a server whose provider lists many models under /v1 only, and
// answers with good alone.
type qsRelay struct {
	mu     sync.Mutex
	provs  []map[string]any
	models []string
	good   string
	log    []string
}

func (s *qsRelay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	s.mu.Lock()
	defer s.mu.Unlock()
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	id, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/api/providers/"), "/")
	at := slices.IndexFunc(s.provs, func(p map[string]any) bool { return p["id"] == id })
	out := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	switch {
	case r.URL.Path == "/api/providers" && r.Method == http.MethodGet:
		out(append([]map[string]any{}, s.provs...))
	case r.URL.Path == "/api/providers" && r.Method == http.MethodPost:
		body["id"] = fmt.Sprintf("made%d", len(s.provs))
		s.provs = append(s.provs, body)
		s.log = append(s.log, fmt.Sprint("create ", body["type"], " ", body["baseURL"], " ", body["apiFormat"], " ", body["name"]))
		out(body)
	case at < 0:
		http.NotFound(w, r)
	case rest == "models/fetch":
		s.log = append(s.log, fmt.Sprint("fetch ", s.provs[at]["baseURL"]))
		if b, _ := s.provs[at]["baseURL"].(string); b != "" && !strings.HasSuffix(b, "/v1") || s.models == nil {
			out(map[string]any{"data": []any{}, "models": []any{}, "warning": "Could not list models from the provider (HTTP 500: out of order). Showing previously stored models — test."})
			return
		}
		ms := []map[string]any{}
		for _, m := range s.models {
			ms = append(ms, map[string]any{"id": m, "name": m})
		}
		out(map[string]any{"data": s.models, "models": ms})
	case rest == "test":
		m := fmt.Sprint(body["modelId"], body["model"])
		s.log = append(s.log, "test")
		if strings.Contains(m, s.good) {
			out(map[string]any{"success": true})
		} else {
			out(map[string]any{"success": false, "error": "no channel for this model"})
		}
	case r.Method == http.MethodPut:
		s.log = append(s.log, strings.TrimSpace("put "+rest))
		for k, v := range body {
			s.provs[at][k] = v
		}
		out(s.provs[at])
	case r.Method == http.MethodDelete:
		s.log = append(s.log, "delete")
		s.provs = slices.Delete(s.provs, at, at+1)
		out(map[string]any{})
	}
}

// qsCard is the home card over s.
func qsCard(t *testing.T, s http.Handler) (*App, *ui.Tester, func(string, func() bool)) {
	t.Helper()
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	a := noModelApp(nil, false)
	a.current = ""
	ch := make(chan func(), 64)
	a.post = func(fn func()) { ch <- fn }
	a.client = api.NewClient(srv.URL)
	a.cv.provChecked, a.cv.provKnown = false, false
	tt := ui.NewTester(a.View, 1280, 820)
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); !ok(); {
			if time.Now().After(end) {
				t.Fatalf("%s: not in 5s; %v", what, tt.Texts())
			}
			select {
			case fn := <-ch:
				fn()
			default:
				time.Sleep(2 * time.Millisecond)
			}
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
		}
	}
	until("the card", func() bool { return a.cv.provKnown })
	return a, tt, until
}

// qsShots pictures the whole window in both themes, the colours at rest.
func qsShots(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	for _, theme := range []string{"light", "dark"} {
		tt.SetDark(theme == "dark")
		for range 60 {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
		artThumbShot(t, tt, name+"-"+theme)
	}
	tt.SetDark(false)
	tt.Frame()
}

// A relay station's address, pasted where the key goes: the card asks for
// both, finds the models under /v1, and skips the ones the key can't use.
func TestQuickSetupCustom(t *testing.T) {
	s := &qsRelay{models: []string{"claude-sonnet-4-5", "gpt-5.2", "text-embedding-3-small", "qwen3-max"}, good: "claude-sonnet-4-5"}
	a, tt, until := qsCard(t, s)
	st := &a.cv.qs
	st.focus = true
	tt.Frame()
	tt.Frame()
	tt.Type("https://api.example.com/v1/chat/completions")
	tt.Frame()
	tt.Frame()
	if st.base != "https://api.example.com/v1/chat/completions" || st.key != "" || st.target() != frQsCustom {
		t.Fatalf("base %q, key %q, for %q", st.base, st.key, st.target())
	}
	tt.Type("sk-relay")
	tt.Frame()
	if st.key != "sk-relay" {
		t.Fatalf("key %q: the field lost the caret; %v", st.key, tt.Texts())
	}
	qsShots(t, tt, "qs-custom")
	tt.Key(0, ui.KeyEnter)
	until("the default", func() bool { return a.defaultModel != "" && st.busy == "" })
	if want := "made0:claude-sonnet-4-5"; a.defaultModel != want {
		t.Fatalf("default %q, want %q", a.defaultModel, want)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	want := []string{"create custom https://api.example.com/v1 openai-chat example.com", "fetch https://api.example.com/v1", "test", "test", "put models"}
	if !reflect.DeepEqual(s.log, want) {
		t.Fatalf("calls %q, want %q", s.log, want)
	}
	if got := fmt.Sprint(s.provs[0]["models"]); got != "[claude-sonnet-4-5 gpt-5.2 qwen3-max]" {
		t.Fatalf("switched on %s", got)
	}
}

// An address that is no service's leaves nothing behind and says why.
func TestQuickSetupCustomFails(t *testing.T) {
	s := &qsRelay{}
	a, tt, until := qsCard(t, s)
	st := &a.cv.qs
	if err := tt.Click("Custom"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	tt.Type("api.example.com")
	tt.Key(0, ui.KeyEnter) // no key yet: to its field
	tt.Frame()
	tt.Frame()
	tt.Type("k")
	tt.Frame()
	if st.base != "api.example.com" || st.key != "k" {
		t.Fatalf("base %q, key %q", st.base, st.key)
	}
	if err := tt.Click("Connect"); err != nil {
		t.Fatal(err)
	}
	until("why", func() bool { return st.err != "" })
	if want := "Couldn't connect: HTTP 500: out of order"; st.err != want {
		t.Fatalf("said %q, want %q", st.err, want)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.provs) != 0 {
		t.Fatalf("left behind: %v", s.provs)
	}
	if n := strings.Count(strings.Join(s.log, "\n"), "fetch"); n != 2 {
		t.Fatalf("%d addresses tried, want /v1 and the bare one: %q", n, s.log)
	}
}

// A provider set up in Settings with no model on: "Use" on the card does
// what its page took a fetch and a row of switches for.
func TestQuickSetupUsesWhatIsSetUp(t *testing.T) {
	s := &qsRelay{models: []string{"gpt-5.2", "gpt-4o"}, provs: []map[string]any{
		{"id": "mine", "name": "My Relay", "type": "custom", "baseURL": "https://api.example.com/v1", "apiKey": "k", "enabled": false},
	}}
	a, tt, until := qsCard(t, s)
	a.defaultModel = "gone:model"
	if !tt.HasText("No models are enabled") || !tt.HasText("My Relay") {
		t.Fatalf("the provider is not offered: %v", tt.Texts())
	}
	qsShots(t, tt, "qs-enable")
	if err := tt.Click("Use"); err != nil {
		t.Fatal(err)
	}
	until("its models", func() bool { return a.defaultModel == "mine:gpt-5.2" })
	s.mu.Lock()
	if got := fmt.Sprint(s.provs[0]["enabled"], s.provs[0]["models"]); got != "true [gpt-5.2 gpt-4o]" {
		t.Fatalf("left as %s", got)
	}
	s.mu.Unlock()
}

// One whose service is down stays as it was, with the reason under it.
func TestQuickSetupUseFails(t *testing.T) {
	s := &qsRelay{provs: []map[string]any{
		{"id": "mine", "name": "My Relay", "type": "custom", "baseURL": "https://api.example.com/v1", "apiKey": "k", "enabled": false},
	}}
	a, tt, until := qsCard(t, s)
	if err := tt.Click("Use"); err != nil {
		t.Fatal(err)
	}
	until("why", func() bool { return a.cv.qs.err != "" && !a.cv.provDirty })
	tt.Frame()
	if !tt.HasText("My Relay") || !tt.HasText("Couldn't connect: HTTP 500: out of order") {
		t.Fatalf("no reason beside it: %v", tt.Texts())
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.provs) != 1 || s.provs[0]["enabled"] != false {
		t.Fatalf("left as %v", s.provs)
	}
}

// The card stays short: four rows, and none of them twice.
func TestQuickSetupFoundRows(t *testing.T) {
	s := &qsRelay{provs: []map[string]any{{"id": "codex-acp", "name": "Codex (ACP)", "type": "acp", "enabled": true}}}
	a, tt, _ := qsCard(t, s)
	a.cv.qs.found = []string{"claude-code-acp", "codex-acp", "antigravity-acp", "cursor-acp", "ollama"}
	tt.Frame()
	if n := len(tt.FindAll("Use")) / 2; n != 4 { // the button's label and its text
		t.Fatalf("%d rows, want 4: %v", n, tt.Texts())
	}
	n := 0
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "Codex") {
			n++
		}
	}
	if n != 1 || tt.HasText("Ollama") {
		t.Fatalf("Codex %d times: %v", n, tt.Texts())
	}
	qsShots(t, tt, "qs-found")
}

// The agents the server finds are offered as the providers they are.
func TestFrQsProbeAgents(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/herdr/agents" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"installed":["claude","agy","codebuddy"]}`))
	}))
	defer srv.Close()
	got := frQsProbeHere(api.NewClient(srv.URL))
	for _, id := range []string{"antigravity-acp", "codebuddy-acp"} {
		if !slices.Contains(got, id) {
			t.Errorf("%s not offered: %v", id, got)
		}
	}
	for _, id := range got {
		if provPredefByID(id) == nil {
			t.Errorf("%s is no provider", id)
		}
	}
}

// What the first run's events say: how far people get, never a key, an
// address or a service's name.
func TestFirstRunEvents(t *testing.T) {
	gb1Sandbox(t)
	f := gb1NewFake(t)
	ph := gb1NewPH("phc_test", f.srv.URL, &http.Client{})
	ph.setConsent(true, "/", "w1")
	set := func(p *gb1PH) {
		gb1ClientMu.Lock()
		gb1Client = p
		gb1ClientMu.Unlock()
	}
	old := gb1PHGet()
	set(ph)
	t.Cleanup(func() { set(old) })

	a, tt, until := qsCard(t, &qsRelay{})
	st := &a.cv.qs
	st.pick, st.base, st.key = frQsCustom, "https://api.secret-relay.example/v1", "sk-secret"
	tt.Frame()
	if err := tt.Click("Connect"); err != nil {
		t.Fatal(err)
	}
	until("the failure", func() bool { return st.err != "" })
	a.showSettings("providers", "")
	sw := ui.NewTester(a.SettingsView, 980, 740)
	sw.Frame()
	sw.Frame()
	a.sw.tab = "general"
	sw.Frame()
	ph.flush(5 * time.Second)

	var got []string
	for _, e := range f.events() {
		switch e.Event {
		case "quick_setup_shown", "quick_setup_failed":
			got = append(got, e.Event)
		case "settings_section_viewed":
			got = append(got, fmt.Sprint(e.Event, " ", e.Properties["section"], " ", e.Properties["$current_url"]))
		}
		if b, _ := json.Marshal(e.Properties); strings.Contains(string(b), "secret") {
			t.Errorf("%s carries what the user typed: %s", e.Event, b)
		}
	}
	want := []string{"quick_setup_shown", "quick_setup_failed", "settings_section_viewed providers /settings", "settings_section_viewed general /settings"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("events %q, want %q", got, want)
	}
}
