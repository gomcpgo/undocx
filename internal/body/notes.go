package body

import (
	"encoding/xml"
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gomcpgo/undocx/internal/diag"
	"github.com/gomcpgo/undocx/internal/model"
	"github.com/gomcpgo/undocx/internal/numfmt"
	"github.com/gomcpgo/undocx/internal/wml"
	"github.com/gomcpgo/undocx/internal/xmlstream"
)

const (
	// WarnNotes: the footnotes or endnotes could not be read in full, or
	// the text refers to notes the document does not have.
	WarnNotes = "notes"
	// WarnNoteMarks: the marks of the notes are not the ones Word shows.
	WarnNoteMarks = "note-marks"

	maxNoteMark = 64 // characters of a custom mark kept
	maxNoteName = 24 // characters of a mark used to name its note
)

// NotesPart is the footnotes part or the endnotes part of a document, opened
// for reading.
type NotesPart struct {
	X *xmlstream.Reader
	// Links maps the relationship ID of an external hyperlink of the part
	// to its address.
	Links map[string]string
	// Close releases the part. It may be nil.
	Close func()
}

type noteKind int

const (
	footnote noteKind = iota
	endnote
)

func (k noteKind) String() string {
	if k == endnote {
		return "endnote"
	}
	return "footnote"
}

type noteKey struct {
	kind noteKind
	id   int
}

type noteMark struct {
	mark, name string
}

// noteState is what the reader keeps about the notes of a document.
//
// A note part is read whole the first time the text refers to a note of its
// kind, so a document read only part of the way, or one with no notes, pays
// nothing for it. Each note is handed on once, after the block that refers
// to it, and then let go.
type noteState struct {
	parts  [2]map[int][]model.Block
	loaded [2]bool
	// sections is how each section numbers its notes, read the first time
	// a note is numbered, and section the index of the section being read.
	sections       wml.Sections
	sectionsLoaded bool
	section        int
	// count is the notes numbered so far in the document, and inSection
	// those numbered in the section being read.
	count, inSection [2]int
	// seen is the notes handed on, with what they are called.
	seen map[noteKey]noteMark
	// used is the names given out, and next the number to add to a name
	// that is taken.
	used map[string]bool
	next map[string]int

	missing int            // references to notes the document does not have
	byPage  [2]int         // notes numbered through, where Word starts again on each page
	formats map[string]int // marks in a number format not supported
}

func newNoteState() noteState {
	return noteState{seen: map[noteKey]noteMark{}, used: map[string]bool{}, next: map[string]int{}, formats: map[string]int{}}
}

// customMark is a reference whose mark is the text of its run, not a
// number.
type customMark struct {
	kind noteKind
	id   int
	ok   bool // the reference names a note
	text strings.Builder
}

// reference handles w:footnoteReference and w:endnoteReference: the place
// in the text where a note is referred to.
func (w *walker) reference(p *para, el xml.StartElement, kind noteKind) error {
	// A reference in hidden text is made: Word gives it its number and
	// prints its note, though not its mark.
	if w.cfg.OpenNotes == nil || !w.present(p) {
		return nil
	}
	if err := w.endMark(p); err != nil {
		return err
	}
	id, err := strconv.Atoi(strings.TrimSpace(wml.Attr(el, "id")))
	if p.runDepth != 0 && wml.AttrOn(el, "customMarkFollows") {
		// The rest of the run is the mark. The reference is made when the
		// run ends.
		p.custom = &customMark{kind: kind, id: id, ok: err == nil}
		return nil
	}
	return w.note(p, kind, id, err == nil, "", false)
}

// ownMark handles w:footnoteRef and w:endnoteRef: the number of a note, at
// the start of the note. It is the label of the note and not its text, and
// neither is what a document puts around it: the brackets of "(1)", the full
// stop of "1.", the slash of "1/". Left in, they would read "() See above".
func (w *walker) ownMark(p *para) {
	if !w.inNote || !w.shown(p) {
		return
	}
	for _, in := range p.inlines {
		if in.Kind != model.Text || strings.Trim(in.Text, " \t([{") != "" {
			// The number is not at the start of the paragraph.
			return
		}
	}
	p.inlines = p.inlines[:0]
	p.afterMark = true
}

// endMark makes the reference whose custom mark has now been read, if there
// is one.
func (w *walker) endMark(p *para) error {
	c := p.custom
	if c == nil {
		return nil
	}
	p.custom = nil
	return w.note(p, c.kind, c.id, c.ok, cleanLabel(c.text.String()), true)
}

// note puts a reference to a note into the paragraph, and the note itself
// among the notes that follow the paragraph.
func (w *walker) note(p *para, kind noteKind, id int, ok bool, mark string, custom bool) error {
	n := &w.notes
	key := noteKey{kind, id}
	if !custom {
		// A reference takes its number whether or not its note can be
		// found, and whether or not it is the first to its note, so that
		// the marks after it stay right.
		var err error
		if mark, err = w.nextMark(kind); err != nil {
			return err
		}
	}
	if prior, again := n.seen[key]; again && ok {
		// A note referred to a second time is not written twice: the
		// reference names the note that is there.
		p.inlines = append(p.inlines, model.Inline{Kind: model.NoteRef, Text: mark, Note: prior.name, Commented: w.commented(), Change: w.change(p)})
		return nil
	}
	if !ok {
		n.missing++
		return nil
	}
	part, err := w.notePart(kind)
	if err != nil {
		return err
	}
	blocks, found := part[id]
	if !found {
		n.missing++
		return nil
	}
	delete(part, id)
	if custom {
		blocks = withoutMark(blocks, mark)
	}
	if len(blocks) == 0 {
		// A note with nothing in it: there is nothing to refer to.
		return nil
	}
	name := n.name(mark)
	n.seen[key] = noteMark{mark, name}
	p.inlines = append(p.inlines, model.Inline{Kind: model.NoteRef, Text: mark, Note: name, Commented: w.commented(), Change: w.change(p)})
	w.pending = append(w.pending, model.Block{
		Kind:  model.Note,
		Label: mark,
		Note:  &model.NoteData{Name: name, Endnote: kind == endnote, Blocks: blocks},
	})
	return nil
}

// nextMark returns the mark of the next note that is numbered.
//
// Word numbers notes by what the section they are in states, and these
// rules are what it does, found by building documents for the purpose:
// a section that starts again numbers its notes from 1 whatever its w:start
// says; any other section numbers a note by its own w:start plus the count
// of every note before it in the document, those of sections that started
// again included; and a w:start of 0 numbers every note 0.
func (w *walker) nextMark(kind noteKind) (string, error) {
	n := &w.notes
	sec, err := w.sectionAt(n.section)
	if err != nil {
		return "", err
	}
	props, format := sec.Footnotes, "decimal"
	if kind == endnote {
		// Word numbers endnotes i, ii, iii when the section does not say.
		props, format = sec.Endnotes, "lowerRoman"
	}
	if props.Format != "" {
		format = props.Format
	}
	num := -1 // past the largest number Word writes: no mark
	switch {
	case props.Restart == wml.RestartSection:
		num = 1 + n.inSection[kind]
	case props.Start == 0:
		num = 0
	case props.Start <= numfmt.Max-n.count[kind]:
		num = props.Start + n.count[kind]
	}
	if props.Restart == wml.RestartPage {
		n.byPage[kind]++
	}
	n.count[kind]++
	n.inSection[kind]++
	s, known := numfmt.Format(num, format, props.Custom)
	if !known {
		n.formats[format]++
	}
	return cleanLabel(s), nil
}

// sectionAt returns what the reader takes from the properties of the section
// with index i, from 0. They are read the first time they are needed, since
// a section states them at its end.
func (w *walker) sectionAt(i int) (wml.Section, error) {
	n := &w.notes
	if !n.sectionsLoaded {
		n.sectionsLoaded = true
		if w.cfg.Sections != nil {
			s, err := w.cfg.Sections()
			if err != nil {
				return wml.DefaultSection(), err
			}
			n.sections = s
		}
	}
	return n.sections.At(i), nil
}

// sectionEnd moves the numbering of notes on to the next section.
func (w *walker) sectionEnd() {
	w.notes.section++
	w.notes.inSection = [2]int{}
}

// name returns a name for a note with the given mark that no other note of
// the document has.
func (n *noteState) name(mark string) string {
	base := model.NoteName(mark)
	if utf8.RuneCountInString(base) > maxNoteName {
		base = string([]rune(base)[:maxNoteName])
	}
	if base == "" {
		base = "note"
	}
	for {
		// The count of a base only goes up, so naming many notes with one
		// mark stays linear.
		k := n.next[base]
		n.next[base] = k + 1
		name := base
		if k > 0 {
			name = base + "-" + strconv.Itoa(k+1)
		}
		if !n.used[name] {
			n.used[name] = true
			return name
		}
	}
}

// withoutMark returns the content of a note without the custom mark at its
// start. Word stores a custom mark twice: in the text, and as ordinary text
// at the start of the note, where a numbered note has an element that
// stands for its number. The mark is the label of the note, so it is not
// also its first word.
func withoutMark(blocks []model.Block, mark string) []model.Block {
	if mark == "" || len(blocks) == 0 || len(blocks[0].Inlines) == 0 {
		return blocks
	}
	first := blocks[0].Inlines[0]
	if first.Kind != model.Text || !strings.HasPrefix(first.Text, mark) {
		return blocks
	}
	rest := first.Text[len(mark):]
	if rest != "" && rest[0] != ' ' && rest[0] != '\t' {
		// The note starts with a word that starts like the mark.
		return blocks
	}
	inlines := slices.Clone(blocks[0].Inlines)
	inlines[0].Text = rest
	inlines = trim(inlines)
	if model.Empty(inlines) && blocks[0].Label == "" {
		return blocks[1:]
	}
	out := slices.Clone(blocks)
	out[0].Inlines = inlines
	return out
}

// flushNotes hands on the notes that the paragraph just handed on refers
// to.
func (w *walker) flushNotes() {
	for _, b := range w.pending {
		w.emit(b)
	}
	w.pending = nil
}

// notePart returns the notes of one kind by their IDs, reading the part
// they are in the first time it is asked for.
func (w *walker) notePart(kind noteKind) (map[int][]model.Block, error) {
	n := &w.notes
	if n.loaded[kind] {
		return n.parts[kind], nil
	}
	n.loaded[kind] = true
	part, err := w.cfg.OpenNotes(kind == endnote)
	if err != nil || part == nil {
		return nil, err
	}
	if part.Close != nil {
		defer part.Close()
	}
	cfg := w.cfg
	cfg.Links, cfg.OpenNotes = part.Links, nil
	child := newWalker(part.X, cfg)
	// A heading in a note is not a section of the document.
	child.box, child.inNote = 1, true
	// A comment may be attached to the text of a note.
	child.comments = w.comments
	notes, err := child.readNotes(kind)
	w.merge(child)
	n.parts[kind] = notes
	if err != nil {
		if !errors.Is(err, diag.ErrDamaged) {
			return notes, err
		}
		w.cfg.Log.Add(WarnNotes, "the %ss are damaged, and those after the damage were not read: %v", kind, err)
	}
	return notes, nil
}

// readNotes reads a footnotes or endnotes part: the content of each note,
// by its ID. On an error it returns the notes read before it.
func (w *walker) readNotes(kind noteKind) (map[int][]model.Block, error) {
	notes := map[int][]model.Block{}
	id := 0
	err := w.stories(kind.String(), func(el xml.StartElement) bool {
		n, err := strconv.Atoi(strings.TrimSpace(wml.Attr(el, "id")))
		typ := wml.Attr(el, "type")
		// The rules drawn above the notes are notes too, of other types.
		// They hold no text.
		if _, twice := notes[n]; err != nil || twice || (typ != "" && typ != "normal") {
			return false
		}
		id = n
		return true
	}, func(blocks []model.Block) {
		notes[id] = blocks
	})
	return notes, err
}

// merge adds what another walker counted to what this one did, so that the
// warnings speak for the document as a whole.
func (w *walker) merge(c *walker) {
	w.placeholders += c.placeholders
	w.equations += c.equations
	w.mergedText += c.mergedText
	for k, v := range c.unmapped {
		w.unmapped[k] += v
	}
	for k, v := range c.badSchemes {
		w.badSchemes[k] += v
	}
	w.lists.missing += c.lists.missing
	for k, v := range c.lists.formats {
		w.lists.formats[k] += v
	}
}

// reportNotes turns what was counted about notes into warnings.
func (w *walker) reportNotes() {
	n := &w.notes
	if n.missing > 0 {
		w.cfg.Log.Add(WarnNotes, "%d references are to footnotes or endnotes that the document does not have, and were left out", n.missing)
	}
	for kind, count := range n.byPage {
		if count > 0 {
			w.cfg.Log.Add(WarnNoteMarks, "the document numbers its %ss anew on each page, and where its pages end is not known; the %d %ss were numbered through the document, so their marks are not the ones Word shows", noteKind(kind), count, noteKind(kind))
		}
	}
	for _, f := range sortedKeys(n.formats) {
		w.cfg.Log.Add(WarnNumberFormat, "%d marks of notes use the number format %q, which is not supported, and were written in decimal", n.formats[f], f)
	}
}
