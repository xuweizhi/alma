package app

import (
	"bytes"
	"encoding/json"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// botsUXServe answers as a computer with a few bots, a room and a chat
// bound to one of them.
func botsUXServe(w http.ResponseWriter, r *http.Request) bool {
	out := func(v any) bool { _ = json.NewEncoder(w).Encode(v); return true }
	bots := []any{
		map[string]any{"id": "alma", "slug": "alma", "name": "Alma", "avatar": "f:orb:calm", "color": "#1f1f23", "isDefault": true, "enabled": true},
		map[string]any{"id": "writer", "slug": "writer", "name": "Writer", "avatar": "f:cloud:happy", "color": "#9a6374", "enabled": true, "dmThreadId": "t1",
			"description": "Drafts release notes and keeps the tone even.", "model": "openai:gpt-5.6", "dailyBudgetUsd": 2, "spentTodayUsd": 0.42,
			"channels": []any{map[string]any{"platform": "telegram", "chatId": "7", "chatName": "Release notes"}},
			"groups":   []any{map[string]any{"id": "g1", "targetKind": "external", "platform": "discord", "targetId": "9", "targetName": "alma-dev", "mode": "mention", "enabled": true}}},
		map[string]any{"id": "developer", "slug": "developer", "name": "Developer", "avatar": "f:squircle:focus", "color": "#527966", "enabled": true, "proactive": true,
			"description": "Implements changes, validates them, and keeps technical debt contained."},
		map[string]any{"id": "researcher", "slug": "researcher", "name": "Researcher", "avatar": "f:egg:keen", "color": "#735f84", "enabled": false,
			"description": "Finds the facts, compares options, and hands back usable evidence."},
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /api/bots":
		return out(map[string]any{"bots": bots, "recruiting": map[string]any{"enabled": true, "outcome": "applied"}, "proposals": []any{
			map[string]any{"id": "p1", "status": "pending",
				"reason": "You shipped four Magpie releases by hand this week, and two of them went out without their Linux build. I can watch every release through to the last platform.",
				"input":  map[string]any{"name": "Juno", "avatar": "f:hex:calm", "color": "#a8844c", "description": "Ships Magpie and keeps it running"},
				"application": map[string]any{"project": "Magpie", "role": "devops", "title": "DevOps engineer", "duties": []string{
					"Run each release and check every platform's build", "Watch CI and say what broke", "Keep the servers and certificates current"}}},
			map[string]any{"id": "p2", "status": "pending",
				"reason":      "Seven chats about the settings pages ended in a question of spacing or colour.",
				"input":       map[string]any{"name": "Iris", "avatar": "f:cloud:happy", "color": "#9a6374", "description": "Designs Alma's screens"},
				"application": map[string]any{"project": "Alma", "role": "designer", "title": "designer", "duties": []string{"Draw a screen before it is built"}}},
		}})
	case "GET /api/bots/templates":
		return out(map[string]any{"templates": []any{
			map[string]any{"id": "designer", "name": "Designer", "slug": "designer", "avatar": "f:cloud:happy", "color": "#9a6374", "description": "Shapes flows, interaction details, and visual direction before code lands."},
			map[string]any{"id": "product-manager", "name": "Product Manager", "slug": "product-manager", "avatar": "f:dome:curio", "color": "#52647a", "description": "Breaks goals into requirements, rollout slices, and accountable handoffs."},
			map[string]any{"id": "developer", "name": "Developer", "slug": "developer", "avatar": "f:squircle:focus", "color": "#527966", "description": "Implements changes, validates them, and keeps technical debt contained."},
			map[string]any{"id": "researcher", "name": "Researcher", "slug": "researcher", "avatar": "f:egg:keen", "color": "#735f84", "description": "Finds the facts, compares options, and hands back usable evidence."},
			map[string]any{"id": "operator", "name": "Operator", "slug": "operator", "avatar": "f:hex:calm", "color": "#a8844c", "description": "Owns runtime configuration, provider wiring, and operational follow-through."},
			map[string]any{"id": "planner", "name": "Planner", "slug": "planner", "avatar": "f:shield:calm", "color": "#565e8a", "description": "Expands briefs into detailed product specs with milestone plans."},
			map[string]any{"id": "evaluator", "name": "Evaluator", "slug": "evaluator", "avatar": "f:diamond:wink", "color": "#447478", "description": "Tests and grades deliverables against acceptance criteria."},
		}})
	case "GET /api/bots/writer/soul", "GET /api/bots/alma/soul", "GET /api/bots/developer/soul":
		return out(map[string]any{"content": "# Writer\n\nYou write the way a careful editor speaks: short, plain, exact.\n\n## Working Style\n- Be direct, grounded, and collaborative.\n- Match the user's language.\n"})
	case "GET /api/bots/writer/memory":
		return out(map[string]any{"memory": "- Release notes go out on Fridays\n- Prefers active voice"})
	case "GET /api/bots/writer/user":
		return out(map[string]any{"content": ""})
	}
	return false
}

// TestBotsUXShots writes Settings → Bots & rooms as it opens and each step
// of its flows into $ALMA_BOTS_SHOTS, light and dark.
func TestBotsUXShots(t *testing.T) {
	dir := os.Getenv("ALMA_BOTS_SHOTS")
	if dir == "" {
		t.Skip("ALMA_BOTS_SHOTS is not set")
	}
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) { botsUXShots(t, dir, mode) })
	}
}

func botsUXShots(t *testing.T, dir, mode string) {
	sh := newSettingsHarnessWith(t, "bots", 740, botsUXServe)
	sh.a.settingsTree = map[string]any{"general": map[string]any{"theme": mode}}
	sh.a.themeSetting = mode
	sh.tt.SetDark(mode == "dark")
	settle := func() {
		for range 40 {
			time.Sleep(time.Millisecond)
			sh.frames(1)
		}
	}
	save := func(name string) {
		settle()
		sh.tt.SetScale(2)
		defer sh.tt.SetScale(1)
		sh.frames(2)
		var buf bytes.Buffer
		if err := png.Encode(&buf, sh.tt.Image()); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+"-"+mode+".png"), buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	st := pageState[botsSettingsState](&sh.a.sw, "bots")
	sh.a.models = []api.Model{{ProviderID: "openai", ProviderType: "openai", ProviderName: "OpenAI", ID: "gpt-5.6", Name: "GPT-5.6"}}
	save("open")
	sh.click(t, "View")
	save("applicant")
	st.apply.close()
	settle()
	st.create.begin("")
	save("create")
	sh.click(t, "Product Manager")
	save("create-template")
	st.create.look = true
	save("create-look")
	st.create.cancel()
	settle()
	sh.a.botsShow(st, "writer", "")
	save("page")
	sAdvOpen["bot-page"] = true
	save("page-advanced")
	delete(sAdvOpen, "bot-page")
	for _, tab := range []string{"routines", "memory", "chats"} {
		st.tab = tab
		save("page-" + tab)
	}
}
