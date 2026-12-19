package undocx_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gomcpgo/undocx"
	"github.com/gomcpgo/undocx/internal/docxtest"
)

// cm is a comment of one paragraph by Ann Lee, as Word writes it: the
// paragraph starts with the element that stands for the comment's own mark.
// Its paragraph has the ID "P" and the number of the comment.
func cm(id int, text string) string {
	return cmBy(id, "Ann Lee", "2026-02-01T09:30:00Z", cmPara(id, r(text)))
}

func cmPara(id int, content ...string) string {
	return fmt.Sprintf(`<w:p w14:paraId="%08X"><w:r><w:annotationRef/></w:r>%s</w:p>`, id, strings.Join(content, ""))
}

// cmBy is a comment with the given author, date and content.
func cmBy(id int, author, date string, content ...string) string {
	attrs := ""
	if author != "" {
		attrs += ` w:author="` + docxtest.Esc(author) + `" w:initials="X"`
	}
	if date != "" {
		attrs += ` w:date="` + date + `"`
	}
	return fmt.Sprintf(`<w:comment w:id="%d"%s>%s</w:comment>`, id, attrs, strings.Join(content, ""))
}

// from and to mark the text a comment is about; to has the reference to the
// comment after it, as Word does. on is both around a run of text.
func from(id int) string { return fmt.Sprintf(`<w:commentRangeStart w:id="%d"/>`, id) }

func to(id int) string { return fmt.Sprintf(`<w:commentRangeEnd w:id="%d"/>`, id) + cmRef(id) }

func cmRef(id int) string {
	return fmt.Sprintf(`<w:r><w:rPr><w:rStyle w:val="CommentReference"/></w:rPr><w:commentReference w:id="%d"/></w:r>`, id)
}

func on(id int, text string) string { return from(id) + r(text) + to(id) }

// ex says that a comment is a reply to another, or resolved, or both: an
// entry of the extended comments part. parent is 0 for a comment that is not
// a reply.
func ex(id, parent int, done bool) string {
	s := fmt.Sprintf(`<w15:commentEx w15:paraId="%08X"`, id)
	if parent != 0 {
		s += fmt.Sprintf(` w15:paraIdParent="%08X"`, parent)
	}
	if done {
		return s + ` w15:done="1"/>`
	}
	return s + ` w15:done="0"/>`
}

// Both outputs of a document with comments, for each rule about them.
func TestComments(t *testing.T) {
	headings := docxtest.NormalStyle + docxtest.Style("H1", "heading 1", "", "", "")
	bullets := abs(0, lvl(0, 1, "bullet", "•", ""), lvl(1, 1, "bullet", "o", "")) + num(1, 0, "")
	deleted := func(content string) string {
		return `<w:del w:id="9" w:author="A" w:date="2026-01-01T00:00:00Z">` + content + `</w:del>`
	}
	cases := []struct {
		name string
		doc  *docxtest.Doc
		md   string
		text string
	}{
		{
			"a comment follows the text it is about, which is highlighted; as text it is a line after the paragraph",
			docxtest.New().Comments(cm(1, "Check this figure.")).Body(para(r("Revenue grew "), on(1, "12 percent"), r(" last year.")), p("Next.")),
			"Revenue grew {==12 percent==}{>>Ann Lee, 2026-02-01: Check this figure.<<} last year.\n\nNext.\n",
			"Revenue grew 12 percent last year.\n[Comment by Ann Lee, 2026-02-01: Check this figure.]\nNext.\n",
		},
		{
			"replies follow their comment, each a comment of its own; a resolved comment says so",
			docxtest.New().Comments(cm(1, "Check this figure.") + cmBy(2, "Raj Patel", "2026-02-02T08:00:00Z", cmPara(2, r("Checked."))) + cmBy(3, "Ann Lee", "2026-02-03T08:00:00Z", cmPara(3, r("Thanks.")))).
				CommentsExtended(ex(1, 0, true) + ex(2, 1, true) + ex(3, 1, true)).
				Body(para(r("Grew "), from(1), from(2), from(3), r("12 percent"), to(1), to(2), to(3), r(" last year."))),
			"Grew {==12 percent==}{>>Ann Lee, 2026-02-01, resolved: Check this figure.<<}{>>Raj Patel, 2026-02-02, reply: Checked.<<}{>>Ann Lee, 2026-02-03, reply: Thanks.<<} last year.\n",
			"Grew 12 percent last year.\n[Comment by Ann Lee, 2026-02-01, resolved: Check this figure.]\n[Reply by Raj Patel, 2026-02-02: Checked.]\n[Reply by Ann Lee, 2026-02-03: Thanks.]\n",
		},
		{
			"a reply to a reply belongs to the comment the thread began with; replies come in the order of their references, not of the part",
			docxtest.New().Comments(cm(1, "One.") + cm(2, "Two.") + cm(3, "Three.") + cm(4, "Other.")).
				CommentsExtended(ex(1, 0, false) + ex(2, 1, false) + ex(3, 2, false) + ex(4, 0, false)).
				Body(para(r("A "), from(3), from(1), from(2), r("b"), to(3), to(2), to(1), r(" c "), on(4, "d"))),
			"A {==b==}{>>Ann Lee, 2026-02-01: One.<<}{>>Ann Lee, 2026-02-01, reply: Three.<<}{>>Ann Lee, 2026-02-01, reply: Two.<<} c {==d==}{>>Ann Lee, 2026-02-01: Other.<<}\n",
			"A b c d\n[Comment by Ann Lee, 2026-02-01: One.]\n[Reply by Ann Lee, 2026-02-01: Three.]\n[Reply by Ann Lee, 2026-02-01: Two.]\n[Comment by Ann Lee, 2026-02-01: Other.]\n",
		},
		{
			"a reply the text does not refer to is left out, as Word leaves it out; so is the highlight of a comment with a range and no reference",
			docxtest.New().Comments(cm(1, "One.") + cm(2, "Two.") + cm(3, "No mark.") + cm(4, "Range only.")).
				CommentsExtended(ex(1, 0, false) + ex(2, 1, false) + ex(3, 1, false)).
				Body(para(r("A "), from(1), from(2), from(3), r("b"), to(1), to(2), `<w:commentRangeEnd w:id="3"/>`, r(" "), from(4), r("c"), `<w:commentRangeEnd w:id="4"/>`, r("."))),
			"A {==b==}{>>Ann Lee, 2026-02-01: One.<<}{>>Ann Lee, 2026-02-01, reply: Two.<<} c.\n",
			"A b c.\n[Comment by Ann Lee, 2026-02-01: One.]\n[Reply by Ann Lee, 2026-02-01: Two.]\n",
		},
		{
			"without the part that says so, every comment stands alone; two comments on the very same text need not say what they are about",
			docxtest.New().Comments(cm(1, "One.") + cm(2, "Two.")).Body(para(r("A "), from(1), from(2), r("b"), to(1), to(2))),
			"A {==b==}{>>Ann Lee, 2026-02-01: One.<<}{>>Ann Lee, 2026-02-01: Two.<<}\n",
			"A b\n[Comment by Ann Lee, 2026-02-01: One.]\n[Comment by Ann Lee, 2026-02-01: Two.]\n",
		},
		{
			"a comment attached to a place has no highlight; one whose text is never ended is about the text up to its reference",
			docxtest.New().Comments(cm(1, "Here.") + cm(2, "Open.")).Body(para(r("A"), cmRef(1), r(" b "), from(2), r("c"), cmRef(2), r(" d"))),
			"A{>>Ann Lee, 2026-02-01: Here.<<} b {==c==}{>>Ann Lee, 2026-02-01: Open.<<} d\n",
			"A b c d\n[Comment by Ann Lee, 2026-02-01: Here.]\n[Comment by Ann Lee, 2026-02-01: Open.]\n",
		},
		{
			"a comment about several paragraphs is written where its text ends",
			docxtest.New().Comments(cm(1, "Too long.")).Body(para(r("Keep. "), from(1), r("First part")), p("Middle."), para(r("Last part"), to(1), r(" and on."))),
			"Keep. {==First part==}\n\n{==Middle.==}\n\n{==Last part==}{>>Ann Lee, 2026-02-01: Too long.<<} and on.\n",
			"Keep. First part\nMiddle.\nLast part and on.\n[Comment by Ann Lee, 2026-02-01: Too long.]\n",
		},
		{
			"where the texts of two comments overlap, the highlight is the text of both, and each comment says what it is about",
			docxtest.New().Comments(cm(1, "Whole.")+cm(2, "Part.")+cm(3, "Across.")+cm(4, "Start.")+cm(5, "Longer.")).
				Body(para(from(1), r("One two "), from(2), r("three"), to(1), to(2), r(" four "), from(3), r("five")), p(""), para(r("six"), to(3)),
					para(from(4), from(5), r("seven"), to(4), r(" eight"), to(5))),
			"{==One two three==}{>>Ann Lee, 2026-02-01, on \"One two three\": Whole.<<}{>>Ann Lee, 2026-02-01, on \"three\": Part.<<} four {==five==}\n\n{==six==}{>>Ann Lee, 2026-02-01: Across.<<}\n\n" +
				"{==seven==}{>>Ann Lee, 2026-02-01: Start.<<} {==eight==}{>>Ann Lee, 2026-02-01, on \"seven eight\": Longer.<<}\n",
			"One two three four five\n[Comment by Ann Lee, 2026-02-01: Whole.]\n[Comment by Ann Lee, 2026-02-01: Part.]\nsix\n[Comment by Ann Lee, 2026-02-01: Across.]\n" +
				"seven eight\n[Comment by Ann Lee, 2026-02-01: Start.]\n[Comment by Ann Lee, 2026-02-01: Longer.]\n",
		},
		{
			"the highlight hugs the text, takes formatting and links inside it, and ends at a line break",
			func() *docxtest.Doc {
				d := docxtest.New()
				id := d.Link("https://example.com/")
				return d.Comments(cm(1, "All of it.")+cm(2, "Two lines.")).Body(
					para(r("See"), from(1), r(" the "), docxtest.RPr(`<w:b/>`, "bold"), r(" "), `<w:hyperlink r:id="`+id+`">`+r("link")+`</w:hyperlink>`, r(" "), to(1), r("now.")),
					para(from(2), r("up"), `<w:r><w:br/></w:r>`, r("down"), to(2)))
			}(),
			"See {==the **bold** [link](https://example.com/)==}{>>Ann Lee, 2026-02-01: All of it.<<} now.\n\n{==up==}\\\n{==down==}{>>Ann Lee, 2026-02-01: Two lines.<<}\n",
			"See the bold link now.\n[Comment by Ann Lee, 2026-02-01: All of it.]\nup\ndown\n[Comment by Ann Lee, 2026-02-01: Two lines.]\n",
		},
		{
			"a comment is one line: its paragraphs are joined, with their formatting and links, and a list item has its label",
			func() *docxtest.Doc {
				d := docxtest.New()
				return d.Numbering(bullets).Comments(cmBy(1, "Ann Lee", "2026-02-01T09:30:00Z",
					cmPara(1, r("See "), docxtest.RPr(`<w:i/>`, "this"), r(" and"), `<w:r><w:br/></w:r>`, docxtest.Field(` HYPERLINK "https://example.org/a" `, r("that"))),
					pnum(1, 0, "first"), tbl(2, tr(tc("a"), tc("b"))))).
					Body(para(on(1, "Text")))
			}(),
			"{==Text==}{>>Ann Lee, 2026-02-01: See *this* and [that](https://example.org/a) • first a b<<}\n",
			"Text\n[Comment by Ann Lee, 2026-02-01: See this and that • first a b]\n",
		},
		{
			"a comment without an author, a date or any text still shows; a date keeps the day it was written with",
			docxtest.New().Comments(cmBy(1, "", "", cmPara(1, r("Who?"))) + cmBy(2, "Raj Patel", "2026-02-01T23:30:00+05:30", cmPara(2)) + cmBy(3, "", "not a date", cmPara(3))).
				Body(para(on(1, "a"), r(" "), on(2, "b"), r(" "), on(3, "c"))),
			"{==a==}{>>Who?<<} {==b==}{>>Raj Patel, 2026-02-01<<} {==c==}{>><<}\n",
			"a b c\n[Comment: Who?]\n[Comment by Raj Patel, 2026-02-01]\n[Comment]\n",
		},
		{
			"a comment in a heading is not part of the heading path; one on a list item is indented with it as text",
			docxtest.New().Styles(headings).Numbering(bullets).Comments(cm(1, "Rename.")+cm(2, "Why?")).
				Body(para(`<w:pPr><w:pStyle w:val="H1"/></w:pPr>`, on(1, "Terms")), pnum(1, 0, "top"),
					para(`<w:pPr><w:numPr><w:ilvl w:val="1"/><w:numId w:val="1"/></w:numPr></w:pPr>`, on(2, "nested"))),
			"# {==Terms==}{>>Ann Lee, 2026-02-01: Rename.<<}\n\n- top\n  - {==nested==}{>>Ann Lee, 2026-02-01: Why?<<}\n",
			"Terms\n[Comment by Ann Lee, 2026-02-01: Rename.]\n• top\n  o nested\n  [Comment by Ann Lee, 2026-02-01: Why?]\n",
		},
		{
			"in a table a comment stays in its cell; as text the comments of a table follow its rows",
			docxtest.New().Comments(cm(1, "Sure?")+cm(2, "Row.")).
				Body(tbl(2, tr(tc("Item"), tc("Cost")), tr(tcPr("", para(from(2), r("Rent"))), tcPr("", para(on(1, "900"), to(2))))), p("After.")),
			"| Item | Cost |\n| --- | --- |\n| {==Rent==} | {==900==}{>>Ann Lee, 2026-02-01, on \"900\": Sure?<<}{>>Ann Lee, 2026-02-01, on \"Rent 900\": Row.<<} |\n\nAfter.\n",
			"Item\tCost\nRent\t900\n[Comment by Ann Lee, 2026-02-01: Sure?]\n[Comment by Ann Lee, 2026-02-01: Row.]\nAfter.\n",
		},
		{
			"in an HTML table the comment is the same marks, as text",
			docxtest.New().Comments(cm(1, "a < b | c")).
				Body(tbl(2, tr(tcPr(`<w:gridSpan w:val="2"/>`, para(on(1, "Wide")))), tr(tc("a"), tc("b"))), p("After.")),
			"<table>\n<tr><td colspan=\"2\">{==Wide==}{&gt;&gt;Ann Lee, 2026-02-01: a &lt; b | c&lt;&lt;}</td></tr>\n<tr><td>a</td><td>b</td></tr>\n</table>\n\nAfter.\n",
			"Wide\na\tb\n[Comment by Ann Lee, 2026-02-01: a < b | c]\nAfter.\n",
		},
		{
			"a comment on an empty cell does not turn a frame into a table, and one on an empty paragraph is kept",
			docxtest.New().Comments(cm(1, "Empty.")+cm(2, "Blank.")).
				Body(tbl(2, tr(tc("Notice"), tcPr("", para(cmRef(1)))), tr(tc("Read this."), tc(""))), para(from(2), to(2)), p("After.")),
			"Notice\n\n{>>Ann Lee, 2026-02-01: Empty.<<}\n\nRead this.\n\n{>>Ann Lee, 2026-02-01: Blank.<<}\n\nAfter.\n",
			"Notice\n[Comment by Ann Lee, 2026-02-01: Empty.]\nRead this.\n[Comment by Ann Lee, 2026-02-01: Blank.]\nAfter.\n",
		},
		{
			"a comment on the text of a footnote is in the footnote",
			docxtest.New().Comments(cm(1, "Which year?")).Footnotes(fnOf(1, para(`<w:r>`+super+`<w:footnoteRef/></w:r>`, r(" See the "), on(1, "schedule"), r(".")))).
				Body(para(r("Rates rise"), fnRef(1), r("."))),
			"Rates rise[^1].\n\n[^1]: See the {==schedule==}{>>Ann Lee, 2026-02-01: Which year?<<}.\n",
			"Rates rise.\n1 See the schedule.\n[Comment by Ann Lee, 2026-02-01: Which year?]\n",
		},
		{
			"the mark of a comment may be hidden text, as older versions of Word write it, and the comment still shows",
			docxtest.New().Comments(cm(1, "Seen.")).
				Body(para(from(1), r("Text"), `<w:commentRangeEnd w:id="1"/><w:r><w:rPr><w:vanish/></w:rPr><w:commentReference w:id="1"/></w:r>`, r(" more."))),
			"{==Text==}{>>Ann Lee, 2026-02-01: Seen.<<} more.\n",
			"Text more.\n[Comment by Ann Lee, 2026-02-01: Seen.]\n",
		},
		{
			"text that is not shown is not highlighted and not what the comment is about",
			docxtest.New().Comments(cm(1, "Mixed.")).
				Body(para(from(1), r("Kept "), deleted(`<w:r><w:delText>gone </w:delText></w:r>`), docxtest.RPr(`<w:vanish/>`, "hidden "), r("text"), to(1), r("."))),
			"{==Kept text==}{>>Ann Lee, 2026-02-01: Mixed.<<}.\n",
			"Kept text.\n[Comment by Ann Lee, 2026-02-01: Mixed.]\n",
		},
		{
			"text of the document that looks like the marks of a comment has its brace escaped, in a comment too",
			docxtest.New().Comments(cm(1, "Not {>>this<<} either.")).Body(para(r("Use {==x==} and {++y++} but {a} and {=b}. "), on(1, "Here"))),
			"Use \\{==x==\\} and \\{++y++\\} but {a} and {=b}. {==Here==}{>>Ann Lee, 2026-02-01: Not \\{>>this<<\\} either.<<}\n",
			"Use {==x==} and {++y++} but {a} and {=b}. Here\n[Comment by Ann Lee, 2026-02-01: Not {>>this<<} either.]\n",
		},
		{
			"a long name is cut, and a name is one line",
			docxtest.New().Comments(cmBy(1, "Ann\n Lee "+strings.Repeat("x", 100), "", cmPara(1, r("Hi.")))).Body(para(on(1, "a"))),
			"{==a==}{>>Ann Lee " + strings.Repeat("x", 72) + "…: Hi.<<}\n",
			"a\n[Comment by Ann Lee " + strings.Repeat("x", 72) + "…: Hi.]\n",
		},
	}
	for _, c := range cases {
		data := c.doc.Bytes()
		doc := mustOpen(t, data)
		md, err := doc.Markdown(ctx, undocx.MarkdownOptions{})
		if err != nil {
			t.Errorf("%s: Markdown: %v", c.name, err)
		}
		text, err := doc.Text(ctx, undocx.ReadOptions{})
		if err != nil {
			t.Errorf("%s: Text: %v", c.name, err)
		}
		if md != c.md {
			t.Errorf("%s: Markdown\n%s\nwant\n%s", c.name, md, c.md)
		}
		if text != c.text {
			t.Errorf("%s: text\n%s\nwant\n%s", c.name, text, c.text)
		}
		if w := doc.Warnings(); len(w) > 0 {
			t.Errorf("%s: warnings %v", c.name, w)
		}
		// Left out, comments leave nothing behind: the document reads as it
		// does without them.
		without := mustOpen(t, data)
		md, _ = without.Markdown(ctx, undocx.MarkdownOptions{ReadOptions: undocx.ReadOptions{OmitComments: true}})
		text, _ = without.Text(ctx, undocx.ReadOptions{OmitComments: true})
		if bare := strings.ReplaceAll(md, `\{`, ""); strings.Contains(bare, "{==") || strings.Contains(bare, "{>>") || strings.Contains(md, "{&gt;") || strings.Contains(text, "[Comment") {
			t.Errorf("%s: comments left out, and still:\n%s\n%s", c.name, md, text)
		}
		var kept []string
		for _, line := range strings.Split(c.text, "\n") {
			if !strings.HasPrefix(strings.TrimSpace(line), "[Comment") && !strings.HasPrefix(strings.TrimSpace(line), "[Reply") {
				kept = append(kept, line)
			}
		}
		if want := strings.Join(kept, "\n"); text != want {
			t.Errorf("%s: text without comments\n%s\nwant\n%s", c.name, text, want)
		}
	}
}

func TestCommentBlocks(t *testing.T) {
	doc := mustOpen(t, docxtest.New().
		Comments(cm(1, "Check.")+cmBy(2, "Raj Patel", "2026-02-02T08:00:00+05:30", cmPara(2, r("Done.")), p("Thanks."))).
		CommentsExtended(ex(1, 0, true)+ex(2, 1, true)).
		Body(para(r("Grew "), from(1), from(2), r("12 "), docxtest.RPr(`<w:b/>`, "percent"), to(1), to(2), r(" last year.")), p("Next.")).Bytes())
	bs := blocksOf(t, doc)
	if len(bs) != 2 || bs[0].Kind != undocx.Paragraph {
		t.Fatalf("blocks %+v", bs)
	}
	var kinds []string
	var c *undocx.CommentData
	for _, in := range bs[0].Inlines {
		switch in.Kind {
		case undocx.Comment:
			kinds = append(kinds, "comment")
			c = in.Comment
		case undocx.Text:
			kinds = append(kinds, fmt.Sprintf("%q %v", in.Text, in.Commented))
		}
	}
	if got, want := strings.Join(kinds, ", "), `"Grew " false, "12 " true, "percent" true, comment, " last year." false`; got != want {
		t.Errorf("inlines %s, want %s", got, want)
	}
	if c == nil {
		t.Fatal("no comment")
	}
	if c.Author != "Ann Lee" || c.Initials != "X" || !c.Resolved || c.On != "12 percent" || c.Overlaps || !c.Date.Equal(time.Date(2026, 2, 1, 9, 30, 0, 0, time.UTC)) {
		t.Errorf("comment %+v", *c)
	}
	if len(c.Blocks) != 1 || c.Blocks[0].Text() != "Check." || len(c.Replies) != 1 {
		t.Fatalf("comment %+v", *c)
	}
	reply := c.Replies[0]
	if reply.Author != "Raj Patel" || reply.Resolved || reply.On != "" || len(reply.Replies) != 0 || len(reply.Blocks) != 2 || reply.Blocks[1].Text() != "Thanks." {
		t.Errorf("reply %+v", reply)
	}
	// The time is the one the file states, in its zone.
	if _, offset := reply.Date.Zone(); offset != 19800 || reply.Date.Hour() != 8 {
		t.Errorf("reply written %v", reply.Date)
	}
	if bs[0].Path != nil || bs[0].Text() != "Grew 12 percent last year.\n[Comment by Ann Lee, 2026-02-01, resolved: Check.]\n[Reply by Raj Patel, 2026-02-02: Done. Thanks.]" {
		t.Errorf("text %q", bs[0].Text())
	}

	// The text a comment is about is kept up to a length.
	long := strings.Repeat("word ", 200)
	doc = mustOpen(t, docxtest.New().Comments(cm(1, "Long.")).Body(para(on(1, long))).Bytes())
	for _, in := range blocksOf(t, doc)[0].Inlines {
		if in.Kind == undocx.Comment {
			if on := []rune(in.Comment.On); len(on) > 501 || !strings.HasSuffix(in.Comment.On, "…") || !strings.HasPrefix(long, strings.TrimSuffix(in.Comment.On, "…")) {
				t.Errorf("about %d characters: %q", len(on), in.Comment.On)
			}
		}
	}
	// Where comments overlap, what a comment is about is quoted up to the
	// end of a word.
	md := markdown(t, docxtest.New().Comments(cm(1, "Long.")+cm(2, "Short.")).Body(para(from(1), r(long), on(2, "end"), to(1))))
	if want := `{>>Ann Lee, 2026-02-01, on "` + strings.TrimSpace(strings.Repeat("word ", 12)) + `…": Long.<<}`; !strings.Contains(md, want) {
		t.Errorf("Markdown %q lacks %s", md[len(md)-200:], want)
	}
}

func TestCommentLinks(t *testing.T) {
	d := docxtest.New()
	d.Link("https://example.com/main")
	comments := cmBy(1, "Ann Lee", "", cmPara(1, r("See "), `<w:hyperlink r:id="rIdC">`+r("the source")+`</w:hyperlink>`))
	entries := d.Comments(comments).Body(para(on(1, "Text"))).Entries()
	// The comments part has relationships of its own.
	entries = append(entries, docxtest.Entry{Name: "word/_rels/comments.xml.rels", Data: []byte(
		`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rIdC" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/hyperlink" Target="https://example.com/comment" TargetMode="External"/></Relationships>`)})
	doc := mustOpen(t, docxtest.Zip(entries...))
	md, err := doc.Markdown(ctx, undocx.MarkdownOptions{})
	if want := "{==Text==}{>>Ann Lee: See [the source](https://example.com/comment)<<}\n"; err != nil || md != want {
		t.Errorf("%q, %v", md, err)
	}
}

func TestCommentWarnings(t *testing.T) {
	deleted := func(content string) string {
		return `<w:del w:id="9" w:author="A" w:date="2026-01-01T00:00:00Z">` + content + `</w:del>`
	}
	cases := []struct {
		name string
		doc  []byte
		md   string
		code string
	}{
		{
			"a comment on deleted text is left out with it, and one inside a table of contents that is left out",
			docxtest.New().Comments(cm(1, "Why cut?")+cm(2, "Stays.")+cm(3, "Old.")).
				Body(para(r("Kept "), on(2, "text"), deleted(`<w:commentRangeStart w:id="1"/><w:r><w:delText> gone</w:delText></w:r><w:commentRangeEnd w:id="1"/><w:r><w:commentReference w:id="1"/></w:r>`), r(".")),
					para(fld(` TOC \o "1-3" `, r("Contents"), cmRef(3))), p("After.")).Bytes(),
			"Kept {==text==}{>>Ann Lee, 2026-02-01: Stays.<<}.\n\nAfter.\n",
			undocx.WarnComments,
		},
		{
			"a comment whose reference is deleted is left out and marks no text, though its text stays; so is a reply whose reference is deleted",
			docxtest.New().Comments(cm(1, "Mark deleted.") + cm(2, "Kept.") + cm(3, "Reply deleted.")).CommentsExtended(ex(2, 0, false) + ex(3, 2, false)).
				Body(para(from(1), r("Kept three."), `<w:commentRangeEnd w:id="1"/>`, deleted(cmRef(1)), r(" "), from(2), from(3), r("four"), to(2), `<w:commentRangeEnd w:id="3"/>`, deleted(cmRef(3)))).Bytes(),
			"Kept three. {==four==}{>>Ann Lee, 2026-02-01: Kept.<<}\n",
			undocx.WarnComments,
		},
		{
			"a reference to a comment that is not there is left out, and a mark for one highlights nothing",
			docxtest.New().Comments(cm(1, "There.")).Body(para(from(7), r("A "), on(1, "b"), r(" c"), to(7), r(" d"))).Bytes(),
			"A {==b==}{>>Ann Lee, 2026-02-01: There.<<} c d\n",
			undocx.WarnComments,
		},
		{
			"references and no comments part",
			docxtest.New().Body(para(on(1, "A"), r(" b"))).Bytes(),
			"A b\n",
			undocx.WarnComments,
		},
		{
			"a comments part cut short keeps the comments before the cut",
			cutPart(t, docxtest.New().Comments(cm(1, "Whole.")+cm(2, "Cut short.")).Body(para(on(1, "A"), r(" "), on(2, "b")), p("After.")), "word/comments.xml", "Cut"),
			"{==A==}{>>Ann Lee, 2026-02-01: Whole.<<} {==b==}{>>Ann Lee, 2026-02-01: Cut<<}\n\nAfter.\n",
			undocx.WarnComments,
		},
		{
			"a part of replies that cannot be read to its end keeps what it said before",
			docxtest.New().Comments(cm(1, "One.") + cm(2, "Two.") + cm(3, "Three.")).CommentsExtended(ex(1, 0, false) + ex(2, 1, false) + `</w15:commentsEx><oops`).
				Body(para(on(1, "A"), on(2, "b"), on(3, "c"))).Bytes(),
			"{==A==}{>>Ann Lee, 2026-02-01: One.<<}{>>Ann Lee, 2026-02-01, reply: Two.<<}b{==c==}{>>Ann Lee, 2026-02-01: Three.<<}\n",
			undocx.WarnComments,
		},
		{
			"a comment of a second comment with the same number is not read; replies in a circle are cut, and a reply to nothing is a comment",
			docxtest.New().Comments(cm(1, "One.") + cmBy(1, "Other", "", `<w:p w14:paraId="00000009">`+r("Same number.")+`</w:p>`) + cm(2, "Two.") + cm(3, "Three.") + cm(4, "Four.")).
				CommentsExtended(ex(1, 0, false) + ex(2, 3, false) + ex(3, 2, false) + ex(4, 77, false) + ex(88, 1, false)).
				Body(para(on(1, "A"), r(" "), on(2, "b"), r(" "), on(3, "c"), r(" "), on(4, "d"))).Bytes(),
			"{==A==}{>>Ann Lee, 2026-02-01: One.<<} {==b==}{>>Ann Lee, 2026-02-01: Two.<<}{>>Ann Lee, 2026-02-01, reply: Three.<<} c {==d==}{>>Ann Lee, 2026-02-01: Four.<<}\n",
			undocx.WarnComments,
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
	// Left out, comments are not looked for, so nothing is said about them.
	doc := mustOpen(t, cases[3].doc)
	if md, err := doc.Markdown(ctx, undocx.MarkdownOptions{ReadOptions: undocx.ReadOptions{OmitComments: true}}); err != nil || md != "A b\n" || codes(doc) != "" {
		t.Errorf("%q, %v, warnings %q", md, err, codes(doc))
	}
}

func TestDuplicateCommentID(t *testing.T) {
	data := docxtest.New().Comments(cm(17, "First.") + cm(17, "Second.") + cm(17, "Third.") + cm(18, "Next.")).
		Body(para(on(17, "A"), r(" "), on(18, "B"))).Bytes()
	doc := mustOpen(t, data)
	if _, err := doc.Text(ctx, undocx.ReadOptions{OmitComments: true}); err != nil || len(doc.Warnings()) != 0 {
		t.Fatalf("omitting comments: %v, warnings %v", err, doc.Warnings())
	}
	review, err := doc.Review(ctx)
	if err != nil || review.Comments != 2 {
		t.Fatalf("review: %+v, %v", review, err)
	}
	if warnings := doc.Warnings(); len(warnings) != 1 || warnings[0].Code != undocx.WarnComments ||
		!strings.Contains(warnings[0].Message, "17") {
		t.Errorf("review warnings: %v", warnings)
	}
	md, err := doc.Markdown(ctx, undocx.MarkdownOptions{})
	if err != nil || md != "{==A==}{>>Ann Lee, 2026-02-01: First.<<} {==B==}{>>Ann Lee, 2026-02-01: Next.<<}\n" {
		t.Errorf("Markdown: %q, %v", md, err)
	}
	if warnings := doc.Warnings(); len(warnings) != 1 {
		t.Errorf("warnings after reading again: %v", warnings)
	}
}

func TestCommentLimits(t *testing.T) {
	big := cm(1, strings.Repeat("long ", 50000))
	data := docxtest.New().Comments(big).Body(p("No comments here."), para(r("A "), on(1, "b"))).Bytes()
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
	// Stopping before the comment never opens the part, and neither does
	// leaving the comments out.
	doc, err = open(data, undocx.Options{Limits: undocx.Limits{MaxTokenBytes: 4096}})
	if err != nil {
		t.Fatal(err)
	}
	for b, err := range doc.Blocks(ctx, undocx.ReadOptions{}) {
		if err != nil || b.Text() != "No comments here." {
			t.Errorf("%q, %v", b.Text(), err)
		}
		break
	}
	if text, err := doc.Text(ctx, undocx.ReadOptions{OmitComments: true}); err != nil || text != "No comments here.\nA b\n" {
		t.Errorf("%q, %v", text, err)
	}
}

func TestStrictComments(t *testing.T) {
	d := docxtest.New().Strict().Comments(cm(1, "Check.")).Body(para(r("A "), on(1, "b")))
	if md := markdown(t, d); md != "A {==b==}{>>Ann Lee, 2026-02-01: Check.<<}\n" {
		t.Errorf("%q", md)
	}
}

func TestReview(t *testing.T) {
	rev := ` w:id="1" w:author="A" w:date="2026-01-01T00:00:00Z"`
	hdr := func(inner string) *docxtest.Doc {
		d := docxtest.New()
		id := d.Header(inner)
		return d.Body(p("Text.")).SectPr(`<w:sectPr><w:headerReference w:type="default" r:id="` + id + `"/></w:sectPr>`)
	}
	// one is a review with one change of a kind, by A.
	one := func(kind string) undocx.Review {
		r := undocx.Review{TrackedChanges: true, Changes: 1, Authors: []undocx.ChangeAuthor{{Name: "A", Changes: 1}}}
		switch kind {
		case "ins":
			r.Insertions = 1
		case "del":
			r.Deletions = 1
		case "move":
			r.Moves = 1
		case "format":
			r.Formatting = 1
		}
		return r
	}
	withComments := one("del")
	withComments.Comments = 3
	cases := []struct {
		name string
		doc  *docxtest.Doc
		want undocx.Review
	}{
		{"nothing", docxtest.New().Body(p("Text.")), undocx.Review{}},
		{"comments are counted with their replies, and with those on deleted text; one the text does not refer to is not", docxtest.New().Comments(cm(1, "One.") + cm(2, "Two.") + cm(3, "Nowhere.") + cm(4, "Range only.") + cm(5, "Deleted.")).CommentsExtended(ex(2, 1, false)).
			Body(para(on(1, "a"), on(2, "b"), from(4), r("c"), `<w:commentRangeEnd w:id="4"/>`, `<w:del`+rev+`>`+cmRef(5)+`</w:del>`)), withComments},
		{"inserted text", docxtest.New().Body(para(r("A "), `<w:ins`+rev+`>`+r("new")+`</w:ins>`)), one("ins")},
		{"deleted text", docxtest.New().Body(para(r("A "), `<w:del`+rev+`><w:r><w:delText>old</w:delText></w:r></w:del>`)), one("del")},
		{"moved text", docxtest.New().Body(para(`<w:moveToRangeStart w:id="8" w:name="m"/><w:moveTo` + rev + `>` + r("here") + `</w:moveTo><w:moveToRangeEnd w:id="8"/>`)), one("move")},
		{"moved text with no move range: an insertion", docxtest.New().Body(para(`<w:moveTo` + rev + `>` + r("here") + `</w:moveTo>`)), one("ins")},
		{"a deleted paragraph mark", docxtest.New().Body(para(`<w:pPr><w:rPr><w:del`+rev+`/></w:rPr></w:pPr>`, r("A")), p("b")), one("del")},
		{"changed formatting", docxtest.New().Body(para(`<w:r><w:rPr><w:b/><w:rPrChange` + rev + `><w:rPr/></w:rPrChange></w:rPr><w:t>bold</w:t></w:r>`)), one("format")},
		{"a deleted table row", docxtest.New().Body(tbl(1, trPr(`<w:del`+rev+`/>`, tc("a")), tr(tc("b"))), p("")), one("del")},
		{"a change in a footnote", docxtest.New().Footnotes(fnOf(1, para(`<w:ins`+rev+`>`+r("new")+`</w:ins>`))).Body(para(r("A"), fnRef(1))), one("ins")},
		{"a change in a header", hdr(para(`<w:ins` + rev + `>` + r("new") + `</w:ins>`)), one("ins")},
		{"a header without one", hdr(p("Plain.")), undocx.Review{}},
		{"the name of an element in another namespace says nothing", docxtest.New().Body(para(`<m:oMath xmlns:m="http://schemas.openxmlformats.org/officeDocument/2006/math"><m:ins/><m:r><m:t>x</m:t></m:r></m:oMath>`)), undocx.Review{}},
	}
	for _, c := range cases {
		doc := mustOpen(t, c.doc.Bytes())
		got, err := doc.Review(ctx)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, %v; want %+v", c.name, got, err, c.want)
		}
		if w := doc.Warnings(); len(w) > 0 {
			t.Errorf("%s: warnings %v", c.name, w)
		}
		// Asked again, and after the document was read, the answer is the
		// same.
		if _, err := doc.Markdown(ctx, undocx.MarkdownOptions{}); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		if again, err := doc.Review(ctx); err != nil || !reflect.DeepEqual(again, got) {
			t.Errorf("%s: asked again: %+v, %v", c.name, again, err)
		}
	}

	// A part that is cut short is searched as far as it goes, with a warning.
	doc := mustOpen(t, cutPart(t, docxtest.New().Comments(cm(1, "One.")+cm(2, "Two.")).Body(para(on(1, "a"), on(2, "b"))), "word/comments.xml", "Two"))
	if got, err := doc.Review(ctx); err != nil || !reflect.DeepEqual(got, undocx.Review{Comments: 2}) || codes(doc) != undocx.WarnReview {
		t.Errorf("%+v, %v, warnings %q", got, err, codes(doc))
	}
	// A limit is an error, and so is giving up.
	doc, err := open(docxtest.New().Comments(cm(1, strings.Repeat("long ", 50000))).Body(p("Text.")).Bytes(), undocx.Options{Limits: undocx.Limits{MaxTokenBytes: 4096}})
	if err != nil {
		t.Fatal(err)
	}
	var lim *undocx.LimitError
	if _, err := doc.Review(ctx); !errors.As(err, &lim) {
		t.Errorf("limit: %v", err)
	}
	doc = mustOpen(t, docxtest.New().Body(p("Text.")).Bytes())
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := doc.Review(stopped); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

func TestCommentTime(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	timeIt := func(n int, build func(n int) *docxtest.Doc) (time.Duration, int) {
		doc := mustOpen(t, build(n).Bytes())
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
	shapes := []struct {
		name  string
		build func(n int) *docxtest.Doc
	}{
		{"a comment on each paragraph", func(n int) *docxtest.Doc {
			var body, part strings.Builder
			for i := 1; i <= n; i++ {
				body.WriteString(para(r("Sentence "), on(i, "here"), r(".")))
				part.WriteString(cm(i, "A comment."))
			}
			return docxtest.New().Comments(part.String()).Body(body.String())
		}},
		{"one thread of replies to replies, the last of them in a circle", func(n int) *docxtest.Doc {
			var part, threads strings.Builder
			for i := 1; i <= n; i++ {
				part.WriteString(cm(i, "A reply."))
				threads.WriteString(ex(i, i%n+1, false))
			}
			return docxtest.New().Comments(part.String()).CommentsExtended(threads.String()).Body(para(on(1, "here")), para(on(n, "there")))
		}},
		{"comments that begin and never end", func(n int) *docxtest.Doc {
			var body, part strings.Builder
			for i := 1; i <= n; i++ {
				body.WriteString(para(from(i), r("Sentence.")))
				part.WriteString(cm(i, "A comment."))
			}
			return docxtest.New().Comments(part.String()).Body(body.String())
		}},
		{"one paragraph of many comments, each on a run of its own", func(n int) *docxtest.Doc {
			var body, part strings.Builder
			body.WriteString(`<w:p>`)
			for i := 1; i <= n; i++ {
				bold := ""
				if i%2 == 0 {
					bold = `<w:b/>`
				}
				body.WriteString(from(i) + docxtest.RPr(bold, "word ") + to(i))
				part.WriteString(cm(i, "A comment."))
			}
			body.WriteString(`</w:p>`)
			return docxtest.New().Comments(part.String()).Body(body.String())
		}},
		{"one comment on a paragraph of many runs", func(n int) *docxtest.Doc {
			var body strings.Builder
			body.WriteString(`<w:p>` + from(1))
			for i := 1; i <= n; i++ {
				bold := ""
				if i%2 == 0 {
					bold = `<w:b/>`
				}
				body.WriteString(docxtest.RPr(bold, "word "))
			}
			body.WriteString(to(1) + `</w:p>`)
			return docxtest.New().Comments(cm(1, "A comment.")).Body(body.String())
		}},
	}
	for _, s := range shapes {
		small, _ := timeIt(4000, s.build)
		large, size := timeIt(40000, s.build)
		if large > 30*small {
			t.Errorf("%s: 10 times the size took %s against %s", s.name, large, small)
		}
		t.Logf("%s: 4,000: %s; 40,000: %s, %d bytes of Markdown", s.name, small, large, size)
	}
}

func FuzzComments(f *testing.F) {
	seed := docxtest.New().
		Comments(cm(1, "One.")+cmBy(2, "Raj Patel", "2026-02-02T08:00:00Z", cmPara(2, r("Two.")), tbl(2, tr(tc("a"), tc("b"))))+cm(3, "Three.")).
		CommentsExtended(ex(1, 0, true)+ex(2, 1, false)+ex(3, 0, false)).
		Footnotes(fnOf(1, para(r("See "), on(3, "this")))).
		Body(para(r("A "), from(1), from(2), r("b"), to(1), to(2), fnRef(1)), tbl(2, tr(tcPr("", para(from(3), r("c"))), tc("d"))), p(""))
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
	main, comments, threads := part("word/document.xml"), part("word/comments.xml"), part("word/commentsExtended.xml")
	f.Add(entries[main].Data, entries[comments].Data, entries[threads].Data)
	f.Add(entries[main].Data, entries[comments].Data[:len(entries[comments].Data)/2], []byte(nil))
	f.Fuzz(func(t *testing.T, document, cmts, ex []byte) {
		e := append([]docxtest.Entry(nil), entries...)
		e[main].Data, e[comments].Data, e[threads].Data = document, cmts, ex
		doc, err := open(docxtest.Zip(e...), undocx.Options{Limits: undocx.Limits{MaxDepth: 64, MaxTokenBytes: 1 << 16, MaxPartBytes: 1 << 20}})
		if err != nil {
			return
		}
		seen := map[*undocx.CommentData]bool{}
		var walk func(bs []undocx.Block)
		walk = func(bs []undocx.Block) {
			for _, b := range bs {
				for _, in := range b.Inlines {
					if in.Kind != undocx.Comment {
						if in.Comment != nil {
							t.Fatalf("a comment on an inline of kind %d", in.Kind)
						}
						continue
					}
					c := in.Comment
					if c == nil || seen[c] {
						t.Fatalf("comment %p, seen before: %v", c, seen[c])
					}
					seen[c] = true
					if len([]rune(c.On)) > 501 {
						t.Fatalf("a comment about %d characters", len([]rune(c.On)))
					}
					for _, r := range c.Replies {
						if len(r.Replies) > 0 || r.On != "" || r.Resolved {
							t.Fatalf("reply %+v", r)
						}
						walk(r.Blocks)
					}
					walk(c.Blocks)
				}
				if b.Table != nil {
					for _, row := range b.Table.Rows {
						for _, c := range row.Cells {
							walk(c.Blocks)
						}
					}
				}
				if b.Note != nil {
					walk(b.Note.Blocks)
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
		walk(bs)
		// With the comments left out there is none, and no text is marked.
		for b, err := range doc.Blocks(ctx, undocx.ReadOptions{OmitComments: true}) {
			if err != nil {
				break
			}
			for _, in := range b.Inlines {
				if in.Kind == undocx.Comment || in.Commented {
					t.Fatalf("comments left out, and %+v", in)
				}
			}
		}
		md, _ := doc.Markdown(ctx, undocx.MarkdownOptions{})
		if strings.Count(md, "{>>") < len(seen) && !strings.Contains(md, "{&gt;&gt;") {
			t.Fatalf("%d comments, and Markdown\n%s", len(seen), md)
		}
		doc.Text(ctx, undocx.ReadOptions{Placeholders: true})
		// Comments on deleted and on inserted text are kept or left out by
		// the mode.
		for _, mode := range []undocx.ChangeMode{undocx.ShowMarkup, undocx.RejectAll} {
			doc.Markdown(ctx, undocx.MarkdownOptions{ReadOptions: undocx.ReadOptions{TrackedChanges: mode}})
		}
		doc.Review(ctx)
	})
}
