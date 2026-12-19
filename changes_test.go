package undocx_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gomcpgo/undocx"
	"github.com/gomcpgo/undocx/internal/docxtest"
)

// The authors of tracked changes in these tests.
const (
	byAnn = ` w:author="Ann Lee" w:date="2026-01-05T10:00:00Z"`
	byRaj = ` w:author="Raj Patel" w:date="2026-01-06T09:30:00Z"`
)

// ins is inserted content, and del deleted text, as Word writes them.
func ins(id int, by string, content ...string) string {
	return fmt.Sprintf(`<w:ins w:id="%d"%s>%s</w:ins>`, id, by, strings.Join(content, ""))
}

func del(id int, by, text string) string {
	return fmt.Sprintf(`<w:del w:id="%d"%s><w:r><w:delText xml:space="preserve">%s</w:delText></w:r></w:del>`, id, by, docxtest.Esc(text))
}

// mark is the properties of a paragraph whose mark a change inserted or
// deleted, with what else the paragraph states.
func mark(kind string, id int, by string, pPr ...string) string {
	return strings.Join(pPr, "") + fmt.Sprintf(`<w:rPr><w:%s w:id="%d"%s/></w:rPr>`, kind, id, by)
}

// modes is the three ways to read changes, in the order the cases give their
// outputs.
var modes = []undocx.ChangeMode{undocx.AcceptAll, undocx.ShowMarkup, undocx.RejectAll}

// Each rule about tracked changes, with the Markdown and the text of the
// document in each of the three modes: accepted, shown, rejected.
func TestChanges(t *testing.T) {
	headings := docxtest.NormalStyle + docxtest.Style("H1", "heading 1", "", "", "")
	numbered := abs(0, lvl(0, 1, "decimal", "%1.", "")) + num(1, 0, "")
	numPr := `<w:numPr><w:ilvl w:val="0"/><w:numId w:val="1"/></w:numPr>`
	cases := []struct {
		name string
		doc  *docxtest.Doc
		md   [3]string
		text [3]string
	}{
		{
			"a deletion straight followed by an insertion by the same person on the same day is a substitution",
			docxtest.New().Body(para(r("The fee is "), del(1, byAnn, "100"), ins(2, byAnn, r("250")), r(" dollars."))),
			[3]string{
				"The fee is 250 dollars.\n",
				"The fee is {~~100~>250~~}{>>Ann Lee, 2026-01-05<<} dollars.\n",
				"The fee is 100 dollars.\n",
			},
			[3]string{
				"The fee is 250 dollars.\n",
				"The fee is {~~100~>250~~}{>>Ann Lee, 2026-01-05<<} dollars.\n",
				"The fee is 100 dollars.\n",
			},
		},
		{
			"changes by two people are each their own",
			docxtest.New().Body(para(r("The fee is "), del(1, byAnn, "100"), ins(2, byRaj, r("250")), r(" dollars."))),
			[3]string{
				"The fee is 250 dollars.\n",
				"The fee is {--100--}{>>Ann Lee, 2026-01-05<<}{++250++}{>>Raj Patel, 2026-01-06<<} dollars.\n",
				"The fee is 100 dollars.\n",
			},
			[3]string{
				"The fee is 250 dollars.\n",
				"The fee is {--100--}{>>Ann Lee, 2026-01-05<<}{++250++}{>>Raj Patel, 2026-01-06<<} dollars.\n",
				"The fee is 100 dollars.\n",
			},
		},
		{
			"the marks hug the text; runs of one change by one person are one change, whatever their times",
			docxtest.New().Body(para(r("Pay"), ins(1, byAnn, r(" in full")),
				ins(2, ` w:author="Ann Lee" w:date="2026-01-05T10:07:00Z"`, `<w:r><w:rPr><w:b/></w:rPr><w:t xml:space="preserve"> now</w:t></w:r>`), r("."))),
			[3]string{"Pay in full **now**.\n", "Pay {++in full **now**++}{>>Ann Lee, 2026-01-05<<}.\n", "Pay.\n"},
			[3]string{"Pay in full now.\n", "Pay {++in full now++}{>>Ann Lee, 2026-01-05<<}.\n", "Pay.\n"},
		},
		{
			"moved text appears once: where it went when accepted, where it was when rejected; shown, it is in both places",
			docxtest.New().Body(
				para(`<w:moveFromRangeStart w:id="1"`+byAnn+` w:name="move1"/>`, `<w:moveFrom w:id="2"`+byAnn+`>`+r("Moved. ")+`</w:moveFrom>`, `<w:moveFromRangeEnd w:id="1"/>`, r("Stays.")),
				para(r("Before. "), `<w:moveToRangeStart w:id="3"`+byAnn+` w:name="move1"/>`, `<w:moveTo w:id="4"`+byAnn+`>`+r("Moved.")+`</w:moveTo>`, `<w:moveToRangeEnd w:id="3"/>`)),
			[3]string{
				"Stays.\n\nBefore. Moved.\n",
				"{--Moved.--}{>>Ann Lee, 2026-01-05, moved<<} Stays.\n\nBefore. {++Moved.++}{>>Ann Lee, 2026-01-05, moved<<}\n",
				"Moved. Stays.\n\nBefore.\n",
			},
			[3]string{
				"Stays.\nBefore. Moved.\n",
				"{--Moved.--}{>>Ann Lee, 2026-01-05, moved<<} Stays.\nBefore. {++Moved.++}{>>Ann Lee, 2026-01-05, moved<<}\n",
				"Moved. Stays.\nBefore.\n",
			},
		},
		{
			"a change of formatting is not marked; rejected, the old formatting is back",
			docxtest.New().Body(para(`<w:r><w:rPr><w:b/><w:rPrChange w:id="1"` + byAnn + `><w:rPr><w:i/></w:rPr></w:rPrChange></w:rPr><w:t>Now bold.</w:t></w:r>`)),
			[3]string{"**Now bold.**\n", "**Now bold.**\n", "*Now bold.*\n"},
			[3]string{"Now bold.\n", "Now bold.\n", "Now bold.\n"},
		},
		{
			"rejected, a paragraph has its old style",
			docxtest.New().Styles(headings).Body(docxtest.PPr(`<w:pStyle w:val="H1"/><w:pPrChange w:id="1"`+byAnn+`><w:pPr/></w:pPrChange>`, r("Terms")), p("Text.")),
			[3]string{"# Terms\n\nText.\n", "# Terms\n\nText.\n", "Terms\n\nText.\n"},
			[3]string{"Terms\nText.\n", "Terms\nText.\n", "Terms\nText.\n"},
		},
		{
			"a deleted paragraph mark joins two paragraphs, shown too; an inserted one does when rejected",
			docxtest.New().Body(
				docxtest.PPr(mark("del", 1, byAnn), r("First part ")), p("second part."),
				docxtest.PPr(mark("ins", 2, byAnn), r("Third part ")), p("fourth part.")),
			[3]string{
				"First part second part.\n\nThird part\n\nfourth part.\n",
				"First part second part.\n\nThird part\n\nfourth part.\n",
				"First part\n\nsecond part.\n\nThird part fourth part.\n",
			},
			[3]string{
				"First part second part.\nThird part\nfourth part.\n",
				"First part second part.\nThird part\nfourth part.\n",
				"First part\nsecond part.\nThird part fourth part.\n",
			},
		},
		{
			"a deleted paragraph is deleted text at the start of the next one when shown",
			docxtest.New().Body(docxtest.PPr(mark("del", 1, byAnn), del(2, byAnn, "Old paragraph.")), p("Next one.")),
			[3]string{"Next one.\n", "{--Old paragraph.--}{>>Ann Lee, 2026-01-05<<} Next one.\n", "Old paragraph.\n\nNext one.\n"},
			[3]string{"Next one.\n", "{--Old paragraph.--}{>>Ann Lee, 2026-01-05<<} Next one.\n", "Old paragraph.\nNext one.\n"},
		},
		{
			"a new paragraph is inserted text of its own when shown, and gone when rejected",
			docxtest.New().Body(p("Before."), docxtest.PPr(mark("ins", 1, byAnn), ins(2, byAnn, r("New paragraph."))), p("After.")),
			[3]string{"Before.\n\nNew paragraph.\n\nAfter.\n", "Before.\n\n{++New paragraph.++}{>>Ann Lee, 2026-01-05<<}\n\nAfter.\n", "Before.\n\nAfter.\n"},
			[3]string{"Before.\nNew paragraph.\nAfter.\n", "Before.\n{++New paragraph.++}{>>Ann Lee, 2026-01-05<<}\nAfter.\n", "Before.\nAfter.\n"},
		},
		{
			"a list counts the paragraphs that are there: an inserted item counts only when not rejected",
			docxtest.New().Numbering(numbered).Body(
				docxtest.PPr(numPr, r("One")),
				docxtest.PPr(mark("ins", 1, byAnn, numPr), ins(2, byAnn, r("New"))),
				docxtest.PPr(numPr, r("Two"))),
			[3]string{
				"1. One\n2. New\n3. Two\n",
				"1. One\n2. {++New++}{>>Ann Lee, 2026-01-05<<}\n3. Two\n",
				"1. One\n2. Two\n",
			},
			[3]string{"1. One\n2. New\n3. Two\n", "1. One\n2. {++New++}{>>Ann Lee, 2026-01-05<<}\n3. Two\n", "1. One\n2. Two\n"},
		},
		{
			"rejected, a paragraph numbered by a change has its old numbering",
			docxtest.New().Numbering(numbered).Body(
				docxtest.PPr(numPr, r("One")),
				docxtest.PPr(numPr+`<w:pPrChange w:id="1"`+byAnn+`><w:pPr/></w:pPrChange>`, r("Now numbered")),
				docxtest.PPr(numPr, r("Two"))),
			[3]string{"1. One\n2. Now numbered\n3. Two\n", "1. One\n2. Now numbered\n3. Two\n", "1. One\n\nNow numbered\n\n2. Two\n"},
			[3]string{"1. One\n2. Now numbered\n3. Two\n", "1. One\n2. Now numbered\n3. Two\n", "1. One\nNow numbered\n2. Two\n"},
		},
		{
			"a deleted row is gone when accepted, and an inserted one when rejected; shown, their text is marked",
			docxtest.New().Body(tbl(2,
				tr(tc("Item"), tc("Price")),
				docxtest.TrPr(`<w:del w:id="1"`+byAnn+`/>`, `<w:tc><w:p>`+del(2, byAnn, "Old")+`</w:p></w:tc>`, `<w:tc><w:p>`+del(3, byAnn, "5")+`</w:p></w:tc>`),
				docxtest.TrPr(`<w:ins w:id="4"`+byRaj+`/>`, tc("New"), tc("7"))), p("")),
			[3]string{
				"| Item | Price |\n| --- | --- |\n| New | 7 |\n",
				"| Item | Price |\n| --- | --- |\n| {--Old--}{>>Ann Lee, 2026-01-05<<} | {--5--}{>>Ann Lee, 2026-01-05<<} |\n| {++New++}{>>Raj Patel, 2026-01-06<<} | {++7++}{>>Raj Patel, 2026-01-06<<} |\n",
				"| Item | Price |\n| --- | --- |\n| Old | 5 |\n",
			},
			[3]string{
				"Item\tPrice\nNew\t7\n",
				"Item\tPrice\n{--Old--}{>>Ann Lee, 2026-01-05<<}\t{--5--}{>>Ann Lee, 2026-01-05<<}\n{++New++}{>>Raj Patel, 2026-01-06<<}\t{++7++}{>>Raj Patel, 2026-01-06<<}\n",
				"Item\tPrice\nOld\t5\n",
			},
		},
		{
			"rejected, an inserted cell is gone and a deleted one is back",
			docxtest.New().Body(tbl(2,
				tr(tc("A"), tc("B")),
				tr(`<w:tc><w:tcPr><w:cellDel w:id="1"`+byAnn+`/></w:tcPr><w:p>`+r("Gone")+`</w:p></w:tc>`, tc("C"), `<w:tc><w:tcPr><w:cellIns w:id="2"`+byAnn+`/></w:tcPr><w:p>`+r("Added")+`</w:p></w:tc>`)), p("")),
			[3]string{
				"| A | B |\n| --- | --- |\n| C | Added |\n",
				"| A | B |  |\n| --- | --- | --- |\n| {--Gone--}{>>Ann Lee, 2026-01-05<<} | C | {++Added++}{>>Ann Lee, 2026-01-05<<} |\n",
				"| A | B |\n| --- | --- |\n| Gone | C |\n",
			},
			[3]string{
				"A\tB\nC\tAdded\n",
				"A\tB\n{--Gone--}{>>Ann Lee, 2026-01-05<<}\tC\t{++Added++}{>>Ann Lee, 2026-01-05<<}\n",
				"A\tB\nGone\tC\n",
			},
		},
		{
			"a note referred to from deleted text comes only when the text is there",
			docxtest.New().Footnotes(fn(1, "Kept.") + fn(2, "Cut.") + fn(3, "Added.")).Body(para(r("A"), fnRef(1),
				`<w:del w:id="1"`+byAnn+`><w:r>`+super+`<w:footnoteReference w:id="2"/></w:r></w:del>`,
				ins(2, byAnn, `<w:r>`+super+`<w:footnoteReference w:id="3"/></w:r>`), r(" B."))),
			[3]string{
				"A[^1][^2] B.\n\n[^1]: Kept.\n\n[^2]: Added.\n",
				"A[^1]{~~[^2]~>[^3]~~}{>>Ann Lee, 2026-01-05<<} B.\n\n[^1]: Kept.\n\n[^2]: Cut.\n\n[^3]: Added.\n",
				"A[^1][^2] B.\n\n[^1]: Kept.\n\n[^2]: Cut.\n",
			},
			[3]string{
				"A B.\n1 Kept.\n2 Added.\n",
				"A B.\n1 Kept.\n2 Cut.\n3 Added.\n",
				"A B.\n1 Kept.\n2 Cut.\n",
			},
		},
		{
			"a comment on deleted text is shown when the changes are; one on inserted text goes when they are rejected",
			docxtest.New().Comments(cm(0, "Why cut?") + cm(1, "Why add?")).Body(para(r("Keep "),
				`<w:del w:id="5"`+byAnn+`>`+from(0)+`<w:r><w:delText>this</w:delText></w:r>`+to(0)+`</w:del>`,
				ins(6, byAnn, on(1, "that")), r("."))),
			[3]string{
				"Keep {==that==}{>>Ann Lee, 2026-02-01: Why add?<<}.\n",
				"Keep {--this--}{>>Ann Lee, 2026-01-05<<}{>>Ann Lee, 2026-02-01: Why cut?<<}{++that++}{>>Ann Lee, 2026-01-05<<}{>>Ann Lee, 2026-02-01: Why add?<<}.\n",
				"Keep {==this==}{>>Ann Lee, 2026-02-01: Why cut?<<}.\n",
			},
			[3]string{
				"Keep that.\n[Comment by Ann Lee, 2026-02-01: Why add?]\n",
				"Keep {--this--}{>>Ann Lee, 2026-01-05<<}{++that++}{>>Ann Lee, 2026-01-05<<}.\n[Comment by Ann Lee, 2026-02-01: Why cut?]\n[Comment by Ann Lee, 2026-02-01: Why add?]\n",
				"Keep this.\n[Comment by Ann Lee, 2026-02-01: Why cut?]\n",
			},
		},
		{
			"rejecting section properties restores both note formats and the old start",
			docxtest.New().Body(para(r("A"), fnRef(1), r(" B"), enRef(1))).
				Footnotes(fn(1, "Foot.")).Endnotes(en(1, "End.")).
				SectPr(`<w:sectPr><w:footnotePr><w:numStart w:val="5"/></w:footnotePr><w:sectPrChange w:id="1"` + byAnn + `>` +
					sect(`<w:numFmt w:val="upperRoman"/><w:numStart w:val="3"/>`, `<w:numFmt w:val="lowerLetter"/>`) +
					`</w:sectPrChange></w:sectPr>`),
			[3]string{
				"A[^5] B[^i]\n\n[^5]: Foot.\n\n[^i]: End.\n",
				"A[^5] B[^i]\n\n[^5]: Foot.\n\n[^i]: End.\n",
				"A[^III] B[^a]\n\n[^III]: Foot.\n\n[^a]: End.\n",
			},
			[3]string{"A B\n5 Foot.\ni End.\n", "A B\n5 Foot.\ni End.\n", "A B\nIII Foot.\na End.\n"},
		},
		{
			"text that reads as the arrow of a substitution has it escaped",
			docxtest.New().Body(p("a ~> b")),
			[3]string{"a \\~> b\n", "a \\~> b\n", "a \\~> b\n"},
			[3]string{"a ~> b\n", "a ~> b\n", "a ~> b\n"},
		},
		{
			"a change with no author or date has no comment after it; rejected, the text is as it was, spaces and all",
			docxtest.New().Body(para(r("A "), `<w:ins w:id="1">`+r("new")+`</w:ins>`, r(" word."))),
			[3]string{"A new word.\n", "A {++new++} word.\n", "A  word.\n"},
			[3]string{"A new word.\n", "A {++new++} word.\n", "A  word.\n"},
		},
	}
	for _, c := range cases {
		doc := mustOpen(t, c.doc.Bytes())
		for i, mode := range modes {
			md, err := doc.Markdown(ctx, undocx.MarkdownOptions{ReadOptions: undocx.ReadOptions{TrackedChanges: mode}})
			if err != nil {
				t.Errorf("%s, mode %d: %v", c.name, i, err)
			}
			if md != c.md[i] {
				t.Errorf("%s, mode %d: Markdown\n%s\nwant\n%s", c.name, i, md, c.md[i])
			}
			txt, err := doc.Text(ctx, undocx.ReadOptions{TrackedChanges: mode})
			if err != nil {
				t.Errorf("%s, mode %d: %v", c.name, i, err)
			}
			if txt != c.text[i] {
				t.Errorf("%s, mode %d: text\n%q\nwant\n%q", c.name, i, txt, c.text[i])
			}
		}
	}
}

func TestRejectSectionProperties(t *testing.T) {
	d := docxtest.New()
	h := d.Header(p("Header"))
	f := d.Footer(p("Footer"))
	d.Body(ppr(`<w:sectPr>`+hdrRef("default", h)+ftrRef("default", f)+
		`<w:footnotePr><w:numStart w:val="5"/></w:footnotePr>`+
		`<w:sectPrChange w:id="1"`+byAnn+`><w:sectPr/></w:sectPrChange></w:sectPr>`, r("One"), fnRef(1)),
		para(r("Two"), fnRef(2))).
		Footnotes(fn(1, "First.") + fn(2, "Second.")).
		SectPr(`<w:sectPr><w:sectPrChange w:id="2"` + byAnn + `><w:sectPr><w:type w:val="continuous"/>` +
			`<w:footnotePr><w:numStart w:val="7"/><w:numRestart w:val="eachSect"/></w:footnotePr>` +
			`</w:sectPr></w:sectPrChange></w:sectPr>`)
	_, text := both(t, d, undocx.ReadOptions{TrackedChanges: undocx.RejectAll, HeadersFooters: true, Breaks: true})
	if want := "[header]\nHeader\nOne\n1 First.\n[footer]\nFooter\nTwo\n1 Second.\n"; text != want {
		t.Errorf("text = %q, want %q", text, want)
	}
}

// More rules, each shown in the one mode it is about.
func TestChangeRules(t *testing.T) {
	headings := docxtest.NormalStyle + docxtest.Style("H1", "heading 1", "", "", "")
	cases := []struct {
		name string
		mode undocx.ChangeMode
		doc  *docxtest.Doc
		md   string
	}{
		{
			"shown, a table with a merged cell is HTML, with the marks as text",
			undocx.ShowMarkup,
			docxtest.New().Body(tbl(2, tr(tcPr(`<w:gridSpan w:val="2"/>`, para(r("Fee "), del(1, byAnn, "100"), ins(2, byAnn, r("250"))))), tr(tc("a"), tc("b"))), p("")),
			"<table>\n<tr><td colspan=\"2\">Fee {--100--}{&gt;&gt;Ann Lee, 2026-01-05&lt;&lt;}{++250++}{&gt;&gt;Ann Lee, 2026-01-05&lt;&lt;}</td></tr>\n<tr><td>a</td><td>b</td></tr>\n</table>\n",
		},
		{
			"shown, a heading keeps its marks, and its path is its text as accepted",
			undocx.ShowMarkup,
			docxtest.New().Styles(headings).Body(docxtest.PStyle("H1", "Terms ")+"", para(r("Text.")),
				`<w:p><w:pPr><w:pStyle w:val="H1"/></w:pPr>`+del(1, byAnn, "Old")+ins(2, byAnn, r("New"))+`</w:p>`),
			"# Terms\n\nText.\n\n# {~~Old~>New~~}{>>Ann Lee, 2026-01-05<<}\n",
		},
		{
			"a text box in deleted text goes with it",
			undocx.AcceptAll,
			docxtest.New().Body(para(r("Kept."), `<w:del w:id="1"`+byAnn+`>`+vmlBox(p("BOXED"))+`</w:del>`)),
			"Kept.\n",
		},
		{
			"rejected, a field has the instruction it had: a deleted one is back",
			undocx.RejectAll,
			docxtest.New().Body(para(r("See "),
				`<w:r><w:fldChar w:fldCharType="begin"/></w:r>`,
				`<w:del w:id="1"`+byAnn+`><w:r><w:delInstrText xml:space="preserve"> HYPERLINK "https://old.example/" </w:delInstrText></w:r></w:del>`,
				ins(2, byAnn, `<w:r><w:instrText xml:space="preserve"> HYPERLINK "https://new.example/" </w:instrText></w:r>`),
				`<w:r><w:fldChar w:fldCharType="separate"/></w:r>`, r("the site"), `<w:r><w:fldChar w:fldCharType="end"/></w:r>`, r("."))),
			"See [the site](https://old.example/).\n",
		},
		{
			"accepted, the same field has the new instruction",
			undocx.AcceptAll,
			docxtest.New().Body(para(r("See "),
				`<w:r><w:fldChar w:fldCharType="begin"/></w:r>`,
				`<w:del w:id="1"`+byAnn+`><w:r><w:delInstrText xml:space="preserve"> HYPERLINK "https://old.example/" </w:delInstrText></w:r></w:del>`,
				ins(2, byAnn, `<w:r><w:instrText xml:space="preserve"> HYPERLINK "https://new.example/" </w:instrText></w:r>`),
				`<w:r><w:fldChar w:fldCharType="separate"/></w:r>`, r("the site"), `<w:r><w:fldChar w:fldCharType="end"/></w:r>`, r("."))),
			"See [the site](https://new.example/).\n",
		},
		{
			"shown, a field has the instruction as accepted",
			undocx.ShowMarkup,
			docxtest.New().Body(para(r("See "),
				`<w:r><w:fldChar w:fldCharType="begin"/></w:r>`,
				`<w:del w:id="1"`+byAnn+`><w:r><w:delInstrText xml:space="preserve"> HYPERLINK "https://old.example/" </w:delInstrText></w:r></w:del>`,
				ins(2, byAnn, `<w:r><w:instrText xml:space="preserve"> HYPERLINK "https://new.example/" </w:instrText></w:r>`),
				`<w:r><w:fldChar w:fldCharType="separate"/></w:r>`, r("the site"), `<w:r><w:fldChar w:fldCharType="end"/></w:r>`, r("."))),
			"See [the site](https://new.example/).\n",
		},
		{
			"rejected, a cell has the span it had",
			undocx.RejectAll,
			docxtest.New().Body(tbl(2, tr(tcPr(`<w:gridSpan w:val="2"/><w:tcPrChange w:id="1"`+byAnn+`><w:tcPr/></w:tcPrChange>`, p("wide")), tc("next")), tr(tc("c"), tc("d"))), p("")),
			"| wide | next |\n| --- | --- |\n| c | d |\n",
		},
		{
			"rejected, a merge made by a change is undone",
			undocx.RejectAll,
			docxtest.New().Body(tbl(2, tr(tcPr(`<w:vMerge w:val="restart"/>`, p("top")), tc("x")), tr(tcPr(`<w:cellMerge w:id="1"`+byAnn+` w:vMerge="cont"/>`, p("under")), tc("y"))), p("")),
			"| top | x |\n| --- | --- |\n| under | y |\n",
		},
		{
			"accepted, it is made",
			undocx.AcceptAll,
			docxtest.New().Body(tbl(2, tr(tcPr(`<w:vMerge w:val="restart"/>`, p("top")), tc("x")), tr(tcPr(`<w:cellMerge w:id="1"`+byAnn+` w:vMerge="cont"/>`, p("under")), tc("y"))), p("")),
			"<table>\n<tr><td rowspan=\"2\">top</td><td>x</td></tr>\n<tr><td>y</td></tr>\n</table>\n",
		},
		{
			"an inserted paragraph mark moved here by a move runs on when rejected",
			undocx.RejectAll,
			docxtest.New().Body(docxtest.PPr(mark("moveTo", 1, byAnn), r("One ")), p("two.")),
			"One two.\n",
		},
	}
	for _, c := range cases {
		doc := mustOpen(t, c.doc.Bytes())
		md, err := doc.Markdown(ctx, undocx.MarkdownOptions{ReadOptions: undocx.ReadOptions{TrackedChanges: c.mode}})
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		if md != c.md {
			t.Errorf("%s: Markdown\n%s\nwant\n%s", c.name, md, c.md)
		}
	}
}

// Header rows follow the properties of the rows and the table as they are
// in each mode.
func TestChangedHeaderRows(t *testing.T) {
	firstRow := docxtest.NormalStyle + `<w:style w:type="table" w:styleId="Grid"><w:name w:val="Grid"/><w:tblStylePr w:type="firstRow"><w:rPr><w:b/></w:rPr></w:tblStylePr></w:style>`
	cases := []struct {
		name string
		doc  *docxtest.Doc
	}{
		{"a row made a header row by a change", docxtest.New().Body(tbl(2, trPr(`<w:tblHeader/><w:trPrChange w:id="1"`+byAnn+`><w:trPr/></w:trPrChange>`, tc("a"), tc("b")), tr(tc("c"), tc("d"))), p(""))},
		{"a table given a style that sets its first row apart", docxtest.New().Styles(firstRow).Body(`<w:tbl><w:tblPr><w:tblStyle w:val="Grid"/><w:tblLook w:firstRow="1"/><w:tblPrChange w:id="1"`+byAnn+`><w:tblPr><w:tblLook w:firstRow="1"/></w:tblPr></w:tblPrChange></w:tblPr><w:tblGrid><w:gridCol w:w="2000"/><w:gridCol w:w="2000"/></w:tblGrid>`+
			tr(tc("a"), tc("b"))+tr(tc("c"), tc("d"))+`</w:tbl>`, p(""))},
	}
	for _, c := range cases {
		doc := mustOpen(t, c.doc.Bytes())
		for _, m := range []struct {
			mode   undocx.ChangeMode
			header bool
		}{{undocx.AcceptAll, true}, {undocx.ShowMarkup, true}, {undocx.RejectAll, false}} {
			var bs []undocx.Block
			for b, err := range doc.Blocks(ctx, undocx.ReadOptions{TrackedChanges: m.mode}) {
				if err != nil {
					t.Fatal(err)
				}
				bs = append(bs, b)
			}
			if len(bs) != 1 || bs[0].Table == nil {
				t.Fatalf("%s: %d blocks", c.name, len(bs))
			}
			if got := bs[0].Table.Rows[0].Header; got != m.header {
				t.Errorf("%s, mode %d: header %v", c.name, m.mode, got)
			}
		}
	}
}

// What Blocks says of a change, when changes are shown.
func TestChangeInlines(t *testing.T) {
	doc := mustOpen(t, docxtest.New().Body(para(r("A "), del(1, byAnn, "old"), ins(2, byRaj, r("new"))),
		para(`<w:moveToRangeStart w:id="9" w:name="m"/><w:moveTo w:id="3"`+byAnn+`>`+r("Moved")+`</w:moveTo><w:moveToRangeEnd w:id="9"/>`),
		para(`<w:moveTo w:id="4"`+byAnn+`>`+r("No range")+`</w:moveTo>`)).Bytes())
	var got []string
	for b, err := range doc.Blocks(ctx, undocx.ReadOptions{TrackedChanges: undocx.ShowMarkup}) {
		if err != nil {
			t.Fatal(err)
		}
		for _, in := range b.Inlines {
			c := in.Change
			got = append(got, fmt.Sprintf("%s:%s:%v:%s:%s", in.Text, c.Kind, c.Moved, c.Author, c.Date.Format("2006-01-02T15:04")))
		}
	}
	want := []string{
		"A :unchanged:false::0001-01-01T00:00",
		"old:deleted:false:Ann Lee:2026-01-05T10:00",
		"new:inserted:false:Raj Patel:2026-01-06T09:30",
		"Moved:inserted:true:Ann Lee:2026-01-05T10:00",
		"No range:inserted:false:Ann Lee:2026-01-05T10:00", // a move with no range is an insertion to Word
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// In the other modes no inline has a change.
	for _, mode := range []undocx.ChangeMode{undocx.AcceptAll, undocx.RejectAll} {
		for b, err := range doc.Blocks(ctx, undocx.ReadOptions{TrackedChanges: mode}) {
			if err != nil {
				t.Fatal(err)
			}
			for _, in := range b.Inlines {
				if in.Change != (undocx.Change{}) {
					t.Errorf("mode %d: %q has a change", mode, in.Text)
				}
			}
		}
	}
}

// How Review counts changes: as Word lists them (checked in Word with
// documents built for the purpose).
func TestReviewCounts(t *testing.T) {
	later := ` w:author="Ann Lee" w:date="2026-01-05T10:07:00Z"`
	nextDay := ` w:author="Ann Lee" w:date="2026-01-06T09:00:00Z"`
	formatted := func(id int, text string) string {
		return fmt.Sprintf(`<w:r><w:rPr><w:b/><w:rPrChange w:id="%d"%s><w:rPr/></w:rPrChange></w:rPr><w:t xml:space="preserve">%s</w:t></w:r>`, id, byAnn, text)
	}
	restyled := func(id int, text string) string {
		return docxtest.PPr(fmt.Sprintf(`<w:pStyle w:val="H1"/><w:pPrChange w:id="%d"%s><w:pPr/></w:pPrChange>`, id, byAnn), r(text))
	}
	cases := []struct {
		name                                         string
		doc                                          *docxtest.Doc
		changes, insertions, deletions, moves, forms int
		authors                                      string
	}{
		{"runs of one person's insertion side by side are one change, whatever their times",
			docxtest.New().Body(para(r("A "), ins(1, byAnn, r("new ")), ins(2, later, r("words ")), ins(3, nextDay, r("here")), r(" B."))), 1, 1, 0, 0, 0, "Ann Lee 1"},
		{"another person's insertion is another change",
			docxtest.New().Body(para(r("A "), ins(1, byAnn, r("new ")), ins(2, byRaj, r("words")), r(" B."))), 2, 2, 0, 0, 0, "Ann Lee 1, Raj Patel 1"},
		{"text that is not changed between two insertions parts them",
			docxtest.New().Body(para(ins(1, byAnn, r("One ")), r("kept "), ins(2, byAnn, r("two.")))), 2, 2, 0, 0, 0, "Ann Lee 2"},
		{"a substitution is a deletion and an insertion",
			docxtest.New().Body(para(r("The fee is "), del(1, byAnn, "100"), ins(2, byAnn, r("250")), r(" dollars."))), 2, 1, 1, 0, 0, "Ann Lee 2"},
		{"two new paragraphs in a row are one insertion, marks and all",
			docxtest.New().Body(p("Before."), docxtest.PPr(mark("ins", 1, byAnn), ins(2, byAnn, r("New one."))), docxtest.PPr(mark("ins", 3, byAnn), ins(4, byAnn, r("New two."))), p("After.")), 1, 1, 0, 0, 0, "Ann Lee 1"},
		{"a paragraph split and two paragraphs joined are a change each",
			docxtest.New().Body(docxtest.PPr(mark("ins", 1, byAnn), r("First half")), p("second half."), docxtest.PPr(mark("del", 2, byAnn), r("Joined ")), p("together.")), 2, 1, 1, 0, 0, "Ann Lee 2"},
		{"a move is two changes, where the text was and where it went",
			docxtest.New().Body(para(`<w:moveFromRangeStart w:id="5" w:name="m"/>`, `<w:moveFrom w:id="1"`+byAnn+`>`+r("Moved. ")+`</w:moveFrom>`, `<w:moveFromRangeEnd w:id="5"/>`, r("Stays.")),
				para(r("Before. "), `<w:moveToRangeStart w:id="6" w:name="m"/>`, `<w:moveTo w:id="2"`+byAnn+`>`+r("Moved.")+`</w:moveTo>`, `<w:moveToRangeEnd w:id="6"/>`)), 2, 0, 0, 2, 0, "Ann Lee 2"},
		{"a move with no move ranges is a deletion and an insertion",
			docxtest.New().Body(para(`<w:moveFrom w:id="1"`+byAnn+`>`+r("Moved. ")+`</w:moveFrom>`, r("Stays.")), para(r("Before. "), `<w:moveTo w:id="2"`+byAnn+`>`+r("Moved.")+`</w:moveTo>`)), 2, 1, 1, 0, 0, "Ann Lee 2"},
		{"a mark inserted by one person and deleted by another is a change of each",
			docxtest.New().Body(docxtest.PPr(`<w:rPr><w:ins w:id="1"`+byRaj+`/><w:del w:id="2"`+byAnn+`/></w:rPr>`, r("First ")), p("second.")), 2, 1, 1, 0, 0, "Raj Patel 1, Ann Lee 1"},
		{"a row inserted by one person and deleted by another is one change of each, with the marks after it",
			docxtest.New().Body(tbl(1, tr(tc("Kept row")), trPr(`<w:ins w:id="1"`+byRaj+`/><w:del w:id="2"`+byAnn+`/>`, `<w:tc>`+docxtest.PPr(`<w:rPr><w:ins w:id="3"`+byRaj+`/><w:del w:id="4"`+byAnn+`/></w:rPr>`)+`</w:tc>`)),
				docxtest.PPr(`<w:rPr><w:ins w:id="5"`+byRaj+`/><w:del w:id="6"`+byAnn+`/></w:rPr>`), docxtest.PPr(`<w:rPr><w:del w:id="7"`+byAnn+`/></w:rPr>`, del(8, byAnn, "Deleted text.")), p("After.")), 2, 1, 1, 0, 0, "Raj Patel 1, Ann Lee 1"},
		{"deleted text inside another person's insertion does not part the deletions around it",
			docxtest.New().Body(para(r("A "), del(1, byAnn, "one "), `<w:ins w:id="2"`+byRaj+`>`+del(3, byAnn, "two ")+`</w:ins>`, del(4, byAnn, "three"), r(" B."))), 2, 1, 1, 0, 0, "Ann Lee 1, Raj Patel 1"},
		{"a field whose field characters were inserted is one insertion, its result and all",
			docxtest.New().Body(para(r("Page "), ins(1, byAnn, `<w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText xml:space="preserve"> PAGE </w:instrText></w:r><w:r><w:fldChar w:fldCharType="separate"/></w:r>`),
				r("1"), ins(2, byAnn, `<w:r><w:fldChar w:fldCharType="end"/></w:r>`), r(" end."))), 1, 1, 0, 0, 0, "Ann Lee 1"},
		{"a table's grid changed is not a change",
			docxtest.New().Body(`<w:tbl><w:tblPr/><w:tblGrid><w:gridCol w:w="3000"/><w:gridCol w:w="1000"/><w:tblGridChange w:id="1"><w:tblGrid><w:gridCol w:w="2000"/><w:gridCol w:w="2000"/></w:tblGrid></w:tblGridChange></w:tblGrid>`+tr(tc("a"), tc("b"))+`</w:tbl>`, p("After.")), 0, 0, 0, 0, 0, ""},
		{"a content control whose start was inserted (w:customXmlInsRangeStart) is an insertion",
			docxtest.New().Body(`<w:customXmlInsRangeStart w:id="1"`+byAnn+`/><w:sdt><w:sdtPr/><w:sdtContent><w:customXmlInsRangeEnd w:id="1"/>`+p("In a content control.")+`</w:sdtContent></w:sdt>`, p("After.")), 1, 1, 0, 0, 0, "Ann Lee 1"},
		{"custom XML whose start was inserted is not: Word drops custom XML",
			docxtest.New().Body(`<w:customXmlInsRangeStart w:id="1"`+byAnn+`/><w:customXml w:element="note"><w:customXmlInsRangeEnd w:id="1"/>`+p("Inside custom XML.")+`</w:customXml>`, p("After.")), 0, 0, 0, 0, 0, ""},
		{"formatting changed on runs side by side is one change",
			docxtest.New().Body(para(formatted(1, "one "), formatted(2, "two "), r("kept "), formatted(3, "three"))), 2, 0, 0, 0, 2, "Ann Lee 2"},
		{"paragraphs restyled one after the other are one change",
			docxtest.New().Styles(docxtest.NormalStyle+docxtest.Style("H1", "heading 1", "", "", "")).Body(restyled(1, "One"), restyled(2, "Two"), p("Body.")), 1, 0, 0, 0, 1, "Ann Lee 1"},
		{"a deleted row is one change with its text; an inserted row is one too",
			docxtest.New().Body(tbl(2, tr(tc("Item"), tc("Price")),
				trPr(`<w:del w:id="1"`+byAnn+`/>`, `<w:tc><w:p>`+del(2, byAnn, "Old")+`</w:p></w:tc>`, `<w:tc><w:p>`+del(3, byAnn, "5")+`</w:p></w:tc>`),
				trPr(`<w:ins w:id="4"`+byRaj+`/>`, tc("New"), tc("7"))), p("")), 2, 1, 1, 0, 0, "Ann Lee 1, Raj Patel 1"},
		{"a cell deleted and a cell inserted are a change each",
			docxtest.New().Body(tbl(3, tr(tc("A"), tc("B"), tc("C")),
				tr(`<w:tc><w:tcPr><w:cellDel w:id="1"`+byAnn+`/></w:tcPr><w:p>`+r("Gone")+`</w:p></w:tc>`, tc("Kept"), `<w:tc><w:tcPr><w:cellIns w:id="2"`+byAnn+`/></w:tcPr><w:p>`+r("Added")+`</w:p></w:tc>`)), p("")), 2, 1, 1, 0, 0, "Ann Lee 2"},
		{"the properties of a table, a row and a cell changed are one change",
			docxtest.New().Body(`<w:tbl><w:tblPr><w:tblStyle w:val="X"/><w:tblPrChange w:id="1"`+byAnn+`><w:tblPr/></w:tblPrChange></w:tblPr><w:tblGrid><w:gridCol w:w="2000"/><w:gridCol w:w="2000"/></w:tblGrid>`+
				trPr(`<w:tblHeader/><w:trPrChange w:id="2"`+byAnn+`><w:trPr/></w:trPrChange>`, tc("a"), tc("b"))+
				tr(tcPr(`<w:gridSpan w:val="2"/><w:tcPrChange w:id="3"`+byAnn+`><w:tcPr/></w:tcPrChange>`, p("wide")))+`</w:tbl>`, p("")), 1, 0, 0, 0, 1, "Ann Lee 1"},
		{"text inserted by one person and deleted by another is a change of each",
			docxtest.New().Body(para(r("A "), `<w:ins w:id="1"`+byAnn+`><w:del w:id="2"`+byRaj+`><w:r><w:delText>short-lived</w:delText></w:r></w:del></w:ins>`, r(" B."))), 2, 1, 1, 0, 0, "Ann Lee 1, Raj Patel 1"},
		{"each story counts its own: an insertion in the body and one in a footnote",
			docxtest.New().Footnotes(fnOf(1, para(`<w:r>`+super+`<w:footnoteRef/></w:r>`, r(" Note "), ins(5, byAnn, r("added"))))).
				Body(para(r("Body "), ins(4, byAnn, r("added")), fnRef(1), r("."))), 2, 2, 0, 0, 0, "Ann Lee 2"},
		{"so is a text box: its insertion does not join the one around it",
			docxtest.New().Body(para(ins(1, byAnn, r("Before "), vmlBox(para(ins(2, byAnn, r("boxed")))), r(" after")))), 2, 2, 0, 0, 0, "Ann Lee 2"},
		{"a change that names no author is counted under the name \"\"",
			docxtest.New().Body(para(r("A "), `<w:ins w:id="1">`+r("new")+`</w:ins>`)), 1, 1, 0, 0, 0, " 1"},
	}
	for _, c := range cases {
		doc := mustOpen(t, c.doc.Bytes())
		got, err := doc.Review(ctx)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		var authors []string
		for _, a := range got.Authors {
			authors = append(authors, fmt.Sprintf("%s %d", a.Name, a.Changes))
		}
		g := fmt.Sprintf("%d: %d ins, %d del, %d moves, %d formatting; %s", got.Changes, got.Insertions, got.Deletions, got.Moves, got.Formatting, strings.Join(authors, ", "))
		w := fmt.Sprintf("%d: %d ins, %d del, %d moves, %d formatting; %s", c.changes, c.insertions, c.deletions, c.moves, c.forms, c.authors)
		if g != w || got.TrackedChanges != (c.changes > 0) {
			t.Errorf("%s:\n got %s\nwant %s", c.name, g, w)
		}
	}
}

// A field whose field characters were inserted: its result goes with them
// when they are rejected, as in Word, and is shown as inserted with them.
func TestChangedField(t *testing.T) {
	doc := mustOpen(t, docxtest.New().Body(para(r("Page "), ins(1, byAnn, `<w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText xml:space="preserve"> PAGE </w:instrText></w:r><w:r><w:fldChar w:fldCharType="separate"/></w:r>`),
		r("1"), ins(2, byAnn, `<w:r><w:fldChar w:fldCharType="end"/></w:r>`), r(" end."))).Bytes())
	for _, c := range []struct {
		mode undocx.ChangeMode
		md   string
	}{
		{undocx.AcceptAll, "Page 1 end.\n"},
		{undocx.ShowMarkup, "Page {++1++}{>>Ann Lee, 2026-01-05<<} end.\n"},
		{undocx.RejectAll, "Page  end.\n"}, // as in Word: the two spaces around it stay
	} {
		md, err := doc.Markdown(ctx, undocx.MarkdownOptions{ReadOptions: undocx.ReadOptions{TrackedChanges: c.mode}})
		if err != nil || md != c.md {
			t.Errorf("mode %d: %q, %v; want %q", c.mode, md, err, c.md)
		}
	}
}
