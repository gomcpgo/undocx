package wml

import (
	"encoding/xml"
	"io"
	"sort"

	"github.com/gomcpgo/undocx/internal/xmlstream"
)

// NoteProps is how a section numbers its footnotes or its endnotes
// (w:footnotePr, w:endnotePr in its w:sectPr).
type NoteProps struct {
	// Format is the number format of the marks (w:numFmt), or empty when
	// the section does not state one.
	Format string
	// Custom is the pattern of a "custom" format.
	Custom string
	// Start is the number of the first note (w:numStart). It is 1 when the
	// section does not state it.
	Start int
	// Restart says where the numbers start again (w:numRestart).
	Restart NoteRestart
}

// NoteRestart says where the numbering of notes starts again.
type NoteRestart int8

const (
	// RestartNever: the notes are numbered on from the section before.
	RestartNever NoteRestart = iota
	// RestartSection: the numbers start again in the section.
	RestartSection
	// RestartPage: the numbers start again on each page.
	RestartPage
)

// SectionStart is how a section begins (w:type in its w:sectPr): on a new
// page, which is what a section that does not say does, or on the same one.
type SectionStart int8

const (
	StartNextPage SectionStart = iota
	StartContinuous
	StartNextColumn
	StartEvenPage
	StartOddPage
)

// Section is what the reader takes from the properties of one section of a
// document: how it numbers its notes, and how it begins.
type Section struct {
	Footnotes, Endnotes NoteProps
	Start               SectionStart
}

// DefaultSection returns the numbering of a section that states none.
func DefaultSection() Section {
	return Section{Footnotes: NoteProps{Start: 1}, Endnotes: NoteProps{Start: 1}}
}

// Sections is how each section of a document numbers its notes, in the
// order of the sections. Its zero value is a document whose sections state
// nothing.
type Sections struct {
	// runs holds a section only where it differs from the one before, so a
	// document of many sections that all say the same costs one entry.
	runs  []sectionRun
	count int // sections read
}

type sectionRun struct {
	from int
	Section
}

// At returns the numbering of the section with index i, from 0.
func (s Sections) At(i int) Section {
	if i < 0 || i >= s.count {
		return DefaultSection()
	}
	k := sort.Search(len(s.runs), func(k int) bool { return s.runs[k].from > i })
	return s.runs[k-1].Section
}

// Len returns the number of sections read.
func (s Sections) Len() int { return s.count }

func (s *Sections) add(sec Section) {
	if n := len(s.runs); n == 0 || s.runs[n-1].Section != sec {
		s.runs = append(s.runs, sectionRun{s.count, sec})
	}
	s.count++
}

// SectionAttrs reports the elements whose attributes ReadSections reads, for
// a quick reader (xmlstream.Options.Quick).
func SectionAttrs(n xml.Name) bool {
	switch n.Local {
	case "numFmt", "numStart", "numRestart", "type":
		return true
	}
	return false
}

// ReadSections reads the main part from x, which must be at its start, for
// how each section numbers its notes and how it begins. x may be quick, with SectionAttrs. A
// section ends with a paragraph whose properties hold a w:sectPr, and the
// last one with the w:sectPr of the body. Paragraphs in text boxes end no
// section. On an error it returns the sections read before it.
//
// Word takes the numbering of notes from the sections alone, and ignores
// what the settings part says.
func ReadSections(x *xmlstream.Reader) (Sections, error) {
	var s Sections
	var names []string // the names of the open elements, by depth
	for {
		tok, err := x.Token()
		if err == io.EOF {
			return s, nil
		}
		if err != nil {
			return s, err
		}
		el, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		d := x.Depth()
		if d < 1 {
			continue
		}
		names = append(names[:min(d-1, len(names))], el.Name.Local)
		if el.Name.Space != NS {
			continue
		}
		switch el.Name.Local {
		case "txbxContent":
			err = x.Skip()
		case "sectPr":
			parent, grand := "", ""
			if d >= 2 {
				parent = names[d-2]
			}
			if d >= 3 {
				grand = names[d-3]
			}
			if parent == "body" || (parent == "pPr" && grand == "p") {
				sec := DefaultSection()
				err = children(x, func(c xml.StartElement) error {
					switch {
					case c.Name.Space == NS && c.Name.Local == "footnotePr":
						return readNoteProps(x, &sec.Footnotes)
					case c.Name.Space == NS && c.Name.Local == "endnotePr":
						return readNoteProps(x, &sec.Endnotes)
					case c.Name.Space == NS && c.Name.Local == "type":
						sec.Start = sectionStart(Val(c))
					}
					return x.Skip()
				})
				if err == nil {
					s.add(sec)
				}
			} else {
				err = x.Skip()
			}
		}
		if err != nil {
			return s, unexpectedEOF(err)
		}
	}
}

func readNoteProps(x *xmlstream.Reader, p *NoteProps) error {
	return children(x, func(el xml.StartElement) error {
		switch el.Name.Local {
		case "numFmt":
			p.Format, p.Custom = Val(el), Attr(el, "format")
		case "numStart":
			if n, ok := number(Val(el)); ok {
				p.Start = n
			}
		case "numRestart":
			switch Val(el) {
			case "eachSect":
				p.Restart = RestartSection
			case "eachPage":
				p.Restart = RestartPage
			default:
				p.Restart = RestartNever
			}
		}
		return x.Skip()
	})
}

// AttrOn reports whether an on/off attribute of an element is there and
// switched on.
func AttrOn(el xml.StartElement, local string) bool {
	switch Attr(el, local) {
	case "1", "true", "on":
		return true
	}
	return false
}

// sectionStart reads the value of w:type (ST_SectionMark in ECMA-376). A
// value that is not known is the default, a new page.
func sectionStart(v string) SectionStart {
	switch v {
	case "continuous":
		return StartContinuous
	case "nextColumn":
		return StartNextColumn
	case "evenPage":
		return StartEvenPage
	case "oddPage":
		return StartOddPage
	}
	return StartNextPage
}
