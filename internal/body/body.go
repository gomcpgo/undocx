// Package body reads the main part of a Word document as a stream and turns
// it into blocks of the model.
//
// The part is read once, front to back. Blocks are handed on as they are
// completed, so memory does not grow with the document. What carries over
// from one paragraph to the next is small: the fields still open, the
// headings the text stands under, a paragraph waiting to be joined to the
// next one, and the rows of a table that has not ended.
package body

import (
	"encoding/xml"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gomcpgo/undocx/internal/diag"
	"github.com/gomcpgo/undocx/internal/model"
	"github.com/gomcpgo/undocx/internal/symbols"
	"github.com/gomcpgo/undocx/internal/wml"
	"github.com/gomcpgo/undocx/internal/xmlstream"
)

const (
	nsMath = "http://schemas.openxmlformats.org/officeDocument/2006/math"

	// Warning codes.
	WarnSymbol      = "unmapped-symbol"
	WarnLink        = "link-dropped"
	WarnEquation    = "equation-as-text"
	WarnAltChunk    = "embedded-content"
	WarnPlaceholder = "placeholders-omitted"

	maxFields    = 64   // nested fields
	maxInstr     = 4096 // bytes of one field instruction kept
	maxPathTitle = 200  // characters of a heading kept in a heading path
)

// Understood reports whether the reader handles the elements of a namespace
// that an mc:Choice requires. It handles text boxes in drawing shapes,
// groups and canvases, and the Word extensions that only add attributes and
// markers. For anything else, such as newer chart and ink formats, the
// fallback is the better branch: it holds a picture or plain markup.
func Understood(ns string) bool {
	switch ns {
	case "http://schemas.microsoft.com/office/word/2010/wordprocessingShape",
		"http://schemas.microsoft.com/office/word/2010/wordprocessingGroup",
		"http://schemas.microsoft.com/office/word/2010/wordprocessingCanvas",
		"http://schemas.microsoft.com/office/word/2010/wordprocessingDrawing",
		"http://schemas.microsoft.com/office/word/2010/wordml",
		"http://schemas.microsoft.com/office/word/2012/wordml":
		return true
	}
	return strings.HasPrefix(ns, "http://schemas.microsoft.com/office/word/20") && strings.Contains(ns, "/wordml")
}

// Config is what the reader needs besides the part itself.
type Config struct {
	Styles *wml.Styles
	// Numbering is the list definitions, or nil when there are none.
	Numbering *wml.Numbering
	// Links maps the relationship ID of an external hyperlink to its
	// address.
	Links map[string]string
	Log   *diag.Log
	// TOC keeps a generated table of contents, which is otherwise left
	// out because it repeats the headings.
	TOC bool
	// Placeholders keeps the prompt text of content controls that nobody
	// has filled in.
	Placeholders bool
	// Sections reads how each section of the document numbers its notes.
	// It is called once, the first time a note is numbered, since a section
	// states its numbering at its end, after the notes it numbers. When it
	// is nil, every section numbers its notes the usual way.
	Sections func() (wml.Sections, error)
	// OpenNotes opens the footnotes part, or the endnotes part, the first
	// time the text refers to a note of that kind. It returns nil when the
	// document has no such part. When OpenNotes is nil, references to notes
	// are passed over.
	OpenNotes func(endnotes bool) (*NotesPart, error)
	// OpenComments opens the comments part, the first time the text has a
	// comment. It returns nil when the document has no such part. When
	// OpenComments is nil, comments are left out.
	OpenComments func() (*CommentsPart, error)
	// Changes is how tracked changes are read.
	Changes Mode
	// Breaks hands on page breaks, and section breaks that start a new
	// page, as blocks of kind NewPage between the blocks of the text. A
	// page break with text on both sides stays in its paragraph, as an
	// inline. Otherwise a page break is a line break.
	Breaks bool
	// OpenMargin opens the header or the footer that the main part refers
	// to by a relationship ID, the first time it is needed. It returns nil
	// when there is no such part. When OpenMargin is nil, headers and
	// footers are left out.
	OpenMargin func(id string) (*NotesPart, error)
	// EvenAndOdd says that the document gives even pages headers and
	// footers of their own (w:evenAndOddHeaders in its settings).
	EvenAndOdd bool
	// Charts maps the relationship ID of a chart of the part being read to
	// the chart's part, and ChartTitle returns the title a chart part gives
	// its chart, or "". ChartTitle may be nil.
	Charts     map[string]string
	ChartTitle func(part string) string

	// pageFields leaves out the results of the fields that number pages,
	// whose saved results are those of whichever page was laid out last:
	// in headers and footers.
	pageFields bool
}

// Mode is how tracked changes are read.
type Mode int

const (
	// Accept reads the document as it is with every change accepted.
	Accept Mode = iota
	// Show reads it with the changes marked on the text: the structure is
	// that of the accepted document, and deleted text is kept, as deleted.
	Show
	// Reject reads it as it was before the changes.
	Reject
)

// Gone returns the elements of tracked changes whose content is not part of
// the text in this mode, for wml.NewCommentRefs.
func (m Mode) Gone() []string {
	switch m {
	case Accept:
		return []string{"del", "moveFrom"}
	case Reject:
		return []string{"ins", "moveTo"}
	}
	return nil
}

// gone reports whether content of a change of this kind is not part of the
// text in this mode.
func (m Mode) gone(k model.ChangeKind) bool {
	return m == Accept && k == model.Deleted || m == Reject && k == model.Inserted
}

// change is a tracked change around the content being read: w:ins, w:del,
// w:moveFrom or w:moveTo.
type change struct {
	depth int
	c     model.Change
	gone  bool
}

// changeOf returns the change an element records, which is of the given
// kind.
func changeOf(el xml.StartElement, kind model.ChangeKind) model.Change {
	rev := wml.ReadRevision(el)
	return model.Change{Kind: kind, Author: rev.Author, Date: rev.Date}
}

// field is a field that has begun and not ended. Between its begin and its
// separator comes the instruction, which is not text of the document; then
// the result that the last program to save the file left in it.
type field struct {
	instr    strings.Builder
	inResult bool
	hide     bool   // the result is left out
	page     bool   // the field numbers pages, and its result is left out
	link     string // the result links here
	// gone says that the field's start is not part of the document as it is
	// read, deleted or inserted: its result goes with it, as in Word. change
	// is how its start changed, when changes are shown, which its result
	// shows too.
	gone   bool
	change model.Change
}

type heading struct {
	level int
	title string
}

type walker struct {
	x *xmlstream.Reader
	// moves counts the move ranges open, moveFrom and moveTo: a move outside
	// one is a deletion or an insertion to Word, not a move.
	moves [2]int
	cfg   Config
	yield func(model.Block) bool
	// out takes the blocks that are not in a table cell: it hands them to
	// the caller, or keeps them for the paragraph a text box is anchored
	// in.
	out func(model.Block) bool
	// cell is the table cell being read, which takes the blocks instead.
	cell   *cell
	stop   bool
	blocks int

	fields   []*field
	overflow int // fields begun beyond maxFields

	headings []heading
	path     []string
	lists    *lists
	// boxLists counts the numbered paragraphs of text boxes, which Word
	// counts apart from the others. lists is boxLists while a text box is
	// read.
	boxLists *lists

	// carry is the content of a paragraph that runs on into the next: one
	// whose paragraph mark is a tracked deletion or hidden, or a drop cap.
	carry []model.Inline
	// held is the paragraph whose mark is hidden that carry began with,
	// whose label and kind the paragraph it runs into takes, or nil.
	held *heldPara

	// breaks says that page breaks in the text are handed on, and nextPage
	// is a break waiting for the next block of the text, or LineBreak for
	// none. A break is handed on only between two blocks, so breaks in a
	// row are one, and none comes first or last. pageAfter is a break at
	// the end of the paragraph being finished, which waits for what is
	// anchored in it.
	breaks    bool
	nextPage  model.BreakKind
	pageAfter bool
	// pending is the notes that the paragraph being read refers to. They
	// are handed on after it.
	pending []model.Block
	notes   noteState
	// box counts the text boxes being read. Their paragraphs do not open
	// sections of the document.
	box int
	// inNote says that this is the reader of a footnotes or endnotes part.
	inNote bool
	// comments is the comments of the document, or nil when they are left
	// out, and ranges the IDs of the comments that the text being read is
	// about.
	comments *commentState
	ranges   []*openRange
	// pos counts the characters read while a comment was open, to tell
	// whether two comments are about the same text.
	pos int
	// paraIDs collects the IDs of the paragraphs read, in a comments part.
	paraIDs *[]string

	// margins is the headers and footers, or nil when they are left out.
	margins *margins
	// cut says that the result of a field that numbers pages was left out
	// just before, so that a space on each side of it is one space.
	cut bool

	placeholders int
	unmapped     map[string]int
	equations    int
	badSchemes   map[string]int
	mergedText   int // cells merged into the one above that hold text
}

// Read reads the main part from x, which must be at its start, and calls
// yield with each block in turn until it returns false.
//
// It returns the number of blocks completed. On malformed XML the error
// matches diag.ErrDamaged and the blocks before the damage have been yielded.
func Read(x *xmlstream.Reader, cfg Config, yield func(model.Block) bool) (int, error) {
	w := newWalker(x, cfg)
	w.yield, w.out = yield, w.top
	w.breaks = cfg.Breaks
	if cfg.OpenMargin != nil {
		w.margins = newMargins(w)
	}
	err := w.readBlocks(0)
	if err == nil && !w.stop {
		w.flushCarry()
		// The footers of the last section, which is the body's.
		if !w.stop && !w.footers() {
			w.stop = true
		}
	}
	w.report()
	return w.blocks, err
}

func newWalker(x *xmlstream.Reader, cfg Config) *walker {
	if cfg.Styles == nil {
		cfg.Styles = wml.NoStyles()
	}
	w := &walker{x: x, cfg: cfg, unmapped: map[string]int{}, badSchemes: map[string]int{}, notes: newNoteState()}
	w.lists = newLists(cfg.Numbering, cfg.Styles)
	if cfg.OpenComments != nil {
		w.comments = &commentState{}
	}
	return w
}

// report turns what was counted along the way into warnings.
func (w *walker) report() {
	for _, font := range sortedKeys(w.unmapped) {
		w.cfg.Log.Add(WarnSymbol, "%d characters in the symbol font %s have no Unicode equivalent and appear as U+FFFD", w.unmapped[font], font)
	}
	for _, scheme := range sortedKeys(w.badSchemes) {
		w.cfg.Log.Add(WarnLink, "%d links of the kind %q were left as plain text", w.badSchemes[scheme], scheme)
	}
	if w.placeholders > 0 {
		w.cfg.Log.Add(WarnPlaceholder, "%d content controls that nobody has filled in were left out; they hold prompts such as \"Click here to enter text\"", w.placeholders)
	}
	if w.equations > 0 {
		w.cfg.Log.Add(WarnEquation, "%d equations were written as plain text", w.equations)
	}
	if w.mergedText > 0 {
		w.cfg.Log.Add(WarnMergedCell, "%d table cells that are merged into the cell above them hold text of their own, which is not shown and was left out", w.mergedText)
	}
	w.lists.report(w.cfg.Log)
	w.reportNotes()
	w.reportComments()
}

func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	// Few keys; insertion sort keeps the package free of imports for it.
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}

// emit hands on a block: to the table cell being read, or else to whoever
// takes the blocks outside tables.
func (w *walker) emit(b model.Block) {
	switch {
	case w.stop:
	case w.cell != nil:
		w.cell.blocks = append(w.cell.blocks, b)
	case !w.out(b):
		w.stop = true
	}
}

// top hands a block of the document's own sequence to the caller, with the
// headings it stands under. A heading opens a section here and not where
// its paragraph was read, because a heading in a cell of a real table opens
// none, and what a table is shows only at its end.
func (w *walker) top(b model.Block) bool {
	if w.nextPage != model.LineBreak && b.Kind != model.Note {
		// A note belongs to the page before the break.
		k := w.nextPage
		w.nextPage = model.LineBreak
		if w.blocks > 0 {
			w.blocks++
			if !w.yield(model.Block{Kind: model.NewPage, Break: k, Path: w.path}) {
				return false
			}
		}
	}
	if b.Kind != model.Note && !w.headers() {
		return false
	}
	w.blocks++
	if b.Kind == model.Heading {
		for n := len(w.headings); n > 0 && w.headings[n-1].level >= b.Level; n = len(w.headings) {
			w.headings = w.headings[:n-1]
		}
		b.Path = titles(w.headings)
		w.headings = append(w.headings, heading{b.Level, pathTitle(b.Label, b.Inlines)})
		w.path = titles(w.headings)
	} else {
		b.Path = w.path
	}
	return w.yield(b)
}

// readBlocks reads block-level content until the element at depth until has
// ended, or to the end of the part when until is 0.
//
// It does not call itself for nested containers. Content controls and
// custom XML wrappers are simply passed through, and the tables that are
// open are kept on a stack of its own, so the depth of nesting costs no
// stack of ours.
func (w *walker) readBlocks(until int) error {
	var tables []*table
	err := w.readContent(until, &tables)
	// Damage may have cut tables short. What was read of them is kept.
	w.closeTables(&tables, 0)
	return err
}

func (w *walker) readContent(until int, tables *[]*table) error {
	var controls []int // depths of the open w:sdt elements
	// muted is the depth of a content control whose paragraphs are left
	// out, or 0.
	muted := 0
	for !w.stop {
		tok, err := w.x.Token()
		if err == io.EOF {
			if until == 0 {
				return nil
			}
			return diag.Damaged("the part ends inside a text box or a note")
		}
		if err != nil {
			return err
		}
		switch el := tok.(type) {
		case xml.EndElement:
			d := w.x.Depth()
			controls = popAbove(controls, d)
			w.closeTables(tables, d)
			if muted > d {
				muted = 0
			}
			if d < until {
				return nil
			}
		case xml.StartElement:
			if el.Name.Space != wml.NS {
				continue
			}
			if w.moveRange(el) {
				continue
			}
			var t *table // the innermost open table
			if n := len(*tables); n > 0 {
				t = (*tables)[n-1]
			}
			switch el.Name.Local {
			case "p":
				if w.paraIDs != nil {
					if id := wml.Attr(el, "paraId"); id != "" {
						*w.paraIDs = append(*w.paraIDs, id)
					}
				}
				if muted != 0 {
					err = w.x.Skip()
				} else {
					err = w.paragraph()
				}
				if err != nil {
					return err
				}
			case "tbl":
				// A paragraph cannot run on into a table.
				w.flushCarry()
				*tables = append(*tables, &table{depth: w.x.Depth(), outer: w.cell})
			case "tr":
				if t != nil && t.row == nil {
					t.row = &row{depth: w.x.Depth()}
					if t.outer != nil {
						// A table in a cell that is deleted or inserted is too.
						t.row.change = t.outer.change
					}
				}
			case "trPr":
				if t == nil || t.row == nil || w.x.Depth() != t.row.depth+1 {
					if err := w.x.Skip(); err != nil {
						return err
					}
					continue
				}
				props, err := wml.ReadRowProps(w.x)
				if err != nil {
					return err
				}
				if w.cfg.Changes == Reject {
					props = props.Original()
				}
				t.row.props = props
				t.row.change = w.rowChange(props.Deleted, props.Inserted, props.Rev, t.row.change)
				if w.cfg.Changes.gone(model.Deleted) && props.Deleted || w.cfg.Changes.gone(model.Inserted) && props.Inserted {
					// A row that is a tracked deletion is gone once the
					// change is accepted, and one that is an insertion once
					// it is rejected.
					depth := t.row.depth
					t.row = nil
					if err := w.x.SkipTo(depth); err != nil {
						return err
					}
				}
			case "tc":
				if t != nil && t.row != nil && t.cell == nil {
					t.cell = &cell{depth: w.x.Depth(), change: t.row.change}
					w.cell = t.cell
				}
			case "tcPr":
				if t == nil || t.cell == nil || w.x.Depth() != t.cell.depth+1 {
					if err := w.x.Skip(); err != nil {
						return err
					}
					continue
				}
				props, err := wml.ReadCellProps(w.x)
				if err != nil {
					return err
				}
				if w.cfg.Changes == Reject {
					props = props.Original()
				}
				t.cell.props = props
				t.cell.change = w.rowChange(props.Deleted, props.Inserted, props.Rev, t.cell.change)
			case "sdt":
				controls = append(controls, w.x.Depth())
			case "sdtPr":
				n := len(controls)
				if n == 0 || w.x.Depth() != controls[n-1]+1 {
					if err := w.x.Skip(); err != nil {
						return err
					}
					continue
				}
				// A content control that nobody has filled in shows a
				// prompt such as "Click here to enter text", which is
				// not content.
				placeholder, err := w.hasChild("showingPlcHdr")
				if err != nil {
					return err
				}
				if !placeholder || w.cfg.Placeholders {
					continue
				}
				w.placeholders++
				if t != nil && t.row != nil && t.cell == nil {
					// The control is around cells of a row. Leaving them
					// out would move the cells after them to the left,
					// so the cells stay and their paragraphs go.
					if muted == 0 {
						muted = controls[n-1]
					}
					continue
				}
				if err := w.x.SkipTo(controls[n-1]); err != nil {
					return err
				}
				controls = controls[:n-1]
			case "altChunk":
				w.cfg.Log.Add(WarnAltChunk, "the document embeds content in another format (w:altChunk), which was not read")
				if err := w.x.Skip(); err != nil {
					return err
				}
			case "tblGrid":
				if t == nil || t.row != nil || w.x.Depth() != t.depth+1 {
					if err := w.x.Skip(); err != nil {
						return err
					}
					continue
				}
				widths, old, err := wml.ReadGrid(w.x)
				if err != nil {
					return err
				}
				if w.cfg.Changes == Reject && old != nil {
					widths = old
				}
				t.widths = widths
			case "commentRangeStart":
				// A comment may begin and end between paragraphs, or between
				// the rows of a table.
				if err := w.rangeStart(el); err != nil {
					return err
				}
			case "commentRangeEnd":
				w.rangeEnd(strings.TrimSpace(wml.Attr(el, "id")))
			case "tblPr":
				if t == nil || t.row != nil || t.total > 0 || w.x.Depth() != t.depth+1 {
					if err := w.x.Skip(); err != nil {
						return err
					}
					continue
				}
				props, err := wml.ReadTableProps(w.x)
				if err != nil {
					return err
				}
				if w.cfg.Changes == Reject {
					props = props.Original()
				}
				// The first row looks like a header when the table's style
				// gives first rows a look of their own and the table has
				// that switched on.
				t.styled = props.FirstRow && w.cfg.Styles.FirstRow(props.Style)
			case "sectPr", "tblPrEx":
				if err := w.x.Skip(); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// popAbove drops the depths of elements that have ended, given the depth
// the reader is at now.
func popAbove(stack []int, depth int) []int {
	for n := len(stack); n > 0 && stack[n-1] > depth; n = len(stack) {
		stack = stack[:n-1]
	}
	return stack
}

// hasChild reads the element whose start tag was read last, and reports
// whether it has a child of the given name that is not switched off.
func (w *walker) hasChild(name string) (bool, error) {
	depth := w.x.Depth()
	found := false
	for {
		tok, err := w.x.Token()
		if err != nil {
			if err == io.EOF {
				err = diag.Damaged("the document ends inside an element")
			}
			return found, err
		}
		switch el := tok.(type) {
		case xml.EndElement:
			if w.x.Depth() < depth {
				return found, nil
			}
		case xml.StartElement:
			if w.x.Depth() == depth+1 && el.Name.Space == wml.NS && el.Name.Local == name && wml.Bool(el) == wml.On {
				found = true
			}
			if err := w.x.Skip(); err != nil {
				return found, err
			}
		}
	}
}

// visible reports whether text at this point is text of the document: not
// part of a field instruction, and not in a result that is left out.
func (w *walker) visible() bool {
	for _, f := range w.fields {
		if !f.inResult || f.hide || f.gone {
			return false
		}
	}
	return true
}

// para is the state of the paragraph being read.
type para struct {
	depth    int
	props    wml.ParaProps
	style    *wml.Style
	styled   bool
	inlines  []model.Inline
	after    []model.Block // text boxes anchored in the paragraph
	links    []frame       // open w:hyperlink elements
	simple   []int         // depths of the open w:fldSimple elements
	controls []int         // depths of the open w:sdt elements
	changes  []change      // the open w:ins, w:del, w:moveFrom and w:moveTo elements
	// goneN counts the open changes that are gone, and kinds those of each
	// kind, so that a check costs nothing however deep they nest.
	goneN  int
	kinds  [3]int
	custom *customMark // a reference to a note whose mark is being read
	// drawTitle is the title of the last drawing begun, from its wp:docPr,
	// and floating says that it floats: it is anchored to the paragraph, not
	// set in its line.
	drawTitle string
	floating  bool
	// afterMark says that the number of the note this paragraph starts was
	// read last, and what closes it may follow: the bracket of "(1)", the
	// slash of "1/".
	afterMark bool

	runDepth int // 0 outside a run
	runProps wml.RunProps
	format   wml.Format
	resolved bool
}

type frame struct {
	depth int
	link  string
}

func (w *walker) paragraph() error {
	p := &para{depth: w.x.Depth(), inlines: w.carry}
	w.carry = nil
	for {
		tok, err := w.x.Token()
		if err != nil {
			if err == io.EOF {
				err = diag.Damaged("the document ends inside a paragraph")
			}
			// Keep what was read of the paragraph that the damage cut.
			w.finish(p)
			return err
		}
		switch el := tok.(type) {
		case xml.EndElement:
			d := w.x.Depth()
			if d < p.depth {
				w.finish(p)
				return nil
			}
			if p.runDepth > d {
				p.runDepth = 0
				if err := w.endMark(p); err != nil {
					w.finish(p)
					return err
				}
			}
			for n := len(p.links); n > 0 && p.links[n-1].depth > d; n = len(p.links) {
				p.links = p.links[:n-1]
			}
			for n := len(p.simple); n > 0 && p.simple[n-1] > d; n = len(p.simple) {
				p.simple = p.simple[:n-1]
				w.endField()
			}
			p.controls = popAbove(p.controls, d)
			for n := len(p.changes); n > 0 && p.changes[n-1].depth > d; n = len(p.changes) {
				p.popChange()
			}
		case xml.StartElement:
			if err := w.inline(p, el); err != nil {
				w.finish(p)
				return err
			}
		}
	}
}

// moveRange counts the move ranges that start and end, and reports whether
// el is the start or the end of one.
func (w *walker) moveRange(el xml.StartElement) bool {
	switch el.Name.Local {
	case "moveFromRangeStart":
		w.moves[0]++
	case "moveToRangeStart":
		w.moves[1]++
	case "moveFromRangeEnd":
		w.moves[0] = max(w.moves[0]-1, 0)
	case "moveToRangeEnd":
		w.moves[1] = max(w.moves[1]-1, 0)
	default:
		return false
	}
	return true
}

// inline handles a start tag inside a paragraph.
func (w *walker) inline(p *para, el xml.StartElement) error {
	x := w.x
	if el.Name.Space == nsMath {
		if el.Name.Local == "oMath" || el.Name.Local == "oMathPara" {
			text, err := w.mathText()
			if err != nil {
				return err
			}
			w.equations++
			w.text(p, text, true)
		}
		return nil
	}
	if el.Name.Space != wml.NS {
		if el.Name.Space == wml.NSOffice && el.Name.Local == "OLEObject" {
			// An object shown by a VML shape outside a w:object.
			w.object(p, wml.OLEObject(el))
			return x.Skip()
		}
		switch {
		case el.Name.Space == nsWP && (el.Name.Local == "anchor" || el.Name.Local == "inline"):
			p.floating = el.Name.Local == "anchor"
		case el.Name.Space == nsWP && el.Name.Local == "docPr":
			// What a drawing shows, said before the drawing itself.
			p.drawTitle = wml.Attr(el, "title")
			if p.drawTitle == "" {
				p.drawTitle = wml.Attr(el, "descr")
			}
			return x.Skip()
		case el.Name.Space == nsDrawing && el.Name.Local == "graphicData":
			return w.graphic(p, el)
		}
		// Drawings and VML shapes: nothing of theirs is text, but a text
		// box inside one holds paragraphs, so the search goes on inside.
		return nil
	}
	if w.moveRange(el) {
		return nil
	}
	switch el.Name.Local {
	case "pPr":
		props, err := wml.ReadParaProps(x)
		if w.cfg.Changes == Reject {
			props = props.Original()
		}
		p.props = props
		return err
	case "r":
		p.runDepth, p.runProps, p.resolved = x.Depth(), wml.RunProps{}, false
	case "rPr":
		if p.runDepth != 0 && x.Depth() == p.runDepth+1 {
			props, err := wml.ReadRunProps(x)
			if w.cfg.Changes == Reject {
				props = props.Original()
			}
			p.runProps, p.resolved = props, false
			return err
		}
		return x.Skip()
	case "t", "delText":
		if el.Name.Local == "delText" && !p.within(model.Deleted) {
			// Deleted text is only ever text inside a deletion.
			return x.Skip()
		}
		s, err := w.chars()
		if p.runDepth != 0 {
			w.text(p, s, false) // also what was read before an error
		}
		if err != nil {
			return err
		}
	case "tab", "ptab":
		w.text(p, "\t", true)
		return x.Skip()
	case "br", "cr":
		if w.shown(p) {
			k := model.LineBreak
			if el.Name.Local == "br" && wml.Attr(el, "type") == "page" && w.pages() {
				k = model.PageBreak
			}
			p.inlines = append(p.inlines, model.Inline{Kind: model.Break, Break: k, Commented: w.commented(), Change: w.change(p)})
			w.feed(" ")
		}
		return x.Skip()
	case "object":
		obj, ok, err := wml.ReadObject(x)
		if ok {
			w.object(p, obj)
		}
		return err
	case "noBreakHyphen":
		w.text(p, "-", true)
		return x.Skip()
	case "softHyphen":
		return x.Skip()
	case "sym":
		w.symbol(p, wml.Attr(el, "font"), wml.Attr(el, "char"))
		return x.Skip()
	case "instrText", "delInstrText":
		s, err := w.chars()
		if err != nil {
			return err
		}
		if el.Name.Local == "delInstrText" && !p.within(model.Deleted) {
			break
		}
		if n := len(w.fields); n > 0 && !w.fields[n-1].inResult && w.instruction(p) {
			if f := w.fields[n-1]; f.instr.Len() < maxInstr {
				f.instr.WriteString(s)
			}
		}
	case "fldChar":
		switch wml.Attr(el, "fldCharType") {
		case "begin":
			// A legacy form field keeps its state here, in w:ffData.
			form, err := wml.ReadFormField(x)
			value, shows := w.formValue(form)
			if shows {
				// The value stands where the field begins, as the text of
				// the document around it.
				w.text(p, value, true)
			}
			if f := w.beginField(""); f != nil {
				f.gone, f.change = p.isGone(), w.change(p)
				// Whatever result a check box or a drop-down holds, Word
				// shows its state instead.
				f.hide = shows
			}
			return err
		case "separate":
			if n := len(w.fields); n > 0 && w.overflow == 0 {
				w.separate(w.fields[n-1])
			}
		case "end":
			w.endField()
		}
		return x.Skip()
	case "fldSimple":
		w.beginField(wml.Attr(el, "instr"))
		if n := len(w.fields); n > 0 && w.overflow == 0 {
			w.separate(w.fields[n-1])
		}
		p.simple = append(p.simple, x.Depth())
	case "hyperlink":
		link := ""
		for _, a := range el.Attr {
			if a.Name.Local == "id" && a.Name.Space != wml.NS {
				link = w.cfg.Links[a.Value]
			}
		}
		if link != "" {
			if anchor := wml.Attr(el, "anchor"); anchor != "" && !strings.Contains(link, "#") {
				link += "#" + anchor
			}
		}
		p.links = append(p.links, frame{x.Depth(), w.safeLink(link)})
	case "del", "moveFrom", "ins", "moveTo":
		// Text that is not part of the document as it is read is read
		// past, not skipped: a field may begin or end inside it, and the
		// count of open fields has to stay right.
		kind := model.Inserted
		if el.Name.Local == "del" || el.Name.Local == "moveFrom" {
			kind = model.Deleted
		}
		c := changeOf(el, kind)
		c.Moved = el.Name.Local == "moveFrom" && w.moves[0] > 0 || el.Name.Local == "moveTo" && w.moves[1] > 0
		p.pushChange(change{x.Depth(), c, w.cfg.Changes.gone(kind)})
	case "sdt":
		p.controls = append(p.controls, x.Depth())
	case "sdtPr":
		placeholder, err := w.hasChild("showingPlcHdr")
		if err != nil {
			return err
		}
		if placeholder && len(p.controls) > 0 && !w.cfg.Placeholders {
			w.placeholders++
			depth := p.controls[len(p.controls)-1]
			p.controls = p.controls[:len(p.controls)-1]
			return x.SkipTo(depth)
		}
	case "txbxContent":
		if p.isGone() {
			// A text box in deleted or moved-away text goes with it.
			return x.Skip()
		}
		return w.textBox(p)
	case "footnoteReference":
		if err := w.reference(p, el, footnote); err != nil {
			return err
		}
		return x.Skip()
	case "endnoteReference":
		if err := w.reference(p, el, endnote); err != nil {
			return err
		}
		return x.Skip()
	case "footnoteRef", "endnoteRef":
		w.ownMark(p)
		return x.Skip()
	case "commentRangeStart":
		if err := w.rangeStart(el); err != nil {
			return err
		}
		return x.Skip()
	case "commentRangeEnd":
		w.rangeEnd(strings.TrimSpace(wml.Attr(el, "id")))
		return x.Skip()
	case "commentReference":
		if err := w.commentRef(p, el); err != nil {
			return err
		}
		return x.Skip()
	case "rt", "annotationRef", "separator", "continuationSeparator":
		return x.Skip()
	}
	// Everything else is passed through: w:smartTag,
	// w:customXml, w:dir, w:bdo, w:sdtContent, w:ruby and whatever a later
	// version of Word adds. Text is only ever taken from w:t in a run, so
	// passing through a wrapper cannot add anything that is not text.
	return nil
}

// textBox reads the paragraphs of a text box, which are shown after the
// paragraph it is anchored in.
func (w *walker) textBox(p *para) error {
	out, in, carry, held, pending := w.out, w.cell, w.carry, w.held, w.pending
	w.out = func(b model.Block) bool {
		p.after = append(p.after, b)
		return true
	}
	w.cell, w.carry, w.held, w.pending = nil, nil, nil, nil
	// Word counts the numbered paragraphs of text boxes apart from those
	// of the text: all the text boxes are one sequence, the text another.
	lists := w.lists
	if w.boxLists == nil {
		w.boxLists = newLists(w.cfg.Numbering, w.cfg.Styles)
	}
	w.lists = w.boxLists
	w.box++
	err := w.readBlocks(w.x.Depth())
	w.flushCarry()
	w.box--
	w.lists = lists
	w.lists.take(w.boxLists)
	w.out, w.cell, w.carry, w.held, w.pending = out, in, carry, held, pending
	return err
}

// chars returns the text content of the element whose start tag was read
// last.
func (w *walker) chars() (string, error) {
	depth := w.x.Depth()
	var first string
	var sb *strings.Builder
	for {
		tok, err := w.x.Token()
		if err != nil {
			if err == io.EOF {
				err = diag.Damaged("the document ends inside a run of text")
			}
			return first, err
		}
		switch t := tok.(type) {
		case xml.CharData:
			if sb == nil && first == "" {
				first = string(t)
			} else {
				if sb == nil {
					sb = &strings.Builder{}
					sb.WriteString(first)
				}
				sb.Write(t)
			}
		case xml.EndElement:
			if w.x.Depth() < depth {
				if sb != nil {
					return sb.String(), nil
				}
				return first, nil
			}
		}
	}
}

// mathText returns the text of an equation: the content of its m:t elements,
// with a slash between the two halves of a fraction. It is a stand-in until
// equations are converted properly.
func (w *walker) mathText() (string, error) {
	depth := w.x.Depth()
	var sb strings.Builder
	for {
		tok, err := w.x.Token()
		if err != nil {
			if err == io.EOF {
				err = diag.Damaged("the document ends inside an equation")
			}
			return sb.String(), err
		}
		switch el := tok.(type) {
		case xml.EndElement:
			if w.x.Depth() < depth {
				return sb.String(), nil
			}
		case xml.StartElement:
			if el.Name.Space != nsMath {
				continue
			}
			switch el.Name.Local {
			case "t":
				s, err := w.chars()
				if err != nil {
					return sb.String(), err
				}
				sb.WriteString(s)
			case "den":
				sb.WriteByte('/')
			}
		}
	}
}

// shown reports whether content of the current run is part of the document
// as it reads with all changes accepted and hidden text left out.
func (w *walker) shown(p *para) bool {
	return w.present(p) && !w.runFormat(p).Hidden
}

// present reports whether content of the current run is part of the
// document as it is read, hidden or not.
func (w *walker) present(p *para) bool {
	return !p.isGone() && w.visible()
}

// isGone reports whether content here is in a tracked change that is not
// part of the document as it is read: deleted text when changes are
// accepted, inserted text when they are rejected.
func (p *para) isGone() bool { return p.goneN > 0 }

// within reports whether content here is inside a tracked change of the
// given kind.
func (p *para) within(k model.ChangeKind) bool { return p.kinds[k] > 0 }

func (p *para) pushChange(c change) {
	p.changes = append(p.changes, c)
	p.kinds[c.c.Kind]++
	if c.gone {
		p.goneN++
	}
}

func (p *para) popChange() {
	c := p.changes[len(p.changes)-1]
	p.changes = p.changes[:len(p.changes)-1]
	p.kinds[c.c.Kind]--
	if c.gone {
		p.goneN--
	}
}

// instruction reports whether the instruction of a field read here is part
// of the instruction as it is read. When changes are shown, that is the
// instruction with them accepted, which is the one whose result the file
// holds.
func (w *walker) instruction(p *para) bool {
	if w.cfg.Changes == Show {
		return !p.within(model.Deleted)
	}
	return !p.isGone()
}

// change returns the tracked change that content here belongs to, when
// changes are shown: the innermost deletion, since inserted text that was
// deleted again is gone once accepted; or the innermost insertion; or else
// the change that the row or cell around it is.
func (w *walker) change(p *para) model.Change {
	if w.cfg.Changes != Show {
		return model.Change{}
	}
	// The change of the field this is the result of, if any.
	var field model.Change
	for i := len(w.fields) - 1; i >= 0 && field.Kind == model.Unchanged; i-- {
		field = w.fields[i].change
	}
	if field.Kind == model.Deleted {
		return field
	}
	var ins *model.Change
	for i := len(p.changes) - 1; i >= 0; i-- {
		c := &p.changes[i].c
		if c.Kind == model.Deleted {
			return *c
		}
		if ins == nil {
			ins = c
		}
	}
	if ins != nil {
		return *ins
	}
	if field.Kind != model.Unchanged {
		return field
	}
	if w.cell != nil {
		return w.cell.change
	}
	return model.Change{}
}

func (w *walker) runFormat(p *para) wml.Format {
	if !p.styled {
		p.style, p.styled = w.cfg.Styles.Para(p.props.Style), true
	}
	if p.runDepth == 0 {
		return w.cfg.Styles.Resolve(p.style, wml.RunProps{})
	}
	if !p.resolved {
		p.format, p.resolved = w.cfg.Styles.Resolve(p.style, p.runProps), true
	}
	return p.format
}

// text adds text to the paragraph. literal text is a character the reader
// made, such as the hyphen for w:noBreakHyphen, and is not looked up in a
// symbol font.
func (w *walker) text(p *para, s string, literal bool) {
	if s == "" {
		return
	}
	if p.custom != nil {
		// The text is the mark of a note, not text of the paragraph. A
		// reference in hidden text is made, and so is its mark.
		if w.present(p) && p.custom.text.Len() < maxNoteMark {
			p.custom.text.WriteString(s)
		}
		return
	}
	if !w.shown(p) {
		return
	}
	if p.afterMark {
		p.afterMark = false
		if s = strings.TrimLeft(s, ")]}.:/"); s == "" {
			return
		}
	}
	f := w.runFormat(p)
	if !literal {
		if symbols.Font(f.Font) {
			s = w.mapSymbols(f.Font, s)
		}
		s = clean(s)
	}
	if w.cut {
		// "Page 3 of 12" without its numbers is "Page of", with one space
		// between the words, and "page 3, printed" is "page, printed".
		n := len(p.inlines)
		if n == 0 || p.inlines[n-1].Kind == model.Text && strings.HasSuffix(p.inlines[n-1].Text, " ") {
			if s = strings.TrimLeft(s, " "); s == "" {
				return
			}
			if n > 0 && strings.ContainsAny(s[:1], ",.;:!?)") {
				p.inlines[n-1].Text = strings.TrimRight(p.inlines[n-1].Text, " ")
			}
		}
		w.cut = false
	}
	w.feed(s)
	in := model.Inline{
		Text:        s,
		Bold:        f.Bold,
		Italic:      f.Italic,
		Strike:      f.Strike,
		Code:        f.CodeStyle || wml.Monospace(f.Font),
		Superscript: f.Vert == wml.VertSuperscript,
		Subscript:   f.Vert == wml.VertSubscript,
		Link:        w.link(p),
		Commented:   w.commented(),
		Change:      w.change(p),
	}
	p.inlines = model.Append(p.inlines, in)
}

// clean makes text easier to search and to read back. A soft hyphen is only
// a place where a word may break. The non-breaking hyphen and space stand
// for a hyphen and a space, and a search for "well-known" should find them.
// Line ends and tabs typed into the XML are not line ends and tabs of the
// document, which have elements of their own.
func clean(s string) string {
	if !strings.ContainsAny(s, "­‑ \n\r\t") {
		return s
	}
	return strings.NewReplacer("­", "", "‑", "-", " ", " ", "\r\n", " ", "\n", " ", "\r", " ", "\t", " ").Replace(s)
}

func (w *walker) mapSymbols(font, s string) string {
	var sb strings.Builder
	for _, r := range s {
		pos, ok := symbols.Position(r)
		if !ok {
			sb.WriteRune(r)
			continue
		}
		if m, ok := symbols.Map(font, pos); ok {
			sb.WriteRune(m)
		} else {
			w.unmapped[font]++
			sb.WriteRune(utf8.RuneError)
		}
	}
	return sb.String()
}

// symbol handles w:sym, a single character of a named font.
func (w *walker) symbol(p *para, font, char string) {
	code, err := strconv.ParseUint(char, 16, 32)
	if err != nil || !w.shown(p) {
		return
	}
	r := rune(code)
	if symbols.Font(font) {
		if pos, ok := symbols.Position(r); ok {
			if m, ok := symbols.Map(font, pos); ok {
				r = m
			} else {
				w.unmapped[font]++
				r = utf8.RuneError
			}
		}
	} else if r >= 0xF000 && r <= 0xF0FF {
		// A private-use position in a font that is not known to be a
		// symbol font: there is no telling what it shows.
		w.unmapped[font]++
		r = utf8.RuneError
	}
	if !utf8.ValidRune(r) || r < 0x20 {
		return
	}
	w.text(p, string(r), true)
}

// link returns the address that text at this point links to.
func (w *walker) link(p *para) string {
	for i := len(w.fields) - 1; i >= 0; i-- {
		if w.fields[i].link != "" {
			return w.fields[i].link
		}
	}
	if n := len(p.links); n > 0 {
		return p.links[n-1].link
	}
	return ""
}

// safeLink returns the address when it is of a kind that is safe to hand to
// a program that shows Markdown: a web page, a mail address or a telephone
// number. Anything else, such as a script or a file path, is dropped and
// counted, and the text of the link stays as plain text.
func (w *walker) safeLink(link string) string {
	link = strings.TrimSpace(link)
	if link == "" {
		return ""
	}
	scheme, _, ok := strings.Cut(link, ":")
	if ok {
		switch strings.ToLower(scheme) {
		case "http", "https", "mailto", "tel":
			return link
		}
	}
	if !ok || strings.ContainsAny(scheme, "/?#. ") {
		scheme = "relative"
	}
	if len(scheme) > 20 {
		scheme = scheme[:20]
	}
	w.badSchemes[strings.ToLower(scheme)]++
	return ""
}

func (w *walker) beginField(instr string) *field {
	if len(w.fields) >= maxFields {
		w.overflow++
		return nil
	}
	f := &field{}
	f.instr.WriteString(instr)
	w.fields = append(w.fields, f)
	return f
}

func (w *walker) endField() {
	if w.overflow > 0 {
		w.overflow--
		return
	}
	if n := len(w.fields); n > 0 {
		if w.fields[n-1].page {
			w.cut = true
		}
		w.fields = w.fields[:n-1]
	}
}

// separate ends the instruction of a field and decides what to do with its
// result.
func (w *walker) separate(f *field) {
	f.inResult = true
	args := fieldArgs(f.instr.String())
	if len(args) == 0 {
		return
	}
	switch strings.ToUpper(args[0]) {
	case "PAGE", "NUMPAGES", "SECTIONPAGES", "STYLEREF":
		if w.cfg.pageFields {
			f.hide, f.page = true, true
		}
	case "TOC":
		f.hide = !w.cfg.TOC
	case "HYPERLINK":
		// HYPERLINK "address" \l "bookmark" \o "tip" \t "frame" \n \m
		link, anchor := "", ""
		for i := 1; i < len(args); i++ {
			switch a := args[i]; {
			case strings.EqualFold(a, `\l`):
				if i+1 < len(args) {
					anchor = args[i+1]
					i++
				}
			case strings.EqualFold(a, `\o`), strings.EqualFold(a, `\t`):
				i++
			case strings.HasPrefix(a, `\`):
			case link == "":
				link = a
			}
		}
		if link != "" {
			if anchor != "" && !strings.Contains(link, "#") {
				link += "#" + anchor
			}
			f.link = w.safeLink(link)
		}
	}
}

// fieldArgs splits a field instruction into its words. A word in double
// quotes may hold spaces, and a backslash inside the quotes makes the next
// character literal.
func fieldArgs(instr string) []string {
	var args []string
	var cur strings.Builder
	quoted, any := false, false
	flush := func() {
		if any {
			args = append(args, cur.String())
			cur.Reset()
			any = false
		}
	}
	for i := 0; i < len(instr); i++ {
		c := instr[i]
		switch {
		case quoted && c == '\\' && i+1 < len(instr) && (instr[i+1] == '"' || instr[i+1] == '\\'):
			cur.WriteByte(instr[i+1])
			i++
		case c == '"':
			quoted = !quoted
			any = true
		case !quoted && (c == ' ' || c == '\t' || c == '\n' || c == '\r'):
			flush()
		default:
			cur.WriteByte(c)
			any = true
		}
	}
	flush()
	return args
}

// finish makes a block of the paragraph and hands it on, with the text
// boxes anchored in it after it.
func (w *walker) finish(p *para) {
	// A w:fldSimple cut off by damage must not stay open.
	for range p.simple {
		w.endField()
	}
	p.simple = nil
	// Nor a custom mark. Its note is one more thing to read, and if that
	// fails here the damage that cut the paragraph is what gets reported.
	_ = w.endMark(p)
	// The text a comment is about may go on in the next paragraph.
	w.feed(" ")
	w.cut = false
	switch {
	case p.props.DropCap, p.props.MarkDeleted && w.cfg.Changes != Reject, p.props.MarkInserted && w.cfg.Changes == Reject:
		// The paragraph runs on into the next one. When changes are shown,
		// the paragraphs are those of the document with them accepted, and
		// the deleted mark is a deleted line break: words on either side of
		// it stay apart, and deleted text runs on into the next paragraph's.
		if w.cfg.Changes == Show && !p.props.DropCap {
			p.inlines = append(p.inlines, model.Inline{Kind: model.Break, Commented: w.commented(),
				Change: model.Change{Kind: model.Deleted, Author: p.props.Mark.Author, Date: p.props.Mark.Date}})
		}
		w.carry = p.inlines
	case w.cfg.Styles.MarkHidden(p.props):
		// Word runs a paragraph whose mark is hidden into the next one, on
		// one line under this one's label. It still counts in its list.
		num, numbered := w.lists.number(p.props)
		switch {
		case w.held != nil:
			w.carry = p.inlines
		case model.Empty(p.inlines):
			// Nothing to run on: the next paragraph keeps its own label. The
			// white space is let go, so that a long run of such paragraphs
			// is not looked through again for each.
			if w.pages() {
				if _, before, after := pageEdges(p.inlines); before || after {
					w.newPage(model.PageBreak)
				}
			}
			w.carry = nil
		default:
			w.held = &heldPara{p.props, num, numbered}
			w.carry = p.inlines
		}
	default:
		w.block(p.props, p.inlines)
	}
	for _, b := range p.after {
		w.emit(b)
	}
	w.settlePage()
	if p.props.SectionEnd && w.box == 0 {
		if !w.stop && !w.footers() {
			w.stop = true
		}
		w.sectionEnd()
		if w.pages() {
			w.sectionBreak(w.notes.section)
		}
	}
}

// settlePage notes the page break that ended the paragraph just handed on,
// now that what is anchored in it has been handed on too.
func (w *walker) settlePage() {
	if w.pageAfter {
		w.pageAfter = false
		w.newPage(model.PageBreak)
	}
}

// flushCarry hands on a paragraph that was waiting to be joined to a next
// one that never came, and the notes it refers to.
func (w *walker) flushCarry() {
	if len(w.carry) > 0 {
		w.block(wml.ParaProps{}, w.carry)
		w.carry = nil
		w.settlePage()
	}
	w.held = nil
	w.flushNotes()
}

func (w *walker) block(props wml.ParaProps, inlines []model.Inline) {
	// An empty numbered paragraph still takes a number, so the counting
	// comes before the check for content.
	num, numbered := w.lists.number(props)
	if h := w.held; h != nil {
		// The paragraph that ran into this one has a hidden mark: the two
		// are one paragraph, under its label.
		w.held = nil
		props, num, numbered = h.props, h.num, h.numbered
	}
	pageAfter := false
	if w.pages() {
		var pageBefore bool
		inlines, pageBefore, pageAfter = pageEdges(inlines)
		if pageBefore || w.cfg.Styles.PageBreakBefore(props) {
			w.newPage(model.PageBreak)
		}
	}
	inlines = trim(inlines)
	if model.Empty(inlines) {
		// In a table an empty numbered paragraph is often all a cell
		// holds: the number of its row.
		if w.cell == nil || num.label == "" {
			if pageAfter {
				w.newPage(model.PageBreak)
			}
			return
		}
		inlines = nil
	}
	w.pageAfter = pageAfter
	style := w.cfg.Styles.Para(props.Style)
	b := model.Block{Inlines: inlines, Label: num.label, Alignment: props.Alignment}
	if style != nil {
		b.Style = style.Name
		if b.Alignment == "" {
			b.Alignment = w.cfg.Styles.Alignment(style.ID)
		}
	}
	level := props.Outline
	switch {
	case level == 0:
		level = w.cfg.Styles.Outline(style)
	case level > 9:
		level = 0 // set to body text on the paragraph itself
	}
	switch {
	case w.box > 0 && numbered:
		b.Kind, b.Level, b.LabelKind = model.ListItem, num.level+1, num.kind
	case w.box > 0:
		// A heading in a text box is not a section of the document.
	case level > 0:
		b.Kind, b.Level = model.Heading, level
	case strings.EqualFold(b.Style, "title"):
		b.Kind = model.Title
	case numbered:
		b.Kind, b.Level, b.LabelKind = model.ListItem, num.level+1, num.kind
	}
	w.emit(b)
	w.flushNotes()
}

func titles(hs []heading) []string {
	if len(hs) == 0 {
		return nil
	}
	out := make([]string, len(hs))
	for i, h := range hs {
		out[i] = h.title
	}
	return out
}

// pathTitle returns the text of a heading as it appears in a heading path:
// on one line and of bounded length.
func pathTitle(label string, inlines []model.Inline) string {
	s := strings.Join(strings.Fields(label+" "+model.PlainText(inlines)), " ")
	if utf8.RuneCountInString(s) > maxPathTitle {
		s = string([]rune(s)[:maxPathTitle]) + "…"
	}
	return s
}

// trim removes white space and line breaks from the two ends of a
// paragraph. A comment at either end stays, and the white space between it
// and the text goes.
func trim(inlines []model.Inline) []model.Inline {
	// solid reports whether an inline is something to keep at an end: a
	// reference to a note, an object, or text that is more than white space.
	solid := func(in *model.Inline) bool {
		return in.Kind == model.NoteRef || in.Kind == model.Object || in.Kind == model.Text && strings.Trim(in.Text, " \t") != ""
	}
	first, last := -1, -1
	for i := range inlines {
		if solid(&inlines[i]) {
			first = i
			break
		}
	}
	for i := len(inlines) - 1; i >= first && first >= 0; i-- {
		if solid(&inlines[i]) {
			last = i
			break
		}
	}
	if first >= 0 {
		if in := &inlines[first]; in.Kind == model.Text {
			in.Text = strings.TrimLeft(in.Text, " \t")
		}
		if in := &inlines[last]; in.Kind == model.Text {
			in.Text = strings.TrimRight(in.Text, " \t")
		}
	}
	// Without a comment outside them, the inlines from first to last are the
	// result as they stand.
	comment := func(part []model.Inline) bool {
		for i := range part {
			if part[i].Kind == model.Comment {
				return true
			}
		}
		return false
	}
	outside := false
	if first < 0 {
		outside = comment(inlines)
	} else {
		outside = comment(inlines[:first]) || comment(inlines[last+1:])
	}
	if !outside {
		if first < 0 {
			return nil
		}
		return inlines[first : last+1]
	}
	out := inlines[:0]
	for i, in := range inlines {
		if in.Kind == model.Comment || first >= 0 && i >= first && i <= last {
			out = append(out, in)
		}
	}
	return out
}
