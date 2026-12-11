package model

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Text returns the text of the block without formatting, with its label in
// front. A line break inside the block is a newline, and a page break a
// form feed; a NewPage block is a form feed alone. An embedded object is
// what it is, in square brackets: "[embedded Excel worksheet]".
//
// A table is one line for each row, with a tab between cells, so that every
// cell is in its column: a cell merged across columns is followed by as many
// tabs as it covers columns. The paragraphs of a cell are joined with a
// space. A table inside a cell follows the row it stands in.
//
// The mark of a footnote or an endnote is left out of the text that refers
// to it, so that the words on either side of it stay words: "rates rise each
// year", not "rates rise1 each year". A note is its mark and its text, with
// a newline between its paragraphs.
//
// A comment is a line after the text of the block it is attached to, in
// square brackets, with who wrote it and on what day, and a line after it
// for each reply: "[Comment by Ann Lee, 2026-02-01: Check this figure.]".
// The words of the block stay as they are. The comments in a table follow
// its rows.
func (b Block) Text() string {
	s := b.plain()
	if b.Kind == Note {
		// The blocks of a note bring their own comments.
		return s
	}
	var sb *strings.Builder
	b.eachComment(func(c *CommentData) {
		if sb == nil {
			sb = &strings.Builder{}
			sb.WriteString(s)
		}
		c.text(sb)
	})
	if sb == nil {
		return s
	}
	return sb.String()
}

// plain is Text without the comments.
func (b Block) plain() string {
	switch b.Kind {
	case NewPage:
		return "\f"
	case Table:
		var sb strings.Builder
		b.Table.text(&sb)
		return sb.String()
	case Note:
		return b.noteText()
	}
	text := PlainText
	if changed(b.Inlines) {
		text = plainChanged
	}
	if b.Label != "" {
		return b.Label + " " + text(b.Inlines)
	}
	return text(b.Inlines)
}

// Markdown returns the block as Markdown, without a newline at its end.
//
// A heading is written with as many # as its level, up to six, and the
// title of the document with one. Bold, italic and struck-out text use
// Markdown marks; superscript and subscript use the HTML tags sup and sub;
// text in a monospace font is a code span.
//
// An embedded object is an HTML comment that says what it is, "<!--
// embedded Excel worksheet -->", and so are a NewPage block, "<!-- page
// break -->", and a page break inside a paragraph. A comment that would
// start a line with more after it is followed by a line end, since Markdown
// would take the rest of that line as HTML.
//
// A list item is written as a bullet or numbered item when Markdown has
// the syntax for its label (see LabelKind), and otherwise as a paragraph
// that starts with its label. A block on its own does not know its place
// in a list, so it is not indented; MarkdownWriter nests items.
//
// A table is a pipe table, with its header row first. Markdown has no way to
// write a merged cell, a table within a cell or a second header row, so a
// table with any of these is written as an HTML table instead.
//
// A reference to a footnote or an endnote is written [^name], and the note
// as a footnote definition, "[^name]: text", with the paragraphs after its
// first indented by four spaces. Inside an HTML table the reference is
// written the same way, as text.
//
// A comment is written in CriticMarkup, where Word anchors it: the text it
// is about is highlighted, "{==text==}", and the comment follows,
// "{>>Ann Lee, 2026-02-01: Check this figure.<<}", with who wrote it and on
// what day. Each reply is a comment of its own straight after, marked
// "reply", and a comment marked as resolved says "resolved". A comment is one
// line: its paragraphs are joined with a space. Text of the document that
// looks like CriticMarkup has its brace escaped.
func (b Block) Markdown() string {
	switch b.Kind {
	case NewPage:
		return htmlComment(b.Break.String())
	case Table:
		var sb strings.Builder
		b.Table.markdown(&sb)
		return sb.String()
	case Note:
		return b.noteMarkdown()
	case Heading:
		return strings.Repeat("#", min(max(b.Level, 1), 6)) + " " + b.headingText()
	case Title:
		return "# " + b.headingText()
	case ListItem:
		switch {
		case b.LabelKind == LabelBullet:
			return "- " + inlines(b.Inlines, false, true)
		case b.numberMarker():
			return b.Label + " " + inlines(b.Inlines, false, true)
		}
	}
	if b.Label != "" {
		return escape(b.Label, true) + " " + inlines(b.Inlines, false, false)
	}
	return inlines(b.Inlines, false, true)
}

// headingText renders the content of a heading, which is one line. A
// heading is bold already, so bold is not marked in it.
func (b Block) headingText() string {
	s := inlines(b.Inlines, true, b.Label == "")
	if b.Label != "" {
		s = escape(b.Label, false) + " " + s
	}
	if strings.HasSuffix(s, "#") && !strings.HasSuffix(s, `\#`) {
		// A row of # at the end of a heading line is a closing sequence.
		s = s[:len(s)-1] + `\#`
	}
	return s
}

// The marks of inline formatting, in the order they nest: bold outermost.
type marks uint8

const (
	bold marks = 1 << iota
	italic
	strike
	super
	sub
	code
)

var nesting = [...]struct {
	m           marks
	open, close string
}{
	{bold, "**", "**"},
	{italic, "*", "*"},
	{strike, "~~", "~~"},
	{super, "<sup>", "</sup>"},
	{sub, "<sub>", "</sub>"},
}

type segment struct {
	text    string
	m       marks
	link    string
	isBrk   bool
	ref     string       // the name of a note referred to here
	raw     string       // markup written as it is: an HTML comment
	pad     bool         // raw is written with a space on either side
	mark    bool         // a comment is about this text
	comment *CommentData // a comment stands here
	chg     Change       // the tracked change this is part of, shown as marks
}

// lineMode says what a line break in the content becomes.
type lineMode int

const (
	// lines is a block of its own: a line break is a backslash and a new
	// line, and a space in a heading.
	lines lineMode = iota
	// cellLine is a cell of a table, which is one line: a line break is
	// <br>.
	cellLine
	// flat is one line with no markup for a line break, which is a space.
	flat
)

func segments(in []Inline, heading bool, mode lineMode) []segment {
	segs := make([]segment, 0, len(in))
	for _, x := range in {
		switch x.Kind {
		case Break:
			// A deleted line break is not one in the text: it is part of what
			// was deleted.
			switch {
			case mode == flat || heading && mode == lines || x.Change.Kind == Deleted:
				segs = append(segs, segment{text: " ", mark: x.Commented, chg: x.Change})
			case x.Break != LineBreak && mode == lines:
				// A page break in the middle of a paragraph is a comment in
				// it, and the paragraph goes on.
				segs = append(segs, segment{raw: htmlComment(x.Break.String()), pad: true, mark: x.Commented, chg: x.Change})
			default:
				segs = append(segs, segment{isBrk: true})
			}
			continue
		case Object:
			if x.Object == nil {
				continue
			}
			if mode == flat {
				// Inside a comment, which is CriticMarkup, as text.
				segs = append(segs, segment{text: "[" + x.Object.Describe() + "]", mark: x.Commented, chg: x.Change})
			} else {
				segs = append(segs, segment{raw: htmlComment(x.Object.Describe()), mark: x.Commented, chg: x.Change})
			}
			continue
		case NoteRef:
			if x.Note != "" {
				segs = append(segs, segment{ref: x.Note, mark: x.Commented, chg: x.Change})
			}
			continue
		case Comment:
			if x.Comment != nil {
				segs = append(segs, segment{comment: x.Comment})
			}
			continue
		}
		var m marks
		set := func(on bool, bit marks) {
			if on {
				m |= bit
			}
		}
		set(x.Bold && !heading, bold)
		set(x.Italic, italic)
		set(x.Strike, strike)
		set(x.Superscript, super)
		set(x.Subscript, sub)
		set(x.Code, code)
		segs = append(segs, segment{text: x.Text, m: m, link: x.Link, mark: x.Commented, chg: x.Change})
	}
	// White space between two parts of the same link belongs to the link.
	for i := range segs {
		if segs[i].isBrk || segs[i].ref != "" || segs[i].raw != "" || segs[i].comment != nil || strings.TrimSpace(segs[i].text) != "" {
			continue
		}
		segs[i].link = ""
		if i > 0 && i+1 < len(segs) && segs[i-1].link == segs[i+1].link {
			segs[i].link = segs[i-1].link
		}
	}
	return segs
}

// inlines renders the content of a block. start says that the content
// begins a line, where a few more characters are markup.
func inlines(in []Inline, heading, start bool) string {
	return render(in, heading, start, lines)
}

// render is inlines with one more choice: what a line break becomes.
func render(in []Inline, heading, start bool, mode lineMode) string {
	segs := segments(in, heading, mode)
	var sb strings.Builder
	lineStart := 0 // where the current line began in sb
	// after is the white space that ended a highlight. A comment on the
	// highlight comes before it, so that the comment touches its text.
	after := ""
	for i := 0; i < len(segs); {
		if segs[i].comment == nil && after != "" {
			sb.WriteString(after)
			after = ""
		}
		if segs[i].isBrk {
			trimTrailingSpace(&sb, lineStart)
			if mode == cellLine {
				sb.WriteString("<br>")
			} else {
				// A backslash at the end of a line is a line break.
				sb.WriteString("\\\n")
			}
			lineStart = sb.Len()
			i++
			continue
		}
		if segs[i].comment != nil {
			segs[i].comment.markdown(&sb)
			i++
			continue
		}
		// A stretch of text that a comment is about, or one that none is,
		// and that one change touches, or none.
		j := end(segs, i)
		atStart := mode == lines && sb.Len() == lineStart && (start || lineStart > 0)
		if segs[i].chg.Kind != Unchanged {
			// The marks of a change take the place of a highlight, which
			// CriticMarkup cannot nest them in.
			i, after = changeMarks(&sb, segs, i, j, atStart)
			continue
		}
		if !segs[i].mark {
			stretch(&sb, segs[i:j], atStart)
			i = j
			continue
		}
		// The highlight hugs the text, like every other mark, and what
		// follows its opening brace does not begin a line.
		var hl strings.Builder
		stretch(&hl, segs[i:j], false)
		inner := hl.String()
		core := strings.TrimSpace(inner)
		lead := inner[:strings.Index(inner, core)]
		if !atStart {
			sb.WriteString(lead)
		}
		if core != "" {
			sb.WriteString(markOpen + core + markClose)
			after = inner[len(lead)+len(core):]
		}
		i = j
	}
	s := strings.TrimRight(sb.String()+after, " \t")
	// An HTML comment that began the last line has nothing after it.
	if strings.HasSuffix(s, "-->\n") {
		s = s[:len(s)-1]
	}
	return s
}

// end returns where the stretch of segments that begins at i ends: at a line
// break, at a comment, or where the highlight or the change differs.
func end(segs []segment, i int) int {
	j := i
	for j < len(segs) && !segs[j].isBrk && segs[j].comment == nil && segs[j].mark == segs[i].mark && segs[j].chg.same(segs[i].chg) {
		j++
	}
	return j
}

// changeMarks writes the stretch of segments from i to j, which a tracked
// change touches, in CriticMarkup, followed by who made the change and when.
// A deletion followed straight by an insertion by the same person on the
// same day is one substitution. It returns where it stopped, and the white
// space that ended the stretch, which is written after anything that is
// attached to it. The marks hug the text, as bold does.
func changeMarks(sb *strings.Builder, segs []segment, i, j int, atStart bool) (int, string) {
	c := segs[i].chg
	split := func(from, to int) (lead, core, trail string) {
		var b strings.Builder
		stretch(&b, segs[from:to], false)
		s := b.String()
		core = strings.TrimSpace(s)
		lead = s[:strings.Index(s, core)]
		return lead, core, s[len(lead)+len(core):]
	}
	lead, core, trail := split(i, j)
	if atStart {
		lead = ""
	}
	esc := func(s string) string { return escape(s, false) }
	if c.Kind == Deleted && !c.Moved && core != "" && trail == "" && j < len(segs) && !segs[j].isBrk && segs[j].comment == nil {
		n := segs[j].chg
		if n.Kind == Inserted && !n.Moved && n.who() == c.who() && n.day() == c.day() {
			k := end(segs, j)
			if lead2, core2, trail2 := split(j, k); core2 != "" && lead2 == "" {
				sb.WriteString(lead + subOpen + core + subArrow + core2 + subClose + c.attribution(esc))
				return k, trail2
			}
		}
	}
	switch {
	case core == "" && c.Kind == Deleted:
		// Deleted white space: the words on either side meet.
		return j, ""
	case core == "":
		return j, lead + trail
	}
	open, close := c.marks()
	sb.WriteString(lead + open + core + close + c.attribution(esc))
	return j, trail
}

// stretch writes segments that have no line break and no comment among them:
// text, links, references to notes, objects and page breaks. atStart says
// that they begin a line.
func stretch(sb *strings.Builder, segs []segment, atStart bool) {
	from := sb.Len()
	newLine := false // what comes next begins a line
	for i := 0; i < len(segs); {
		if segs[i].ref != "" {
			sb.WriteString(noteRef(segs[i].ref))
			newLine = false
			i++
			continue
		}
		if raw := segs[i].raw; raw != "" {
			switch {
			case atStart && sb.Len() == from || newLine:
				// An HTML comment at the start of a line begins an HTML
				// block, which would take the rest of the line as HTML.
				// The rest goes on the next line.
				sb.WriteString(raw + "\n")
				newLine = true
			case segs[i].pad:
				sb.WriteString(" " + raw + " ")
			default:
				sb.WriteString(raw)
			}
			i++
			continue
		}
		j := i
		for j < len(segs) && segs[j].ref == "" && segs[j].raw == "" && segs[j].link == segs[i].link {
			j++
		}
		run := segs[i:j]
		lineStart := atStart && sb.Len() == from || newLine
		newLine = false
		if segs[i].link == "" {
			sb.WriteString(formatted(run, lineStart))
		} else if text := formatted(run, false); strings.TrimSpace(text) != "" {
			sb.WriteString("[" + text + "](" + destination(segs[i].link) + ")")
		}
		i = j
	}
}

func trimTrailingSpace(sb *strings.Builder, from int) {
	s := sb.String()
	t := strings.TrimRight(s[from:], " \t")
	if len(t) != len(s)-from {
		sb.Reset()
		sb.WriteString(s[:from] + t)
	}
}

// formatted renders segments that share a link, or have none, opening and
// closing the marks of bold, italic and so on as they change.
//
// Markdown wants a mark to touch the text it applies to: "**bold **text" is
// not bold. So white space at the edge of a formatted run is written outside
// its marks.
func formatted(segs []segment, atLineStart bool) string {
	var sb strings.Builder
	var open []int // indexes into nesting, in the order opened
	pending := ""  // white space not yet written
	closeTo := func(keep int) {
		for len(open) > keep {
			sb.WriteString(nesting[open[len(open)-1]].close)
			open = open[:len(open)-1]
		}
	}
	isOpen := func(i int) bool {
		for _, o := range open {
			if o == i {
				return true
			}
		}
		return false
	}
	for _, s := range segs {
		core := strings.TrimSpace(s.text)
		if core == "" {
			pending += s.text
			continue
		}
		lead := s.text[:strings.Index(s.text, core)]
		trail := s.text[len(lead)+len(core):]
		if atLineStart && sb.Len() == 0 {
			lead, pending = "", ""
		}
		// Keep the marks that go on, close the rest.
		keep := 0
		for keep < len(open) && s.m&nesting[open[keep]].m != 0 {
			keep++
		}
		closeTo(keep)
		sb.WriteString(pending)
		sb.WriteString(lead)
		start := atLineStart && sb.Len() == 0
		for i, n := range nesting {
			if s.m&n.m != 0 && !isOpen(i) {
				sb.WriteString(n.open)
				open = append(open, i)
			}
		}
		if s.m&code != 0 {
			sb.WriteString(codeSpan(core))
		} else {
			sb.WriteString(escape(core, start))
		}
		pending = trail
	}
	closeTo(0)
	sb.WriteString(pending)
	return sb.String()
}

// codeSpan wraps text in backticks: more of them than the text has in a
// row, and with a space of padding when the text itself begins or ends
// with one.
func codeSpan(s string) string {
	longest, run := 0, 0
	for _, r := range s {
		if r == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", longest+1)
	if strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`") {
		return fence + " " + s + " " + fence
	}
	return fence + s + fence
}

// destination writes a link address so that it cannot end the link early.
func destination(link string) string {
	return strings.NewReplacer(" ", "%20", "(", "%28", ")", "%29", "<", "%3C", ">", "%3E", "|", "%7C", "\n", "", "\r", "", "\t", "%20").Replace(link)
}

// escape protects the characters of s that Markdown would read as markup.
//
// It escapes only where a character would be taken as markup. Escaping
// every punctuation mark is always safe for a renderer, but it turns
// snake_case into snake\_case, which is worse to read and to search.
// atLineStart says that s begins a line, where a few more things are markup:
// a heading, a quotation, a list item, a rule.
func escape(s string, atLineStart bool) string {
	if !strings.ContainsAny(s, "\\`*_[]<&~#>+-=.)0123456789{") {
		return s
	}
	var sb strings.Builder
	sb.Grow(len(s) + 8)
	rest := s
	if atLineStart {
		rest = lineStart(&sb, s)
	}
	prev := rune(-1)
	if len(rest) < len(s) {
		prev, _ = utf8.DecodeLastRuneInString(s[:len(s)-len(rest)])
	}
	for i, r := range rest {
		next := rune(-1)
		if j := i + utf8.RuneLen(r); j < len(rest) {
			next, _ = utf8.DecodeRuneInString(rest[j:])
		}
		esc := false
		switch r {
		case '\\', '`', '*':
			esc = true
		case '_':
			// An underscore inside a word is not emphasis.
			esc = !(alnum(prev) && alnum(next))
		case '[':
			esc = next == '^'
		case ']':
			esc = next == '(' || next == '[' || next == ':'
		case '<':
			esc = unicode.IsLetter(next) || next == '/' || next == '!' || next == '?'
		case '&':
			esc = entity(rest[i:])
		case '~':
			// ~~ is struck-out text, and ~> parts the two halves of a
			// substitution in CriticMarkup.
			esc = prev == '~' || next == '~' || next == '>'
		case '{':
			// What would open a piece of CriticMarkup: {++ {-- {~~ {== {>>
			esc = criticMark(rest[i+1:], "+-~=>")
		case '}':
			// And what would close one: ++} --} ~~} ==} <<}
			esc = i >= 2 && criticMark(rest[i-2:], "+-~=<")
		}
		if esc {
			sb.WriteByte('\\')
		}
		sb.WriteRune(r)
		prev = r
	}
	return sb.String()
}

// lineStart writes the start of s escaped, if it is something that only
// counts at the start of a line, and returns the rest of s.
func lineStart(sb *strings.Builder, s string) string {
	// A line of nothing but = or - underlines the line before as a heading,
	// and three - make a rule.
	if t := strings.TrimSpace(s); t != "" && (strings.Trim(t, "=") == "" || strings.Trim(t, "- ") == "" || strings.Trim(t, "_ ") == "" && len(t) >= 3) {
		sb.WriteByte('\\')
		sb.WriteByte(s[0])
		return s[1:]
	}
	switch s[0] {
	case '#':
		n := 0
		for n < len(s) && s[n] == '#' {
			n++
		}
		if n <= 6 && (n == len(s) || s[n] == ' ' || s[n] == '\t') {
			sb.WriteString(`\#`)
			return s[1:]
		}
	case '>':
		sb.WriteString(`\>`)
		return s[1:]
	case '-', '+':
		if len(s) == 1 || s[1] == ' ' || s[1] == '\t' {
			sb.WriteByte('\\')
			sb.WriteByte(s[0])
			return s[1:]
		}
	}
	// "12. " and "12) " begin a numbered list item.
	n := 0
	for n < len(s) && n < 9 && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	if n > 0 && n < len(s) && (s[n] == '.' || s[n] == ')') && (n+1 == len(s) || s[n+1] == ' ' || s[n+1] == '\t') {
		sb.WriteString(s[:n])
		sb.WriteByte('\\')
		sb.WriteByte(s[n])
		return s[n+1:]
	}
	return s
}

// criticMark reports whether s starts with one of the given characters
// twice.
func criticMark(s, chars string) bool {
	return len(s) >= 2 && s[0] == s[1] && strings.IndexByte(chars, s[0]) >= 0
}

func alnum(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// entity reports whether s, which starts with an ampersand, starts with
// something Markdown would read as a character reference: &amp; or &#38;.
func entity(s string) bool {
	for i := 1; i < len(s) && i < 34; i++ {
		c := s[i]
		switch {
		case c == ';':
			return i > 1
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '#' && i == 1:
		default:
			return false
		}
	}
	return false
}

// htmlComment returns an HTML comment that holds s, which Markdown passes
// on and a renderer does not show. s is put on one line, and any "--" in it
// is made "-", so that it cannot end the comment early.
func htmlComment(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	for strings.Contains(s, "--") {
		s = strings.ReplaceAll(s, "--", "-")
	}
	return "<!-- " + s + " -->"
}
