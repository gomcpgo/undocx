package undocx_test

import (
	"strings"
	"testing"

	"github.com/gomcpgo/undocx"
	"github.com/gomcpgo/undocx/internal/docxtest"
)

// both returns the document as Markdown and as plain text, read with opts.
func both(t *testing.T, d *docxtest.Doc, opts undocx.ReadOptions) (md, text string) {
	t.Helper()
	doc := mustOpen(t, d.Bytes())
	md, err := doc.Markdown(ctx, undocx.MarkdownOptions{ReadOptions: opts})
	if err != nil {
		t.Fatal(err)
	}
	text, err = doc.Text(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	return md, text
}

// form is a legacy form field: its begin marker with data, the w:ffData
// content, its instruction, then result, which may be empty, and its end.
func form(data, instr string, result ...string) string {
	s := `<w:r><w:fldChar w:fldCharType="begin"><w:ffData><w:name w:val="f"/><w:enabled/>` + data + `</w:ffData></w:fldChar></w:r>` +
		`<w:r><w:instrText xml:space="preserve"> ` + instr + ` </w:instrText></w:r>`
	if len(result) > 0 {
		s += `<w:r><w:fldChar w:fldCharType="separate"/></w:r>` + strings.Join(result, "")
	}
	return s + `<w:r><w:fldChar w:fldCharType="end"/></w:r>`
}

func checkBox(inner string) string {
	return form(`<w:checkBox><w:sizeAuto/>`+inner+`</w:checkBox>`, "FORMCHECKBOX")
}

func dropDown(inner string, result ...string) string {
	return form(`<w:ddList>`+inner+`</w:ddList>`, "FORMDROPDOWN", result...)
}

func TestFormFields(t *testing.T) {
	entries := `<w:listEntry w:val="Red"/><w:listEntry w:val="Green"/><w:listEntry w:val="Blue"/>`
	cases := []struct {
		name    string
		content []string
		text    string
	}{
		{"checked decides", []string{checkBox(`<w:default w:val="0"/><w:checked/>`), r(" A")}, "☒ A"},
		{"checked off decides over default on", []string{checkBox(`<w:default w:val="1"/><w:checked w:val="0"/>`), r(" A")}, "☐ A"},
		{"default on without checked", []string{checkBox(`<w:default w:val="1"/>`), r(" A")}, "☒ A"},
		{"neither", []string{checkBox(``), r(" A")}, "☐ A"},
		{"a result of a check box is not shown", []string{form(`<w:checkBox><w:default w:val="0"/></w:checkBox>`, "FORMCHECKBOX", r("X")), r(" A")}, "☐ A"},
		{"drop-down result", []string{r("C: "), dropDown(`<w:result w:val="2"/>` + entries)}, "C: Blue"},
		{"drop-down default", []string{r("C: "), dropDown(`<w:default w:val="1"/>` + entries)}, "C: Green"},
		{"drop-down result over default", []string{r("C: "), dropDown(`<w:result w:val="0"/><w:default w:val="1"/>` + entries)}, "C: Red"},
		{"drop-down neither is the first", []string{r("C: "), dropDown(entries)}, "C: Red"},
		{"drop-down out of range is the first", []string{r("C: "), dropDown(`<w:result w:val="7"/>` + entries), r(".")}, "C: Red."},
		{"drop-down old result is not shown", []string{r("C: "), dropDown(`<w:result w:val="1"/>`+entries, r("Red"))}, "C: Green"},
		{"text input shows its result", []string{r("Name: "), form(`<w:textInput><w:default w:val="Your name"/></w:textInput>`, "FORMTEXT", r("Ann Lee"))}, "Name: Ann Lee"},
		{"a check box in hidden text", []string{`<w:r><w:rPr><w:vanish/></w:rPr><w:fldChar w:fldCharType="begin"><w:ffData><w:checkBox><w:checked/></w:checkBox></w:ffData></w:fldChar></w:r>` +
			`<w:r><w:rPr><w:vanish/></w:rPr><w:instrText> FORMCHECKBOX </w:instrText></w:r><w:r><w:rPr><w:vanish/></w:rPr><w:fldChar w:fldCharType="end"/></w:r>`, r("A")}, "A"},
		{"a check box in deleted text", []string{del(1, byAnn, "x"), `<w:del w:id="2"` + byAnn + `>` + checkBox(`<w:checked/>`) + `</w:del>`, r("A")}, "A"},
		{"a check box in a field result is shown", []string{fld(" IF 1 = 1 \"x\" ", checkBox(`<w:checked/>`)), r(" A")}, "☒ A"},
		{"a check box in a field instruction is not", []string{`<w:r><w:fldChar w:fldCharType="begin"/></w:r>`, checkBox(`<w:checked/>`), `<w:r><w:fldChar w:fldCharType="separate"/></w:r>`, r("R"), `<w:r><w:fldChar w:fldCharType="end"/></w:r>`}, "R"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, text := both(t, docxtest.New().Body(para(c.content...)), undocx.ReadOptions{})
			if got := strings.TrimSuffix(text, "\n"); got != c.text {
				t.Errorf("text %q, want %q", got, c.text)
			}
		})
	}
}

// A check box keeps the formatting of its run, and its value is marked as
// changed text when changes are shown.
func TestFormFieldChanged(t *testing.T) {
	d := docxtest.New().Body(para(r("Agree: "), ins(1, byAnn, checkBox(`<w:checked/>`)), r(" yes")))
	md, _ := both(t, d, undocx.ReadOptions{TrackedChanges: undocx.ShowMarkup})
	if want := "Agree: {++☒++}{>>Ann Lee, 2026-01-05<<} yes\n"; md != want {
		t.Errorf("Markdown %q, want %q", md, want)
	}
	md, _ = both(t, d, undocx.ReadOptions{TrackedChanges: undocx.RejectAll})
	if want := "Agree:  yes\n"; md != want { // the two spaces around the insertion
		t.Errorf("rejected: Markdown %q, want %q", md, want)
	}
}

func TestObjects(t *testing.T) {
	ole := docxtest.OLE
	cases := []struct {
		name     string
		body     []string
		md, text string
	}{
		{
			"an object alone in a paragraph",
			[]string{para(ole("Excel.Sheet.12", false, ""))},
			"<!-- embedded Excel worksheet -->\n", "[embedded Excel worksheet]\n",
		},
		{
			"an object that starts a line has the rest on the next line, which an HTML block would take",
			[]string{para(ole("Equation.3", false, ""), r(" # is the number of rows."))},
			"<!-- equation (Equation Editor) -->\n\\# is the number of rows.\n", "[equation (Equation Editor)] # is the number of rows.\n",
		},
		{
			"in a list item",
			[]string{"numbering:" + abs(0, lvl(0, 1, "bullet", "•", "")) + num(1, 0, ""), ppr(`<w:numPr><w:ilvl w:val="0"/><w:numId w:val="1"/></w:numPr>`, ole("Visio.Drawing.11", false, ""), r(" Network"))},
			"- <!-- embedded Visio drawing -->\n  Network\n", "• [embedded Visio drawing] Network\n",
		},
		{
			"in a table",
			[]string{docxtest.Tbl(2, docxtest.Tr(docxtest.Tc("Data"), docxtest.TcPr("", para(ole("Excel.Sheet.8", true, "A|B"))))), p("")},
			"| Data | <!-- linked Excel worksheet: A\\|B --> |\n| --- | --- |\n", "Data\t[linked Excel worksheet: A|B]\n",
		},
		{
			"in a heading",
			[]string{"styles:" + docxtest.NormalStyle + style("H1", "heading 1", "", "", ""), docxtest.PPr(`<w:pStyle w:val="H1"/>`, r("Result "), ole("Equation.DSMT4", false, ""))},
			"# Result <!-- equation (MathType) -->\n", "Result [equation (MathType)]\n",
		},
		{
			"a title that would end the comment",
			[]string{para(r("See "), ole("Word.Document.12", false, "a --> b -- c\n d"), r("."))},
			"See <!-- embedded Word document: a -> b - c d -->.\n", "See [embedded Word document: a --> b -- c d].\n",
		},
		{
			"an unknown kind keeps only the characters of a ProgID",
			[]string{para(ole("Acme <Gadget>--7", false, ""))},
			"<!-- embedded object (AcmeGadget7) -->\n", "[embedded object (AcmeGadget7)]\n",
		},
		{
			"no ProgID",
			[]string{para(`<w:r><w:object><o:OLEObject Type="Embed"/></w:object></w:r>`)},
			"<!-- embedded object -->\n", "[embedded object]\n",
		},
		{
			"a VML object outside w:object",
			[]string{para(r("A "), `<w:r><w:pict><v:shape/><o:OLEObject Type="Embed" ProgID="Package"/></w:pict></w:r>`)},
			"A <!-- embedded file -->\n", "A [embedded file]\n",
		},
		{
			"an ActiveX control is not an object",
			[]string{para(r("A "), `<w:r><w:object><w:control r:id="rId99" w:name="CheckBox1"/></w:object></w:r>`, r("B"))},
			"A B\n", "A B\n",
		},
		{
			"an object in a deleted run is gone",
			[]string{para(r("A"), `<w:del w:id="1"`+byAnn+`>`+ole("Excel.Sheet.12", false, "")+`</w:del>`)},
			"A\n", "A\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := docxtest.New()
			var body []string
			for _, b := range c.body {
				switch {
				case strings.HasPrefix(b, "styles:"):
					d.Styles(strings.TrimPrefix(b, "styles:"))
				case strings.HasPrefix(b, "numbering:"):
					d.Numbering(strings.TrimPrefix(b, "numbering:"))
				default:
					body = append(body, b)
				}
			}
			md, text := both(t, d.Body(body...), undocx.ReadOptions{})
			if md != c.md {
				t.Errorf("Markdown %q, want %q", md, c.md)
			}
			if text != c.text {
				t.Errorf("text %q, want %q", text, c.text)
			}
		})
	}
}

// An object in the text a comment is about, and one in a comment, which is
// written as text since a comment is one line of CriticMarkup.
func TestObjectsInComments(t *testing.T) {
	d := docxtest.New().Comments(cmBy(1, "Ann Lee", "2026-02-01T09:30:00Z", cmPara(1, r("See "), docxtest.OLE("Excel.Sheet.12", false, "")))).
		Body(para(r("Total "), from(1), docxtest.OLE("Equation.3", false, ""), to(1), r(" end.")))
	md, _ := both(t, d, undocx.ReadOptions{})
	want := "Total {==<!-- equation (Equation Editor) -->==}{>>Ann Lee, 2026-02-01: See [embedded Excel worksheet]<<} end.\n"
	if md != want {
		t.Errorf("Markdown %q, want %q", md, want)
	}
}

// The data of an object, for a caller of Blocks.
func TestObjectData(t *testing.T) {
	doc := mustOpen(t, docxtest.New().Body(para(r("A "), docxtest.OLE("Word.Document.8", true, "Annual report"))).Bytes())
	for b, err := range doc.Blocks(ctx, undocx.ReadOptions{}) {
		if err != nil {
			t.Fatal(err)
		}
		in := b.Inlines[len(b.Inlines)-1]
		want := undocx.ObjectData{Name: "Word document", ProgID: "Word.Document.8", Title: "Annual report", Linked: true}
		if in.Kind != undocx.Object || in.Object == nil || *in.Object != want {
			t.Errorf("inline %+v, want an object %+v", in, want)
		}
	}
}
