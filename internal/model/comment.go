package model

import (
	"strings"
	"unicode/utf8"
)

const (
	// maxAuthor is how many characters of the name of a comment's author
	// are written. A name is whatever the file says, of any length.
	maxAuthor = 80
	// maxQuote is how many characters of the text a comment is about are
	// quoted in it, where the highlight does not show which text that is.
	maxQuote = 60
)

// The marks of CriticMarkup that a comment is written with: the text it is
// about is highlighted, and the comment follows it.
const (
	markOpen, markClose       = "{==", "==}"
	commentOpen, commentClose = "{>>", "<<}"
)

// who returns the name of the author on one line and of bounded length.
func (c *CommentData) who() string {
	s := strings.Join(strings.Fields(c.Author), " ")
	if utf8.RuneCountInString(s) > maxAuthor {
		s = string([]rune(s)[:maxAuthor]) + "…"
	}
	return s
}

// day returns the day the comment was written, or "" when the file does not
// say. The time of day is left out: Word writes the time on the author's
// machine and calls it UTC.
func (c *CommentData) day() string {
	if c.Date.IsZero() {
		return ""
	}
	return c.Date.Format("2006-01-02")
}

// body returns the content of the comment on one line. As Markdown it keeps
// the formatting and the links of its paragraphs; a table in a comment is
// its text.
func (c *CommentData) body(markdown bool) string {
	var sb strings.Builder
	for _, b := range c.Blocks {
		if b.Kind == Note {
			continue
		}
		var s string
		switch {
		case !markdown:
			s = strings.Join(strings.Fields(b.plain()), " ")
		case b.Kind == Table:
			s = escape(strings.Join(strings.Fields(b.plain()), " "), false)
		default:
			s = render(b.Inlines, false, false, flat)
			if b.Label != "" {
				s = strings.TrimSpace(escape(b.Label, false) + " " + s)
			}
		}
		if s == "" {
			continue
		}
		if sb.Len() > 0 {
			sb.WriteByte(' ')
		}
		sb.WriteString(s)
	}
	return sb.String()
}

// quote returns the start of the text the comment is about, when the
// highlight cannot show it: the text of another comment overlaps it, and the
// highlight is the text of both.
func (c *CommentData) quote() string {
	if !c.Overlaps || c.On == "" {
		return ""
	}
	r := []rune(c.On)
	if len(r) <= maxQuote {
		return c.On
	}
	// Cut at the end of a word, if that does not lose most of it.
	s := string(r[:maxQuote])
	if i := strings.LastIndexByte(s, ' '); i > len(s)/2 {
		s = s[:i]
	}
	return strings.TrimSpace(s) + "…"
}

// markdown writes the comment and its replies in CriticMarkup, each as a
// comment of its own: {>>Ann Lee, 2026-02-01, resolved: Check this.<<}. A
// reply says that it is one. A comment whose text overlaps the text of
// another says what it is about: {>>Ann Lee, 2026-02-01, on "the text":
// Check.<<}.
func (c *CommentData) markdown(sb *strings.Builder) {
	about := c.quote()
	one := func(c *CommentData, reply bool) {
		sb.WriteString(commentOpen)
		n := sb.Len()
		part := func(s string) {
			if s == "" {
				return
			}
			if sb.Len() > n {
				sb.WriteString(", ")
			}
			sb.WriteString(s)
		}
		part(escape(c.who(), false))
		part(c.day())
		switch {
		case reply:
			part("reply")
		case c.Resolved:
			part("resolved")
		}
		if !reply && about != "" {
			part(`on "` + escape(about, false) + `"`)
		}
		if body := c.body(true); body != "" {
			if sb.Len() > n {
				sb.WriteString(": ")
			}
			sb.WriteString(body)
		}
		sb.WriteString(commentClose)
	}
	one(c, false)
	for i := range c.Replies {
		one(&c.Replies[i], true)
	}
}

// critic returns the comment and its replies in CriticMarkup with nothing in
// it escaped, for a place where nothing is Markdown.
func (c *CommentData) critic() string {
	about := c.quote()
	var sb strings.Builder
	one := func(c *CommentData, reply bool) {
		sb.WriteString(commentOpen)
		line := c.line("", false, about)
		if reply {
			line = c.line("", true, "")
		}
		// Nothing can be escaped here, so text that reads like the end of
		// the comment is pulled apart.
		sb.WriteString(strings.ReplaceAll(line, commentClose, "<< }"))
		sb.WriteString(commentClose)
	}
	one(c, false)
	for i := range c.Replies {
		one(&c.Replies[i], true)
	}
	return sb.String()
}

// line returns the comment as plain text on one line: who wrote it and when,
// then what it says. what is "Comment" or "Reply", or empty to leave the
// word out and name a reply after the date. about is the text to say the
// comment is about, or empty.
func (c *CommentData) line(what string, reply bool, about string) string {
	var sb strings.Builder
	sb.WriteString(what)
	sep := func() {
		if sb.Len() > 0 {
			sb.WriteString(", ")
		}
	}
	if who := c.who(); who != "" {
		if what != "" {
			sb.WriteString(" by ")
		}
		sb.WriteString(who)
	}
	if day := c.day(); day != "" {
		sep()
		sb.WriteString(day)
	}
	switch {
	case reply && what == "":
		sep()
		sb.WriteString("reply")
	case !reply && c.Resolved:
		sep()
		sb.WriteString("resolved")
	}
	if about != "" {
		sep()
		sb.WriteString(`on "` + about + `"`)
	}
	if body := c.body(false); body != "" {
		if sb.Len() > 0 {
			sb.WriteString(": ")
		}
		sb.WriteString(body)
	}
	return sb.String()
}

// text writes the comment and its replies as plain text, a line for each:
// [Comment by Ann Lee, 2026-02-01, resolved: Check this.]
func (c *CommentData) text(sb *strings.Builder) {
	one := func(c *CommentData, what string) {
		if sb.Len() > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString("[" + c.line(what, what == "Reply", "") + "]")
	}
	one(c, "Comment")
	for i := range c.Replies {
		one(&c.Replies[i], "Reply")
	}
}

// eachComment calls f with every comment in the block, in reading order:
// those among its inlines, and those in the cells of a table.
func (b Block) eachComment(f func(*CommentData)) {
	for _, in := range b.Inlines {
		if in.Kind == Comment && in.Comment != nil {
			f(in.Comment)
		}
	}
	if b.Kind != Table || b.Table == nil {
		return
	}
	for _, row := range b.Table.Rows {
		for _, c := range row.Cells {
			for _, inner := range c.Blocks {
				inner.eachComment(f)
			}
		}
	}
}
