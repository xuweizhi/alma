package app

import (
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// A bot's page saves what is changed on it by itself: a choice at once, text
// once the typing rests. It had four Save buttons, one a file, beside groups
// that saved as they were clicked.

// botSave is one thing of the page that saves itself: the profile, or one of
// the bot's files.
type botSave[T comparable] struct {
	seen T // as last drawn, and since when
	at   time.Time

	sending bool // sent is on its way
	sent    T
	refused bool // bad was not taken: it is not sent again until it changes
	bad     T
}

// due is whether now has to be sent: it isn't what is saved, and it has
// stood for wait.
func (s *botSave[T]) due(c *ui.Context, now, saved T, wait time.Duration) bool {
	if now != s.seen || s.at.IsZero() {
		s.seen, s.at = now, c.Now()
	}
	if now == saved || s.sending || (s.refused && now == s.bad) {
		return false
	}
	if rest := wait - c.Now().Sub(s.at); rest > 0 {
		c.After(rest)
		return false
	}
	return true
}

// left is whether now has to be sent as its page is left: whatever is
// neither saved nor on its way, one refused before included.
func (s *botSave[T]) left(now, saved T) bool {
	return now != saved && !(s.sending && now == s.sent)
}

// botLanes runs what is asked of one bot's file in the order it was asked:
// two saves at once can land the wrong way round, and a page opened again
// must not read the file before its own save got there.
type botLanes map[string][]func()

func (a *App) botLane(key string, run func() (then func())) {
	if a.bots.lanes == nil {
		a.bots.lanes = botLanes{}
	}
	step := func() {
		go func() {
			then := run()
			a.update(func() {
				then()
				q := a.bots.lanes[key][1:]
				if len(q) == 0 {
					delete(a.bots.lanes, key)
					return
				}
				a.bots.lanes[key] = q
				q[0]()
			})
		}()
	}
	a.bots.lanes[key] = append(a.bots.lanes[key], step)
	if len(a.bots.lanes[key]) == 1 {
		step()
	}
}

// botSend saves v; ok runs on the UI thread with what send gave once it is
// kept. What was refused is said once, and stays as it was typed.
func botSend[T comparable, R any](a *App, st *botsSettingsState, s *botSave[T], lane string, v T, send func() (R, error), ok func(R)) {
	s.sending, s.sent, s.refused = true, v, false
	a.botLane(lane, func() func() {
		r, err := send()
		return func() {
			if s.sent == v {
				s.sending = false
			}
			if err != nil {
				s.refused, s.bad = true, v
				if a.settingsOpen {
					a.dataSToast(toastError, d6ErrText(err))
				} else {
					a.showError(d6ErrText(err))
				}
				return
			}
			st.savedAt = time.Now()
			ok(r)
		}
	})
}

// over is e as it can be saved, over what is saved now: trimmed, and with
// was's in the place of what is no name, no handle or no amount.
func (e botEdit) over(was botEdit) botEdit {
	trim := func(s *string, blank string) {
		if *s = strings.TrimSpace(*s); *s == "" {
			*s = blank
		}
	}
	trim(&e.name, was.name)
	trim(&e.slug, was.slug)
	trim(&e.avatar, "")
	trim(&e.color, "")
	trim(&e.desc, "")
	trim(&e.model, "")
	trim(&e.effort, "")
	trim(&e.budget, "")
	if _, ok := e.limit(); !ok {
		e.budget = was.budget
	}
	return e
}

// limit is the daily budget typed, nil for none.
func (e botEdit) limit() (usd any, ok bool) {
	if e.budget == "" {
		return nil, true
	}
	v, err := strconv.ParseFloat(e.budget, 64)
	return v, err == nil && v >= 0
}

// patch is what of e isn't was, as the server takes it. Only that: the rest
// may have been changed elsewhere since the page was read.
func (e botEdit) patch(was botEdit) map[string]any {
	out := map[string]any{}
	text := func(key, now, old string) {
		if now != old {
			out[key] = now
		}
	}
	text("name", e.name, was.name)
	text("slug", e.slug, was.slug)
	text("avatar", e.avatar, was.avatar)
	text("color", e.color, was.color)
	text("description", e.desc, was.desc)
	optional := func(key, now, old string) {
		if now == old {
			return
		}
		if now == "" {
			out[key] = nil
		} else {
			out[key] = now
		}
	}
	optional("model", e.model, was.model)
	optional("reasoningEffort", e.effort, was.effort)
	if e.budget != was.budget {
		out["dailyBudgetUsd"], _ = e.limit()
	}
	if e.enabled != was.enabled {
		out["enabled"] = e.enabled
	}
	if e.proactive != was.proactive {
		out["proactive"] = e.proactive
	}
	return out
}

// wait is how long e stands before it is saved: a choice isn't typed.
func (e botEdit) wait(was botEdit) time.Duration {
	was.model, was.effort, was.enabled, was.proactive = e.model, e.effort, e.enabled, e.proactive
	if e == was {
		return 0
	}
	return g3NumSettle
}

func (a *App) botsSaveProfile(st *botsSettingsState, botID string) {
	client, s, was := a.client, st.saves, st.base
	now := st.edit().over(was)
	patch := now.patch(was)
	if client == nil || len(patch) == 0 {
		return
	}
	if a.bots.edits == nil {
		a.bots.edits = map[string]botEdit{}
	}
	a.bots.edits[botID] = now
	botSend(a, st, s, "profile/"+botID, now, func() (*api.BotProfile, error) {
		b, err := client.UpdateBot(a.ctx, botID, patch)
		a.update(func() {
			if a.bots.edits[botID] == now {
				delete(a.bots.edits, botID)
			}
		})
		return b, err
	}, func(b *api.BotProfile) {
		a.botPut(b)
		if st.saves == s {
			// What was sent is what is saved: a server that writes it another
			// way would be sent the same thing for ever. Its way shows once
			// nobody is typing (botsSettle).
			st.base, st.kept, st.keptFor = now, botEditOf(b), now
		}
		a.botsChanged()
	})
}

// botsSettle shows the profile as the server kept it, once no field of it is
// being typed in and it is still what was sent. The fields never go back to
// the list: that is the old one until it is read again, and the next save
// would write it back (Discord: Ringe).
func (st *botsSettingsState) botsSettle(typing bool) {
	if typing {
		return
	}
	if st.keptFor != (botEdit{}) && st.edit().over(st.base) == st.keptFor {
		st.base = st.kept
		st.keptFor = botEdit{}
		st.fill(st.base)
		return
	}
	// A name or an amount left empty or wrong goes back to the saved one.
	if e := st.edit(); strings.TrimSpace(e.name) == "" || strings.TrimSpace(e.slug) == "" {
		st.editName, st.editSlug = e.over(st.base).name, e.over(st.base).slug
	} else if f := e.over(st.base); strings.TrimSpace(e.budget) != f.budget {
		st.editBudget = f.budget
	}
}

func (a *App) botsSaveSoul(st *botsSettingsState, botID string) {
	client, s, content := a.client, st.soulSave, st.soulDraft
	if client == nil {
		return
	}
	botSend(a, st, s, "soul/"+botID, content, func() (any, error) {
		return nil, client.UpdateBotSoul(a.ctx, botID, content)
	}, func(any) {
		if st.soulSave == s {
			st.soulSaved = content
		}
	})
}

func (a *App) botsSaveUser(st *botsSettingsState, u *botUserState) {
	client, content := a.client, u.draft
	if client == nil {
		return
	}
	botSend(a, st, &u.save, "user/"+u.botID, content, func() (any, error) {
		return nil, client.UpdateBotUser(a.ctx, u.botID, content)
	}, func(any) { u.saved = content })
}

func (a *App) botMemSave(st *botsSettingsState, m *botMemState) {
	client, content := a.client, m.draft
	if client == nil {
		return
	}
	botSend(a, st, &m.save, "memory/"+m.botID, content, func() (*api.BotMemory, error) {
		return client.PutBotMemory(a.ctx, m.botID, content)
	}, func(data *api.BotMemory) { m.data, m.saved = *data, content })
}

// botsAutosave saves what of the open page has stood long enough.
func (a *App) botsAutosave(c *ui.Context, st *botsSettingsState) {
	id := st.loadedBotID
	if id == "" || a.client == nil {
		return
	}
	if now := st.edit().over(st.base); st.saves.due(c, now, st.base, now.wait(st.base)) {
		a.botsSaveProfile(st, id)
	}
	if st.soulReady() && st.soulSave.due(c, st.soulDraft, st.soulSaved, g3NumSettle) {
		a.botsSaveSoul(st, id)
	}
	if u := st.user; u != nil && u.offered && u.save.due(c, u.draft, u.saved, g3NumSettle) {
		a.botsSaveUser(st, u)
	}
	if m := st.mem; m != nil && m.loaded && m.save.due(c, m.draft, m.saved, g3NumSettle) {
		a.botMemSave(st, m)
	}
}

// botsFlush saves what the page still holds as it is left.
func (a *App) botsFlush(st *botsSettingsState) {
	id := st.loadedBotID
	if id == "" || a.client == nil {
		return
	}
	if st.saves.left(st.edit().over(st.base), st.base) {
		a.botsSaveProfile(st, id)
	}
	if st.soulReady() && st.soulSave.left(st.soulDraft, st.soulSaved) {
		a.botsSaveSoul(st, id)
	}
	if u := st.user; u != nil && u.offered && u.save.left(u.draft, u.saved) {
		a.botsSaveUser(st, u)
	}
	if m := st.mem; m != nil && m.loaded && m.save.left(m.draft, m.saved) {
		a.botMemSave(st, m)
	}
}

// refused is whether something on the page was not taken.
func (st *botsSettingsState) refused() bool {
	return st.saves.refused || st.soulSave.refused ||
		(st.user != nil && st.user.save.refused) || (st.mem != nil && st.mem.save.refused)
}

// botsSavedFor is how long "Saved" stands after a save.
const botsSavedFor = 2 * time.Second

// botsSaved is the page's one word on its saving: Saved, for a moment, or
// that something was not, with Retry.
func (a *App) botsSaved(c *ui.Context, p *theme.Palette, st *botsSettingsState) {
	T := i18n.T
	if st.refused() {
		ui.Text(c, T("settings.bots.notSaved", "Not saved")).FontSize(textXs).LineHeight(lhXs).TextColor(p.Destructive).MaxLines(1).Shrink(0)
		if sButton(c.Key("again"), p, btnOutlineSm, T("common.retry", "Retry"), false).Clicked() {
			st.saves.refused, st.soulSave.refused = false, false
			if st.user != nil {
				st.user.save.refused = false
			}
			if st.mem != nil {
				st.mem.save.refused = false
			}
			c.Invalidate()
		}
		return
	}
	on := float32(0)
	if rest := botsSavedFor - c.Now().Sub(st.savedAt); rest > 0 {
		on = 1
		c.After(rest)
	}
	w := ui.Text(c.Key("saved"), T("settings.bots.saved", "Saved")).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).MaxLines(1).Shrink(0)
	w.Opacity(fadeValue(w, sItemActKey{}, on, hoverDuration)).Hidden(st.savedAt.IsZero())
}
