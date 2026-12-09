package undocx_test

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gomcpgo/undocx"
	"github.com/gomcpgo/undocx/internal/docxtest"
)

const super = `<w:rPr><w:vertAlign w:val="superscript"/></w:rPr>`

// fnRef and enRef are the mark of a note in the text.
func fnRef(id int) string {
	return fmt.Sprintf(`<w:r>%s<w:footnoteReference w:id="%d"/></w:r>`, super, id)
}

func enRef(id int) string {
	return fmt.Sprintf(`<w:r>%s<w:endnoteReference w:id="%d"/></w:r>`, super, id)
}

// fn and en are a note of one paragraph, as Word writes it: the element that
// stands for the number, a space, the text.
func fn(id int, text string) string {
	return fnOf(id, `<w:p><w:r>`+super+`<w:footnoteRef/></w:r>`+r(" "+text)+`</w:p>`)
}

func en(id int, text string) string {
	return fmt.Sprintf(`<w:endnote w:id="%d"><w:p><w:r>%s<w:endnoteRef/></w:r>%s</w:p></w:endnote>`, id, super, r(" "+text))
}

// fnOf is a footnote with the given content.
func fnOf(id int, content ...string) string {
	return fmt.Sprintf(`<w:footnote w:id="%d">%s</w:footnote>`, id, strings.Join(content, ""))
}

// sect is the properties of a section that numbers its footnotes and its
// endnotes as the given w:footnotePr and w:endnotePr contents say. Word takes
// the numbering of notes from the sections alone.
func sect(footnotePr, endnotePr string) string {
	s := `<w:sectPr>`
	if footnotePr != "" {
		s += `<w:footnotePr>` + footnotePr + `</w:footnotePr>`
	}
	if endnotePr != "" {
		s += `<w:endnotePr>` + endnotePr + `</w:endnotePr>`
	}
	return s + `<w:pgSz w:w="11906" w:h="16838"/></w:sectPr>`
}

// customRef is a reference whose mark is typed, not counted.
func customRef(id int, mark string) string {
	return fmt.Sprintf(`<w:r>%s<w:footnoteReference w:customMarkFollows="1" w:id="%d"/><w:t>%s</w:t></w:r>`, super, id, mark)
}

// Both outputs of a document with notes, for each rule about them.
func TestNotes(t *testing.T) {
	bullets := abs(0, lvl(0, 1, "bullet", "•", ""), lvl(1, 1, "bullet", "o", "")) + num(1, 0, "")
	numbered := abs(0, lvl(0, 1, "decimal", "%1.", ""), lvl(1, 1, "bullet", "•", "")) + num(1, 0, "")
	headings := docxtest.NormalStyle + docxtest.Style("H1", "heading 1", "", "", "")
	eachSect := `<w:numRestart w:val="eachSect"/>`
	cases := []struct {
		name string
		doc  *docxtest.Doc
		md   string
		text string
	}{
		{
			"a note follows the paragraph that refers to it; footnotes count 1, 2, 3 and endnotes i, ii, iii",
			docxtest.New().Footnotes(fn(1, "First.")+fn(2, "Second.")).Endnotes(en(1, "At the end.")).
				Body(para(r("One"), fnRef(1), r(" two"), enRef(1), r(".")), para(r("Three."), fnRef(2)), p("Four.")),
			"One[^1] two[^i].\n\n[^1]: First.\n\n[^i]: At the end.\n\nThree.[^2]\n\n[^2]: Second.\n\nFour.\n",
			"One two.\n1 First.\ni At the end.\nThree.\n2 Second.\nFour.\n",
		},
		{
			"the section gives the format and the first number",
			docxtest.New().SectPr(sect(`<w:numFmt w:val="upperRoman"/><w:numStart w:val="3"/>`, `<w:numFmt w:val="lowerLetter"/>`)).
				Footnotes(fn(1, "First.") + fn(2, "Second.")).Endnotes(en(1, "End.")).
				Body(para(r("A"), fnRef(1), r(" B"), enRef(1), r(" C"), fnRef(2))),
			"A[^III] B[^a] C[^IV]\n\n[^III]: First.\n\n[^a]: End.\n\n[^IV]: Second.\n",
			"A B C\nIII First.\na End.\nIV Second.\n",
		},
		{
			"notes are numbered in the order of their references, not of their IDs",
			docxtest.New().Footnotes(fn(1, "Stored first.")+fn(2, "Stored second.")).
				Body(para(r("A"), fnRef(2)), para(r("B"), fnRef(1))),
			"A[^1]\n\n[^1]: Stored second.\n\nB[^2]\n\n[^2]: Stored first.\n",
			"A\n1 Stored second.\nB\n2 Stored first.\n",
		},
		{
			"two notes with one mark get different names, and keep their mark",
			docxtest.New().SectPr(sect("", `<w:numFmt w:val="decimal"/>`)).
				Footnotes(fn(1, "Foot.")).Endnotes(en(1, "End.")).
				Body(para(r("A"), fnRef(1), r(" B"), enRef(1))),
			"A[^1] B[^1-2]\n\n[^1]: Foot.\n\n[^1-2]: End.\n",
			"A B\n1 Foot.\n1 End.\n",
		},
		{
			"numbers that start again in each section do so after the paragraph that ends the section",
			docxtest.New().SectPr(sect(eachSect, "")).
				Footnotes(fn(1, "One.")+fn(2, "Two.")+fn(3, "Three.")).
				Body(para(r("A"), fnRef(1)), docxtest.PPr(sect(eachSect, ""), r("B"), fnRef(2)), para(r("C"), fnRef(3))),
			"A[^1]\n\n[^1]: One.\n\nB[^2]\n\n[^2]: Two.\n\nC[^1-2]\n\n[^1-2]: Three.\n",
			"A\n1 One.\nB\n2 Two.\nC\n1 Three.\n",
		},
		{
			"the settings part does not number notes: Word ignores it",
			docxtest.New().Settings(`<w:footnotePr><w:numFmt w:val="upperRoman"/><w:numStart w:val="3"/></w:footnotePr><w:endnotePr><w:numFmt w:val="decimal"/></w:endnotePr>`).
				Footnotes(fn(1, "First.")).Endnotes(en(1, "End.")).
				Body(para(r("A"), fnRef(1), r(" B"), enRef(1))),
			"A[^1] B[^i]\n\n[^1]: First.\n\n[^i]: End.\n",
			"A B\n1 First.\ni End.\n",
		},
		{
			"a section that does not start again numbers from its own first number plus every note before it",
			docxtest.New().SectPr(sect(`<w:numStart w:val="5"/>`, "")).
				Footnotes(fn(1, "A.")+fn(2, "B.")+fn(3, "C.")).
				Body(para(r("One"), fnRef(1)), docxtest.PPr(sect("", ""), r("Two"), fnRef(2)), para(r("Three"), fnRef(3))),
			"One[^1]\n\n[^1]: A.\n\nTwo[^2]\n\n[^2]: B.\n\nThree[^7]\n\n[^7]: C.\n",
			"One\n1 A.\nTwo\n2 B.\nThree\n7 C.\n",
		},
		{
			"a section that starts again numbers from 1, whatever its first number; the section after it counts every note before",
			docxtest.New().SectPr(sect("", "")).
				Footnotes(fn(1, "A.")+fn(2, "B.")+fn(3, "C.")+fn(4, "D.")).
				Body(docxtest.PPr(sect(`<w:numStart w:val="3"/>`, ""), r("One"), fnRef(1)),
					para(r("Two"), fnRef(2)), docxtest.PPr(sect(`<w:numStart w:val="7"/>`+eachSect, ""), r("Three"), fnRef(3)),
					para(r("Four"), fnRef(4))),
			"One[^3]\n\n[^3]: A.\n\nTwo[^1]\n\n[^1]: B.\n\nThree[^2]\n\n[^2]: C.\n\nFour[^4]\n\n[^4]: D.\n",
			"One\n3 A.\nTwo\n1 B.\nThree\n2 C.\nFour\n4 D.\n",
		},
		{
			"a first number of 0 numbers every note 0",
			docxtest.New().SectPr(sect(`<w:numStart w:val="0"/>`, "")).Footnotes(fn(1, "A.") + fn(2, "B.")).
				Body(para(r("One"), fnRef(1), r(" two"), fnRef(2))),
			"One[^0] two[^0-2]\n\n[^0]: A.\n\n[^0-2]: B.\n",
			"One two\n0 A.\n0 B.\n",
		},
		{
			"paragraphs in a text box end no section",
			docxtest.New().SectPr(sect(`<w:numStart w:val="5"/>`, "")).Footnotes(fn(1, "A.")+fn(2, "B.")).
				Body(para(r("One"), fnRef(1), `<w:r><w:pict><v:shape><v:textbox><w:txbxContent>`+docxtest.PPr(sect("", ""), r("Boxed."))+`</w:txbxContent></v:textbox></v:shape></w:pict></w:r>`),
					para(r("Two"), fnRef(2))),
			"One[^5]\n\n[^5]: A.\n\nBoxed.\n\nTwo[^6]\n\n[^6]: B.\n",
			"One\n5 A.\nBoxed.\nTwo\n6 B.\n",
		},
		{
			"a custom mark is the name of its note, takes no number, and is not said twice",
			docxtest.New().Footnotes(fnOf(1, `<w:p><w:r>`+super+`<w:t>*</w:t></w:r>`+r(" Before tax.")+`</w:p>`) + fn(2, "Counted.") +
				fnOf(3, p("† In one run.")) + fnOf(4, p("an article starts this note."))).
				Body(para(r("Price"), customRef(1, "*"), r(" rises"), fnRef(2), r(" a lot"), customRef(3, "†"), r(" now"), customRef(4, "a"), r("."))),
			"Price[^*] rises[^1] a lot[^†] now[^a].\n\n[^*]: Before tax.\n\n[^1]: Counted.\n\n[^†]: In one run.\n\n[^a]: an article starts this note.\n",
			"Price rises a lot now.\n* Before tax.\n1 Counted.\n† In one run.\na an article starts this note.\n",
		},
		{
			"what a note puts around its own number is not its text",
			docxtest.New().Footnotes(fnOf(1, `<w:p>`+r("(")+`<w:r><w:footnoteRef/></w:r>`+r(") In brackets.")+`</w:p>`) +
				fnOf(2, `<w:p><w:r><w:footnoteRef/></w:r>`+r(". With a full stop.")+`</w:p>`) +
				fnOf(3, `<w:p><w:r><w:footnoteRef/><w:tab/></w:r>`+r("(After a tab.)")+`</w:p>`) +
				fnOf(4, `<w:p>`+r("See (")+`<w:r><w:footnoteRef/></w:r>`+r(") in the middle.")+`</w:p>`) +
				fnOf(5, `<w:p><w:r><w:footnoteRef/></w:r>`+docxtest.RPr(`<w:vertAlign w:val="superscript"/>`, "/")+r("   With a slash.")+`</w:p>`)).
				Body(para(r("A ("), fnRef(1), r(") B"), fnRef(2), r(" C"), fnRef(3), r(" D"), fnRef(4), r(" E"), fnRef(5))),
			"A ([^1]) B[^2] C[^3] D[^4] E[^5]\n\n[^1]: In brackets.\n\n[^2]: With a full stop.\n\n[^3]: (After a tab.)\n\n[^4]: See () in the middle.\n\n[^5]: With a slash.\n",
			"A () B C D E\n1 In brackets.\n2 With a full stop.\n3 (After a tab.)\n4 See () in the middle.\n5 With a slash.\n",
		},
		{
			"a deleted reference is not there: no note and no number; a hidden one takes its number and brings its note, as Word prints it",
			docxtest.New().Footnotes(fn(1, "Kept.") + fn(2, "DELETED") + fn(3, "Hidden reference.") + fn(4, "Also kept.") + fnOf(5, p("‡ Hidden custom mark."))).
				Body(para(r("A"), fnRef(1), `<w:del w:id="1" w:author="a" w:date="2026-01-05T10:00:00Z"><w:r><w:footnoteReference w:id="2"/></w:r></w:del>`,
					`<w:r><w:rPr><w:vanish/></w:rPr><w:footnoteReference w:id="3"/></w:r>`, r(" B"), fnRef(4),
					`<w:r><w:rPr><w:vanish/></w:rPr><w:footnoteReference w:customMarkFollows="1" w:id="5"/><w:t>‡</w:t></w:r>`, r(" C"))),
			"A[^1][^2] B[^3][^‡] C\n\n[^1]: Kept.\n\n[^2]: Hidden reference.\n\n[^3]: Also kept.\n\n[^‡]: Hidden custom mark.\n",
			"A B C\n1 Kept.\n2 Hidden reference.\n3 Also kept.\n‡ Hidden custom mark.\n",
		},
		{
			"a note referred to twice is written once; each reference still takes a number",
			docxtest.New().Footnotes(fn(1, "Once.")+fn(2, "Next.")).
				Body(para(r("A"), fnRef(1), r(" B"), fnRef(1)), para(r("C"), fnRef(1), r(" D"), fnRef(2))),
			"A[^1] B[^1]\n\n[^1]: Once.\n\nC[^1] D[^4]\n\n[^4]: Next.\n",
			"A B\n1 Once.\nC D\n4 Next.\n",
		},
		{
			"a note of several paragraphs, with a list and a table",
			docxtest.New().Numbering(bullets).Footnotes(fnOf(1, `<w:p><w:r><w:footnoteRef/></w:r>`+r(" First.")+`</w:p>`, p("Second."),
				docxtest.PNum(1, 0, "point"), docxtest.PNum(1, 1, "detail"), tbl(2, tr(tc("a"), tc("b")), tr(tc("c"), tc("d"))), p("Last."))).
				Body(para(r("Text"), fnRef(1)), p("After.")),
			"Text[^1]\n\n[^1]: First.\n\n    Second.\n\n    - point\n      - detail\n\n    | a | b |\n    | --- | --- |\n    | c | d |\n\n    Last.\n\nAfter.\n",
			"Text\n1 First.\nSecond.\n• point\no detail\na\tb\nc\td\nLast.\nAfter.\n",
		},
		{
			"a note that begins with a table",
			docxtest.New().Footnotes(fnOf(1, tbl(2, tr(tc("a"), tc("b")), tr(tc("c"), tc("d"))), `<w:p/>`)).
				Body(para(r("Text"), fnRef(1))),
			"Text[^1]\n\n[^1]:\n\n    | a | b |\n    | --- | --- |\n    | c | d |\n",
			"Text\n1 a\tb\nc\td\n",
		},
		{
			"a heading in a note is a paragraph, and the note of a heading is not in its path",
			docxtest.New().Styles(headings).Footnotes(fnOf(1, docxtest.PStyle("H1", "Not a section"))).
				Body(para(`<w:pPr><w:pStyle w:val="H1"/></w:pPr>`, r("Terms"), fnRef(1)), p("Body.")),
			"# Terms[^1]\n\n[^1]: Not a section\n\nBody.\n",
			"Terms\n1 Not a section\nBody.\n",
		},
		{
			"the notes of a table follow the table",
			docxtest.New().Footnotes(fn(1, "One.")+fn(2, "Two.")).
				Body(tbl(2, tr(tcPr("", para(r("Rate"), fnRef(1))), tc("5%")), tr(tc("Fee"), tcPr("", para(r("2%"), fnRef(2))))), p("After.")),
			"| Rate[^1] | 5% |\n| --- | --- |\n| Fee | 2%[^2] |\n\n[^1]: One.\n\n[^2]: Two.\n\nAfter.\n",
			"Rate\t5%\nFee\t2%\n1 One.\n2 Two.\nAfter.\n",
		},
		{
			"in an HTML table the reference is text, and the notes of a table in a cell follow the outer table",
			docxtest.New().Footnotes(fn(1, "One.")+fn(2, "Two.")).
				Body(tbl(2, tr(tcPr(`<w:gridSpan w:val="2"/>`, para(r("Both"), fnRef(1)))),
					tr(tc("a"), tcPr("", tbl(2, tr(tcPr("", para(r("in"), fnRef(2))), tc("ner"))), p("")))), p("After.")),
			"<table>\n<tr><td colspan=\"2\">Both[^1]</td></tr>\n<tr><td>a</td><td>\n<table>\n<tr><td>in[^2]</td><td>ner</td></tr>\n</table>\n</td></tr>\n</table>\n\n[^1]: One.\n\n[^2]: Two.\n\nAfter.\n",
			"Both\na\nin\tner\n1 One.\n2 Two.\nAfter.\n",
		},
		{
			"in a frame the note follows its paragraph",
			docxtest.New().Footnotes(fn(1, "One.")+fn(2, "Two.")).
				Body(tbl(1, tr(tcPr("", para(r("Notice"), fnRef(1)), p("More."))), tr(tcPr("", para(r("Last"), fnRef(2))))), p("After.")),
			"Notice[^1]\n\n[^1]: One.\n\nMore.\n\nLast[^2]\n\n[^2]: Two.\n\nAfter.\n",
			"Notice\n1 One.\nMore.\nLast\n2 Two.\nAfter.\n",
		},
		{
			"a note in a nested list waits until the list is back at the margin",
			docxtest.New().Numbering(numbered).Footnotes(fn(1, "One.")+fn(2, "Two.")+fn(3, "Three.")).
				Body(para(`<w:pPr><w:numPr><w:ilvl w:val="0"/><w:numId w:val="1"/></w:numPr></w:pPr>`, r("first"), fnRef(1)),
					para(`<w:pPr><w:numPr><w:ilvl w:val="1"/><w:numId w:val="1"/></w:numPr></w:pPr>`, r("inner"), fnRef(2)),
					docxtest.PNum(1, 1, "inner still"),
					docxtest.PNum(1, 0, "second"),
					para(`<w:pPr><w:numPr><w:ilvl w:val="0"/><w:numId w:val="1"/></w:numPr></w:pPr>`, r("third"), fnRef(3))),
			"1. first[^1]\n   - inner[^2]\n   - inner still\n\n[^1]: One.\n\n[^2]: Two.\n\n2. second\n3. third[^3]\n\n[^3]: Three.\n",
			"1. first\n1 One.\n  • inner\n2 Two.\n  • inner still\n2. second\n3. third\n3 Three.\n",
		},
		{
			"a paragraph joined to the next keeps its note, and a note stands where its mark stood",
			docxtest.New().Footnotes(fn(1, "One.")+fn(2, "Two.")+fn(3, "Three.")).
				Body(docxtest.PPr(`<w:rPr><w:del w:id="1" w:author="a" w:date="2026-01-05T10:00:00Z"/></w:rPr>`, r("First part"), fnRef(1), r(" ")),
					para(r("second part."), fnRef(2)), para(fnRef(3))),
			"First part[^1] second part.[^2]\n\n[^1]: One.\n\n[^2]: Two.\n\n[^3]\n\n[^3]: Three.\n",
			"First part second part.\n1 One.\n2 Two.\n3 Three.\n",
		},
		{
			"the notes of a paragraph come before its text boxes",
			docxtest.New().Footnotes(fn(1, "One.")).
				Body(para(r("Outer"), fnRef(1), `<w:r><w:pict><v:shape><v:textbox><w:txbxContent>`+p("Boxed.")+`</w:txbxContent></v:textbox></v:shape></w:pict></w:r>`, r(" tail."))),
			"Outer[^1] tail.\n\n[^1]: One.\n\nBoxed.\n",
			"Outer tail.\n1 One.\nBoxed.\n",
		},
		{
			"formatting and line breaks in a note; a mark that Markdown could not take as a name",
			docxtest.New().SectPr(sect(`<w:numFmt w:val="none"/>`, "")).
				Footnotes(fnOf(1, `<w:p><w:r><w:footnoteRef/></w:r>`+docxtest.RPr(`<w:i/>`, "Ibid.")+r(", at 4.")+`<w:r><w:br/></w:r>`+r("[sic]")+`</w:p>`) + fn(2, "No mark.") +
					fnOf(3, p("x y] The mark has a space and a bracket."))).
				Body(para(r("A"), fnRef(1), r(" B"), fnRef(2), r(" C"), customRef(3, "x y]"))),
			"A[^note] B[^note-2] C[^xy]\n\n[^note]: *Ibid.*, at 4.\\\n    [sic]\n\n[^note-2]: No mark.\n\n[^xy]: The mark has a space and a bracket.\n",
			"A B C\nIbid., at 4.\n[sic]\nNo mark.\nx y] The mark has a space and a bracket.\n",
		},
	}
	for _, c := range cases {
		doc := mustOpen(t, c.doc.Bytes())
		md, err := doc.Markdown(ctx, undocx.MarkdownOptions{})
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		if md != c.md {
			t.Errorf("%s: Markdown\n%s\nwant\n%s", c.name, md, c.md)
		}
		txt, err := doc.Text(ctx, undocx.ReadOptions{})
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		if txt != c.text {
			t.Errorf("%s: text\n%q\nwant\n%q", c.name, txt, c.text)
		}
		if w := codes(doc); w != "" {
			t.Errorf("%s: warnings %s", c.name, w)
		}
	}
}

// What a caller of Blocks sees of a note.
func TestNoteBlocks(t *testing.T) {
	styles := docxtest.NormalStyle + docxtest.Style("H1", "heading 1", "", "", "")
	doc := mustOpen(t, docxtest.New().Styles(styles).SectPr(sect("", `<w:numFmt w:val="decimal"/>`)).
		Footnotes(fnOf(1, `<w:p><w:r><w:footnoteRef/></w:r>`+r(" First.")+`</w:p>`, p("Second."))).Endnotes(en(1, "End.")).
		Body(docxtest.PStyle("H1", "Terms"), para(r("One"), fnRef(1), r(" two"), enRef(1), r("."))).Bytes())
	bs := blocksOf(t, doc)
	if len(bs) != 4 {
		t.Fatalf("%d blocks", len(bs))
	}
	var refs []string
	for _, in := range bs[1].Inlines {
		if in.Kind == undocx.NoteRef {
			refs = append(refs, in.Text+"="+in.Note)
		}
	}
	if got := strings.Join(refs, " "); got != "1=1 1=1-2" {
		t.Errorf("references %q", got)
	}
	if bs[1].Text() != "One two." {
		t.Errorf("text %q", bs[1].Text())
	}
	foot, end := bs[2], bs[3]
	if foot.Kind != undocx.Note || foot.Label != "1" || foot.Note.Name != "1" || foot.Note.Endnote || len(foot.Note.Blocks) != 2 || foot.Note.Blocks[1].Text() != "Second." {
		t.Errorf("footnote %+v %+v", foot, foot.Note)
	}
	if end.Kind != undocx.Note || end.Label != "1" || end.Note.Name != "1-2" || !end.Note.Endnote {
		t.Errorf("endnote %+v %+v", end, end.Note)
	}
	if foot.Kind.String() != "note" || strings.Join(foot.Path, ">") != "Terms" || len(foot.Inlines) != 0 {
		t.Errorf("footnote block: kind %s, path %v", foot.Kind, foot.Path)
	}
	if got, want := foot.Markdown(), "[^1]: First.\n\n    Second."; got != want {
		t.Errorf("Markdown %q, want %q", got, want)
	}
	if got, want := end.Text(), "1 End."; got != want {
		t.Errorf("Text %q, want %q", got, want)
	}
}

// A long table comes in parts, and each part starts with the header rows
// again. The note of a header row follows the first part only, and the note
// of a row follows the part the row is in.
func TestLongTableNotes(t *testing.T) {
	var rows strings.Builder
	rows.WriteString(trPr(`<w:tblHeader/>`, tcPr("", para(r("Name"), fnRef(1))), tc("Value")))
	for i := range 2200 {
		cell := tc("x")
		if i == 1500 {
			cell = tcPr("", para(r("x"), fnRef(2)))
		}
		rows.WriteString(tr(tc(fmt.Sprintf("row %d", i)), cell))
	}
	doc := mustOpen(t, docxtest.New().Footnotes(fn(1, "Of the header.")+fn(2, "Of a row.")).Body(tbl(2, rows.String()), p("after")).Bytes())
	var got []string
	for _, b := range blocksOf(t, doc) {
		switch b.Kind {
		case undocx.Table:
			got = append(got, fmt.Sprintf("table of %d rows, header %q", len(b.Table.Rows), b.Table.Rows[0].Cells[0].Blocks[0].Markdown()))
		default:
			got = append(got, b.Kind.String()+" "+b.Text())
		}
	}
	want := []string{
		`table of 1000 rows, header "Name[^1]"`, "note 1 Of the header.",
		`table of 1001 rows, header "Name[^1]"`, "note 2 Of a row.",
		`table of 202 rows, header "Name[^1]"`, "paragraph after",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// A link in a note is looked up in the relationships of the notes part, not
// in those of the main part, which may use the same ID for something else.
func TestNoteLinks(t *testing.T) {
	d := docxtest.New()
	id := d.Link("https://example.com/main")
	rels := `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
		`<Relationship Id="` + id + `" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/hyperlink" Target="https://example.com/note" TargetMode="External"/></Relationships>`
	link := func(text string) string { return `<w:hyperlink r:id="` + id + `">` + r(text) + `</w:hyperlink>` }
	d.Footnotes(fnOf(1, `<w:p><w:r><w:footnoteRef/></w:r>`+r(" See ")+link("the source")+r(".")+`</w:p>`)).
		Part("word/_rels/footnotes.xml.rels", "", []byte(rels)).
		Body(para(r("Read "), link("this"), fnRef(1)))
	got := markdown(t, d)
	want := "Read [this](https://example.com/main)[^1]\n\n[^1]: See [the source](https://example.com/note).\n"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// What is wrong with the notes of a document is a warning, and the text is
// still read.
func TestNoteWarnings(t *testing.T) {
	cases := []struct {
		name string
		doc  []byte
		md   string
		code string
	}{
		{
			"a reference to a note that is not there is left out, and still takes its number",
			docxtest.New().Footnotes(fn(1, "There.")).Body(para(r("A"), fnRef(7), r(" B"), fnRef(1), r(" C"), fnRef(0), r(" D"), `<w:r><w:footnoteReference w:id="x"/></w:r>`)).Bytes(),
			"A B[^2] C D\n\n[^2]: There.\n",
			undocx.WarnNotes,
		},
		{
			"references and no notes part",
			docxtest.New().Body(para(r("A"), fnRef(1), r(" B"), enRef(1))).Bytes(),
			"A B\n",
			undocx.WarnNotes,
		},
		{
			"a notes part cut short keeps the notes before the cut",
			cutPart(t, docxtest.New().Footnotes(fn(1, "Whole.")+fn(2, "Cut short.")).Body(para(r("A"), fnRef(1), r(" B"), fnRef(2)), p("After.")), "word/footnotes.xml", "Cut"),
			"A[^1] B[^2]\n\n[^1]: Whole.\n\n[^2]: Cut\n\nAfter.\n",
			undocx.WarnNotes,
		},
		{
			"numbers that start again on each page are counted through the document",
			docxtest.New().SectPr(sect(`<w:numRestart w:val="eachPage"/>`, "")).Footnotes(fn(1, "One.")+fn(2, "Two.")).
				Body(para(r("A"), fnRef(1)), para(`<w:r><w:br w:type="page"/></w:r>`, r("B"), fnRef(2))).Bytes(),
			"A[^1]\n\n[^1]: One.\n\nB[^2]\n\n[^2]: Two.\n",
			undocx.WarnNoteMarks,
		},
		{
			"a number format that is not known is written in decimal",
			docxtest.New().SectPr(sect(`<w:numFmt w:val="thaiCounting"/>`, "")).Footnotes(fn(1, "One.")).Body(para(r("A"), fnRef(1))).Bytes(),
			"A[^1]\n\n[^1]: One.\n",
			undocx.WarnNumberFormat,
		},
	}
	for _, c := range cases {
		doc := mustOpen(t, c.doc)
		md, err := doc.Markdown(ctx, undocx.MarkdownOptions{})
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		if md != c.md || codes(doc) != c.code {
			t.Errorf("%s: warnings %q, Markdown\n%s\nwant\n%s", c.name, codes(doc), md, c.md)
		}
	}
}

// cutPart returns the package of d with one part cut off after the first
// occurrence of a word.
func cutPart(t *testing.T, d *docxtest.Doc, name, after string) []byte {
	t.Helper()
	entries := d.Entries()
	for i, e := range entries {
		if e.Name == name {
			k := bytes.Index(e.Data, []byte(after))
			if k < 0 {
				t.Fatalf("%s has no %q", name, after)
			}
			entries[i].Data = e.Data[:k+len(after)]
			return docxtest.Zip(entries...)
		}
	}
	t.Fatalf("no part %s", name)
	return nil
}

// The notes part is read only when the text refers to a note, and a limit
// met in it is an error like one met in the body.
func TestNoteLimits(t *testing.T) {
	big := fn(1, strings.Repeat("long ", 50000))
	body := []string{p("No notes here."), para(r("A"), fnRef(1))}
	data := docxtest.New().Footnotes(big).Body(body...).Bytes()
	doc, err := open(data, undocx.Options{Limits: undocx.Limits{MaxTokenBytes: 4096}})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	var last error
	for _, err := range doc.Blocks(ctx, undocx.ReadOptions{}) {
		if err != nil {
			last = err
			break
		}
		n++
	}
	var lim *undocx.LimitError
	// The paragraph that the limit cut is kept, as one cut by damage is.
	if n != 2 || !errors.As(last, &lim) {
		t.Errorf("%d blocks, then %v", n, last)
	}
	// Stopping before the reference never opens the part.
	doc, err = open(data, undocx.Options{Limits: undocx.Limits{MaxTokenBytes: 4096}})
	if err != nil {
		t.Fatal(err)
	}
	for b, err := range doc.Blocks(ctx, undocx.ReadOptions{}) {
		if err != nil || b.Text() != "No notes here." {
			t.Errorf("%q, %v", b.Text(), err)
		}
		break
	}
}

// A cut at MaxBytes keeps the notes of the blocks before it.
func TestNotesCut(t *testing.T) {
	numbered := abs(0, lvl(0, 1, "decimal", "%1.", ""), lvl(1, 1, "bullet", "•", "")) + num(1, 0, "")
	item := func(level int, content ...string) string {
		return para(append([]string{fmt.Sprintf(`<w:pPr><w:numPr><w:ilvl w:val="%d"/><w:numId w:val="1"/></w:numPr></w:pPr>`, level)}, content...)...)
	}
	doc := mustOpen(t, docxtest.New().Numbering(numbered).Footnotes(fn(1, "One.")+fn(2, "Two.")).
		Body(para(r("Start"), fnRef(1)), item(0, r("first")), item(1, r("inner"), fnRef(2)), item(1, r(strings.Repeat("long ", 40))), p("After.")).Bytes())
	md, err := doc.Markdown(ctx, undocx.MarkdownOptions{MaxBytes: 80})
	if err != nil {
		t.Fatal(err)
	}
	want := "Start[^1]\n\n[^1]: One.\n\n1. first\n   - inner[^2]\n\n[^2]: Two.\n\n<!-- The document continues. This output was cut short at the size asked for. -->\n"
	if md != want {
		t.Errorf("got\n%s\nwant\n%s", md, want)
	}
}

// A Strict document names its notes parts with other relationship types.
func TestStrictNotes(t *testing.T) {
	got := markdown(t, docxtest.New().Strict().Footnotes(fn(1, "One.")).Endnotes(en(1, "End.")).Body(para(r("A"), fnRef(1), enRef(1))))
	if want := "A[^1][^i]\n\n[^1]: One.\n\n[^i]: End.\n"; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// The cost of notes grows with their number and no faster: many notes, many
// notes with one mark, and one note referred to many times.
func TestNoteTime(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	timeIt := func(n int, ref func(i int) string, notes func(i int) string) (time.Duration, int) {
		var body, part strings.Builder
		for i := 1; i <= n; i++ {
			body.WriteString(para(r("Sentence."), ref(i)))
			part.WriteString(notes(i))
		}
		doc := mustOpen(t, docxtest.New().Footnotes(part.String()).Body(body.String()).Bytes())
		var md, text bytes.Buffer
		start := time.Now()
		if err := doc.WriteMarkdown(ctx, &md, undocx.MarkdownOptions{}); err != nil {
			t.Fatal(err)
		}
		if err := doc.WriteText(ctx, &text, undocx.ReadOptions{}); err != nil {
			t.Fatal(err)
		}
		return time.Since(start), md.Len()
	}
	note := func(i int) string { return fn(i, "A note.") }
	shapes := []struct {
		name  string
		ref   func(i int) string
		notes func(i int) string
	}{
		{"numbered", fnRef, note},
		{"one mark", func(i int) string { return customRef(i, "*") }, note},
		{"one note", func(int) string { return fnRef(1) }, func(i int) string {
			if i > 1 {
				return ""
			}
			return fn(1, strings.Repeat("A long note. ", 1000))
		}},
	}
	for _, s := range shapes {
		small, _ := timeIt(4000, s.ref, s.notes)
		large, size := timeIt(40000, s.ref, s.notes)
		if large > 30*small {
			t.Errorf("%s: 10 times the notes took %s against %s", s.name, large, small)
		}
		t.Logf("%s: 4,000 notes: %s; 40,000 notes: %s, %d bytes of Markdown", s.name, small, large, size)
	}
}

// FuzzNotes reads a document whose main part, footnotes and endnotes are
// arbitrary bytes inside a sound package.
func FuzzNotes(f *testing.F) {
	seed := docxtest.New().SectPr(sect(`<w:numFmt w:val="chicago"/><w:numStart w:val="2147483647"/>`, `<w:numRestart w:val="eachSect"/>`)).
		Footnotes(fn(1, "One.")+fnOf(2, p("* Two."), tbl(2, tr(tc("a"), tc("b"))), p(""))+fn(3, "Three.")).Endnotes(en(1, "End.")).
		Body(docxtest.PPr(sect(`<w:numStart w:val="0"/>`, `<w:numFmt w:val="decimal"/>`), r("A"), fnRef(1), customRef(2, "*"), enRef(1)),
			tbl(2, tr(tcPr("", para(r("c"), fnRef(3))), tc("d"))), p(""))
	entries := seed.Entries()
	part := func(name string) int {
		for i, e := range entries {
			if e.Name == name {
				return i
			}
		}
		f.Fatalf("no part %s", name)
		return 0
	}
	main, foot, end := part("word/document.xml"), part("word/footnotes.xml"), part("word/endnotes.xml")
	f.Add(entries[main].Data, entries[foot].Data, entries[end].Data)
	f.Add(entries[main].Data, entries[foot].Data[:len(entries[foot].Data)/2], []byte(nil))
	f.Fuzz(func(t *testing.T, document, footnotes, endnotes []byte) {
		e := append([]docxtest.Entry(nil), entries...)
		e[main].Data, e[foot].Data, e[end].Data = document, footnotes, endnotes
		doc, err := open(docxtest.Zip(e...), undocx.Options{Limits: undocx.Limits{MaxDepth: 64, MaxTokenBytes: 1 << 16, MaxPartBytes: 1 << 20}})
		if err != nil {
			return
		}
		names := map[string]bool{}
		refs := map[string]bool{}
		var walk func(bs []undocx.Block, top bool)
		walk = func(bs []undocx.Block, top bool) {
			for _, b := range bs {
				for _, in := range b.Inlines {
					if in.Kind == undocx.NoteRef {
						refs[in.Note] = true
					}
				}
				switch b.Kind {
				case undocx.Note:
					if !top {
						t.Fatalf("a note inside another block")
					}
					if b.Note == nil || b.Note.Name == "" || names[b.Note.Name] || strings.ContainsAny(b.Note.Name, " \t\n^[]") {
						t.Fatalf("note named %q", b.Note.Name)
					}
					names[b.Note.Name] = true
					if !refs[b.Note.Name] {
						t.Fatalf("note %q comes before any reference to it", b.Note.Name)
					}
					walk(b.Note.Blocks, false)
				case undocx.Table:
					for _, row := range b.Table.Rows {
						for _, c := range row.Cells {
							walk(c.Blocks, false)
						}
					}
				}
			}
		}
		var bs []undocx.Block
		for b, err := range doc.Blocks(ctx, undocx.ReadOptions{}) {
			if err != nil {
				break
			}
			bs = append(bs, b)
		}
		walk(bs, true)
		doc.Markdown(ctx, undocx.MarkdownOptions{MaxBytes: 4096})
		doc.Text(ctx, undocx.ReadOptions{Placeholders: true})
	})
}
