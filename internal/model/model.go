// Package model is the document as the reader hands it on: a sequence of
// blocks, each a sequence of inline runs. The reader fills it from the file
// and the writers turn it into Markdown or plain text; neither knows about
// the other. The public package exports these types under the same names.
package model

import (
	"strings"
	"time"
	"unicode/utf8"
)

// BlockKind says what part a block plays in the document.
type BlockKind int

const (
	// Paragraph is body text, and anything not recognised as something
	// else.
	Paragraph BlockKind = iota
	// Heading is a section heading. Block.Level is its rank, from 1.
	Heading
	// Title is the title of the document: a paragraph in the Title style.
	Title
	// ListItem is a paragraph of a numbered or bulleted list. Block.Level
	// is its level in the list, from 1, and Block.Label its number or
	// bullet.
	ListItem
	// Table is a table. Block.Table holds its rows and cells, and
	// Block.Inlines is empty.
	Table
	// Note is a footnote or an endnote. It follows the block whose text
	// refers to it. Block.Label is its mark, Block.Note holds its content,
	// and Block.Inlines is empty.
	Note
	// NewPage is a page break, or a section break that starts a new page,
	// between two blocks. Block.Break says which. It has no content. There
	// are none unless page breaks are asked for.
	NewPage
)

func (k BlockKind) String() string {
	switch k {
	case NewPage:
		return "new page"
	case Heading:
		return "heading"
	case Title:
		return "title"
	case ListItem:
		return "list item"
	case Table:
		return "table"
	case Note:
		return "note"
	}
	return "paragraph"
}

// Block is one paragraph-level piece of the document: a paragraph of some
// kind, a table, or a footnote or endnote. A comment is not a block: it is
// part of the block whose text it is about.
type Block struct {
	Kind BlockKind
	// Level is the rank of a heading, from 1 for the highest to 9. It is
	// the outline level Word gives the paragraph, so it does not depend on
	// what the heading styles are called. For a list item it is the level
	// in the list, from 1 for the outermost to 9.
	Level int
	// Label is the number or bullet that Word shows in front of the
	// paragraph, worked out the way Word counts: "4.2", "(b)", "iii.",
	// "Article VII", "•". List items have one, and so do headings numbered
	// through their style. It is empty for a paragraph that is not
	// numbered, and for a list level that shows no label.
	//
	// For a note it is the mark that Word shows in the text and in front of
	// the note: "3", "iv", "*".
	//
	// Text writes the label in front of the content, and so does Markdown
	// for everything but a note. A heading path includes it. Inlines does
	// not hold it.
	Label string
	// LabelKind says how Markdown writes the label of a list item.
	LabelKind LabelKind
	// Style is the name of the paragraph style, as Word shows it: "Normal",
	// "heading 1", "Quote". It is empty when the paragraph names no style
	// or the style is not defined.
	Style string
	// Alignment is the paragraph's w:jc value, set on the paragraph or
	// inherited from its style. It is empty when neither sets it.
	Alignment string
	// Path is the headings the block stands under, outermost first: for a
	// paragraph in section 3.2, the text of heading 3 and of heading 3.2.
	// For a heading it is the headings above it. The slice is shared
	// between blocks and must not be changed. A block inside a table cell
	// has no path of its own; it stands where its table stands.
	Path []string
	// Inlines is the content of the block, in reading order. A table has
	// none, and neither has a note. A comment on the text is one of the
	// inlines, of kind Comment, at the end of the text it is about.
	Inlines []Inline
	// Table is the rows of a Table block, and nil for any other kind.
	Table *TableData
	// Note is the content of a Note block, and nil for any other kind.
	Note *NoteData
	// Break is what a NewPage block is: a page break or a section break.
	Break BreakKind
	// Story says where the block is: in the text of the document, which is
	// the zero value, or in a header or a footer.
	Story Story
}

// Story says which part of the document a block belongs to.
type Story int8

const (
	// MainStory is the text of the document, and its notes.
	MainStory Story = iota
	// HeaderStory is a header: the text at the top of each page.
	HeaderStory
	// FooterStory is a footer: the text at the bottom of each page.
	FooterStory
)

func (s Story) String() string {
	switch s {
	case HeaderStory:
		return "header"
	case FooterStory:
		return "footer"
	}
	return "main"
}

// BreakKind says what a break is.
type BreakKind int8

const (
	// LineBreak is a line break: the text goes on on the next line.
	LineBreak BreakKind = iota
	// PageBreak is a page break: the text goes on on the next page.
	PageBreak
	// SectionBreak is a section break: a new section starts on the next
	// page.
	SectionBreak
	// SectionOddPage is a section break after which the new section starts
	// on the next odd page.
	SectionOddPage
	// SectionEvenPage is a section break after which the new section starts
	// on the next even page.
	SectionEvenPage
)

func (k BreakKind) String() string {
	switch k {
	case PageBreak:
		return "page break"
	case SectionBreak:
		return "section break (next page)"
	case SectionOddPage:
		return "section break (odd page)"
	case SectionEvenPage:
		return "section break (even page)"
	}
	return "line break"
}

// ObjectData is an object of another program that the document embeds or
// links to (OLE), such as a worksheet, a drawing or an equation made with an
// older equation editor, or a chart or a SmartArt diagram. Its content is not
// read; the text says that it is there and what it is.
type ObjectData struct {
	// Name says what the object is, in words: "Excel worksheet", "Visio
	// drawing", "equation (MathType)". For a kind of object the reader does
	// not know, it is the ProgID.
	Name string
	// ProgID names the program and the kind of object as the file states it,
	// such as "Excel.Sheet.12". It may be empty.
	ProgID string
	// Title is what the document says the object shows, or empty.
	Title string
	// Equation reports that the object is an equation.
	Equation bool
	// Linked reports that the object is kept in another file, which the
	// document refers to and the reader does not open.
	Linked bool
	// Drawing reports that the object is a chart or a SmartArt diagram,
	// which Word draws itself, and not an object of another program. Its
	// Name is "chart" or "SmartArt diagram", and its ProgID is empty.
	Drawing bool
}

// Describe returns what the object is, on one line: "embedded Excel
// worksheet", "linked Word document: Annual report", "equation (MathType)",
// "chart: Sales by region".
func (o *ObjectData) Describe() string {
	s := o.Name
	switch {
	case o.Equation, o.Drawing:
	case o.Linked:
		s = "linked " + s
	default:
		s = "embedded " + s
	}
	if o.Title != "" {
		s += ": " + o.Title
	}
	return clip(s, maxDescribe)
}

// maxDescribe bounds the description of an object, in characters.
const maxDescribe = 200

// clip puts s on one line, with runs of white space as one space, and cuts
// it to at most max characters, with "…" when something was cut.
func clip(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > max {
		s = string([]rune(s)[:max]) + "…"
	}
	return s
}

// NoteData is the content of a Note block: a footnote or an endnote.
type NoteData struct {
	// Name is what the note is called in Markdown: the text refers to it as
	// [^Name]. It is the mark of the note, Block.Label, wherever that is
	// enough to tell the notes of a document apart. Where two notes have
	// the same mark, as when footnotes and endnotes are both numbered 1, 2,
	// 3, the later one has a number added: "1-2". It has no white space and
	// none of the characters ^, [ and ].
	Name string
	// Endnote reports that the note is an endnote, which Word shows at the
	// end of the document or of a section. Otherwise it is a footnote.
	Endnote bool
	// Blocks is the content of the note: paragraphs, list items and tables.
	// A heading in a note is a paragraph.
	Blocks []Block
}

// CommentData is a comment that someone attached to the text, as Word shows
// it in the margin, with the replies to it.
type CommentData struct {
	// Author is the name of the person who wrote the comment, and Initials
	// their initials, as the file states them. Either may be empty.
	Author, Initials string
	// Date is when the comment was written, as the file states it, and zero
	// when it does not. Word writes the time of day on the author's machine
	// and marks it as UTC, so only the day can be relied on.
	Date time.Time
	// Resolved reports that the comment, with its replies, was marked as
	// resolved. A reply does not have a state of its own.
	Resolved bool
	// On is the text the comment is about, as plain text on one line. It is
	// empty for a comment attached to a place and not to text, and for a
	// reply, which is about what its comment is about. Text that is not
	// shown, such as deleted text, is not part of it. At most 500 characters
	// are kept, and "…" at the end says that there was more.
	On string
	// Overlaps reports that the text of another comment overlaps the text
	// of this one without being the same text, so that the marks on the
	// text (Inline.Commented) do not show which text is whose. Markdown then
	// writes what the comment is about into the comment. Two comments on
	// the very same text do not overlap in this sense.
	Overlaps bool
	// Blocks is the content of the comment: paragraphs, list items and
	// tables. A heading in a comment is a paragraph.
	Blocks []Block
	// Replies is the replies to the comment, in the order they were
	// written. A reply to a reply is a reply to the comment the thread
	// began with, as it is in Word, so a reply has no replies itself.
	Replies []CommentData
}

// TableData is the content of a Table block: its rows, each cell placed on
// the grid of columns that the table's cells line up on.
type TableData struct {
	// Columns is the number of columns of the grid.
	Columns int
	// Rows is the rows from top to bottom. A row whose cells are all
	// covered by cells merged down from above has no cells.
	Rows []Row
	// Continued reports that this block carries on the table of the block
	// before it. A table of several thousand rows is handed on in parts,
	// so that it need not be held in memory whole. Each part starts with
	// the table's header rows again, as each page of the table does in
	// Word.
	Continued bool
}

// Row is one row of a table.
type Row struct {
	// Header reports that the row is a header row: one of the rows at the
	// top of the table that Word repeats on each page, or the first row of
	// a table whose style sets its first row apart.
	Header bool
	// Cells is the cells that begin in this row, from left to right. A
	// cell merged down from a row above is not repeated.
	Cells []Cell
}

// Cell is one cell of a table.
type Cell struct {
	// Col is the grid column the cell starts in, from 0. Columns that no
	// cell of a row covers are empty space: the row is indented, or
	// shorter than the table is wide.
	Col int
	// ColSpan and RowSpan are the columns and rows the cell covers, 1 for
	// a cell that is not merged.
	ColSpan, RowSpan int
	// Blocks is the content of the cell: paragraphs, list items, and
	// tables nested in it. A heading in a cell keeps its kind, but does
	// not open a section of the document. A numbered paragraph with no
	// text is kept, since its number is often all a cell holds.
	Blocks []Block
}

// LabelKind says how Markdown writes the label of a list item.
type LabelKind int

const (
	// LabelText is a label Markdown has no list syntax for, such as "4.2",
	// "(b)" or "Article VII". It is written as text at the start of the
	// paragraph.
	LabelText LabelKind = iota
	// LabelBullet is a bullet. Markdown writes the item with "-", whatever
	// the glyph.
	LabelBullet
	// LabelNumber is a plain number followed by a full stop or a
	// parenthesis, "7." or "7)", which Markdown writes as an item of an
	// ordered list.
	LabelNumber
)

// InlineKind says what an Inline is.
type InlineKind int

const (
	// Text is a run of text with one set of formatting.
	Text InlineKind = iota
	// Break is a line break inside a paragraph, or a page break with text on
	// both sides of it when page breaks are asked for. Inline.Break says
	// which.
	Break
	// NoteRef is the place in the text where a footnote or an endnote is
	// referred to. Inline.Note names the note, and Inline.Text is the mark
	// Word shows there. The note itself is the Note block that follows the
	// block this one is in; a note referred to in a table follows the
	// table.
	NoteRef
	// Comment is a comment on the text, with the replies to it.
	// Inline.Comment holds it. It stands where Word anchors the comment: at
	// the end of the text it is about, which is the text before it that has
	// Inline.Commented set.
	Comment
	// Object is an object of another program that the document embeds or
	// links to, such as a worksheet or an equation of an older equation
	// editor. Inline.Object holds it.
	Object
)

// Inline is a piece of a block's content.
type Inline struct {
	Kind InlineKind
	// Text is the text of a Text inline. Adjacent runs with the same
	// formatting are joined, so the way Word happened to split a sentence
	// into runs does not show. For a NoteRef it is the mark of the note,
	// which is not part of the text of the block.
	Text string

	Bold   bool
	Italic bool
	Strike bool
	// Code reports that the run is set in a monospace font or a style
	// meant for code.
	Code        bool
	Superscript bool
	Subscript   bool

	// Link is the address the run links to, or empty. Only web, mail and
	// telephone addresses are kept; a link of any other kind is reported
	// as a warning and its text left plain.
	Link string

	// Note is the name of the note a NoteRef refers to: the NoteData.Name
	// of its Note block.
	Note string

	// Commented reports that the text is text a comment is about. The
	// comment is a later inline of kind Comment, which may be in a later
	// block when the comment is about several paragraphs. Where the texts of
	// two comments overlap, this does not say which text belongs to which;
	// CommentData.On does.
	Commented bool
	// Comment is the comment of a Comment inline, and nil for any other
	// kind.
	Comment *CommentData
	// Object is the object of an Object inline, and nil for any other kind.
	Object *ObjectData
	// Break is what a Break inline is: LineBreak, or PageBreak.
	Break BreakKind

	// Change is the tracked change the text, line break or note reference
	// belongs to, when changes are shown as marks. It is the zero Change in
	// the other ways of reading, and for content no change touched.
	Change Change
}

// ChangeKind says what a tracked change did to a piece of the text.
type ChangeKind int8

const (
	// Unchanged is content no tracked change touched.
	Unchanged ChangeKind = iota
	// Inserted is content added with changes being tracked.
	Inserted
	// Deleted is content removed with changes being tracked. It is gone
	// once the change is accepted.
	Deleted
)

func (k ChangeKind) String() string {
	switch k {
	case Inserted:
		return "inserted"
	case Deleted:
		return "deleted"
	}
	return "unchanged"
}

// Change is a tracked change: what it did, and who made it when.
type Change struct {
	Kind ChangeKind
	// Moved reports that the change moved the content: it is Deleted where
	// the content was, and Inserted where it went.
	Moved bool
	// Author is the name of the person who made the change, as the file
	// states it, and Date when, in UTC and zero when the file does not say.
	// Word writes the time on the author's machine and marks it as UTC, so
	// only the day can be relied on.
	Author string
	Date   time.Time
}

// who returns the name of the author on one line and of bounded length.
func (c Change) who() string {
	return (&CommentData{Author: c.Author}).who()
}

// day returns the day of the change, or "".
func (c Change) day() string {
	return (&CommentData{Date: c.Date}).day()
}

// sameFormat reports whether two inlines can be joined into one.
func (a Inline) sameFormat(b Inline) bool {
	a.Text, b.Text = "", ""
	return a == b
}

// Append adds an inline to a list, joining it to the last one when the two
// are text with the same formatting.
func Append(list []Inline, in Inline) []Inline {
	if in.Kind == Text {
		if in.Text == "" {
			return list
		}
		if n := len(list); n > 0 && list[n-1].Kind == Text && list[n-1].sameFormat(in) {
			list[n-1].Text += in.Text
			return list
		}
	}
	return append(list, in)
}

// PlainText returns the text of the inlines without formatting, with a
// newline for each line break and a form feed for each page break. An
// object is what it is, in square brackets: "[embedded Excel worksheet]".
// The mark of a note is not part of it, and neither is a comment. Neither
// is text shown as deleted: this is the text as it reads with the changes
// accepted.
func PlainText(inlines []Inline) string {
	var sb strings.Builder
	for _, in := range inlines {
		if in.Change.Kind == Deleted {
			continue
		}
		switch in.Kind {
		case Text:
			sb.WriteString(in.Text)
		case Break:
			sb.WriteByte(in.Break.char())
		case Object:
			if in.Object != nil {
				sb.WriteString("[" + in.Object.Describe() + "]")
			}
		}
	}
	return sb.String()
}

// Empty reports whether the inlines hold nothing but white space. A
// reference to a note is something, and so is a comment, an object, and
// text shown as deleted.
func Empty(inlines []Inline) bool {
	for _, in := range inlines {
		if in.Kind == NoteRef || in.Kind == Comment || in.Kind == Object || in.Kind == Text && strings.TrimSpace(in.Text) != "" {
			return false
		}
	}
	return true
}

// char returns the character a break is in plain text: a newline for a line
// break, and a form feed for a break that starts a new page.
func (k BreakKind) char() byte {
	if k == LineBreak {
		return '\n'
	}
	return '\f'
}
