package app

import (
	"bytes"
	"encoding/json"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// applyRig is a window whose sidebar has an applicant, and the server it
// applies to.
type applyRig struct {
	a      *App
	tt     *ui.Tester
	posted chan func()

	mu    sync.Mutex
	open  bool // p1 waits for an answer
	hired map[string]any
	seen  []string
}

func newApplyRig(t *testing.T, mode string, open bool) *applyRig {
	t.Helper()
	prev := i18n.Language()
	t.Cleanup(func() { i18n.SetLanguage(prev) })
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	r := &applyRig{posted: make(chan func(), 256), open: open}
	prop := map[string]any{"id": "p1", "status": "pending",
		"reason":      "You shipped four Magpie releases by hand this week.",
		"input":       map[string]any{"name": "Juno", "avatar": "f:hex:calm", "color": "#a8844c", "description": "Ships Magpie"},
		"application": map[string]any{"project": "Magpie", "role": "devops", "title": "DevOps engineer", "duties": []string{"Check every platform's build"}}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		body, _ := io.ReadAll(q.Body)
		r.mu.Lock()
		defer r.mu.Unlock()
		out := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		if q.Method != "GET" {
			r.seen = append(r.seen, q.Method+" "+q.URL.Path+" "+string(body))
		}
		switch q.Method + " " + q.URL.Path {
		case "GET /api/bots":
			bots := []any{map[string]any{"id": "alma", "slug": "alma", "name": "Alma", "color": "#1f1f23", "isDefault": true, "enabled": true}}
			if r.hired != nil {
				bots = append(bots, r.hired)
			}
			props := []any{}
			if r.open {
				props = append(props, prop)
			}
			out(map[string]any{"bots": bots, "proposals": props, "recruiting": map[string]any{"enabled": true, "outcome": "applied"}})
		case "POST /api/bots/proposals/p1":
			var in struct {
				Decision  string
				Overrides map[string]any
			}
			_ = json.Unmarshal(body, &in)
			r.open = in.Decision == "reopen"
			if in.Decision == "approve" {
				r.hired = map[string]any{"id": "juno", "slug": "juno", "name": in.Overrides["name"], "color": "#a8844c", "enabled": true, "dmThreadId": "dm1"}
			}
			out(map[string]any{"bot": r.hired})
		case "POST /api/bots/juno/dm":
			out(map[string]any{"threadId": "dm1"})
		case "GET /api/threads":
			now := time.Now().UTC().Format(time.RFC3339)
			out([]map[string]any{{"id": "t1", "title": "Hello", "updatedAt": now}, {"id": "dm1", "title": "Rel", "updatedAt": now}})
		default:
			w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(srv.Close)
	r.a, _ = liveApp()
	r.a.post = func(fn func()) { r.posted <- fn }
	r.a.client = api.NewClient(srv.URL)
	r.a.sidebarShown = true
	r.a.settingsTree = map[string]any{"general": map[string]any{"theme": mode}}
	r.a.themeSetting = mode
	r.a.botsRefresh()
	r.tt = ui.NewTester(r.a.View, 1100, 760)
	r.tt.SetDark(mode == "dark")
	return r
}

func (r *applyRig) frames(n int) {
	for range n {
		for drained := false; !drained; {
			select {
			case fn := <-r.posted:
				fn()
			default:
				drained = true
			}
		}
		r.tt.Advance(16 * time.Millisecond)
		r.tt.Frame()
	}
}

func (r *applyRig) until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	// On a loaded machine ten seconds can be fewer frames than a dialog
	// takes to leave.
	end := time.Now().Add(10 * time.Second)
	for n := 0; n < 200 || time.Now().Before(end); n++ {
		time.Sleep(time.Millisecond)
		if r.frames(1); ok() {
			return
		}
	}
	t.Fatalf("never: %s; on screen %q", what, r.tt.Texts())
}

func (r *applyRig) decisions() (out []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.seen {
		if strings.HasPrefix(s, "POST /api/bots/proposals/p1 ") {
			out = append(out, strings.TrimPrefix(s, "POST /api/bots/proposals/p1 "))
		}
	}
	return
}

const applyRow = "DevOps engineer for Magpie"

// An applicant stands in the sidebar without anything being opened first. Its
// row tells what it noticed, and Hire makes the bot as the dialog has it and
// goes to its chat.
func TestApplicantIsHired(t *testing.T) {
	r := newApplyRig(t, "light", true)
	r.until(t, "the applicant", func() bool { return r.tt.HasText(applyRow) })
	r.tt.Click(applyRow)
	r.until(t, "what it says", func() bool {
		return r.tt.HasText("You shipped four Magpie releases by hand this week.") && r.tt.HasText("Check every platform's build")
	})
	r.frames(30)
	r.a.bots.apply.name = "Rel"
	r.frames(2)
	r.tt.Click("Hire")
	r.until(t, "its chat", func() bool { return r.a.current == "dm1" })
	if d := r.decisions(); len(d) != 1 || !strings.Contains(d[0], `"approve"`) || !strings.Contains(d[0], `"name":"Rel"`) {
		t.Fatalf("sent %q", d)
	}
	r.until(t, "the bot in the list", func() bool { return r.tt.HasText("Rel") && !r.tt.HasText(applyRow) })
}

// Escape leaves the applicant waiting: it is not an answer.
func TestApplicantWaitsWhenTheDialogIsClosed(t *testing.T) {
	r := newApplyRig(t, "light", true)
	r.until(t, "the applicant", func() bool { return r.tt.HasText(applyRow) })
	r.tt.Click(applyRow)
	r.until(t, "the dialog", func() bool { return r.tt.HasText("Hire") })
	r.tt.Key(0, ui.KeyEscape)
	r.until(t, "the dialog to go", func() bool { return !r.tt.HasText("Hire") })
	if d := r.decisions(); len(d) != 0 || !r.tt.HasText(applyRow) {
		t.Fatalf("closing it answered: %q; on screen %q", d, r.tt.Texts())
	}
}

// Not needed makes no bot, and Undo has the applicant back.
func TestApplicantNotNeeded(t *testing.T) {
	r := newApplyRig(t, "light", true)
	r.until(t, "the applicant", func() bool { return r.tt.HasText(applyRow) })
	r.tt.Click(applyRow)
	r.until(t, "the dialog", func() bool { return r.tt.HasText("Not needed") })
	r.frames(30)
	r.tt.Click("Not needed")
	r.until(t, "the toast", func() bool { return r.tt.HasText("Undo") })
	r.until(t, "it to go", func() bool { return !r.tt.HasText(applyRow) })
	if slices.ContainsFunc(r.a.bots.bots, func(b api.BotProfile) bool { return !b.IsDefault }) {
		t.Fatalf("it is still here: %q", r.tt.Texts())
	}
	r.tt.Click("Undo")
	r.until(t, "it to be back", func() bool { return r.tt.HasText(applyRow) })
	if d := r.decisions(); len(d) != 2 || !strings.Contains(d[0], `"deny"`) || !strings.Contains(d[1], `"reopen"`) {
		t.Fatalf("sent %q", d)
	}
}

// With no bot of one's own the group is open and has the way to make one:
// it was a folded line whose click went to Settings.
func TestBotsGroupOffersAFirstBot(t *testing.T) {
	r := newApplyRig(t, "light", false)
	r.until(t, "the row", func() bool { return r.a.bots.loaded && r.tt.HasText("New bot") && !r.tt.HasText(applyRow) })
	r.tt.Click("New bot")
	r.until(t, "the form", func() bool { return r.a.bots.create.open && r.tt.HasText("Create bot") })
}

// TestBotsApplyShots writes the window with its applicant into
// $ALMA_BOTS_SHOTS, in English and Chinese, light and dark.
func TestBotsApplyShots(t *testing.T) {
	dir := os.Getenv("ALMA_BOTS_SHOTS")
	if dir == "" {
		t.Skip("ALMA_BOTS_SHOTS is not set")
	}
	for _, s := range []struct{ lang, mode string }{{"en", "light"}, {"zh", "dark"}} {
		r := newApplyRig(t, s.mode, true)
		i18n.SetLanguage(s.lang)
		save := func(name string) {
			r.frames(40)
			r.tt.SetScale(2)
			defer r.tt.SetScale(1)
			r.frames(2)
			var buf bytes.Buffer
			if err := png.Encode(&buf, r.tt.Image()); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, name+"-"+s.lang+".png"), buf.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		r.until(t, "the applicant", func() bool { return len(r.a.bots.proposals) == 1 })
		save("sidebar")
		r.a.bots.apply.begin(r.a.bots.proposals[0])
		save("sidebar-applicant")
	}
}

// New bot is an action of ⌘K, and opens the form where the person is.
func TestPaletteMakesABot(t *testing.T) {
	a, _ := liveApp()
	for i := range paletteActions {
		if it := &paletteActions[i]; it.id == "action:new-bot" {
			a.paletteAction(it)
		}
	}
	if !a.bots.create.open || a.settingsOpen {
		t.Fatalf("form open %v, settings open %v", a.bots.create.open, a.settingsOpen)
	}
}
