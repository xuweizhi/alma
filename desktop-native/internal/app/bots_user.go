package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Who a bot talks with: a USER.md of its own, for a bot that answers
// somebody else's chat (Discord: Grex). Blank, it reads the owner's profile
// like every other bot. Folded until it holds something.

// botUserState is the selected bot's own USER.md.
type botUserState struct {
	botID   string
	draft   string
	saved   string
	save    botSave[string]
	offered bool // read, and this server and this bot have the file
}

// botsUser is the state for bot, reading the file the first time.
func (a *App) botsUser(st *botsSettingsState, bot *api.BotProfile) *botUserState {
	if st.user != nil && st.user.botID == bot.ID {
		return st.user
	}
	u := &botUserState{botID: bot.ID}
	st.user = u
	if a.client == nil || bot.IsDefault {
		return u
	}
	client, id := a.client, bot.ID
	a.botLane("user/"+id, func() func() {
		own, err := client.BotUser(a.ctx, id)
		return func() {
			if err != nil || own == nil {
				return // an older server, or unread: nothing to type over
			}
			u.draft, u.saved, u.offered = *own, *own, true
		}
	})
	return u
}

func (a *App) botsUserSection(c *ui.Context, p *theme.Palette, st *botsSettingsState, bot *api.BotProfile) {
	u := a.botsUser(st, bot)
	if !u.offered {
		return
	}
	T := i18n.T
	title := T("settings.bots.userTitle", "Who it talks with (USER.md)")
	sFold(c, p, "bot-user-"+bot.ID, title, nil, u.saved != "", func() {
		sBlock(c, p, func() {
			ui.Column(c).Gap(sgFieldY).Children(func() {
				botsArea(c.Key("ed-user"), p, &u.draft, T("settings.bots.userPlaceholder", "Their name, how to address them… Empty: your own profile.")).
					MinHeight(66).Label("USER.md")
			})
		})
	})
}
