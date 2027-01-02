package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/bots"
	"github.com/yetone/alma/server-go/internal/cron"
	"github.com/yetone/alma/server-go/internal/genreg"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/threads"
	"github.com/yetone/alma/server-go/internal/threadshttp"
)

// A bot that applied is made by the yes, and says hello first in its chat.
func TestHiringABotOverHTTP(t *testing.T) {
	db, dir := openBotsServerTestDB(t)
	t.Setenv("ALMA_USER_DATA_DIR", dir)
	s := &Server{cfg: Config{DataDir: dir}, db: db, Registry: router.New(""), Cron: &cron.Service{}}
	s.Threads = threads.New(func() string { return "" }, "", nil, nil, nil)
	s.Threads.EnableControls(&threads.Controls{Gen: &genreg.Registry{}, DB: s.DB})
	s.Threads.LocalHub = func() bool { return true }
	s.initBots(&threadshttp.Service{DB: s.DB}, nil)
	s.recruits = s.newRecruit()

	do := func(method, path string, body any) map[string]any {
		t.Helper()
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		if err := s.Registry.Lookup(req).Handler(rec, req, raw, false); err != nil || rec.Code != 200 {
			t.Fatalf("%s %s: %d %v %s", method, path, rec.Code, err, rec.Body.String())
		}
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	p, err := s.Bots.Registry.Apply(bots.CreateBotInput{Name: "Magpie 设计师", Soul: "# Magpie 设计师\n"}, "这周六次都在改间距",
		bots.BotApplication{Project: "Magpie", Role: "designer", Title: "设计师", Duties: []string{"统一间距"}, Hello: "我先看看设置页？"})
	if err != nil {
		t.Fatal(err)
	}
	list := do("GET", "/api/bots", nil)
	got := list["proposals"].([]any)[0].(map[string]any)["application"].(map[string]any)
	if got["project"] != "Magpie" || got["title"] != "设计师" {
		t.Fatalf("application = %v", got)
	}
	if r := list["recruiting"].(map[string]any); r["enabled"] != true {
		t.Fatalf("recruiting = %v", r)
	}
	path := "/api/bots/proposals/" + p.ID
	do("POST", path, map[string]any{"decision": "deny"})
	do("POST", path, map[string]any{"decision": "reopen"})
	bot := do("POST", path, map[string]any{"decision": "approve", "overrides": map[string]any{"name": "小麦"}})["bot"].(map[string]any)
	dm, _ := bot["dmThreadId"].(string)
	if bot["name"] != "小麦" || dm == "" {
		t.Fatalf("hired = %v", bot)
	}
	var msg string
	if err := db.QueryRow(`SELECT message FROM chat_messages WHERE thread_id = ?`, dm).Scan(&msg); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(msg, "我先看看设置页？") || !strings.Contains(msg, `"assistant"`) {
		t.Errorf("first message = %s", msg)
	}
}

func TestWhatRecruitingReads(t *testing.T) {
	ctx := context.Background()
	db, dir := openBotsServerTestDB(t)
	s := &Server{cfg: Config{DataDir: dir}, db: db}
	now := time.Now().UTC()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	ws := func(id, name, path, parent string, temp bool) {
		var up any
		if parent != "" {
			up = parent
		}
		exec(`INSERT INTO workspaces (id, name, path, is_temporary, is_worktree, parent_workspace_id, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?)`,
			id, name, path, temp, parent != "", up, now.Format(time.RFC3339), now.Format(time.RFC3339))
	}
	ws("w1", "Magpie", "/w/magpie", "", false)
	ws("w2", "magpie-fix", "/wt/magpie-fix", "w1", false)
	ws("w3", "tmp", "/tmp/x", "", true)
	ws("w4", "Default", filepath.Join(dir, "workspaces", "default"), "", false)
	chat := func(id, title, ws, meta string, incognito bool, ago time.Duration) {
		at := now.Add(-ago).Format("2006-01-02T15:04:05.000Z")
		exec(`INSERT INTO chat_threads (id, title, workspace_id, metadata, is_incognito, created_at, updated_at) VALUES (?,?,?,?,?,?,?)`, id, title, ws, meta, incognito, at, at)
	}
	chat("a", "调整间距", "w1", "{}", false, time.Hour)
	chat("b", "修滚动", "w2", "{}", false, 2*time.Hour)
	chat("c", "随便聊聊", "w3", "{}", false, 3*time.Hour)
	chat("g", "晚饭吃什么", "w4", "{}", false, 4*time.Hour)
	for i := range 450 {
		chat(fmt.Sprint("r", i), "⏰ Cron: 看邮件", "w4", `{"isCron":true}`, false, time.Duration(i)*time.Minute)
	}
	chat("d", "秘密", "w1", "{}", true, time.Hour)
	chat("e", "很久以前", "w1", "{}", false, 40*24*time.Hour)
	chat("f", "设计师", "w1", `{"botDm":{"botId":"bot_1"}}`, false, time.Hour)

	got, err := s.recruitSessions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var said []string
	for _, x := range got {
		if x.Routine {
			x.Title += fmt.Sprint("×", x.Times)
		}
		said = append(said, x.Title+"@"+x.Project+x.Path)
	}
	if want := "看邮件×450@ 调整间距@Magpie/w/magpie 修滚动@Magpie/w/magpie 随便聊聊@ 晚饭吃什么@"; strings.Join(said, " ") != want {
		t.Errorf("read %q, want %q", said, want)
	}
	if w := s.recruitWorkspaces(ctx); len(w) != 1 || w["/w/magpie"].ID != "w1" {
		t.Errorf("workspaces = %v", w)
	}

	for raw, want := range map[string]bool{
		`{}`:                                    true,
		`{"general":{}}`:                        true,
		`{"general":{"botApplications":false}}`: false,
		`{"general":{"hiddenFeatures":["bots"]}}`: false,
	} {
		exec(`DELETE FROM app_settings`)
		exec(`INSERT INTO app_settings (id, settings_data, created_at, updated_at) VALUES ('default', ?, '', ?)`, raw, now.Format(time.RFC3339))
		if got := s.botApplicationsOn(); got != want {
			t.Errorf("%s: on = %v", raw, got)
		}
	}
}
