package body

import (
	"strings"

	"github.com/gomcpgo/undocx/internal/model"
	"github.com/gomcpgo/undocx/internal/wml"
)

// pages reports whether a page break read here is handed on as one: when
// breaks are asked for, in the text itself and not in a table, a text box,
// a note or a comment, where a page break is a line break.
func (w *walker) pages() bool {
	return w.breaks && w.box == 0 && w.cell == nil
}

// newPage notes a break before the next block of the text. Of two breaks
// with nothing between them, a section break is the one kept.
func (w *walker) newPage(k model.BreakKind) {
	w.nextPage = max(w.nextPage, k)
}

// sectionBreak notes the break that starts the section with index i, from
// 0, when it starts on a new page.
func (w *walker) sectionBreak(i int) {
	sec, err := w.sectionAt(i)
	if err != nil {
		// The context ended or a limit was met. The reading of the text
		// meets it too and reports it.
		return
	}
	switch sec.Start {
	case wml.StartNextPage:
		w.newPage(model.SectionBreak)
	case wml.StartOddPage:
		w.newPage(model.SectionOddPage)
	case wml.StartEvenPage:
		w.newPage(model.SectionEvenPage)
	}
}

// pageEdges takes the page breaks off the two ends of a paragraph's content
// and reports whether there were any before and after its text. A page break
// with text on both sides stays where it is.
func pageEdges(inlines []model.Inline) (_ []model.Inline, before, after bool) {
	solid := func(in *model.Inline) bool {
		return in.Kind == model.NoteRef || in.Kind == model.Object || in.Kind == model.Text && strings.TrimSpace(in.Text) != ""
	}
	page := func(in *model.Inline) bool {
		return in.Kind == model.Break && in.Break != model.LineBreak && in.Change.Kind != model.Deleted
	}
	first := len(inlines)
	for i := range inlines {
		if solid(&inlines[i]) {
			first = i
			break
		}
		before = before || page(&inlines[i])
	}
	last := first - 1
	for i := len(inlines) - 1; i >= first; i-- {
		if solid(&inlines[i]) {
			last = i
			break
		}
		after = after || page(&inlines[i])
	}
	if !before && !after {
		return inlines, false, false
	}
	// The page breaks at the ends become line breaks, which trimming the
	// paragraph takes away.
	out := make([]model.Inline, len(inlines))
	copy(out, inlines)
	for i := range out {
		if (i < first || i > last) && out[i].Kind == model.Break {
			out[i].Break = model.LineBreak
		}
	}
	return out, before, after
}

// heldPara is a paragraph whose mark is hidden, which Word runs into the
// next one: the paragraph they make has its label and its kind.
type heldPara struct {
	props    wml.ParaProps
	num      item
	numbered bool
}
