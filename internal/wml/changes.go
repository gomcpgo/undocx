package wml

import (
	"encoding/xml"
	"io"
	"strings"

	"github.com/gomcpgo/undocx/internal/xmlstream"
)

// RevisionKind is a kind of tracked change, as Word counts them.
type RevisionKind int

const (
	// RevInsert is inserted text, paragraphs or table rows.
	RevInsert RevisionKind = iota
	// RevDelete is deleted text, paragraphs or table rows.
	RevDelete
	// RevMoveFrom is text moved away from here, and RevMoveTo text moved
	// here. A move is one of each.
	RevMoveFrom
	RevMoveTo
	// RevFormat is changed formatting of text (w:rPrChange).
	RevFormat
	// RevParagraph is changed properties of paragraphs (w:pPrChange), or of
	// their numbering (w:numberingChange).
	RevParagraph
	// RevTable is changed properties of a table, its rows or its cells.
	RevTable
	// RevSection is changed properties of a section (w:sectPrChange).
	RevSection
	// RevCellInsert, RevCellDelete and RevCellMerge are table cells
	// inserted, deleted, and merged or split.
	RevCellInsert
	RevCellDelete
	RevCellMerge
	// RevisionKinds is the number of kinds.
	RevisionKinds
)

// chained is the number of kinds whose changes Word joins into one when they
// follow each other: the first six.
const chained = int(RevParagraph) + 1

// Revisions counts the tracked changes of a document as Word counts them,
// story by story, by kind and by author.
//
// Word joins changes that follow each other into one: text inserted by one
// person is one change however many runs, paragraphs and times it was typed
// in, until text that is not inserted, or inserted by someone else, comes
// between. A paragraph mark is part of the text, so two new paragraphs in a
// row are one change. So are formatting changes to runs side by side, and
// changes to the properties of paragraphs one after the other. A table row
// inserted or deleted is one change with its text. The changes to the
// properties of one table, its rows and its cells are one; a change of its
// grid alone is none. Cells inserted, deleted or merged, and sections
// changed, are one change each. A move is a deletion and an insertion unless
// it is inside a move range (w:moveFromRangeStart, w:moveToRangeStart). The
// result of a field changes as the start of the field does. A row or a
// paragraph mark inserted by one person and deleted by another is a change
// of each. (Checked in Word, with documents built for the purpose.)
type Revisions struct {
	ByKind [RevisionKinds]int
	// Authors is who made the changes, in the order first met, and ByAuthor
	// how many each made.
	Authors  []string
	ByAuthor map[string]int
}

// RevisionAttrs reports the elements whose attributes Revisions.Read reads,
// for a quick reader (xmlstream.Options.Quick).
func RevisionAttrs(n xml.Name) bool {
	if n.Space != NS {
		return false
	}
	switch n.Local {
	case "ins", "del", "moveFrom", "moveTo", "rPrChange", "pPrChange", "sectPrChange", "numberingChange",
		"tblPrChange", "trPrChange", "tcPrChange", "tblGridChange", "tblPrExChange", "cellIns", "cellDel", "cellMerge",
		"customXmlInsRangeStart", "customXmlDelRangeStart", "customXmlMoveFromRangeStart", "customXmlMoveToRangeStart",
		"moveFromRangeStart", "moveFromRangeEnd", "moveToRangeStart", "moveToRangeEnd", "fldChar":
		return true
	}
	return false
}

// Total returns the number of changes.
func (r *Revisions) Total() int {
	n := 0
	for _, k := range r.ByKind {
		n += k
	}
	return n
}

func (r *Revisions) add(k RevisionKind, author string) {
	r.ByKind[k]++
	if r.ByAuthor == nil {
		r.ByAuthor = map[string]int{}
	}
	if _, ok := r.ByAuthor[author]; !ok {
		r.Authors = append(r.Authors, author)
	}
	r.ByAuthor[author]++
}

// textKind returns the kind of an element that wraps changed text, or -1.
func textKind(local string) RevisionKind {
	switch local {
	case "ins":
		return RevInsert
	case "del":
		return RevDelete
	case "moveFrom":
		return RevMoveFrom
	case "moveTo":
		return RevMoveTo
	}
	return -1
}

// wrapper is an open element around changed text.
type wrapper struct {
	depth  int
	kind   RevisionKind
	author string
}

// event is a piece of a story: a character of text, a paragraph mark, the end
// of a row. Who changed it in each chained kind, if anyone.
type event struct {
	changed [chained]bool
	who     [chained]string
	// mark says that this is a paragraph mark, which is all that changes of
	// paragraph properties follow.
	mark bool
}

// story is the state of counting in one story: the body, the notes, a header,
// a text box.
type story struct {
	// open is the author of the change of each kind that the text read last
	// is part of, while one is.
	open     [chained]bool
	openWho  [chained]string
	wrappers []wrapper
	// para is the paragraph being read: what its mark and its properties say.
	markKind    [4]bool
	markWho     [4]string
	markFormat  *string
	paraChange  *string
	runFormat   *string
	runDepth    int
	row         []rowState // the rows open, innermost last
	tableAuthor []map[string]bool
	// moveFrom and moveTo are the ids of the move ranges open: a move outside
	// one is a deletion or an insertion to Word.
	moveFrom, moveTo []string
	// fields are the fields open, innermost last. Word counts a field whose
	// field characters were inserted as one insertion, its result and all: the
	// text of a result is changed as the field's start is.
	fields []field
	// pending is a change of the start tag of the element to come
	// (w:customXmlInsRangeStart and the like).
	pending *wrapper
}

// field is a field open in a story: whether its result is being read, and
// how its start (w:fldChar begin) changed.
type field struct {
	result bool
	begin  event
}

type rowState struct {
	depth int
	// changed says whether the row was inserted and whether it was deleted
	// (both, when one person inserted it and another deleted it), and who
	// did each.
	changed [2]bool
	who     [2]string
}

func newStory() *story { return &story{} }

// Read adds the changes of one part, read from x at its start; x may be
// quick, with RevisionAttrs. Each part is a story of its own, and so is each
// text box in it. On an error it keeps what was counted before it.
func (r *Revisions) Read(x *xmlstream.Reader) error {
	var names []string // the open elements, as local names in the main namespace or ""
	stories := []*story{newStory()}
	boxes := []int{} // depths of the open text boxes
	for {
		tok, err := x.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		s := stories[len(stories)-1]
		switch el := tok.(type) {
		case xml.StartElement:
			name := ""
			if el.Name.Space == NS {
				name = el.Name.Local
			}
			parent, grand := at(names, 0), at(names, 1) // the current element is not in names yet
			if p := s.pending; p != nil && !strings.HasPrefix(name, "customXml") {
				s.pending = nil
				if name != "" {
					e := s.content(false, nil)
					e.changed[p.kind], e.who[p.kind] = true, p.author
					r.event(s, e)
				}
			} else if name == "customXml" {
				s.pending = nil
			}
			names = append(names, name)
			d := x.Depth()
			switch name {
			case "txbxContent":
				stories = append(stories, newStory())
				boxes = append(boxes, d)
			case "ins", "del", "moveFrom", "moveTo":
				k, who := textKind(name), Attr(el, "author")
				switch {
				case parent == "rPr" && grand == "pPr":
					if !s.markKind[k] {
						s.markKind[k], s.markWho[k] = true, who
					}
					// (Whether it is a move is known at the mark, at the end.)
				case parent == "trPr":
					if n := len(s.row); n > 0 && (k == RevInsert || k == RevDelete) {
						s.row[n-1].changed[k], s.row[n-1].who[k] = true, who
					}
				case parent == "rPr", parent == "tcPr":
				default:
					s.wrappers = append(s.wrappers, wrapper{d, s.moved(k), who})
				}
			case "rPrChange":
				who := Attr(el, "author")
				if parent == "rPr" && grand == "pPr" {
					s.markFormat = &who
				} else if parent == "rPr" && grand == "r" {
					s.runFormat = &who
				}
			case "pPrChange":
				if parent == "pPr" {
					who := Attr(el, "author")
					s.paraChange = &who
				}
			case "numberingChange":
				r.add(RevParagraph, Attr(el, "author"))
			case "sectPrChange":
				r.add(RevSection, Attr(el, "author"))
			case "cellIns":
				r.add(RevCellInsert, Attr(el, "author"))
			case "cellDel":
				r.add(RevCellDelete, Attr(el, "author"))
			case "cellMerge":
				r.add(RevCellMerge, Attr(el, "author"))
			case "tblPrChange", "trPrChange", "tcPrChange", "tblPrExChange":
				// (A w:tblGridChange is not a change of its own: Word lists
				// none for one, whether the widths changed or not.)
				if n := len(s.tableAuthor); n > 0 {
					s.tableAuthor[n-1][Attr(el, "author")] = true
				} else {
					r.add(RevTable, Attr(el, "author"))
				}
			case "customXmlInsRangeStart", "customXmlDelRangeStart", "customXmlMoveFromRangeStart", "customXmlMoveToRangeStart":
				// The start tag of the element that follows was inserted or
				// deleted: a piece of the story, unless that element is
				// w:customXml, which Word drops and its change with it.
				k := map[string]RevisionKind{"customXmlInsRangeStart": RevInsert, "customXmlDelRangeStart": RevDelete,
					"customXmlMoveFromRangeStart": RevMoveFrom, "customXmlMoveToRangeStart": RevMoveTo}[name]
				s.pending = &wrapper{kind: k, author: Attr(el, "author")}
			case "moveFromRangeStart":
				s.moveFrom = addRange(s.moveFrom, Attr(el, "id"))
			case "moveToRangeStart":
				s.moveTo = addRange(s.moveTo, Attr(el, "id"))
			case "moveFromRangeEnd":
				s.moveFrom = endRange(s.moveFrom, Attr(el, "id"))
			case "moveToRangeEnd":
				s.moveTo = endRange(s.moveTo, Attr(el, "id"))
			case "fldChar":
				switch Attr(el, "fldCharType") {
				case "begin":
					if len(s.fields) < 64 {
						s.fields = append(s.fields, field{begin: s.content(false, nil)})
					}
				case "separate":
					if n := len(s.fields); n > 0 {
						s.fields[n-1].result = true
					}
				case "end":
					if n := len(s.fields); n > 0 {
						s.fields = s.fields[:n-1]
					}
				}
			case "p":
				s.markKind, s.markWho, s.markFormat, s.paraChange = [4]bool{}, [4]string{}, nil, nil
			case "r":
				s.runFormat, s.runDepth = nil, len(names)
			case "tbl":
				s.tableAuthor = append(s.tableAuthor, map[string]bool{})
			case "tr":
				s.row = append(s.row, rowState{depth: d})
			}
			if parent == "r" && name != "rPr" && s.runDepth == len(names)-1 {
				// A child of a run is a piece of its text: a character, a
				// tab, a break, a reference, a picture.
				e := s.content(false, s.runFormat)
				if n := len(s.fields); n > 0 && s.fields[n-1].result && name != "fldChar" {
					b := s.fields[n-1].begin
					for k := RevInsert; k <= RevMoveTo; k++ {
						if b.changed[k] && !e.changed[k] {
							e.changed[k], e.who[k] = true, b.who[k]
						}
					}
				}
				r.event(s, e)
			}
		case xml.EndElement:
			d := x.Depth() // the depth of the element that ended, less one
			name := at(names, 0)
			if len(names) > 0 {
				names = names[:len(names)-1]
			}
			for n := len(s.wrappers); n > 0 && s.wrappers[n-1].depth > d; n = len(s.wrappers) {
				s.wrappers = s.wrappers[:n-1]
			}
			switch name {
			case "txbxContent":
				if n := len(boxes); n > 0 && boxes[n-1] > d {
					boxes, stories = boxes[:n-1], stories[:len(stories)-1]
				}
			case "p":
				e := s.content(true, s.markFormat)
				for k := range s.markKind {
					if s.markKind[k] {
						if m := s.moved(RevisionKind(k)); !e.changed[m] {
							e.changed[m], e.who[m] = true, s.markWho[k]
						}
					}
				}
				if s.paraChange != nil {
					e.changed[RevParagraph], e.who[RevParagraph] = true, *s.paraChange
				}
				r.event(s, e)
			case "r":
				s.runFormat, s.runDepth = nil, 0
			case "tr":
				// The end of a row is a mark of its own.
				r.event(s, s.content(false, nil))
				if n := len(s.row); n > 0 {
					s.row = s.row[:n-1]
				}
			case "tbl":
				if n := len(s.tableAuthor); n > 0 {
					for _, who := range sortedAuthors(s.tableAuthor[n-1]) {
						r.add(RevTable, who)
					}
					s.tableAuthor = s.tableAuthor[:n-1]
				}
			}
		}
	}
}

// moved returns the kind of a change here: a move with no move range open
// is a deletion or an insertion to Word.
func (s *story) moved(k RevisionKind) RevisionKind {
	if k == RevMoveFrom && len(s.moveFrom) == 0 {
		return RevDelete
	}
	if k == RevMoveTo && len(s.moveTo) == 0 {
		return RevInsert
	}
	return k
}

func addRange(ids []string, id string) []string {
	if len(ids) < 64 {
		ids = append(ids, id)
	}
	return ids
}

func endRange(ids []string, id string) []string {
	for i, x := range ids {
		if x == id {
			return append(ids[:i], ids[i+1:]...)
		}
	}
	return ids
}

// content returns an event for a piece of text here: changed by the open
// wrappers, innermost first in each kind, and else by the row around it. mark
// says that it is a paragraph mark, and format who changed its formatting.
func (s *story) content(mark bool, format *string) event {
	e := event{mark: mark}
	for i := len(s.wrappers) - 1; i >= 0; i-- {
		w := s.wrappers[i]
		if !e.changed[w.kind] {
			e.changed[w.kind], e.who[w.kind] = true, w.author
		}
	}
	if n := len(s.row); n > 0 {
		rw := s.row[n-1]
		for k, changed := range rw.changed {
			if changed && !e.changed[k] {
				e.changed[k], e.who[k] = true, rw.who[k]
			}
		}
	}
	if format != nil {
		e.changed[RevFormat], e.who[RevFormat] = true, *format
	}
	return e
}

// event counts a piece of the story: in each kind, a change that does not go
// on from the one before begins a new one, and an unchanged piece ends the
// one before. Changes of paragraph properties look only at paragraph marks.
func (r *Revisions) event(s *story, e event) {
	for k := 0; k < chained; k++ {
		if RevisionKind(k) == RevParagraph && !e.mark {
			continue
		}
		if !e.changed[k] {
			s.open[k] = false
			continue
		}
		if s.open[k] && s.openWho[k] == e.who[k] {
			continue
		}
		s.open[k], s.openWho[k] = true, e.who[k]
		r.add(RevisionKind(k), e.who[k])
	}
}

// at returns the name i elements up from the last in names, or "".
func at(names []string, i int) string {
	if n := len(names) - 1 - i; n >= 0 {
		return names[n]
	}
	return ""
}

func sortedAuthors(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && strings.Compare(out[j], out[j-1]) < 0; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}
