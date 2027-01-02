package app

import (
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/lazyre"
)

// One try of the home card's (fr_quicksetup.go): a provider made or taken
// as it stands, its models read, one of them answering, the best few on,
// and the first the default.

// frQsCustom is the chip for a service of the user's own: an address and
// its key. Most providers added by hand are one (a relay station, a
// company's gateway, LM Studio), and there was no way to it but Settings.
const frQsCustom = "custom"

// frQsTests is how many models a try asks before it gives up: a service can
// list more than the key may use.
const frQsTests = 3

// frQsTestWait is how long each of them has to answer.
const frQsTestWait = 30 * time.Second

// frQsTry is one try to connect.
type frQsTry struct {
	id   string // busy on the card, and the provider of frQsPrefer
	name string // in "… didn't accept this key"
	how  string // analytics: "found", "key", "custom" or "enable"

	// open makes the provider, or switches on one that stands; undo puts it
	// back as it was.
	open func(ctx context.Context) (pr *api.ProvConfig, undo func(context.Context), err error)
	// bases are more addresses to read the models from, when the one it was
	// made with has none.
	bases []string
	keyed bool // a pasted key: a model has to answer with it
	done  func(failed string)
}

// frQsRun runs a try off the UI thread.
func (a *App) frQsRun(t frQsTry) {
	cl := a.client
	if cl == nil {
		return
	}
	st := &a.cv.qs
	st.busy, st.err = t.id, ""
	go func() {
		pr, undo, err := t.open(a.ctx)
		var chosen []string
		var avail []map[string]any
		if err == nil {
			chosen, avail, err = frQsModels(a.ctx, cl, pr, t)
			if err == nil {
				_, err = cl.ProvUpdateModels(a.ctx, pr.ID, chosen, avail)
			}
			if err != nil {
				undo(context.WithoutCancel(a.ctx))
			}
		}
		if err != nil {
			refused := t.keyed && frQsKeyRefused(err)
			a.update(func() { a.frQsFailed(t, err, refused) })
			return
		}
		a.update(func() {
			a.gb1Track("quick_setup_connected", map[string]any{"provider": t.id, "how": t.how}) // gb1_analytics.go
			a.frQsConnected(pr.ID + ":" + chosen[0])
			if t.done != nil {
				t.done("")
			}
		})
	}()
}

// frQsFailed says why a try failed.
func (a *App) frQsFailed(t frQsTry, err error, refused bool) {
	st := &a.cv.qs
	why, reason := "", "other"
	switch {
	case refused:
		reason = "refused"
		why = i18n.T("main.quickSetup.keyRefused", "{{provider}} didn't accept this key. Check that it's complete and still active.", "provider", t.name)
		if t.how == "key" {
			why += " " + i18n.T("main.quickSetup.keyElsewhere", "For a key from another service, choose Custom.")
		}
	case err == errNoModels:
		reason = "no_models"
		why = i18n.T("main.quickSetup.failed", "Couldn't connect: {{error}}", "error", i18n.T("main.quickSetup.noModels", "No models were found for this provider."))
	default:
		why = i18n.T("main.quickSetup.failed", "Couldn't connect: {{error}}", "error", err.Error())
	}
	// The kind of failure only: an error's own words can hold an address.
	a.gb1Track("quick_setup_failed", map[string]any{"provider": t.id, "how": t.how, "reason": reason})
	st.busy = ""
	a.cv.provDirty = true
	if t.done != nil {
		t.done(why)
		return
	}
	st.err = why
}

// frQsConnected makes model the default where there is none to keep, and
// the card's fields empty again.
func (a *App) frQsConnected(model string) {
	st := &a.cv.qs
	st.busy, st.key, st.pick, st.base = "", "", "", ""
	// With no model on, a default that stands is of one that is gone.
	if a.defaultModel == "" || a.modelsLoaded && len(a.models) == 0 {
		a.defaultModel = model
		chat := map[string]any{}
		if cur, ok := a.settingsTree["chat"].(map[string]any); ok {
			for k, v := range cur {
				chat[k] = v
			}
		}
		chat["defaultModel"] = model
		if a.settingsTree != nil {
			a.settingsTree["chat"] = chat
		}
		cl := a.client
		go func() { _ = cl.UpdateSettings(a.ctx, map[string]any{"chat": chat}) }()
	}
	a.provModelsChanged()
}

// frQsModels reads the provider's models and picks the ones to switch on,
// the one that answered first.
func frQsModels(ctx context.Context, cl *api.Client, pr *api.ProvConfig, t frQsTry) ([]string, []map[string]any, error) {
	ids, avail, err := frQsList(ctx, cl, pr.ID)
	for _, base := range t.bases {
		if err == nil || frQsKeyRefused(err) {
			break
		}
		if _, uerr := cl.ProvUpdate(ctx, pr.ID, map[string]any{"baseURL": base}); uerr != nil {
			return nil, nil, uerr
		}
		var again error
		if ids, avail, again = frQsList(ctx, cl, pr.ID); again == nil || frQsKeyRefused(again) {
			err = again
		}
	}
	if err != nil {
		return nil, nil, err
	}
	pick := frQsPickModels
	if provPredefByID(t.id) == nil {
		pick = frQsPickEach
	}
	chosen := pick(t.id, ids)
	if len(chosen) == 0 {
		return nil, nil, errNoModels
	}
	if !t.keyed {
		return chosen, avail, nil
	}
	// A pasted key is tried for real: the server answers a refused key's
	// model fetch with its built-in list (Anthropic's fallback), so a list
	// alone does not prove the key works. More than one model gets to
	// answer: a free Gemini key lists the Pro models and may not use them.
	var first error
	for i := range min(frQsTests, len(chosen)) {
		err := frQsTest(ctx, cl, pr.ID, chosen[i])
		if err == nil {
			m := chosen[i]
			chosen = append([]string{m}, slices.Delete(chosen, i, i+1)...)
			return chosen, avail, nil
		}
		if first == nil {
			first = err
		}
		if frQsKeyRefused(err) {
			return nil, nil, err
		}
	}
	return nil, nil, first
}

// frQsTest asks one model for a word.
func frQsTest(ctx context.Context, cl *api.Client, id, model string) error {
	ctx, cancel := context.WithTimeout(ctx, frQsTestWait)
	defer cancel()
	r, err := cl.ProvTest(ctx, id, model)
	switch {
	case err != nil:
		return err
	case r.Success:
		return nil
	case r.Error == "":
		return frQsErr("the key was refused")
	}
	return frQsErr(r.Error)
}

// frQsList is a provider's models: the ids a chat can use, and the whole
// list to keep.
func frQsList(ctx context.Context, cl *api.Client, id string) ([]string, []map[string]any, error) {
	r, err := cl.ProvFetchModels(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	var ids []string
	var avail []map[string]any
	if r.Models != nil {
		for _, m := range r.Models {
			// One that embeds is for memory; a chat can't use it.
			if caps, _ := m["capabilities"].(map[string]any); !provBool(caps["embedding"]) {
				ids = append(ids, provMID(m))
			}
			avail = append(avail, map[string]any{"id": provMID(m), "name": provMName(m), "isManual": false})
		}
	} else {
		for _, item := range r.Data {
			id, name := a2ModelIDName(item)
			ids = append(ids, id)
			avail = append(avail, map[string]any{"id": id, "name": name, "isManual": false})
		}
	}
	if len(ids) == 0 {
		if why := frQsWarning(r.Warning); why != "" {
			return nil, nil, frQsErr(why)
		}
		return nil, nil, errNoModels
	}
	return ids, avail, nil
}

// frQsWarning is why a service of the user's own listed no models, out of
// the server's "Could not list models from the provider (HTTP 401: …).
// Showing previously stored models — …".
func frQsWarning(s string) string {
	_, rest, ok := strings.Cut(s, "provider (")
	if !ok {
		return s
	}
	why, _, ok := strings.Cut(rest, "). Showing")
	if !ok {
		return s
	}
	return why
}

// frQsConnectCustom connects a service by its address, a key being optional
// (LM Studio and its like ask for none).
func (a *App) frQsConnectCustom(address, key string) {
	bases := frQsBases(address)
	if len(bases) == 0 || a.client == nil {
		return
	}
	cl := a.client
	format := "openai-chat"
	if strings.Contains(bases[0], "/anthropic") {
		format = "anthropic"
	}
	name := frQsHostName(bases[0])
	body := map[string]any{
		"name": name, "type": "custom", "apiKey": key, "baseURL": bases[0], "apiFormat": format,
		"useMaxCompletionTokens": false, "imageGenerationMode": "sync", "models": []string{}, "enabled": true,
		"customHeaders": nil, "icon": nil,
	}
	a.frQsRun(frQsTry{id: frQsCustom, name: name, how: "custom", keyed: true, bases: bases[1:],
		open: func(ctx context.Context) (*api.ProvConfig, func(context.Context), error) {
			pr, err := cl.ProvCreate(ctx, body)
			return pr, func(ctx context.Context) { _ = cl.ProvDelete(ctx, pr.ID) }, err
		}})
}

// frQsEnable switches models on for a provider that is set up and has none.
func (a *App) frQsEnable(pv api.Provider) {
	cl := a.client
	a.frQsRun(frQsTry{id: pv.ID, name: pv.Name, how: "enable",
		open: func(ctx context.Context) (*api.ProvConfig, func(context.Context), error) {
			if pv.Enabled {
				return &api.ProvConfig{ID: pv.ID}, func(context.Context) {}, nil
			}
			pr, err := cl.ProvUpdate(ctx, pv.ID, map[string]any{"enabled": true})
			return pr, func(ctx context.Context) { _, _ = cl.ProvUpdate(ctx, pv.ID, map[string]any{"enabled": false}) }, err
		}})
}

// frQsIsURL is whether what was pasted is an address and not a key.
func frQsIsURL(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

// frQsBases is the base URLs to try for a service's address as people have
// it: its page, its API's root, or a whole endpoint. Most serve under /v1,
// and one that answers any path with its web page would pass for the API
// without it, so /v1 comes first.
func frQsBases(raw string) []string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	if !frQsIsURL(s) {
		scheme := "https://"
		if h := strings.ToLower(s); strings.HasPrefix(h, "localhost") || strings.HasPrefix(h, "127.") ||
			strings.HasPrefix(h, "192.168.") || strings.HasPrefix(h, "10.") {
			scheme = "http://"
		}
		s = scheme + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return nil
	}
	u.RawQuery, u.Fragment = "", ""
	path := strings.TrimRight(u.Path, "/")
	for _, end := range []string{"/chat/completions", "/completions", "/responses", "/messages", "/models"} {
		path = strings.TrimSuffix(path, end)
	}
	u.Path = strings.TrimRight(path, "/")
	s = u.String()
	if provVersionTail.MatchString(s) || strings.Contains(u.Path, "/anthropic") {
		return []string{s}
	}
	if strings.Count(u.Path, "/") >= 2 { // a path of its own, likely whole
		return []string{s, s + "/v1"}
	}
	return []string{s + "/v1", s}
}

// frQsHostName names a provider after its address: "example.com" of
// https://api.example.com/v1.
func frQsHostName(base string) string {
	u, err := url.Parse(base)
	if err != nil {
		return base
	}
	h := u.Host
	for _, pre := range []string{"www.", "api."} {
		if rest, ok := strings.CutPrefix(h, pre); ok && strings.Contains(rest, ".") {
			h = rest
		}
	}
	return h
}

// frQsFamilies are the makers' model lines a service that carries many is
// offered by, one of each before a second of any.
var frQsFamilies = []string{"gpt-", "claude", "gemini", "deepseek", "glm", "kimi", "qwen", "grok", "minimax", "llama"}

// frQsPickEach is frQsPickModels for a service with everyone's models: the
// best of each line first, then the rest.
func frQsPickEach(_ string, ids []string) []string {
	return frQsPickFrom(frQsFamilies, ids, true)
}

// frQsVersion is the version in a model id: 4.5 of claude-sonnet-4-5-20250929,
// 5.1 of gpt-5.1-codex, 0 when it has none. A date is not one.
func frQsVersion(id string) float64 {
	for i := 0; i < len(id); i++ {
		if id[i] < '0' || id[i] > '9' {
			continue
		}
		j := i
		for j < len(id) && id[j] >= '0' && id[j] <= '9' {
			j++
		}
		if j-i > 2 { // a date, or a size
			i = j
			continue
		}
		v, end := id[i:j], j
		if j+1 < len(id) && (id[j] == '.' || id[j] == '-') {
			k := j + 1
			for k < len(id) && id[k] >= '0' && id[k] <= '9' {
				k++
			}
			if n := k - j - 1; n == 1 || n == 2 && id[j] == '.' {
				v, end = id[i:j]+"."+id[j+1:k], k
			}
		}
		if end < len(id) && id[end] == 'b' { // 70b is how big it is
			i = end
			continue
		}
		f, _ := strconv.ParseFloat(v, 64)
		return f
	}
	return 0
}

// frQsLesser are the words of a model that is not the one to start with:
// the dearest of its line, one for a special job, or its small one.
var frQsLesser = []string{"-codex", "-chat-latest", "-mini", "-nano", "-lite", "-flash", "-fast", "-air", "-thinking", "-high", "-low", "-medium", "-xhigh", "-max", "-free", ":free"}

// frQsDated is a model pinned to a day: gpt-5-2025-08-07.
var frQsDated = lazyre.New(`-\d{4}-\d{2}-\d{2}|-\d{8}|-\d{4}$`)

// frQsPlain is how far a model is from the plain one of its version.
func frQsPlain(id string) int {
	n := 0
	if frQsDated.MatchString(id) {
		n++ // the plain name stays with the latest
	}
	for _, w := range frQsLesser {
		if strings.Contains(id, w) {
			n += 2
		}
	}
	if strings.Contains(id, "gpt-") && strings.Contains(id, "-pro") {
		n += 4 // ten times the price, and minutes an answer
	}
	return n
}
