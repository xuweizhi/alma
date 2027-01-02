package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// botRoomModelKey is the model a member's turns in the room run on, as the
// server picks it (Orchestrator.botTurnModel): the bot's own, else the
// room's, else the default. from says which of the three.
func (a *App) botRoomModelKey(room *api.BotRoom, botID string) (key, from string) {
	if b := a.botByID(botID); b != nil && b.Model != nil {
		key, from = strings.TrimSpace(*b.Model), "own"
	}
	if key == "" {
		from = "room"
		if ts := a.states[room.ThreadID]; ts != nil && ts.data != nil {
			key = ts.data.Model
		}
		if t := a.threadByID(room.ThreadID); key == "" && t != nil {
			key = t.Model
		}
	}
	if key == "" {
		key, from = a.defaultModel, "default"
	}
	if key == "" {
		return "", ""
	}
	return key, from
}

// botRoomModelLine is that model and its harness, with where it comes from.
func (a *App) botRoomModelLine(room *api.BotRoom, botID string) string {
	key, from := a.botRoomModelKey(room, botID)
	harness, name := a.botRunsOn(key)
	if l := botRanLabel("", harness, name); l != "" {
		name = l
	}
	switch {
	case name == "":
		return ""
	case from == "own":
		return i18n.T("bots.room.modelOwn", "{{model}} · set on this bot", "model", name)
	case from == "room":
		return i18n.T("bots.room.modelRoom", "{{model}} · the room's model", "model", name)
	}
	return i18n.T("bots.room.modelDefault", "{{model}} · default model", "model", name)
}

// botRoomMemberTip is what a member says under the pointer: its name when the
// row has only its face, who it is, and what it speaks with.
func (a *App) botRoomMemberTip(c *ui.Context, p *theme.Palette, chip ui.Element, room *api.BotRoom, m *api.BotRoomMember, name string) {
	model, desc := a.botRoomModelLine(room, m.BotID), strings.TrimSpace(m.Description)
	if name == "" && model == "" && desc == "" {
		return
	}
	ui.TooltipBase(c, chip, func(tip ui.Element) {
		tipShadow(tip.MaxWidth(280).Padding(8, 10).Gap(3.25).Radius(radiusMd).Background(p.Popover).Border(1, p.Border), p)
		tip.Children(func() {
			if name != "" {
				ui.Text(c, name).FontSize(textXs).LineHeight(lhXs).FontWeight(600).TextColor(p.Foreground)
			}
			if desc != "" {
				ui.Text(c, desc).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).MaxLines(3).Ellipsis("…")
			}
			if model != "" {
				ui.Text(c, model).FontSize(textXs).LineHeight(lhXs).TextColor(p.Foreground)
			}
		})
	})
}
