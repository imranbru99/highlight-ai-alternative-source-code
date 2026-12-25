package app

import (
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/imranbru99/highlight-ai-alternative-source-code/internal/platform"
)

var keepDays = []int64{0, 7, 30, 90, 365}

const (
	day = int64(86400)
	// a picture is in use while a guide or a report shows it, or a link to it is open
	unused = "s.keep=0 AND NOT EXISTS(SELECT 1 FROM guide_shots t WHERE t.shot_id=s.id) AND NOT EXISTS(SELECT 1 FROM reports r WHERE r.picture=s.id AND r.workspace_id=s.workspace_id) AND NOT EXISTS(SELECT 1 FROM shares l WHERE l.shot_id=s.id AND l.until>?)"
	stay   = 30 * day // for private things of a person who left the workspace
)

// ends says when a picture will be deleted by the rule of its workspace.
func (s *service) ends(x Row) (string, error) {
	r, err := s.a.DB.One("SELECT * FROM rules WHERE workspace_id=?", x.I("workspace_id"))
	if err != nil || r.I("days") == 0 {
		return "", err
	}
	if s.a.DB.Int("SELECT COUNT(*) FROM shots s WHERE s.id=? AND "+unused, x.I("id"), platform.Now()) == 0 {
		return fmt.Sprintf("Pictures are deleted after %d days here. This one stays while it is kept or in use.", r.I("days")), nil
	}
	at := max(x.I("updated_at")+r.I("days")*day, r.I("since")+day)
	return "Will be deleted on " + time.Unix(at, 0).UTC().Format("2 January 2006") + ", because nothing uses it.", nil
}

// sweep deletes what the rules say.
func (s *service) sweep(now time.Time) error {
	n := now.Unix()
	due := "SELECT s.id FROM shots s JOIN rules r ON r.workspace_id=s.workspace_id WHERE r.days>0 AND s.updated_at<?-r.days*86400 AND r.since<?-86400 AND " + unused
	if _, err := s.a.DB.Run("INSERT OR IGNORE INTO left_since(workspace_id,user_id,at) SELECT x.workspace_id,x.user_id,? FROM (SELECT workspace_id,user_id FROM shots UNION SELECT workspace_id,user_id FROM guides) x WHERE NOT EXISTS(SELECT 1 FROM members m WHERE m.workspace_id=x.workspace_id AND m.user_id=x.user_id)", n); err != nil {
		return err
	}
	if _, err := s.a.DB.Run("DELETE FROM left_since WHERE EXISTS(SELECT 1 FROM members m WHERE m.workspace_id=left_since.workspace_id AND m.user_id=left_since.user_id)"); err != nil {
		return err
	}
	const gone = " IN(SELECT x.id FROM %s x JOIN left_since e ON e.workspace_id=x.workspace_id AND e.user_id=x.user_id WHERE x.team=0 AND e.at<?)"
	work := s.a.DB.Int("SELECT EXISTS("+due+") OR EXISTS(SELECT 1 FROM asks WHERE state='ready' AND created_at<?) OR EXISTS(SELECT 1 FROM shares WHERE until<?) OR EXISTS(SELECT 1 FROM left_since WHERE at<?)", n, n, n, n-day, n-30*day, n-stay)
	if work == 0 {
		return nil
	}
	return s.secure(func(t *sql.Tx) error {
		for _, q := range []struct {
			q    string
			args []any
		}{
			{"DELETE FROM shots WHERE id IN(" + due + ")", []any{n, n, n}},
			{"DELETE FROM asks WHERE state='ready' AND created_at<?", []any{n - day}},
			{"DELETE FROM shares WHERE until<?", []any{n - 30*day}},
			{"DELETE FROM shots WHERE id" + fmt.Sprintf(gone, "shots"), []any{n - stay}},
			{"DELETE FROM guides WHERE id" + fmt.Sprintf(gone, "guides"), []any{n - stay}},
			{"DELETE FROM left_since WHERE at<?", []any{n - stay}},
		} {
			if _, err := t.Exec(q.q, q.args...); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *service) ruleRoutes() {
	a, db := s.a, s.a.DB
	a.Member("GET /app/rules", "viewer", func(c *ctx) error {
		r, err := db.One("SELECT * FROM rules WHERE workspace_id=?", c.WSID())
		if err != nil {
			return err
		}
		now := platform.Now()
		opts := []Row{}
		for _, d := range keepDays {
			o := Row{"days": d, "on": r.I("days") == d}
			if d > 0 {
				o["hit"] = db.Int("SELECT COUNT(*) FROM shots s WHERE s.workspace_id=? AND s.updated_at<? AND "+unused, c.WSID(), now-d*day, now)
			}
			opts = append(opts, o)
		}
		lim, err := s.space(c.WSID())
		if err != nil {
			return err
		}
		return c.Render("rules", Row{"Title": "Keep and delete", "Days": r.I("days"), "Options": opts, "MB": (db.Int("SELECT COALESCE(SUM(bytes),0) FROM shots WHERE workspace_id=?", c.WSID()) + 1<<20 - 1) >> 20, "Limit": lim,
			"Pictures": db.Int("SELECT COUNT(*) FROM shots WHERE workspace_id=? AND user_id=?", c.WSID(), c.UID()), "Guides": db.Int("SELECT COUNT(*) FROM guides WHERE workspace_id=? AND user_id=?", c.WSID(), c.UID()), "Links": db.Int("SELECT COUNT(*) FROM shares WHERE workspace_id=? AND user_id=?", c.WSID(), c.UID())})
	})
	a.Member("POST /app/rules", "manager", func(c *ctx) error {
		d := num(c.F("days"))
		if !slices.Contains(keepDays, d) || c.F("days") == "" {
			return fail("Choose one of the times.")
		}
		if _, err := db.Run("INSERT INTO rules(workspace_id,days,since) VALUES(?,?,?) ON CONFLICT(workspace_id) DO UPDATE SET days=excluded.days,since=excluded.since WHERE days<>excluded.days", c.WSID(), d, platform.Now()); err != nil {
			return err
		}
		c.Audit("rules.days", fmt.Sprint(d))
		if d == 0 {
			return c.Go("/app/rules", "Pictures stay until somebody deletes them.")
		}
		return c.Go("/app/rules", fmt.Sprintf("Unused pictures go after %d days. Nothing is deleted in the next 24 hours, so you can still change this.", d))
	})
	a.Member("POST /app/rules/forget", "viewer", func(c *ctx) error {
		if !strings.EqualFold(c.F("word"), "delete") {
			return c.Fail("/app/rules", "Type the word delete to confirm.")
		}
		if err := s.secure(func(t *sql.Tx) error {
			for _, q := range []string{"DELETE FROM asks", "DELETE FROM shares", "DELETE FROM guides", "DELETE FROM shots", "DELETE FROM remarks"} {
				if _, err := t.Exec(q+" WHERE workspace_id=? AND user_id=?", c.WSID(), c.UID()); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
		c.Audit("rules.forget", "All own pictures, guides, questions, links and comments")
		return c.Go("/app/rules", "Your pictures, guides, questions, links and comments in this workspace are deleted.")
	})
}
