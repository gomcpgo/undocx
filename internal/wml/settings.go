package wml

import (
	"encoding/xml"
	"io"

	"github.com/gomcpgo/undocx/internal/xmlstream"
)

// NoteProps is how the footnotes or the endnotes of a document are numbered
// (w:footnotePr, w:endnotePr).
type NoteProps struct {
	// Format is the number format of the marks (w:numFmt), or empty when
	// the document does not state one.
	Format string
	// Custom is the pattern of a "custom" format.
	Custom string
	// Start is the number of the first note (w:numStart). It is 1 when the
	// document does not state it.
	Start int
	// Restart says where the numbers start again (w:numRestart).
	Restart NoteRestart
}

// NoteRestart says where the numbering of notes starts again.
type NoteRestart int8

const (
	// RestartNever: the notes are numbered through the document.
	RestartNever NoteRestart = iota
	// RestartSection: the numbers start again in each section.
	RestartSection
	// RestartPage: the numbers start again on each page.
	RestartPage
)

// Settings is what the settings part states, of what the reader uses.
type Settings struct {
	Footnotes, Endnotes NoteProps
}

// NoSettings returns the settings of a document that states none.
func NoSettings() Settings {
	return Settings{Footnotes: NoteProps{Start: 1}, Endnotes: NoteProps{Start: 1}}
}

// ReadSettings reads the settings part from x, which must be at its start.
// On an error it returns what was read before it.
func ReadSettings(x *xmlstream.Reader) (Settings, error) {
	s := NoSettings()
	for {
		tok, err := x.Token()
		if err == io.EOF {
			return s, nil
		}
		if err != nil {
			return s, err
		}
		el, ok := tok.(xml.StartElement)
		if !ok || x.Depth() == 1 {
			continue
		}
		// Only the children of the root: a section states the same
		// properties in a w:sectPr, and the settings part has none, but a
		// part that is not what it says it is might.
		switch {
		case x.Depth() == 2 && el.Name.Space == NS && el.Name.Local == "footnotePr":
			err = readNoteProps(x, &s.Footnotes)
		case x.Depth() == 2 && el.Name.Space == NS && el.Name.Local == "endnotePr":
			err = readNoteProps(x, &s.Endnotes)
		default:
			err = x.Skip()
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
