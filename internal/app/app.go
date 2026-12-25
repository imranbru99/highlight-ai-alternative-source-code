package app

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/imranbru99/highlight-ai-alternative-source-code/internal/agent"
	"github.com/imranbru99/highlight-ai-alternative-source-code/internal/platform"
)

type (
	// Row is a database record.
	Row = platform.Row
	ctx = platform.Ctx
)

func fail(format string, args ...any) error {
	return platform.UserError(fmt.Sprintf(format, args...))
}

// A picture has its pixels in a table of its own, so that lists never load them. base is the
// picture after covering and cropping, flat has the marks painted in and is empty without marks.
const schema = `
CREATE TABLE IF NOT EXISTS shots(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, title TEXT NOT NULL, note TEXT NOT NULL DEFAULT '', said TEXT NOT NULL DEFAULT '', seen TEXT NOT NULL DEFAULT '', source TEXT NOT NULL DEFAULT 'file', w INTEGER NOT NULL, h INTEGER NOT NULL, bytes INTEGER NOT NULL DEFAULT 0, marks TEXT NOT NULL DEFAULT '[]', team INTEGER NOT NULL DEFAULT 0, keep INTEGER NOT NULL DEFAULT 0, collection_id INTEGER NOT NULL DEFAULT 0, version INTEGER NOT NULL DEFAULT 1, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_shots ON shots(workspace_id,created_at);
CREATE TABLE IF NOT EXISTS pixels(shot_id INTEGER PRIMARY KEY REFERENCES shots(id) ON DELETE CASCADE, base BLOB NOT NULL, flat BLOB, thumb BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS asks(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, shot_id INTEGER NOT NULL REFERENCES shots(id) ON DELETE CASCADE, kind TEXT NOT NULL DEFAULT 'ask', question TEXT NOT NULL, answer TEXT NOT NULL DEFAULT '', dest TEXT NOT NULL DEFAULT '', state TEXT NOT NULL DEFAULT 'ready', x INTEGER NOT NULL, y INTEGER NOT NULL, w INTEGER NOT NULL, h INTEGER NOT NULL, sent BLOB NOT NULL, created_at INTEGER NOT NULL, done_at INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS ix_asks ON asks(shot_id,user_id);
CREATE TABLE IF NOT EXISTS guides(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, title TEXT NOT NULL, body TEXT NOT NULL DEFAULT '', team INTEGER NOT NULL DEFAULT 0, n INTEGER NOT NULL DEFAULT 1, steps INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_guides ON guides(workspace_id,id);
CREATE TABLE IF NOT EXISTS guide_versions(id INTEGER PRIMARY KEY AUTOINCREMENT, guide_id INTEGER NOT NULL REFERENCES guides(id) ON DELETE CASCADE, n INTEGER NOT NULL, user_id INTEGER NOT NULL, data TEXT NOT NULL, created_at INTEGER NOT NULL, UNIQUE(guide_id,n));
CREATE TABLE IF NOT EXISTS guide_shots(guide_id INTEGER NOT NULL REFERENCES guides(id) ON DELETE CASCADE, shot_id INTEGER NOT NULL REFERENCES shots(id) ON DELETE CASCADE, PRIMARY KEY(guide_id,shot_id));
CREATE INDEX IF NOT EXISTS ix_guide_shots ON guide_shots(shot_id);
CREATE TABLE IF NOT EXISTS remarks(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, report_id INTEGER NOT NULL, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, text TEXT NOT NULL, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_remarks ON remarks(report_id);
CREATE TABLE IF NOT EXISTS shares(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, shot_id INTEGER REFERENCES shots(id) ON DELETE CASCADE, guide_id INTEGER REFERENCES guides(id) ON DELETE CASCADE, token TEXT NOT NULL, hash TEXT NOT NULL UNIQUE, pass TEXT NOT NULL DEFAULT '', until INTEGER NOT NULL, opened INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS rules(workspace_id INTEGER PRIMARY KEY REFERENCES workspaces(id) ON DELETE CASCADE, days INTEGER NOT NULL DEFAULT 0, since INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS left_since(workspace_id INTEGER NOT NULL, user_id INTEGER NOT NULL, at INTEGER NOT NULL, PRIMARY KEY(workspace_id,user_id));
CREATE VIRTUAL TABLE IF NOT EXISTS finds USING fts5(title, body, tokenize='unicode61 remove_diacritics 2');
CREATE TRIGGER IF NOT EXISTS shots_in AFTER INSERT ON shots BEGIN INSERT INTO finds(rowid,title,body) VALUES(new.id*4,new.title,new.note||' '||new.said||' '||new.seen); END;
CREATE TRIGGER IF NOT EXISTS shots_new AFTER UPDATE OF title,note,said,seen ON shots BEGIN UPDATE finds SET title=new.title, body=new.note||' '||new.said||' '||new.seen WHERE rowid=new.id*4; END;
CREATE TRIGGER IF NOT EXISTS shots_out AFTER DELETE ON shots BEGIN DELETE FROM finds WHERE rowid=old.id*4; UPDATE reports SET picture=0 WHERE picture=old.id AND workspace_id=old.workspace_id; END;
CREATE TRIGGER IF NOT EXISTS guides_in AFTER INSERT ON guides BEGIN INSERT INTO finds(rowid,title,body) VALUES(new.id*4+1,new.title,new.body); END;
CREATE TRIGGER IF NOT EXISTS guides_new AFTER UPDATE OF title,body ON guides BEGIN UPDATE finds SET title=new.title, body=new.body WHERE rowid=new.id*4+1; END;
CREATE TRIGGER IF NOT EXISTS guides_out AFTER DELETE ON guides BEGIN DELETE FROM finds WHERE rowid=old.id*4+1; END;
CREATE TRIGGER IF NOT EXISTS reports_in AFTER INSERT ON reports BEGIN INSERT INTO finds(rowid,title,body) VALUES(new.id*4+2,new.title,new.steps||' '||new.expected||' '||new.actual||' '||new.place); END;
CREATE TRIGGER IF NOT EXISTS reports_new AFTER UPDATE OF title,steps,expected,actual,place ON reports BEGIN UPDATE finds SET title=new.title, body=new.steps||' '||new.expected||' '||new.actual||' '||new.place WHERE rowid=new.id*4+2; END;
CREATE TRIGGER IF NOT EXISTS reports_out AFTER DELETE ON reports BEGIN DELETE FROM finds WHERE rowid=old.id*4+2; DELETE FROM remarks WHERE report_id=old.id; END;
CREATE TRIGGER IF NOT EXISTS collections_out AFTER DELETE ON collections BEGIN UPDATE shots SET collection_id=0 WHERE collection_id=old.id AND workspace_id=old.workspace_id; END;
`

type service struct {
	a    *platform.App
	bg   context.Context
	desk chan struct{} // places for questions that wait for a model
}

// Setup registers modules, pages and background work.
func Setup(bg context.Context, a *platform.App) error {
	s := &service{a: a, bg: bg, desk: make(chan struct{}, 4)}
	for _, m := range s.modules() {
		if err := a.AddResource(m); err != nil {
			return err
		}
	}
	if _, err := a.DB.Exec(schema); err != nil {
		return err
	}
	// removed words are overwritten in the search index, not only marked as gone
	if _, err := a.DB.Exec("INSERT INTO finds(finds,rank) VALUES('secure-delete',1)"); err != nil {
		return err
	}
	if _, err := a.DB.Run("UPDATE asks SET state='failed',answer='The server was restarted before the answer came. Nothing was counted.' WHERE state='waiting'"); err != nil {
		return err
	}
	s.pictureRoutes()
	s.askRoutes()
	s.guideRoutes()
	s.exportRoutes()
	s.shareRoutes()
	s.findRoutes()
	s.ruleRoutes()
	s.reportRoutes()
	s.apiRoutes()
	a.Dashboard = s.dashboard
	a.Every(bg, time.Minute, func(context.Context) {
		if err := s.sweep(time.Now()); err != nil {
			slog.Error("deleting old pictures", "err", err)
		}
	})
	return nil
}

func (s *service) dashboard(c *ctx) (string, Row, error) {
	ps, _, err := s.shots(c, "", 1, 8)
	if err != nil {
		return "", nil, err
	}
	gs, err := s.a.DB.All("SELECT g.*,u.name AS writer FROM guides g JOIN users u ON u.id=g.user_id WHERE "+mayGuide+" ORDER BY g.updated_at DESC,g.id DESC LIMIT 5", c.WSID(), c.UID())
	if err != nil {
		return "", nil, err
	}
	rs, err := s.a.DB.All("SELECT * FROM reports WHERE workspace_id=? AND status IN('open','looking') ORDER BY id DESC LIMIT 5", c.WSID())
	if err != nil {
		return "", nil, err
	}
	return "dash", Row{"Title": "Overview", "Shots": ps, "Guides": gs, "Reports": rs, "Model": dest(s.model(c.WSID()))}, nil
}

// secure runs fn in a transaction and then empties the write-ahead log. The database
// overwrites what it deletes, so nothing readable stays behind in its files.
func (s *service) secure(fn func(*sql.Tx) error) error {
	t, err := s.a.DB.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = t.Rollback() }()
	if err := fn(t); err != nil {
		return err
	}
	if err := t.Commit(); err != nil {
		return err
	}
	if _, err := s.a.DB.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		slog.Warn("checkpoint after a deletion", "err", err) // the next one catches up
	}
	return nil
}

func changed(t *sql.Tx, q string, args ...any) (int64, error) {
	r, err := t.Exec(q, args...)
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}

// model returns the endpoint of a workspace, or the shared one of the server.
func (s *service) model(ws int64) agent.Model {
	t := .2
	w, _ := s.a.DB.One("SELECT * FROM workspaces WHERE id=?", ws)
	if w.S("llm_base") != "" && w.S("llm_model") != "" {
		return agent.Model{Base: w.S("llm_base"), Name: w.S("llm_model"), Key: s.a.Open(w.S("llm_key")), AllowPrivate: s.a.Cfg.AllowPrivateNet, Temperature: &t, MaxTokens: 1500}
	}
	return agent.Model{Base: s.a.Cfg.LLMBase, Name: s.a.Cfg.LLMModel, Key: s.a.Cfg.LLMKey, AllowPrivate: true, Temperature: &t, MaxTokens: 1500}
}

// dest names the model and the machine that would receive a picture.
func dest(m agent.Model) string {
	if !m.Ready() {
		return ""
	}
	h := "an unknown address"
	if p, err := url.Parse(m.Base); err == nil && p.Host != "" {
		h = p.Host
	}
	return m.Name + " at " + h
}

// clean shortens a line of text and removes control characters.
func clean(s string, n int) string {
	return platform.Trunc(n, strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r <= 32 || r == 127 }), " "))
}

func plural(n int64, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
