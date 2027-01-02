package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The home screen with no provider: instead of a hint and a button into
// Settings > Providers (where a new user still had to pick a provider,
// paste a key, fetch models and switch some on — about half of new
// installs never sent a message), the card connects a model in one step.
// It offers what this computer already has (Claude Code, Codex, Antigravity,
// Magpie, Ollama …) and takes a pasted API key, guessing its provider from
// the key, or the address and key of a service of the user's own. A
// provider that is set up with no model on is the first row: "Use" switches
// its models on here. It used to be a card of its own that sent people to
// Settings, where the provider's page, its "Fetch", and a switch for each
// model were theirs to find.
// Either way the provider is created, its models fetched, a few good ones
// switched on and the first made the default, so the composer above works
// at once.

// frQsMaxFound is how many of the things found here the card offers; the
// Providers page has "Use" on every one.
const frQsMaxFound = 4

// frQsMaxModels is how many fetched models are switched on.
const frQsMaxModels = 6

// frQsKeyProviders are the providers a pasted key can be for, as chips.
var frQsKeyProviders = []string{"openai", "anthropic", "gemini", "deepseek", "openrouter"}

type frQsState struct {
	probed bool
	found  []string // predefined provider ids found on this computer

	key  string
	show bool   // the key unmasked (ux23_reveal.go)
	pick string // the chip chosen for the key; "" follows the guess
	base string // the address of a service of the user's own (frQsCustom)

	busy string // the provider id being connected
	err  string

	focusKey bool // the chip or the pasted address asks for the key next
	focusURL bool
	shown    bool // counted by analytics this run

	focus bool // Send was pressed with no model: the key field takes the caret

	// The window's focus as of the last frame, to look again when the user
	// comes back from starting Ollama or installing Claude Code.
	drawn, focused bool
	lookedAt       time.Time
}

// frQsAgentsWait is how long the server has to say which agents are
// installed: it asks the user's shell, whose own start can be slow.
const frQsAgentsWait = 8 * time.Second

// frQsLookAgain is the least time between two looks.
const frQsLookAgain = 3 * time.Second

// frQuickSetup is the card, in place of Main.tsx's hasNoProviders hint.
func (a *App) frQuickSetup(c *ui.Context, p *theme.Palette) {
	st := &a.cv.qs
	if !st.probed && a.client != nil {
		st.probed = true
		st.lookedAt = c.Now()
		a.frQsLook()
	}
	focused := c.WindowFocused()
	if st.drawn && focused && !st.focused && c.Now().Sub(st.lookedAt) >= frQsLookAgain {
		st.lookedAt = c.Now()
		a.frQsLook()
	}
	st.drawn, st.focused = true, focused
	ours := a.cv.provList[:min(len(a.cv.provList), frQsMaxFound)]
	title, more := i18n.T("main.quickSetup.title", "Connect a model to start chatting"), i18n.T("main.quickSetup.moreProviders", "More providers")
	if len(ours) > 0 {
		title, more = i18n.T("main.quickSetup.noEnabledTitle", "No models are enabled"), i18n.T("main.quickSetup.enableModels", "Enable models in Settings")
	}
	a.frQsShown(len(ours) > 0)
	ui.Column(c).WidthPercent(100).MaxWidth(494).MinWidth(0).Margin(26, 0, 0, 0).Gap(9.75).Children(func() {
		ui.Text(c, title).
			FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground).AlignSelf(ui.Center)
		for _, pv := range ours {
			frQsUseRow(c, p, st, pv.ID, pv.Name, func() {
				if d := provPredefByID(pv.ID); d != nil {
					frQsLogo(c, p, d, 16)
				} else {
					provLogo(c, p, pv.Type, "", 16, p.Foreground.Alpha(0.6))
				}
			}, func() { a.frQsEnable(pv) })
		}
		left := frQsMaxFound - len(ours)
		for _, id := range st.found {
			if left > 0 && !slices.ContainsFunc(ours, func(pv api.Provider) bool { return pv.ID == id }) {
				left--
				a.frQsFoundRow(c, p, st, id)
			}
		}
		a.frQsKeyRow(c, p, st)
		if st.err != "" {
			ui.Text(c, st.err).FontSize(textXs).LineHeight(lhXs).TextColor(p.Destructive)
		}
		ui.Row(c).AlignSelf(ui.Center).Gap(6.5).AlignItems(ui.Center).Children(func() {
			// Where the chosen provider's keys are made, as in Settings.
			if link, ok := provAPIKeyLinks[st.target()]; ok {
				if frQsFootLink(c.Key("qs-get-key"), p, provT("settings.providersUi.getKey"), siExternalLink) {
					c.OpenURL(link[0])
				}
			}
			if frQsFootLink(c.Key("qs-more"), p, more, nil) {
				st.err = ""
				a.gb1Track("quick_setup_more", nil) // gb1_analytics.go
				a.showSettings("providers", "")
			}
		})
	})
}

// frQsShown counts the card once a run.
func (a *App) frQsShown(haveProvider bool) {
	if st := &a.cv.qs; !st.shown {
		st.shown = true
		a.gb1Track("quick_setup_shown", map[string]any{"has_provider": haveProvider}) // gb1_analytics.go
	}
}

// frQsFootLink is one of the quiet links under the card.
func frQsFootLink(c *ui.Context, p *theme.Palette, label string, icon *ui.SVG) bool {
	b := ui.ButtonBase(c).Padding(3.25, 6.5).Gap(sgStep4).Radius(6).AlignItems(ui.Center).Label(label)
	fg := p.MutedForeground
	if b.Hovered() {
		fg = p.Foreground
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(textXs).LineHeight(lhXs).TextColor(fg)
		if icon != nil {
			ui.Icon(c, icon).Size(9.75, 9.75).TextColor(fg)
		}
	})
	return b.Clicked()
}

// target is the provider the key is for: the chip picked, else the guess.
func (st *frQsState) target() string {
	if st.pick != "" {
		return st.pick
	}
	return frQsGuess(st.key)
}

// frQsFoundRow is one provider found on this computer: logo, name, Use.
func (a *App) frQsFoundRow(c *ui.Context, p *theme.Palette, st *frQsState, id string) {
	d := provPredefByID(id)
	if d == nil {
		return
	}
	frQsUseRow(c, p, st, id, d.name, func() { frQsLogo(c, p, d, 16) }, func() { a.frQsConnect(d, "") })
}

// frQsUseRow is a row of the card: a logo, a name, and "Use". "(ACP)" says
// how Alma talks to an agent, which is for Settings to tell.
func frQsUseRow(c *ui.Context, p *theme.Palette, st *frQsState, id, name string, logo, use func()) {
	name = strings.TrimSuffix(name, " (ACP)")
	ui.Row(c.Key("qs-found-"+id)).Height(44).Padding(0, 6.5, 0, 13).Gap(9.75).AlignItems(ui.Center).
		Radius(swCardRadius).Border(1, p.Border).Children(func() {
		logo()
		ui.Text(c, name).Grow(1).MinWidth(0).MaxLines(1).TextAlign(ui.Start).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground)
		if st.busy == id {
			ui.Spinner(c).FontSize(textSm).TextColor(p.MutedForeground).Margin(0, 9.75)
			return
		}
		if sButton(c.Key("qs-use-"+id), p, btnOutlineSm, i18n.T("main.quickSetup.use", "Use"), st.busy != "").Clicked() && st.busy == "" {
			use()
		}
	})
}

// frQsKeyRow is the API key field, Connect, and the provider chips under
// it (the guessed one selected).
func (a *App) frQsKeyRow(c *ui.Context, p *theme.Palette, st *frQsState) {
	target := st.target()
	key := strings.TrimSpace(st.key)
	custom := target == frQsCustom
	ready := key != "" && target != "" && st.busy == ""
	if custom {
		ready = strings.TrimSpace(st.base) != "" && st.busy == ""
	}
	connect := func() {
		if !ready {
			return
		}
		if custom {
			a.frQsConnectCustom(st.base, key)
		} else if d := provPredefByID(target); d != nil {
			a.frQsConnect(d, key)
		}
	}
	if custom {
		in := provInput(c.Key("qs-base"), p, &st.base, "https://api.example.com/v1").Label(provT("settings.providersUi.baseUrl"))
		if st.focusURL {
			st.focusURL = false
			in.Focus()
		}
		if in.Changed() {
			st.err = ""
		}
		if in.Submitted() {
			if key == "" {
				st.focusKey = true
				c.Invalidate()
			} else {
				connect()
			}
		}
	}
	// Keyed, or the address field that appears over it takes its caret.
	ui.Row(c.Key("qs-key-row")).Gap(6.5).AlignItems(ui.Center).Children(func() {
		in := ux23Mask(provInput(c.Key("qs-key"), p, &st.key, i18n.T("main.quickSetup.keyPlaceholder", "Paste an API key")), st.show).Grow(1).MinWidth(0)
		if st.focus || st.focusKey {
			st.focus, st.focusKey = false, false
			in.Focus()
		}
		if in.Changed() {
			st.err = ""
			if frQsIsURL(st.key) { // an address, pasted where the key goes
				st.base, st.key, st.pick = strings.TrimSpace(st.key), "", frQsCustom
				c.Invalidate()
			}
		}
		if in.Submitted() {
			connect()
		}
		if st.key != "" {
			ux23Reveal(c, p, &st.show, swControlH)
		}
		if st.busy != "" && st.busy == target && (key != "" || custom) {
			ui.Spinner(c).FontSize(textSm).TextColor(p.MutedForeground).Margin(0, 9.75)
			return
		}
		if sButton(c.Key("qs-connect"), p, btnPrimary, i18n.T("main.quickSetup.connect", "Connect"), !ready).Clicked() {
			connect()
		}
	})
	ui.Row(c).Gap(3.25).Wrap().Children(func() {
		for _, id := range append(slices.Clone(frQsKeyProviders), frQsCustom) {
			d, name := provPredefByID(id), ""
			switch {
			case d != nil:
				name = strings.TrimPrefix(d.name, "Google ") // all of them on one line
			case id == frQsCustom:
				name = provT("settings.providersUi.custom")
			default:
				continue
			}
			on := id == target
			b := ui.ButtonBase(c.Key("qs-chip-"+id)).Height(24).Padding(0, 6.5).Gap(4.875).Radius(999).AlignItems(ui.Center).Label(name)
			fg := p.MutedForeground
			switch {
			case on:
				b.Background(p.Muted).Border(1, p.Foreground.Alpha(0.25))
				fg = p.Foreground
			case b.Hovered():
				b.Background(rowHover(p)).Border(1, ui.Transparent)
				fg = p.Foreground
			default:
				b.Border(1, ui.Transparent)
			}
			b.Transition(colorFade(hoverDuration))
			if b.Clicked() {
				st.pick = id
				st.err = ""
				st.focusURL = id == frQsCustom && st.base == ""
				st.focusKey = !st.focusURL
				c.Invalidate()
			}
			b.Children(func() {
				if d != nil {
					frQsLogo(c, p, d, 12)
				} else {
					provLogo(c, p, "custom", "", 12, p.Foreground.Alpha(0.6))
				}
				ui.Text(c, name).FontSize(textXs).LineHeight(lhXs).TextColor(fg)
			})
		}
	})
}

// frQsLogo is a provider's logo for the card: Claude Code and Codex by
// their makers' marks rather than ACP's terminal.
func frQsLogo(c *ui.Context, p *theme.Palette, d *provDef, size float32) {
	color := p.Foreground.Alpha(0.6)
	switch d.id {
	case "claude-code-acp":
		if s := provBrand("Claude"); s != nil {
			ui.Icon(c, s).Size(size, size).Shrink(0).TextColor(color)
			return
		}
	case "codex-acp":
		if s := provBrand("OpenAI"); s != nil {
			ui.Icon(c, s).Size(size, size).Shrink(0).TextColor(color)
			return
		}
	}
	icon := ""
	if d.id == "magpie" {
		icon = provMagpieIconID
	}
	provLogo(c, p, d.typ, icon, size, color)
}

// frQsConnect creates the provider, fetches its models, switches the
// best few on and makes the first the default. A provider whose models
// can't be fetched (a wrong key, an agent that won't start) is removed
// again, so a failed try leaves nothing half set up.
func (a *App) frQsConnect(d *provDef, apiKey string) { a.frQsConnectThen(d, apiKey, nil) }

// frQsConnectThen is frQsConnect that then calls done, on the UI thread,
// with why it failed ("" when it didn't).
func (a *App) frQsConnectThen(d *provDef, apiKey string, done func(failed string)) {
	cl := a.client
	if cl == nil {
		return
	}
	body := provPredefBody(d, apiKey)
	how := "found"
	if apiKey != "" {
		how = "key"
	}
	a.frQsRun(frQsTry{id: d.id, name: d.name, how: how, keyed: apiKey != "", done: done,
		open: func(ctx context.Context) (*api.ProvConfig, func(context.Context), error) {
			if old := frQsStands(ctx, cl, d.id); old != nil && apiKey != "" {
				// Switched on in Settings, its key never pasted, or one that
				// stopped working: the key goes into that one, and a failed try
				// puts back what was there.
				was := map[string]any{"apiKey": old.APIKey, "enabled": old.Enabled}
				pr, err := cl.ProvUpdate(ctx, old.ID, map[string]any{"apiKey": apiKey, "enabled": true})
				return pr, func(ctx context.Context) { _, _ = cl.ProvUpdate(ctx, old.ID, was) }, err
			}
			pr, err := cl.ProvCreate(ctx, body)
			return pr, func(ctx context.Context) { _ = cl.ProvDelete(ctx, pr.ID) }, err
		}})
}

type frQsErr string

func (e frQsErr) Error() string { return string(e) }

const errNoModels = frQsErr("no models")

// frQsUsable is whether a provider can be asked for models: any but one of
// the card's own (frQsKeyProviders), switched on in Settings and left
// without its key. Counted as set up, it put "No models are enabled" in
// the place of the card that asks for the key.
func frQsUsable(p api.Provider) bool {
	if p.APIKey != "" || !slices.Contains(frQsKeyProviders, p.ID) {
		return true
	}
	d := provPredefByID(p.ID)
	return d == nil || (p.BaseURL != "" && p.BaseURL != d.baseURL) // a gateway of the user's own may need none
}

// frQsStands is the provider id as it is set up already, or nil.
func frQsStands(ctx context.Context, cl *api.Client, id string) *api.Provider {
	ps, err := cl.Providers(ctx)
	if err != nil {
		return nil
	}
	for i := range ps {
		if ps[i].ID == id {
			return &ps[i]
		}
	}
	return nil
}

// frQsRefusals are the words of the providers' own "wrong key" answers.
var frQsRefusals = []string{
	"unauthorized", "invalid api key", "invalid_api_key", "incorrect api key", "api key not valid", "api_key_invalid",
	"invalid x-api-key", "authentication_error", "authentication fails", "no auth credentials", "user not found",
}

// frQsKeyRefused is whether a failed try means the provider turned the key
// down, rather than a network that is down or a region it does not serve
// (a 403), whose own words say more.
func frQsKeyRefused(err error) bool {
	s := err.Error()
	var pe *api.ProvError
	if errors.As(err, &pe) {
		if pe.Status == http.StatusUnauthorized {
			return true
		}
		s += " " + pe.Details
	}
	s = strings.ToLower(s)
	return slices.ContainsFunc(frQsRefusals, func(w string) bool { return strings.Contains(s, w) })
}

// frQsGuess is the provider an API key looks like it is for, or "".
func frQsGuess(key string) string {
	k := strings.TrimSpace(key)
	switch {
	case strings.HasPrefix(k, "sk-ant-"):
		return "anthropic"
	case strings.HasPrefix(k, "sk-or-"):
		return "openrouter"
	case strings.HasPrefix(k, "AIza"):
		return "gemini"
	case strings.HasPrefix(k, "sk-proj-"), strings.HasPrefix(k, "sk-svcacct-"), strings.HasPrefix(k, "sk-admin-"):
		return "openai"
	case strings.HasPrefix(k, "sk-"):
		// DeepSeek's keys are sk- and 32 hex digits; OpenAI's legacy keys
		// are longer and mixed-case.
		if rest := k[3:]; len(rest) == 32 && strings.Trim(strings.ToLower(rest), "0123456789abcdef") == "" {
			return "deepseek"
		}
		return "openai"
	}
	return ""
}

// frQsPrefer ranks a provider's model ids: the first pattern a model id
// contains is its rank, and within a rank the later version (the
// larger id) comes first.
var frQsPrefer = map[string][]string{
	"anthropic":       {"sonnet", "opus", "haiku"},
	"claude-code-acp": {"sonnet", "opus", "haiku", "default"},
	"openai":          {"gpt-", "o4", "o3"},
	"codex-acp":       {"gpt-", "codex"},
	"gemini":          {"gemini-"},
	"openrouter":      {"anthropic/claude-sonnet", "openai/gpt-", "google/gemini-", "deepseek/"},
}

// frQsSkip are model kinds a chat never uses.
var frQsSkip = []string{"embed", "tts", "whisper", "dall-e", "image", "audio", "moderation", "realtime", "transcribe", "search", "rerank", "vision-preview"}

// frQsPickModels is the models to switch on: those matching the
// provider's preferences first, then the rest in the provider's order,
// at most frQsMaxModels.
func frQsPickModels(provider string, ids []string) []string {
	return frQsPickFrom(frQsPrefer[provider], ids, false)
}

// frQsPickFrom ranks ids by the first of prefer each contains, the latest
// version's plain model leading each rank. With each, the first of every
// rank comes before the second of any.
func frQsPickFrom(prefer, ids []string, each bool) []string {
	type ranked struct {
		id              string
		rank, pos, turn int
		version         float64
		plain           int
	}
	var rs []ranked
	seen := map[string]bool{}
	for i, id := range ids {
		low := strings.ToLower(id)
		if id == "" || seen[id] || slices.ContainsFunc(frQsSkip, func(w string) bool { return strings.Contains(low, w) }) {
			continue
		}
		seen[id] = true
		rank := len(prefer)
		for j, pat := range prefer {
			if strings.Contains(low, pat) {
				rank = j
				break
			}
		}
		r := ranked{id: id, rank: rank, pos: i}
		if rank < len(prefer) {
			r.version, r.plain = frQsVersion(low), frQsPlain(low)
		}
		rs = append(rs, r)
	}
	sort.SliceStable(rs, func(i, j int) bool {
		x, y := rs[i], rs[j]
		switch {
		case x.rank != y.rank:
			return x.rank < y.rank
		case x.rank == len(prefer):
			return x.pos < y.pos
		case x.version != y.version:
			return x.version > y.version
		case x.plain != y.plain:
			return x.plain < y.plain
		}
		return x.id > y.id
	})
	if each {
		for i := 1; i < len(rs); i++ {
			if rs[i].rank == rs[i-1].rank {
				rs[i].turn = rs[i-1].turn + 1
			}
			if rs[i].rank == len(prefer) { // no line of its own: last
				rs[i].turn = len(rs)
			}
		}
		sort.SliceStable(rs, func(i, j int) bool { return rs[i].turn < rs[j].turn })
	}
	var out []string
	for _, r := range rs {
		if len(out) == frQsMaxModels {
			break
		}
		out = append(out, r.id)
	}
	return out
}

// frQsProbe finds what this computer can already talk to, in the order
// the card shows it. A variable for the tests: what the test host has
// installed is not theirs to show.
var frQsProbe = frQsProbeHere

// frQsLook asks for it, off the UI thread. A server on another computer
// can't start this one's agents.
func (a *App) frQsLook() {
	if a.client == nil || a.client.Remote {
		return
	}
	probe, cl := frQsProbe, a.client
	go func() {
		found := probe(cl)
		a.update(func() {
			// Not the row being connected from under its spinner.
			st := &a.cv.qs
			if slices.Contains(st.found, st.busy) && !slices.Contains(found, st.busy) {
				return
			}
			st.found = found
		})
	}()
}

// frQsAgents are the coding agents a model can be had from, by the kind
// the server finds them as.
var frQsAgents = []struct{ kind, provider string }{
	{"agy", "antigravity-acp"}, {"codebuddy", "codebuddy-acp"},
}

func frQsProbeHere(cl *api.Client) []string {
	var out []string
	home, _ := os.UserHomeDir()
	if frQsHasBin("claude", home, ".local/bin/claude", ".claude/local/claude") {
		out = append(out, "claude-code-acp")
	}
	if fi, err := os.Stat(filepath.Join(home, ".codex", "auth.json")); err == nil && !fi.IsDir() {
		out = append(out, "codex-acp")
	}
	if frQsGet(magpieGatewayBaseURL+"/models", nil) {
		out = append(out, "magpie")
	}
	// The rest as the server finds them, by the PATH of the user's own
	// shell: an app started from the Dock has a short one.
	if cl != nil {
		ctx, cancel := context.WithTimeout(context.Background(), frQsAgentsWait)
		kinds, _ := cl.InstalledAgents(ctx)
		cancel()
		for _, x := range frQsAgents {
			if slices.Contains(kinds, x.kind) {
				out = append(out, x.provider)
			}
		}
	}
	if frQsHasBin("cursor-agent", home, ".local/bin/cursor-agent") {
		out = append(out, "cursor-acp")
	}
	// Gemini's CLI starts without an account and then has nothing to offer.
	if fi, err := os.Stat(filepath.Join(home, ".gemini", "oauth_creds.json")); err == nil && !fi.IsDir() && frQsHasBin("gemini", home, ".local/bin/gemini") {
		out = append(out, "gemini-acp")
	}
	if frQsGet("http://127.0.0.1:11434/api/tags", func(b []byte) bool {
		var r struct {
			Models []json.RawMessage `json:"models"`
		}
		return json.Unmarshal(b, &r) == nil && len(r.Models) > 0
	}) {
		out = append(out, "ollama")
	}
	return out
}

// frQsHasBin is whether a command is on PATH or at one of the places its
// installer puts it (a Finder-launched app has a short PATH).
func frQsHasBin(name, home string, homeRel ...string) bool {
	if _, err := exec.LookPath(name); err == nil {
		return true
	}
	var paths []string
	for _, r := range homeRel {
		paths = append(paths, filepath.Join(home, r))
	}
	if runtime.GOOS != "windows" {
		paths = append(paths, "/opt/homebrew/bin/"+name, "/usr/local/bin/"+name)
	} else {
		paths = append(paths, filepath.Join(home, "AppData", "Roaming", "npm", name+".cmd"))
	}
	for _, p := range paths {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return true
		}
	}
	return false
}

// frQsGet is whether a quick GET answers 200 (and ok accepts the body).
func frQsGet(url string, ok func([]byte) bool) bool {
	cl := &http.Client{Timeout: 800 * time.Millisecond}
	resp, err := cl.Get(url)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	if ok == nil {
		return true
	}
	var b []byte
	buf := make([]byte, 32<<10)
	for len(b) < 1<<20 {
		n, err := resp.Body.Read(buf)
		b = append(b, buf[:n]...)
		if err != nil {
			break
		}
	}
	return ok(b)
}
