package app

import (
	"slices"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestBotsQualifyModel: the bot editor shows a bare saved model as the one
// "providerId:modelId" it names (Discord: Pin).
func TestBotsQualifyModel(t *testing.T) {
	ms := []api.Model{
		{ProviderID: "ol", ID: "deepseek-v4.1-flash:1214"},
		{ProviderID: "a", ID: "glm-5.4"},
		{ProviderID: "b", ID: "glm-5.4"},
	}
	for in, want := range map[string]string{
		"":                            "",
		"deepseek-v4.1-flash:1214":    "ol:deepseek-v4.1-flash:1214",
		"ol:deepseek-v4.1-flash:1214": "ol:deepseek-v4.1-flash:1214",
		"glm-5.4":                     "glm-5.4", // two providers have it
		"x:y":                         "x:y",
	} {
		if got := botsQualifyModel(ms, in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestBotEffortOpts(t *testing.T) {
	a := &App{}
	a.cmp.models = []api.CmpModel{
		{ProviderID: "cli", ID: "model", ProviderType: "acp", Capabilities: api.CmpCaps{
			Reasoning: true, AcpEffortLevels: []string{"low", "high"}, ReasoningLevels: []string{"low", "high"},
		}},
		{ProviderID: "p", ID: "plain"},
	}
	check := func(model, current string, want ...string) {
		t.Helper()
		var got []string
		for _, o := range a.botEffortOpts(model, current) {
			got = append(got, o.value)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q on %q: got %q, want %q", current, model, got, want)
		}
	}
	check("", "", append([]string{""}, cmpEffortOrder...)...)
	check("cli:model", "", "", "off", "low", "high")
	check("cli:model", "custom", "", "off", "low", "high", "custom")
	check("p:plain", "")
	check("p:plain", "high", "", "high")
}

func TestBotEffortAutosavePatch(t *testing.T) {
	was := botEdit{slug: "writer", model: "cli:model", effort: "high"}
	now := was
	now.slug = "editor"
	if got := now.patch(was); len(got) != 1 || got["slug"] != "editor" {
		t.Fatalf("editing the handle also changed the model or effort: %v", got)
	}
	now = was
	now.effort = "off"
	if got := now.patch(was); len(got) != 1 || got["reasoningEffort"] != "off" || now.wait(was) != 0 {
		t.Fatalf("Off should be saved immediately: %v", got)
	}
}

func TestBotEditorSavesAndClearsReasoningEffort(t *testing.T) {
	s, sh, st := newSlowBots(t)
	sh.frames(20)
	save := func(from, to, want string) {
		t.Helper()
		sh.click(t, from)
		sh.frames(15)
		sh.click(t, to)
		sh.until(t, "the autosaved effort", func() bool {
			return st.base.effort == want && !st.saves.sending && !sh.a.bots.loading
		})
		sh.frames(20)
		if b := sh.a.botByID("writer"); st.editEffort != want || botEditOf(b).effort != want {
			t.Fatalf("editor = %q, saved = %q, want %q", st.editEffort, botEditOf(b).effort, want)
		}
	}
	save("Automatic", "High", "high")
	save("High", "Automatic", "")
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.puts) != 2 || len(s.puts[0]) != 1 || len(s.puts[1]) != 1 || s.puts[0]["reasoningEffort"] != "high" {
		t.Fatalf("profile saves: %v", s.puts)
	}
	if v, ok := s.puts[1]["reasoningEffort"]; !ok || v != nil {
		t.Fatalf("Automatic must send an explicit null: %v", s.puts[1])
	}
}
