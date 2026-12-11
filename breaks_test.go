package undocx_test

import (
	"strings"
	"testing"

	"github.com/gomcpgo/undocx"
	"github.com/gomcpgo/undocx/internal/docxtest"
)

const page = `<w:r><w:br w:type="page"/></w:r>`

func fixture(t *testing.T, name string) *docxtest.Doc {
	t.Helper()
	for _, f := range docxtest.Fixtures() {
		if f.Name == name {
			return f.Doc()
		}
	}
	t.Fatalf("no fixture %s", name)
	return nil
}

func TestBreaks(t *testing.T) {
	numbered := abs(0, lvl(0, 1, "decimal", "%1.", "")) + num(1, 0, "")
	box := func(content string) string {
		return `<w:r><w:pict><v:shape><v:textbox><w:txbxContent>` + content + `</w:txbxContent></v:textbox></v:shape></w:pict></w:r>`
	}
	cases := []struct {
		name     string
		doc      *docxtest.Doc
		md, text string
	}{
		{
			"between, inside and at the ends of paragraphs; a style; sections",
			fixture(t, "page-breaks"),
			"Opening text.\n\n<!-- page break -->\n\nAfter an empty page.\n\n<!-- page break -->\n\n# Chapter two\n\nEnd of the part.\n\n<!-- page break -->\n\nStarts a page.\n\n" +
				"Before break. <!-- page break --> After break.\n\nLast of section one.\n\n<!-- section break (odd page) -->\n\nFirst of section two.\n\nLast of section two.\n\nFirst of section three.\n\nLast of all.\n",
			"Opening text.\n\f\nAfter an empty page.\n\f\nChapter two\nEnd of the part.\n\f\nStarts a page.\nBefore break.\fAfter break.\nLast of section one.\n\f\n" +
				"First of section two.\nLast of section two.\nFirst of section three.\nLast of all.\n",
		},
		{
			"breaks in a row are one, and none is first or last",
			docxtest.New().Body(para(page), para(page, page), p("A"), para(page), para(page), p("B"), para(page)),
			"A\n\n<!-- page break -->\n\nB\n", "A\n\f\nB\n",
		},
		{
			"of a section break and a page break, the section break is kept",
			docxtest.New().Styles(docxtest.NormalStyle+style("New", "New", "Normal", `<w:pageBreakBefore/>`, "")).
				SectPr(`<w:sectPr><w:type w:val="evenPage"/></w:sectPr>`).Body(docxtest.PPr(`<w:sectPr/>`, r("A"), page), docxtest.PStyle("New", "B")),
			"A\n\n<!-- section break (even page) -->\n\nB\n", "A\n\f\nB\n",
		},
		{
			"a section that starts on the same page or column makes no break",
			docxtest.New().SectPr(`<w:sectPr><w:type w:val="nextColumn"/></w:sectPr>`).
				Body(docxtest.PPr(`<w:sectPr><w:type w:val="oddPage"/></w:sectPr>`, r("A")), docxtest.PPr(`<w:sectPr><w:type w:val="continuous"/></w:sectPr>`, r("B")), p("C")),
			"A\n\nB\n\nC\n", "A\nB\nC\n",
		},
		{
			"a section that does not say starts on a new page",
			docxtest.New().Body(docxtest.PPr(`<w:sectPr/>`, r("A")), p("B")),
			"A\n\n<!-- section break (next page) -->\n\nB\n", "A\n\f\nB\n",
		},
		{
			"a paragraph that does not take the style's page break",
			docxtest.New().Styles(docxtest.NormalStyle+style("New", "New", "Normal", `<w:pageBreakBefore/>`, "")).
				Body(p("A"), docxtest.PPr(`<w:pStyle w:val="New"/><w:pageBreakBefore w:val="0"/>`, r("B"))),
			"A\n\nB\n", "A\nB\n",
		},
		{
			"a note belongs to the page before the break",
			docxtest.New().Footnotes(fn(1, "Note.")).Body(para(r("A"), fnRef(1), page), p("B")),
			"A[^1]\n\n[^1]: Note.\n\n<!-- page break -->\n\nB\n", "A\n1 Note.\n\f\nB\n",
		},
		{
			"so does a text box anchored before the break",
			docxtest.New().Body(para(r("A"), box(p("Boxed.")), page), p("B")),
			"A\n\nBoxed.\n\n<!-- page break -->\n\nB\n", "A\nBoxed.\n\f\nB\n",
		},
		{
			"a list goes on after a break",
			docxtest.New().Numbering(numbered).Body(pnum(1, 0, "One"), para(page), pnum(1, 0, "Two")),
			"1. One\n\n<!-- page break -->\n\n2. Two\n", "1. One\n\f\n2. Two\n",
		},
		{
			"in a table, a text box and a heading a page break is a line break or a space",
			docxtest.New().Styles(docxtest.NormalStyle+style("H1", "heading 1", "", "", "")).
				Body(p("Start."), docxtest.Tbl(2, docxtest.Tr(docxtest.Tc("W"), docxtest.TcPr("", para(r("X"), page, r("Y"))))), para(r("C"), box(para(r("D"), page, r("E")))),
					docxtest.PPr(`<w:pStyle w:val="H1"/>`, r("F"), page, r("G"))),
			"Start.\n\n| W | X<br>Y |\n| --- | --- |\n\nC\n\nD\\\nE\n\n# F G\n", "Start.\nW\tX Y\nC\nD\nE\nF\fG\n",
		},
		{
			"hidden and deleted page breaks are not breaks",
			docxtest.New().Body(p("A"), para(`<w:r><w:rPr><w:vanish/></w:rPr><w:br w:type="page"/></w:r>`), p("B"), para(`<w:del w:id="1"`+byAnn+`>`+page+`</w:del>`), p("C")),
			"A\n\nB\n\nC\n", "A\nB\nC\n",
		},
		{
			"a column break is a line break",
			docxtest.New().Body(para(r("A"), `<w:r><w:br w:type="column"/></w:r>`, r("B"))),
			"A\\\nB\n", "A\nB\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			md, text := both(t, c.doc, undocx.ReadOptions{Breaks: true})
			if md != c.md {
				t.Errorf("Markdown\n%q\nwant\n%q", md, c.md)
			}
			if text != c.text {
				t.Errorf("text\n%q\nwant\n%q", text, c.text)
			}
		})
	}
}

// Without Breaks, the reading is as it was: a page break is a line break.
func TestBreaksOff(t *testing.T) {
	md, text := both(t, fixture(t, "page-breaks"), undocx.ReadOptions{})
	want := "Opening text.\n\nAfter an empty page.\n\n# Chapter two\n\nEnd of the part.\n\nStarts a page.\n\nBefore break.\\\nAfter break.\n\n" +
		"Last of section one.\n\nFirst of section two.\n\nLast of section two.\n\nFirst of section three.\n\nLast of all.\n"
	if md != want {
		t.Errorf("Markdown\n%q\nwant\n%q", md, want)
	}
	if want := "Before break.\nAfter break.\n"; !strings.Contains(text, want) {
		t.Errorf("text %q lacks %q", text, want)
	}
}

func TestBreakBlocks(t *testing.T) {
	doc := mustOpen(t, fixture(t, "page-breaks").Bytes())
	var got []undocx.BreakKind
	for b, err := range doc.Blocks(ctx, undocx.ReadOptions{Breaks: true}) {
		if err != nil {
			t.Fatal(err)
		}
		if b.Kind == undocx.NewPage {
			got = append(got, b.Break)
			if len(b.Inlines) != 0 {
				t.Errorf("a break with content %+v", b.Inlines)
			}
		}
		for _, in := range b.Inlines {
			if in.Kind == undocx.Break && in.Break != undocx.LineBreak && in.Break != undocx.PageBreak {
				t.Errorf("an inline break of kind %v", in.Break)
			}
		}
	}
	want := []undocx.BreakKind{undocx.PageBreak, undocx.PageBreak, undocx.PageBreak, undocx.SectionOddPage}
	if len(got) != len(want) {
		t.Fatalf("breaks %v, want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("break %d is %v, want %v", i, got[i], want[i])
		}
	}
}

// Word runs a paragraph whose mark is hidden into the next one, on one line
// under its own label, and both count in their list.
func TestHiddenMark(t *testing.T) {
	numbered := abs(0, lvl(0, 1, "decimal", "%1.", "")) + num(1, 0, "")
	numPr := `<w:numPr><w:ilvl w:val="0"/><w:numId w:val="1"/></w:numPr>`
	hidden := `<w:rPr><w:vanish/></w:rPr>`
	cases := []struct {
		name string
		doc  *docxtest.Doc
		text string
	}{
		{"the fixture", fixture(t, "hidden-mark"), "1. One\n2. Two, mark hiddenThree\n5. Four\n"},
		{
			"three in a row are one paragraph",
			docxtest.New().Numbering(numbered).Body(ppr(numPr+hidden, r("A")), ppr(numPr+hidden, r("B")), pnum(1, 0, "C"), pnum(1, 0, "D")),
			"1. ABC\n4. D\n",
		},
		{
			"a heading takes the paragraph after it",
			docxtest.New().Styles(docxtest.NormalStyle+style("H1", "heading 1", "", "", "")).
				Body(ppr(`<w:pStyle w:val="H1"/>`+hidden, r("Title ")), p("body.")),
			"Title body.\n",
		},
		{
			"before a table the paragraph stands alone",
			docxtest.New().Numbering(numbered).Body(ppr(numPr+hidden, r("A")), docxtest.Tbl(1, docxtest.Tr(docxtest.Tc("Cell"))), pnum(1, 0, "B")),
			"1. A\nCell\n2. B\n",
		},
		{
			"in a cell, it does not run into the next cell",
			docxtest.New().Body(docxtest.Tbl(2, docxtest.Tr(docxtest.TcPr("", ppr(hidden, r("A"))), docxtest.Tc("B"))), p("")),
			"A\tB\n",
		},
		{
			"a mark that a style hides",
			docxtest.New().Styles(docxtest.NormalStyle+style("Quiet", "Quiet", "Normal", "", `<w:vanish/>`)).
				Body(ppr(`<w:pStyle w:val="Quiet"/><w:rPr><w:vanish w:val="0"/></w:rPr>`, `<w:r><w:rPr><w:vanish w:val="0"/></w:rPr><w:t>A</w:t></w:r>`), p("B"), ppr(`<w:pStyle w:val="Quiet"/>`, `<w:r><w:rPr><w:vanish w:val="0"/></w:rPr><w:t>C</w:t></w:r>`), p("D")),
			"A\nB\nCD\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, text := both(t, c.doc, undocx.ReadOptions{})
			if text != c.text {
				t.Errorf("text\n%q\nwant\n%q", text, c.text)
			}
		})
	}
	// The kind and label of the paragraph are the first one's.
	doc := mustOpen(t, docxtest.New().Numbering(numbered).Body(p("Lead."), ppr(numPr+hidden, r("A")), p("B")).Bytes())
	var got []undocx.Block
	for b, err := range doc.Blocks(ctx, undocx.ReadOptions{}) {
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, b)
	}
	if len(got) != 2 || got[1].Kind != undocx.ListItem || got[1].Label != "1." {
		t.Errorf("blocks %+v, want a paragraph and the list item 1. AB", got)
	}
}
