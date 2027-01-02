package bots

import (
	"context"
	"database/sql"
	"strings"
	"testing"
)

// A second bot from one template was refused, "Bot slug @designer is already
// in use", though nobody had typed a handle.
func TestTemplateMakesAsManyBotsAsAsked(t *testing.T) {
	ctx := context.Background()
	db, dir := openTestDB(t)
	reg := NewRegistry(func() *sql.DB { return db }, dir)
	make := func(in CreateBotInput) *BotProfile {
		t.Helper()
		b, err := reg.CreateBotFromTemplate(ctx, "designer", in)
		if err != nil {
			t.Fatalf("%+v: %v", in, err)
		}
		return b
	}
	for i, c := range []struct {
		in         CreateBotInput
		slug, soul string
	}{
		{CreateBotInput{}, "designer", "# Designer\n"},
		{CreateBotInput{}, "designer-2", "# Designer\n"},
		{CreateBotInput{Name: "Designer"}, "designer-3", "# Designer\n"},
		{CreateBotInput{Name: "Mia Chen"}, "mia-chen", "# Mia Chen\n"},
		{CreateBotInput{Name: "小美"}, "designer-4", "# 小美\n"}, // no letters for a handle
		{CreateBotInput{Name: "Mia Chen", Slug: "mia"}, "mia", "# Mia Chen\n"},
	} {
		b := make(c.in)
		if b.Slug != c.slug || !strings.HasPrefix(reg.ReadSoul(b), c.soul) {
			t.Errorf("%d: @%s, SOUL.md %.20q; want @%s, %q", i, b.Slug, reg.ReadSoul(b), c.slug, c.soul)
		}
	}
	// A handle someone typed is theirs to change.
	if _, err := reg.CreateBotFromTemplate(ctx, "designer", CreateBotInput{Slug: "mia"}); err == nil {
		t.Error("a typed handle that is taken was given to another bot")
	}
}

// A form filled in from a template shows the bot that it makes.
func TestTemplatesAreListedInTheUILanguage(t *testing.T) {
	ctx := context.Background()
	db, dir := openTestDB(t)
	reg := NewRegistry(func() *sql.DB { return db }, dir)
	lang := "zh-CN"
	reg.uiLang = func(context.Context) string { return lang }
	first := func() BotTemplate { return reg.ListTemplates(ctx)[0] }
	zh := first()
	if zh.ID != "designer" || zh.Name != "设计师" || !strings.Contains(zh.Description, "视觉方向") {
		t.Errorf("in Chinese it is %+v", zh)
	}
	b, err := reg.CreateBotFromTemplate(ctx, zh.ID, CreateBotInput{Name: zh.Name, Description: zh.Description})
	if err != nil || b.Name != zh.Name || b.Description != zh.Description || b.Slug != "designer" {
		t.Errorf("made %+v, %v", b, err)
	}
	if lang = "en"; first().Name != "Designer" {
		t.Errorf("in English it is %+v", first())
	}
}
