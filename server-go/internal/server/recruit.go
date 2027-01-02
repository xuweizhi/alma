package server

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/bots"
	"github.com/yetone/alma/server-go/internal/herdr"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/recruit"
	"github.com/yetone/alma/server-go/internal/smartclassify"
)

// newRecruit is the look for positions the person's projects have open.
func (s *Server) newRecruit() *recruit.Service {
	ask := s.smartClassifyGenerate(s.newSmartClassifyGen())
	return &recruit.Service{
		Bots: func() *bots.Registry {
			if s.Bots == nil || s.DB() == nil {
				return nil
			}
			return s.Bots.Registry
		},
		Enabled:    s.botApplicationsOn,
		Collect:    s.recruitSessions,
		Workspaces: s.recruitWorkspaces,
		Language:   s.smartClassifyLanguage,
		StateFile:  filepath.Join(s.cfg.DataDir, "bot-recruiting.json"),
		Generate: func(ctx context.Context, system, prompt string) (string, error) {
			text, _, err := ask(ctx, system, prompt)
			if err == smartclassify.ErrNoModel {
				err = recruit.ErrNoModel
			}
			return text, err
		},
	}
}

// botApplicationsOn: general.botApplications, on unless switched off. Someone
// who doesn't show Bots at all gets no applicants.
func (s *Server) botApplicationsOn() bool {
	db := s.DB()
	if db == nil {
		return false
	}
	o := storedSettings(context.Background(), db)
	if o == nil {
		return true
	}
	g, ok := jsonx.AsObject(o.Val("general"))
	if !ok {
		return true
	}
	if hidden, ok := g.Val("hiddenFeatures").([]any); ok {
		for _, f := range hidden {
			if f == "bots" {
				return false
			}
		}
	}
	on, set := g.Val("botApplications").(bool)
	return on || !set
}

func (s *Server) recruitWorkspaces(ctx context.Context) map[string]recruit.Workspace {
	out := map[string]recruit.Workspace{}
	db := s.DB()
	if db == nil {
		return out
	}
	rows, err := db.QueryContext(ctx, `SELECT id, path, name FROM workspaces
		WHERE is_temporary = 0 AND is_worktree = 0 AND remote_host_id IS NULL AND archived_at IS NULL`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, path, name string
		if rows.Scan(&id, &path, &name) == nil && path != "" && filepath.Clean(path) != s.ownArchiveDir() {
			out[filepath.Clean(path)] = recruit.Workspace{ID: id, Name: name}
		}
	}
	return out
}

const recruitWindow = 15 * 24 * time.Hour

// recruitSessions is what the person worked on lately: their chats with Alma,
// the agent sessions open in Herdr, and the past ones in its projects. Titles
// and what was asked; incognito chats and those the app made itself are out.
func (s *Server) recruitSessions(ctx context.Context) ([]recruit.Session, error) {
	out, err := s.recruitChats(ctx)
	if err != nil {
		return nil, err
	}
	if rt := s.herdrRecruits; rt != nil {
		live, _, err := collectHerdrSmartSessions(rt)(ctx)
		if err != nil {
			return nil, err
		}
		for _, x := range live {
			if x.Agent == "" {
				continue
			}
			out = append(out, recruit.Session{ID: x.ID, Project: x.Workspace, Path: x.Folder, Agent: x.Agent, Title: x.Title, Ask: x.Snippet, At: time.UnixMilli(x.UpdatedAt)})
		}
		for _, o := range rt.PastChats() {
			out = append(out, recruit.Session{
				ID: strField(o, "id"), Project: strField(o, "workspace"), Path: strField(o, "folder"),
				Agent: strField(o, "agent"), Title: strField(o, "title"),
				At: time.UnixMilli(int64(jsonx.ToNumber(o.Val("last_active_at")))),
			})
		}
	}
	// Alma's own folder, "Default", is where chats in no project go.
	own := s.ownArchiveDir()
	for i := range out {
		if x := &out[i]; x.Path != "" && filepath.Clean(x.Path) == own {
			x.WorkspaceID, x.Project, x.Path = "", "", ""
		}
	}
	return out, nil
}

func (s *Server) recruitChats(ctx context.Context) ([]recruit.Session, error) {
	db := s.DB()
	if db == nil {
		return nil, nil
	}
	since := time.Now().Add(-recruitWindow)
	// A chat in a worktree is the project's the worktree was made from.
	rows, err := db.QueryContext(ctx, `
		SELECT t.id, COALESCE(t.title, ''), COALESCE(t.metadata, ''), COALESCE(t.updated_at, ''),
			COALESCE(p.id, w.id, ''), COALESCE(p.name, w.name, ''), COALESCE(p.path, w.path, ''),
			COALESCE(p.remote_host_id, w.remote_host_id, ''), COALESCE(w.is_temporary, 0)
		FROM chat_threads t
		LEFT JOIN workspaces w ON w.id = t.workspace_id
		LEFT JOIN workspaces p ON p.id = w.parent_workspace_id
		WHERE COALESCE(t.is_incognito, 0) = 0 AND t.updated_at >= ?
		ORDER BY t.updated_at DESC LIMIT 2000`, since.AddDate(0, 0, -1).UTC().Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []recruit.Session
	var ids []string
	runs := map[string]int{} // a routine's runs are one, the newest
	for rows.Next() {
		var x recruit.Session
		var meta, at, host string
		var temp bool
		if err := rows.Scan(&x.ID, &x.Title, &meta, &at, &x.WorkspaceID, &x.Project, &x.Path, &host, &temp); err != nil {
			return nil, err
		}
		if x.At = time.UnixMilli(parseTimeMillis(at)); x.At.Before(since) || s.lanes.Has(x.ID) || s.sideChats.Has(x.ID) {
			continue
		}
		if skip, _ := parseAlmaThreadMeta(meta); skip {
			continue
		}
		if temp {
			x.WorkspaceID, x.Project, x.Path = "", "", ""
		} else if host != "" {
			x.Path = ""
		}
		if x.Routine = strings.HasPrefix(x.Title, "⏰ Cron:"); x.Routine {
			x.Title = strings.TrimSpace(strings.TrimPrefix(x.Title, "⏰ Cron:"))
			key := x.Path + "\n" + x.Title
			if i, had := runs[key]; had {
				out[i].Times++
				continue
			}
			x.Times, runs[key] = 1, len(out)
		}
		if len(out) == 400 {
			break
		}
		out, ids = append(out, x), append(ids, x.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	asks, err := fetchAlmaThreadSnippets(ctx, db, ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Ask = strings.TrimSpace(asks[out[i].ID])
	}
	return out, nil
}

// recruitIn is the Herdr whose sessions are read too.
func (s *Server) recruitIn(rt *herdr.Runtime) { s.herdrRecruits = rt }
