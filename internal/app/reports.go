package app

import (
	"database/sql"
	"fmt"
	"slices"

	"github.com/imranbru99/highlight-ai-alternative-source-code/internal/platform"
)

var states = []string{"open", "looking", "fixed", "closed"}

func (s *service) modules() []*platform.Resource {
	db := s.a.DB
	move := func(to, label string) platform.Action {
		return platform.Action{Name: to, Label: label, Min: "editor", Do: func(c *ctx, r Row) (string, error) {
			n, err := db.Changed("UPDATE reports SET status=?,updated_at=? WHERE id=? AND workspace_id=? AND status<>?", to, platform.Now(), r.I("id"), c.WSID(), to)
			if err != nil || n == 0 {
				return "Nothing changed.", err
			}
			if w := r.I("created_by"); w != c.UID() {
				s.tell(c.WSID(), w, "Report "+r.S("id")+" is now "+to, "/app/reports/"+r.S("id"))
			}
			return "The report is " + to + " now.", nil
		}}
	}
	return []*platform.Resource{
		{Key: "reports", Title: "Reports", Singular: "report", Desc: "What went wrong, with a picture of it. Reports are visible to the whole team.", Order: "CASE status WHEN 'open' THEN 0 WHEN 'looking' THEN 1 ELSE 2 END, id DESC",
			Fields: []platform.Field{
				{Name: "title", Label: "What is wrong", Type: "text", Required: true, List: true},
				{Name: "status", Label: "Status", Type: "select", Options: states, Default: "open", List: true},
				{Name: "severity", Label: "How bad", Type: "select", Options: []string{"small", "annoying", "blocking"}, Default: "annoying", List: true},
				{Name: "place", Label: "Program and version", Type: "text", List: true},
				{Name: "picture", Label: "Picture", Type: "number"},
				{Name: "steps", Label: "What you did, step by step", Type: "textarea"},
				{Name: "expected", Label: "What you expected", Type: "textarea"},
				{Name: "actual", Label: "What happened", Type: "textarea"},
			},
			Actions: []platform.Action{move("open", "Open again"), move("looking", "Looking into it"), move("fixed", "Fixed"), move("closed", "Close")},
			Check:   s.checkReport, Show: s.showReport},
		{Key: "collections", Title: "Collections", Singular: "collection", Desc: "Groups of pictures. Everybody sees the name, but only pictures that are shown to the team.", Order: "name",
			Fields: []platform.Field{{Name: "name", Label: "Name", Type: "text", Required: true, List: true}, {Name: "about", Label: "What belongs here", Type: "textarea", List: true}},
			Show: func(c *ctx, r Row) error {
				page := max(1, num(c.F("page")))
				rs, total, err := s.shots(c, r.S("id"), page, 24)
				if err != nil {
					return err
				}
				return c.Render("collection", Row{"Title": r.S("name"), "X": r, "Shots": rs, "Total": total, "Page": page, "Next": page + 1, "Prev": page - 1, "More": total > page*24})
			}},
	}
}

// tell notifies a person who still belongs to the workspace.
func (s *service) tell(ws, uid int64, text, href string) {
	if s.a.DB.Int("SELECT COUNT(*) FROM members WHERE workspace_id=? AND user_id=?", ws, uid) > 0 {
		s.a.Notify(uid, text, href)
	}
}

// checkReport makes sure that the team can see the picture of a report, and that its owner agreed to that.
func (s *service) checkReport(c *ctx, r Row) error {
	p := r.I("picture")
	if p == 0 {
		return nil
	}
	if id := r.I("id"); id > 0 && s.a.DB.Int("SELECT COUNT(*) FROM reports WHERE id=? AND workspace_id=? AND picture=?", id, c.WSID(), p) > 0 {
		return nil
	}
	x, err := s.shot(c.WSID(), c.UID(), p)
	if err == platform.ErrNotFound || (err == nil && !x.B("team") && c.R.Header.Get("Authorization") != "") {
		return fail("There is no picture with the number %d that the team can see.", p)
	}
	if err != nil || x.B("team") {
		return err
	}
	if c.F("show_picture") != "1" {
		return fail("This picture is private. Go back and tick “Show it to the team”, or choose another one.")
	}
	_, err = s.a.DB.Run("UPDATE shots SET team=1 WHERE id=? AND user_id=?", p, c.UID())
	return err
}

func (s *service) showReport(c *ctx, r Row) error {
	var pic Row
	if r.I("picture") > 0 {
		var err error
		if pic, err = s.shot(c.WSID(), c.UID(), r.I("picture")); err != nil && err != platform.ErrNotFound {
			return err
		}
	}
	rs, err := s.a.DB.All("SELECT r.*,u.name FROM remarks r JOIN users u ON u.id=r.user_id WHERE r.report_id=? AND r.workspace_id=? ORDER BY r.id", r.I("id"), c.WSID())
	if err != nil {
		return err
	}
	w, err := s.a.DB.One("SELECT name FROM users WHERE id=?", r.I("created_by"))
	if err != nil {
		return err
	}
	return c.Render("report", Row{"Title": r.S("title"), "X": r, "Pic": pic, "Remarks": rs, "Writer": w.S("name"), "States": states})
}

func (s *service) reportRoutes() {
	a, db := s.a, s.a.DB
	a.Member("POST /app/reports/{id}/remarks", "editor", func(c *ctx) error {
		r, err := a.Record("reports", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		text := platform.Trunc(5000, c.F("text"))
		if text == "" {
			return fail("Write something first.")
		}
		if _, err := db.Insert("remarks", Row{"workspace_id": c.WSID(), "report_id": r.I("id"), "user_id": c.UID(), "text": text, "created_at": platform.Now()}); err != nil {
			return err
		}
		here := "/app/reports/" + r.S("id")
		told := []int64{c.UID()}
		ws, err := db.All("SELECT DISTINCT user_id FROM remarks WHERE report_id=? UNION SELECT ?", r.I("id"), r.I("created_by"))
		if err != nil {
			return err
		}
		for _, w := range ws {
			if u := w.I("user_id"); !slices.Contains(told, u) {
				told = append(told, u)
				s.tell(c.WSID(), u, fmt.Sprintf("New comment on report %d", r.I("id")), here)
			}
		}
		return c.Go(here, "")
	})
	a.Member("POST /app/remarks/{id}/delete", "viewer", func(c *ctx) error {
		r, err := db.One("SELECT * FROM remarks WHERE id=? AND workspace_id=?", c.ID("id"), c.WSID())
		if err != nil {
			return err
		}
		if r == nil {
			return platform.ErrNotFound
		}
		if r.I("user_id") != c.UID() && !c.Can("manager") {
			return platform.ErrForbidden
		}
		if err := s.secure(func(t *sql.Tx) error {
			_, err := t.Exec("DELETE FROM remarks WHERE id=?", r.I("id"))
			return err
		}); err != nil {
			return err
		}
		return c.Go("/app/reports/"+r.S("report_id"), "Comment deleted.")
	})
}
