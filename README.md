# undocx

A pure-Go package that reads Word documents (`.docx`) and returns their content as Markdown, plain text or a structured model, for language models and search indexes. It is the companion of [unpdf](https://github.com/gomcpgo/unpdf) and the reverse of [htmltodocx](https://github.com/gomcpgo/htmltodocx).

**Status: early. The package reads text, headings, formatting, links, fields, lists with the numbers Word shows, tables, footnotes and endnotes, comments, and form fields. See "Not yet" below.**

What works today:

- Telling what a file is, whatever its name: a `.docx`, `.docm`, `.dotx` or `.dotm`, or something else, named for what it is (a Word 97-2003 `.doc`, a password-protected document, a spreadsheet, a PDF).
- Opening the package safely: limits on the number and size of parts, on compression ratio, and on XML depth and token size.
- Document properties: title, author, dates, revision, and the page and word counts the file records.
- Transitional and Strict documents alike.
- The text as Markdown or plain text, read as Word shows it with tracked changes accepted: deleted and hidden text left out, moved text once, text boxes once. Or with the changes rejected, or shown as marks in CriticMarkup, each with who made it and when: `The fee is {~~100~>250~~}{>>Ann Lee, 2026-01-05<<} dollars.`
- Headings by outline level and built-in style name, so documents in any language and with renamed styles work.
- Bold, italic, strike-through, superscript, subscript and code; links; the cached results of fields.
- Legacy form fields as they are filled in: check boxes as ☒ or ☐, drop-down lists as the entry chosen, text inputs as typed. Content controls likewise, with unfilled prompts left out.
- Embedded and linked objects (OLE) named where they stand, so an equation of an older equation editor or an embedded worksheet does not vanish from its sentence: `<!-- equation (MathType) -->`, `<!-- embedded Excel worksheet -->`. Nothing in them is opened.
- Optionally, page breaks and the section breaks that start a new page, as `<!-- page break -->` between blocks (`ReadOptions.Breaks`).
- Lists and numbered headings with the labels Word displays, counted the way Word counts: `4.2`, `(b)`, `iii.`, `Article VII`, continued across interruptions and restarted where Word restarts them. Bullets and plain `1.` lists become Markdown lists; other labels are kept as text, so "see clause 4.2" still means something.
- Tables with their cells where a reader sees them: merged cells, tables in cells, header rows, and the hair-wide columns Word leaves in a grid folded away. A pipe table in Markdown, or an HTML table where cells are merged; a line for each row with tabs between cells in plain text. A table that only frames text is written as that text.
- Footnotes and endnotes as Markdown footnotes, under the marks Word shows (`[^3]`, `[^iv]`, `[^*]`), so "see note 12 above" still points at note 12. A note is written straight after the paragraph or table that refers to it, not at the end, so a piece cut out of the document keeps its notes.
- Comments where Word anchors them, with author, day, replies and the resolved state, in CriticMarkup: `{==the text==}{>>Ann Lee, 2026-02-01: the comment<<}`. In plain text a comment is a line after its paragraph. `ReadOptions.OmitComments` leaves them out.
- Whether a document has comments or tracked changes that nobody has dealt with, and how many changes of each kind and by whom, counted as Word lists them (`Review`).
- Each block with the headings it stands under, for citations and for cutting a document into chunks. A table is one block with its rows and cells; a very long one comes in parts. A note is a block of its own, and a comment is part of the block it is about.

Not yet: headers and footers, images, and equations.

```go
doc, err := undocx.OpenFile(ctx, "contract.docx", undocx.Options{})
switch {
case errors.Is(err, undocx.ErrLegacyFormat):
	// a .doc or .rtf: ask for it to be saved as .docx
case errors.Is(err, undocx.ErrEncrypted):
	// needs its password removed
case errors.Is(err, undocx.ErrNotDOCX):
	// some other kind of file; a *FormatError says which
case err != nil:
	return err
}
defer doc.Close()

info := doc.Info()
fmt.Println(info.Title, info.Author, info.Modified)

review, err := doc.Review(ctx) // reads the document through
fmt.Println(review.Comments, review.Changes, review.Authors)

md, err := doc.Markdown(ctx, undocx.MarkdownOptions{})
shown, err := doc.Markdown(ctx, undocx.MarkdownOptions{ReadOptions: undocx.ReadOptions{TrackedChanges: undocx.ShowMarkup}})

for block, err := range doc.Blocks(ctx, undocx.ReadOptions{}) {
	if err != nil {
		return err
	}
	fmt.Println(block.Path, block.Text()) // [1 Terms 1.2 Payment] (a) Invoices are due in 30 days.
}
```

```
$ go run ./cmd/undocx info contract.docx
Format:           docx
Title:            Supply Agreement
Author:           Ann Lee
Modified:         2026-02-03T17:30:00Z
$ go run ./cmd/undocx markdown contract.docx
$ go run ./cmd/undocx markdown -changes show contract.docx     # or reject; accept is the default
$ go run ./cmd/undocx markdown -breaks contract.docx            # mark page and section breaks
$ go run ./cmd/undocx info -review contract.docx
$ go run ./cmd/undocx text contract.docx
```

## Goals

- Pure Go, standard library only, no cgo and no external programs.
- The text Word shows, not just the text in the file: list labels as printed (`4.2`, `(b)`, `Article IV`), tracked changes accepted by default, hidden text left out, text boxes and moved text once.
- Headings, lists, tables, links, footnotes, comments, content controls and form fields as Markdown.
- Safe with untrusted files: limits on size, depth and compression ratio, typed errors, no panics, and nothing outside the package is ever fetched.

## Test documents

`internal/docxtest` builds packages from WordprocessingML written by hand from ECMA-376: 46 documents, one per feature, each with the text Word displays. No file saved by Word or any other program is part of this repository.

```
go test ./...
go test -fuzz FuzzOpen -fuzztime 1m .
go run ./internal/docxtest/gen -o /tmp/fixtures -expected /tmp/expected
```

The last command writes the fixture documents and the text expected from each, for use with other tools. Design decisions are recorded in [docs/design.md](docs/design.md).

## Clean room

This is a clean-room implementation, written from the ECMA-376 specification and Microsoft's published implementation notes. It contains no code from pandoc or any other copyleft converter.

## Licence

Apache-2.0. See [LICENSE](LICENSE).
