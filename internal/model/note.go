package model

import "strings"

// noteIndent is how far the lines of a footnote definition after its first
// are indented, which is what makes them part of it.
const noteIndent = "    "

// NoteName makes a name for a note from its mark: the mark without white
// space and without the characters that would end a Markdown footnote label,
// a code span, a tag or a table cell. It may be empty.
func NoteName(mark string) string {
	clean := func(r rune) rune {
		switch {
		case r == '^' || r == '[' || r == ']' || r == '\\' || r == '`' || r == '|' || r == '<' || r == '>':
			return -1
		case r <= ' ' || r == 0x7F || r == 0xA0 || r == 0xFFFD:
			return -1
		}
		return r
	}
	if strings.IndexFunc(mark, func(r rune) bool { return clean(r) < 0 }) < 0 {
		return mark
	}
	return strings.Map(clean, mark)
}

// noteRef writes a reference to the note of the given name.
func noteRef(name string) string {
	return "[^" + name + "]"
}

// name returns what the note is called in Markdown.
func (b Block) noteName() string {
	name := ""
	if b.Note != nil {
		name = NoteName(b.Note.Name)
	}
	if name == "" {
		name = NoteName(b.Label)
	}
	if name == "" {
		name = "note"
	}
	return name
}

// noteText writes a note as plain text: its mark, then its paragraphs, each
// on a line.
func (b Block) noteText() string {
	var sb strings.Builder
	sb.WriteString(b.Label)
	if b.Note == nil {
		return sb.String()
	}
	first := true
	for _, c := range b.Note.Blocks {
		if c.Kind == Note {
			continue
		}
		s := c.Text()
		if s == "" {
			continue
		}
		switch {
		case !first:
			sb.WriteByte('\n')
		case sb.Len() > 0:
			sb.WriteByte(' ')
		}
		first = false
		sb.WriteString(s)
	}
	return sb.String()
}

// noteMarkdown writes a note as a Markdown footnote definition. A note with
// nothing in it is not written.
func (b Block) noteMarkdown() string {
	if b.Note == nil {
		return ""
	}
	var body strings.Builder
	var mw MarkdownWriter
	table := false // the note begins with a table
	for _, c := range b.Note.Blocks {
		if c.Kind == Note {
			continue
		}
		if body.Len() == 0 {
			table = c.Kind == Table
		}
		body.WriteString(mw.Block(c))
	}
	if body.Len() == 0 {
		return ""
	}
	var sb strings.Builder
	sb.Grow(body.Len() + len(b.Note.Name) + 16)
	sb.WriteString(noteRef(b.noteName()))
	sb.WriteByte(':')
	if table {
		// A table cannot start in the middle of a line.
		sb.WriteString("\n\n" + noteIndent)
	} else {
		sb.WriteByte(' ')
	}
	// Every line after the first is indented. An empty line stays empty.
	rest := body.String()
	for {
		i := strings.IndexByte(rest, '\n')
		if i < 0 {
			sb.WriteString(rest)
			break
		}
		sb.WriteString(rest[:i+1])
		rest = rest[i+1:]
		if rest != "" && rest[0] != '\n' {
			sb.WriteString(noteIndent)
		}
	}
	return sb.String()
}
