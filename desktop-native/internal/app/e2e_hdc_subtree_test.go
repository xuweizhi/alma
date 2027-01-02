//go:build e2e

package app

// Subagents that started their own (postmortem/906): the list over the
// composer shows them under the one they hang on, which stays, quiet and
// its clock stopped, once it has finished; the pill counts them all, and
// stands while any of them is at work, though the chat's own are done.

import (
	"encoding/json"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

func hdcSubtreeJS(now time.Time, id, parent, kind, title string, ago, ended time.Duration) map[string]any {
	at := func(d time.Duration) string { return now.Add(-d).UTC().Format("2006-01-02T15:04:05.000Z") }
	m := map[string]any{"id": id, "kind": "tool", "time": at(ago), "tool": map[string]any{"id": id, "name": "Agent",
		"input": map[string]any{"subagent_type": kind, "description": title}, "done": ended > 0}}
	if parent != "" {
		m["parent"] = parent
	}
	if ended > 0 {
		m["ended"] = at(ended)
	}
	return m
}

func testE2EHdcSubagentTree(t *testing.T, dark bool, lang string) {
	name := lang + map[bool]string{false: "-light", true: "-dark"}[dark]
	i18n.SetLanguage(lang)
	t.Cleanup(func() { i18n.SetLanguage("en") })
	hdcFakeSubagent = func(r *http.Request) any {
		step := map[string][2]string{
			"n1": {"Read", "ios-native/Alma/Agents/AgentSubagentSheet.swift"}, "n2": {"Bash", "./gradlew :app:testDebugUnitTest"},
			"t5": {"Bash", "pnpm vitest threadStateLedger"}, "n3": {"Grep", "ElapsedText"},
		}[r.URL.Query().Get("tool")]
		var items []any
		if step[0] != "" {
			items = append(items, map[string]any{"id": "s", "kind": "tool", "time": "2026-11-02T10:00:20Z",
				"tool": map[string]any{"id": "s", "name": step[0], "summary": step[1], "input": map[string]any{}, "done": false}})
		}
		return map[string]any{"page": map[string]any{"items": items, "start": 0, "end": len(items)}, "agent": map[string]any{"finished": false}}
	}
	now := time.Now()
	tree := []any{
		hdcSubtreeJS(now, "t4", "", "general-purpose", "Update the mobile apps (iOS and Android) for the new subagent list", 12*time.Minute+21*time.Second, 34*time.Second),
		hdcSubtreeJS(now, "n1", "t4", "general-purpose", "Update the iOS app", 12*time.Minute+4*time.Second, 0),
		hdcSubtreeJS(now, "n2", "t4", "general-purpose", "Update the Android app", 12*time.Minute+2*time.Second, 0),
	}
	// The chat's own: t4 done, t5 at work.
	hdcE2EChatPage = func(r *http.Request) any {
		if r.URL.Query().Get("pane") != "p1" || r.URL.Query().Get("before") != "" {
			return nil
		}
		var page map[string]any
		if err := json.Unmarshal(hdcLoadFixture(t).Chats["p1"], &page); err != nil {
			t.Error(err)
		}
		for _, it := range page["page"].(map[string]any)["items"].([]any) {
			it := it.(map[string]any)
			tool, _ := it["tool"].(map[string]any)
			switch {
			case it["id"] == "t4":
				tool["done"], tool["result"] = true, "Both are on their way."
			case it["id"] == "t5":
				it["time"] = now.Add(-(10*time.Minute + 8*time.Second)).UTC().Format(time.RFC3339Nano)
			}
		}
		page["subagents"] = tree
		return page
	}
	push := make(chan []byte, 4)
	hdcE2EChatPush = push
	t.Cleanup(func() { hdcFakeSubagent, hdcE2EChatPage, hdcE2EChatPush = nil, nil, nil })
	e := hdcE2ESetup(t, dark)
	tt := e.tt
	noun := hdcPlural("herdr.subagent.noun", "subagent", "subagents", 4)
	e.until(t, "the pill", func() bool { return tt.HasText(noun) })
	tt.Move(640, 5)
	e.idle(900 * time.Millisecond)
	shot(t, tt, "subtree-pill-"+name)
	r := e.find(t, noun)
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	e.until(t, "the nested ones' steps", func() bool {
		return tt.HasText("general-purpose · Bash ./gradlew :app:testDebugUnitTest")
	})
	tt.Move(640, 5)
	e.idle(900 * time.Millisecond)
	shot(t, tt, "subtree-list-"+name)
	// In order, those nested a step in; the finished one's clock stands.
	at := map[string]ui.Rect{}
	for _, s := range []string{"Update the iOS app", "Update the Android app", "11:47"} {
		at[s] = e.find(t, s)
	}
	own := e.find(t, "general-purpose · Bash pnpm vitest threadStateLedger")
	ios, droid := at["Update the iOS app"], at["Update the Android app"]
	if !(at["11:47"].Y < ios.Y && ios.Y < droid.Y && droid.Y < own.Y) {
		t.Errorf("out of order: %v, %v, %v, %v", at["11:47"], ios, droid, own)
	}
	// Measured by their second lines: a title is also its button's label.
	in, in2 := e.find(t, "general-purpose · Read ios-native/Alma/Agents/AgentSubagentSheet.swift"), e.find(t, "general-purpose · Bash ./gradlew :app:testDebugUnitTest")
	if in.X != in2.X || math.Abs(float64(in.X-own.X-hdcSubIndent)) > .5 {
		t.Errorf("the nested stand at %.1f and %.1f, the others at %.1f", in.X, in2.X, own.X)
	}
	// With the row it hangs from lit, none of the line is in that row; it
	// starts at its foot (postmortem/903).
	over := e.find(t, "Update the mobile apps (iOS and Android) for the new subagent list")
	tt.Move(over.X+over.W/2, over.Y+over.H/2)
	e.idle(300 * time.Millisecond)
	shot(t, tt, "subtree-lit-"+name)
	img, scale := tt.Image(), float32(tt.Image().Bounds().Dx())/1280
	ink := func(y float32) int { // the line against the ground beside it
		x := over.X + hdcSubLineX
		r, g, b, _ := img.At(int((x+.5)*scale), int(y*scale)).RGBA()
		R, G, B, _ := img.At(int((x-4)*scale), int(y*scale)).RGBA()
		return max(int(r>>8), int(R>>8)) - min(int(r>>8), int(R>>8)) + max(int(g>>8), int(G>>8)) - min(int(g>>8), int(G>>8)) + max(int(b>>8), int(B>>8)) - min(int(b>>8), int(B>>8))
	}
	foot := over.Y + over.H
	if in, under := ink(foot-3), ink(foot+6); in > 6 || under < 30 {
		t.Errorf("the line's ink is %d in the lit row and %d under it", in, under)
	}
	// A nested one's log opens as any other's.
	tt.ClickAt(ios.X+10, ios.Y+ios.H/2)
	e.until(t, "its log", func() bool { return strings.Count(strings.Join(tt.Texts(), "\n"), "Update the iOS app") > 1 })
	e.idle(900 * time.Millisecond)
	shot(t, tt, "subtree-log-"+name)
	tt.Key(0, ui.KeyEscape)
	e.idle(900 * time.Millisecond)

	say := func(rows []any) {
		b, _ := json.Marshal(map[string]any{"type": "subagents", "subagents": rows})
		push <- b
	}
	// One more, a step further in; then iOS is done and it is all Android's.
	say(append(append([]any{}, tree...), hdcSubtreeJS(now, "n3", "n2", "Explore", "Find where the clock is drawn", 3*time.Second, 0)))
	e.until(t, "the third step", func() bool { return tt.HasText("Find where the clock is drawn") })
	e.idle(900 * time.Millisecond)
	shot(t, tt, "subtree-deep-"+name)
	if got := e.find(t, "Find where the clock is drawn"); math.Abs(float64(got.X-droid.X-hdcSubIndent)) > .5 {
		t.Errorf("the third step stands at %.1f, the second at %.1f", got.X, droid.X)
	}
	say([]any{tree[0], tree[2]})
	e.until(t, "the iOS one gone", func() bool { return !tt.HasText("Update the iOS app") })
	e.idle(900 * time.Millisecond)
	shot(t, tt, "subtree-last-"+name)
	say(nil)
	e.until(t, "only the chat's own", func() bool { return !tt.HasText("Update the Android app") })
	e.idle(900 * time.Millisecond)
	if one := hdcPlural("herdr.subagent.noun", "subagent", "subagents", 1); !tt.HasText(one) {
		t.Errorf("the pill says no %q; texts: %s", one, strings.Join(tt.Texts(), " | "))
	}
}

func TestE2EHdcSubagentTree(t *testing.T)     { testE2EHdcSubagentTree(t, false, "en") }
func TestE2EHdcSubagentTreeDark(t *testing.T) { testE2EHdcSubagentTree(t, true, "zh") }
