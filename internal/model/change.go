package model

import "strings"

// The marks of CriticMarkup that tracked changes are written with.
const (
	insOpen, insClose = "{++", "++}"
	delOpen, delClose = "{--", "--}"
	subOpen, subClose = "{~~", "~~}"
	subArrow          = "~>"
)

// same reports whether two changes are written as one: of the same kind, by
// the same person on the same day. Word records each run of a change with
// its own time, so the time of day would split a sentence typed in one go.
func (c Change) same(o Change) bool {
	return c.Kind == o.Kind && c.Moved == o.Moved && c.who() == o.who() && c.day() == o.day()
}

// marks returns the CriticMarkup a change of this kind is written between.
func (c Change) marks() (open, close string) {
	if c.Kind == Deleted {
		return delOpen, delClose
	}
	return insOpen, insClose
}

// about returns who made the change and when, and whether it moved the
// text, on one line: "Ann Lee, 2026-01-05, moved". It is empty when the file
// says none of it. Nothing in it is escaped.
func (c Change) about() string {
	var parts []string
	for _, s := range []string{c.who(), c.day()} {
		if s != "" {
			parts = append(parts, s)
		}
	}
	if c.Moved {
		parts = append(parts, "moved")
	}
	return strings.Join(parts, ", ")
}

// attribution returns who made the change and when as a CriticMarkup
// comment, or "" when the file says neither. esc escapes the name for where
// it is written.
func (c Change) attribution(esc func(string) string) string {
	s := c.about()
	if s == "" {
		return ""
	}
	if who := c.who(); who != "" {
		s = esc(who) + s[len(who):]
	}
	return commentOpen + s + commentClose
}

// changed reports whether a tracked change touches any of the inlines.
func changed(in []Inline) bool {
	for i := range in {
		if in[i].Change.Kind != Unchanged {
			return true
		}
	}
	return false
}

// plainChanged returns the text of inlines that changes touch, as PlainText
// does, with the changes marked in CriticMarkup as Markdown marks them,
// since a change has to stay in its place in the line. Nothing is escaped:
// this is not Markdown.
func plainChanged(in []Inline) string {
	var sb strings.Builder
	for i := 0; i < len(in); {
		c := in[i].Change
		j := i + 1
		for j < len(in) && in[j].Change.same(c) && in[j].Kind != Comment {
			j++
		}
		text := func(part []Inline) string {
			var t strings.Builder
			for _, x := range part {
				switch x.Kind {
				case Text:
					t.WriteString(x.Text)
				case Break:
					if c.Kind == Deleted {
						t.WriteByte(' ')
					} else {
						t.WriteByte(x.Break.char())
					}
				case Object:
					if x.Object != nil {
						t.WriteString("[" + x.Object.Describe() + "]")
					}
				}
			}
			return t.String()
		}
		s := text(in[i:j])
		if c.Kind == Unchanged || in[i].Kind == Comment {
			sb.WriteString(s)
			i = j
			continue
		}
		core := strings.TrimSpace(s)
		lead := s[:strings.Index(s, core)]
		trail := s[len(lead)+len(core):]
		// A deletion straight followed by an insertion by the same person
		// on the same day is one substitution.
		if c.Kind == Deleted && !c.Moved && core != "" && trail == "" && j < len(in) {
			k := j + 1
			n := in[j].Change
			for k < len(in) && in[k].Change.same(n) && in[k].Kind != Comment {
				k++
			}
			if n.Kind == Inserted && !n.Moved && n.who() == c.who() && n.day() == c.day() && in[j].Kind != Comment {
				s2 := text(in[j:k])
				if core2 := strings.TrimSpace(s2); core2 != "" && strings.Index(s2, core2) == 0 {
					sb.WriteString(lead + subOpen + core + subArrow + core2 + subClose)
					sb.WriteString(c.attribution(func(s string) string { return s }))
					sb.WriteString(s2[len(core2):])
					i = k
					continue
				}
			}
		}
		switch {
		case core == "" && c.Kind == Deleted:
			// Deleted white space: the words on either side meet.
		case core == "":
			sb.WriteString(s)
		default:
			open, close := c.marks()
			sb.WriteString(lead + open + core + close)
			sb.WriteString(c.attribution(func(s string) string { return s }))
			sb.WriteString(trail)
		}
		i = j
	}
	return sb.String()
}
