package app

import (
	"embed"
	"encoding/json"

	"github.com/imranbru99/highlight-ai-alternative-source-code/internal/platform"
)

// The demo pictures show an invented till program and an invented shop.
//
//go:embed demo
var demo embed.FS

// Seed fills the demo workspace.
func Seed(a *platform.App, ws, owner int64) error {
	s := &service{a: a}
	db, now := a.DB, platform.Now()
	who := func(name string) int64 { return db.Int("SELECT id FROM users WHERE email=?", name+"@demo.test") }
	manager, editor := who("manager"), who("editor")
	var marks map[string]json.RawMessage
	b, err := demo.ReadFile("demo/marks.json")
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, &marks); err != nil {
		return err
	}
	groups := map[string]int64{}
	for _, g := range [][2]string{{"Kettle help", "Pictures for the staff handbook"}, {"Packing", "Orders and labels"}} {
		if groups[g[0]], err = db.Insert("collections", Row{"workspace_id": ws, "created_by": manager, "name": g[0], "about": g[1], "created_at": now - 9*day}); err != nil {
			return err
		}
	}
	ids := map[string]int64{}
	for _, p := range []struct {
		key, title, note, said, group string
		uid, team, ago                int64
	}{
		{"settings", "Settings, shop details", "Opening hours is the second line on the left.", "Shop details, Leaf and Lantern, Copper Row 12", "Kettle help", editor, 1, 6 * day},
		{"hours", "Sunday is closed", "", "Opening hours, Monday, Sunday, Closed", "Kettle help", editor, 1, 6*day - 300},
		{"sunday", "Sunday from 11 to 4", "", "Sunday, Open, 11:00 to 16:00, Save", "Kettle help", editor, 1, 6*day - 600},
		{"shop", "The new hours in the web shop", "It took about a minute until the page showed them.", "Visit us in Copper Row, Sunday 11:00 – 16:00", "Kettle help", editor, 1, 6*day - 900},
		{"week", "Tea sold per day", "Look at Thursday.", "Sold per day, Thursday 76, Saturday 58", "", owner, 0, 2 * day},
		{"delivery", "Order 1204, ready to pack", "Name, street and phone are covered.", "Order 1204, green tea, teapot, print label", "Packing", manager, 1, 26 * 3600},
		{"total", "Total is zero after removing a voucher", "", "Order 318, Sum 25.30, Total 0.00, Voucher SPRING was removed", "", editor, 1, 5 * 3600},
	} {
		base, err := demo.ReadFile("demo/" + p.key + ".png")
		if err != nil {
			return err
		}
		flat, _ := demo.ReadFile("demo/" + p.key + "-marked.png") // only pictures with marks have one
		id, err := s.add(ws, p.uid, Row{"title": p.title, "note": p.note, "said": p.said, "source": "window", "team": p.team, "collection": groups[p.group]}, base, flat, string(marks[p.key]))
		if err != nil {
			return err
		}
		if _, err := db.Run("UPDATE shots SET created_at=?,updated_at=? WHERE id=?", now-p.ago, now-p.ago, id); err != nil {
			return err
		}
		ids[p.key] = id
	}
	g := guide{Title: "Change the opening hours in Kettle", Intro: "The receipts and the web shop use the same hours, so you only change them once.", Steps: []step{
		{Shot: ids["settings"], Caption: "Open Settings, then Opening hours", Text: "You need the role Shop lead. Without it, Settings is missing at the top."},
		{Shot: ids["hours"], Caption: "Switch Sunday on", Text: "Press the switch in the last line."},
		{Shot: ids["sunday"], Caption: "Type the times and save", Text: "Use the 24-hour clock. Without Save nothing changes."},
	}}
	id, err := s.saveGuide(ws, editor, 0, 0, g, true, true)
	if err != nil {
		return err
	}
	g.Steps = append(g.Steps, step{Shot: ids["shop"], Caption: "Check the web shop", Text: "The page Visit us shows the new hours after about a minute."})
	if _, err := s.saveGuide(ws, manager, id, 1, g, true, true); err != nil {
		return err
	}
	for n, ago := range map[int64]int64{1: 5 * day, 2: 4 * day} {
		if _, err := db.Run("UPDATE guide_versions SET created_at=? WHERE guide_id=? AND n=?", now-ago, id, n); err != nil {
			return err
		}
	}
	if _, err := db.Run("UPDATE guides SET created_at=?,updated_at=? WHERE id=?", now-5*day, now-4*day, id); err != nil {
		return err
	}
	rep, err := db.Insert("reports", Row{"workspace_id": ws, "created_by": editor, "title": "Total shows 0.00 after a voucher is removed", "status": "looking", "severity": "blocking", "place": "Kettle 4.2, counter 1", "picture": ids["total"], "steps": "1. Scan three articles\n2. Enter the voucher SPRING\n3. Remove the voucher again", "expected": "The total is 25.30, the same as the sum.", "actual": "The total is 0.00. Cash and Card can still be pressed.", "created_at": now - 5*3600, "updated_at": now - 4*3600})
	if err != nil {
		return err
	}
	if _, err := db.Insert("reports", Row{"workspace_id": ws, "created_by": manager, "title": "Label prints the shelf instead of the street", "status": "fixed", "severity": "annoying", "place": "Kettle 4.1", "picture": ids["delivery"], "steps": "Open an order under To pack and press Print label.", "expected": "The street in the second line.", "actual": "The shelf number B4.", "created_at": now - 25*3600, "updated_at": now - 7200}); err != nil {
		return err
	}
	for _, m := range []Row{{"user_id": manager, "text": "Same on counter 2. Adding any article brings the total back.", "created_at": now - 4*3600}, {"user_id": editor, "text": "Until this is fixed we add a bag for 0.10 and take it out again.", "created_at": now - 3*3600}} {
		m["workspace_id"], m["report_id"] = ws, rep
		if _, err := db.Insert("remarks", m); err != nil {
			return err
		}
	}
	// a sample answer, so that the page has something to show without a model
	week, err := s.pixels(ids["week"], "flat")
	if err != nil {
		return err
	}
	if _, err := db.Insert("asks", Row{"workspace_id": ws, "user_id": owner, "shot_id": ids["week"], "question": "Which day sold most, and how much more than the next best?", "answer": "Thursday sold most, with 76 packs. The next best day is Saturday with 58, so Thursday is 18 packs ahead.", "dest": "sample answer, no model was asked", "state": "done", "x": 0, "y": 0, "w": 1440, "h": 900, "sent": week, "created_at": now - 2*day + 120, "done_at": now - 2*day + 125}); err != nil {
		return err
	}
	t := platform.Token(24)
	_, err = db.Insert("shares", Row{"workspace_id": ws, "user_id": owner, "guide_id": id, "token": a.Seal(t), "hash": platform.Hash(t), "until": now + 30*day, "opened": 4, "created_at": now - 3*day})
	return err
}
