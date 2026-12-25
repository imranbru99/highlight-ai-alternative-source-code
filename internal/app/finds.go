package app

import (
	"html"
	"html/template"
	"slices"
	"strings"
	"unicode"
)

// asked turns typed words into a full-text query. Every word must occur, as the start of a word.
func asked(q string) string {
	out := []string{}
	for _, w := range strings.FieldsFunc(q, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) }) {
		if len(out) < 12 {
			out = append(out, `"`+w+`"*`)
		}
	}
	return strings.Join(out, " ")
}

// unspaced reports whether a query uses a script without spaces between words, where word search finds little.
func unspaced(q string) bool {
	return strings.IndexFunc(q, func(r rune) bool {
		return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar)
	}) >= 0
}

const from, till = "\x02", "\x03"

// lit shows an excerpt with the found words marked. Everything else is escaped.
func lit(s string) template.HTML {
	return template.HTML(strings.NewReplacer(from, "<mark>", till, "</mark>").Replace(html.EscapeString(s)))
}

// around cuts a part of a text around a word. It counts letters, because some letters
// change their length in bytes between upper and lower case.
func around(s, word string) string {
	text, low := []rune(strings.Join(strings.Fields(s), " ")), func(rs []rune) []rune {
		out := make([]rune, len(rs))
		for i, r := range rs {
			out[i] = unicode.ToLower(r)
		}
		return out
	}
	w, all := low([]rune(word)), low(text)
	if len(w) == 0 {
		return string(text[:min(len(text), 120)])
	}
	for i := 0; i+len(w) <= len(all); i++ {
		if slices.Equal(all[i:i+len(w)], w) {
			a, b := max(0, i-50), min(len(text), i+len(w)+70)
			return string(text[a:i]) + from + string(text[i:i+len(w)]) + till + string(text[i+len(w):b])
		}
	}
	return string(text[:min(len(text), 120)])
}

func (s *service) find(ws, uid int64, q, kind string) ([]Row, error) {
	where, arg, cols := "", "", ""
	if unspaced(q) {
		where = `(f.title LIKE ? ESCAPE '\' OR f.body LIKE ? ESCAPE '\')`
		arg, cols = "%"+strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(q)+"%", "f.title AS head,f.body AS part"
	} else {
		if arg = asked(q); arg == "" {
			return nil, nil
		}
		where, cols = "finds MATCH ?", "highlight(finds,0,char(2),char(3)) AS head,snippet(finds,1,char(2),char(3),' … ',22) AS part"
	}
	args := []any{arg}
	if unspaced(q) {
		args = append(args, arg)
	}
	only := map[string]string{"pictures": " AND f.rowid%4=0", "guides": " AND f.rowid%4=1", "reports": " AND f.rowid%4=2"}[kind]
	order := " ORDER BY rank"
	if unspaced(q) {
		order = " ORDER BY f.rowid DESC"
	}
	rs, err := s.a.DB.All("SELECT f.rowid/4 AS id,f.rowid%4 AS kind,"+cols+" FROM finds f WHERE "+where+only+
		" AND CASE f.rowid%4 WHEN 0 THEN EXISTS(SELECT 1 FROM shots s WHERE s.id=f.rowid/4 AND "+mayShot+") WHEN 1 THEN EXISTS(SELECT 1 FROM guides g WHERE g.id=f.rowid/4 AND "+mayGuide+") ELSE EXISTS(SELECT 1 FROM reports r WHERE r.id=f.rowid/4 AND r.workspace_id=?) END"+order+" LIMIT 60",
		append(args, ws, uid, ws, uid, ws)...)
	if err != nil {
		return nil, err
	}
	for _, r := range rs {
		head, part := r.S("head"), r.S("part")
		if unspaced(q) {
			head, part = around(head, q), around(part, q)
		}
		r["Head"], r["Part"] = lit(head), lit(part)
		r["Kind"] = []string{"picture", "guide", "report"}[r.I("kind")]
		delete(r, "head")
		delete(r, "part")
	}
	return rs, nil
}

func (s *service) findRoutes() {
	s.a.Member("GET /app/find", "viewer", func(c *ctx) error {
		q := clean(c.F("q"), 200)
		rs, err := s.find(c.WSID(), c.UID(), q, c.F("kind"))
		if err != nil {
			return err
		}
		return c.Render("find", Row{"Title": "Search", "Q": q, "Kind": c.F("kind"), "Found": rs})
	})
}
