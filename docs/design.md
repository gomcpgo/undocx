# Design notes

This file records how undocx is built and why. It doubles as the record that the work is independent: every decision here was made from the public specifications and from watching how documents and other programs behave, not from another converter's source code.

## Clean-room rules

1. **Sources are the specifications:** ECMA-376 (Office Open XML: Part 1 for WordprocessingML, Part 2 for packaging, Part 3 for markup compatibility) and Microsoft's published notes on how Word implements them ([MS-OI29500], [MS-DOCX], [MS-CFB], [MS-OFFCRYPTO]).
2. **Other converters are black boxes.** pandoc, LibreOffice and others are run as programs to compare output. Their source is never read. This applies above all to anything under a copyleft licence.
3. **Nothing other tools write is committed.** No document saved by Word, LibreOffice or pandoc, and no excerpt of one, is in this repository.
4. **Test documents are our own.** `internal/docxtest` builds every test document in memory from markup written by hand from the standard.
5. **No dependencies.** The standard library only.

## Layers

```
bytes (io.ReaderAt)
  │ internal/sniff: what kind of file is this?
  ▼
internal/opc: the zip archive as a package: parts, content types, relationships
  │ internal/xmlstream: tokens from a part, with limits, one namespace dialect,
  │                     and mc:AlternateContent resolved
  ▼
internal/wml: the styles and the list definitions, read whole, and how each
              section numbers its notes and which headers and footers it
              refers to
internal/body: the main part, read as a stream into blocks, with the list
               counters kept as it goes (internal/numfmt writes the numbers)
               and each table kept until it ends; the footnotes, the endnotes
               and the comments, each read whole the first time the text
               refers to one; the headers and footers, each read whole the
               first time a section shows it
  ▼
internal/model: blocks and inline runs, and their Markdown and plain text
  ▼
undocx: Open, Info, Blocks, Markdown, Text, Warnings
```

- `opc` and `xmlstream` know nothing about Word, so readers for `.xlsx` and `.pptx` can use them unchanged.
- **A pass that looks for a few elements reads the XML quickly** (`xmlstream.Options.Quick`). It finds tags by their angle brackets, passes over text without decoding it, and parses the attributes of a tag only for the elements it is asked for, for namespace declarations and for `mc:` elements; the depth, the namespaces, the Strict names and `mc:AlternateContent` are kept by the same code as a full read. For a parsed tag it hands the tag to `encoding/xml`, and it follows `encoding/xml`'s rules for names, namespaces, comments, CDATA, directives and the declared encoding, so it returns the tags a full read returns: `FuzzQuick` compares the two on every input that a full read reads without an error. It checks less: a mistake in text, or in the attributes of a tag it does not parse, is not noticed, which is harmless because the full read of the same part notices it. About four times as fast as a full read.
- `internal/diag` holds what every layer reports with: `ErrDamaged`, `LimitError` and the warning log. The public package re-exports them.

## Decisions

### What the file is

- **The content decides, never the name.** `sniff` looks at the first bytes. A zip archive goes on to `opc`; anything else is turned away with a `FormatError` that names it, so a caller can tell a user "this is a spreadsheet" or "save this .doc as .docx".
- **A compound file needs its directory read.** A Word 97-2003 `.doc` and a password-protected `.docx` both start with the same eight bytes. They differ in the streams they hold: `WordDocument` or `EncryptedPackage`. `sniff/cfb.go` follows the allocation table to the directory and walks the root's children, with every loop bounded by a count, and gives up quietly on damage. Stream names compare without regard to case; one corpus file writes them in upper case.
- **A `.doc` with a password is reported as a `.doc`.** Its encryption is inside the Word stream, and the answer for the user is the same: it must be saved as `.docx`.
- **An encrypted package may not be a Word file.** The container does not say which Office program wrote it, so an encrypted spreadsheet also gives `ErrEncrypted`.
- **Unrecognised bytes still get a try as a zip.** A zip archive may have other data in front, and Go's reader copes with that.
- **`ErrLegacyFormat` also matches `ErrNotDOCX`.** A caller that only asks "is this a .docx?" gets the right answer; one that wants to say more checks for the legacy formats first.

### The package

- **The main part is found, not assumed.** The package relationships name it. Its content type then says whether this is a document, a template or a macro-enabled one, and its root element must be `w:document`. Failing a relationship, a part with the right content type is used, then `word/document.xml`, each with a warning.
- **A spreadsheet or presentation is recognised by its main part's content type**, and OpenDocument and EPUB files by their `mimetype` entry.
- **Part names compare in lower case, with percent escapes decoded and backslashes turned into slashes.** The standard makes part names case-insensitive, and real files differ in how they write the same name in the archive and in a relationship.
- **A part stored twice: the first copy wins, with a warning.** Two readers that pick different copies would show different documents, so the choice is fixed and reported.
- **A relationship target only ever names a part.** It is resolved as a path inside the package, steps above the root stay at the root, and nothing is read from disk or the network. External targets are kept as text for reporting.
- **Missing or malformed content types, relationships and properties are warnings.** The document is still read when it can be found.

### Limits

Defaults were set against a corpus of 965 real documents: the largest part is 18 MiB, the highest compression ratio of any part over 256 KiB is 74, the most entries is 910, and the deepest nesting is 33 elements, apart from one stress file.

- **Parts are checked when read, not when the package is opened.** A document with a huge embedded video should still give up its text, so an oversized part fails only if something asks for it.
- **The total counts each part once.** `MaxTotalBytes` adds up the parts actually inflated, and reading a part a second time is free. Converting a document twice must not run into a limit that converting it once did not.
- **The compression ratio is checked only above 8 MiB.** A small part of repetitive table markup compresses very well and costs nothing. The check uses the sizes the archive declares; Go's zip reader refuses to inflate a part past its declared size, so the declaration is a true upper bound.
- **Token size is guarded before the XML decoder sees the bytes.** `encoding/xml` reads a whole text node or tag into memory before returning it. A small filter in front of it counts the bytes between angle brackets and stops at the limit. The default is generous (32 MiB) because VML shapes legitimately carry large base64 attributes.
- **Depth is counted everywhere, including in content that is being skipped.** One corpus file nests tables 15,005 elements deep, and two other converters run for over a minute on it. The reader stops at the limit in under a millisecond. Reading it to the end with the limit raised takes 67 ms, so the limit is there for the code above the reader, not for the reader.

### XML

- **`encoding/xml` behind our own reader.** The wrapper holds the limits, the cancellation check and the clean-up below, so the tokenizer can be replaced if profiling ever asks for it.
- **No DTD processing.** The decoder does not expand entities that a document declares, so entity-expansion attacks do not apply. A part that uses its own entity is malformed, which matches the packaging standard: it forbids DTDs.
- **Strict becomes Transitional at the reader.** Strict documents use different namespace URIs for the same elements. The reader maps them on every element and attribute, so everything above it sees one dialect. The rule is mechanical (`http://purl.oclc.org/ooxml/AREA/REST` becomes `http://schemas.openxmlformats.org/AREA/2006/REST`), with two properties names spelled differently. It was checked against the corpus: each of the 41 Strict namespaces and relationship types found there maps to a Transitional one that also occurs there.
- **`mc:AlternateContent` is resolved at the reader.** The first `mc:Choice` whose required namespaces are all understood is passed on, otherwise the `mc:Fallback`, never both. The wrapper elements themselves are not passed on. The caller says which namespaces it understands, so the choice follows what the caller can actually use.
- **UTF-16 parts are converted.** The standard allows UTF-8 and UTF-16. UTF-16 is recognised by its byte order mark, or by the zero bytes around the first angle bracket.

### Metadata

- **`Info` reports what the file says.** Counts of pages and words are whatever the last program saved. Nothing is recounted.
- **Lenient values.** A revision that is not a number, or a date in no recognised form, is left at zero and is not an error. A time without a zone is taken as UTC.
- **Whether a document has comments or tracked changes is not in `Info`.** Neither can be read from the properties, and the settings say only whether changes are being tracked now. `Review` reads the document through, the first time it is asked, and remembers the answer. It is a method of its own, with a context and an error, so that `Info` stays free and cannot fail.
- **`Review` counts tracked changes as Word lists them,** by kind and by author, in the body, the footnotes, the endnotes, the headers and the footers. A tracked change is any element the standard lists as one (ECMA-376 17.13.5), but Word joins those that follow each other: text inserted by one person is one change however many runs, paragraphs and sittings it took, until text not inserted, or inserted by someone else, comes between. The rules are in `wml.Revisions`, each found in Word with documents built for the purpose. The kinds: insertions (text, paragraphs, rows and cells inserted), deletions, moves (a move is two: where the text was and where it went) and formatting (of text, paragraphs, tables and sections, and cells merged). The count reads only the elements it needs, with a quick reader (see the layers above), but it reads every part through.
- **The count of comments is the count Word gives:** the comments of the comments part that the text refers to (`w:commentReference`), replies included, and those attached to deleted text included. A comment the text does not refer to is neither shown nor counted by Word (checked in Word).
- **The settings part is not read.** It was read for how notes are numbered, but Word takes that from the sections alone and ignores the settings part, format included (checked in Word, see "The mark").

### Reading the body

- **One pass, a paragraph or a table at a time.** The main part is read as a stream and each block is handed on when it is complete. What carries over between paragraphs is small: the open fields, the headings the text stands under, a paragraph waiting to be joined to the next, and the rows of a table that has not ended. Converting 50,000 paragraphs takes ten times as long as 5,000, and the largest corpus document (18 MiB of XML) peaks at 14 MB of memory.
- **The block loop does not call itself.** Content controls and custom XML wrappers are passed through, and the open tables are kept on a stack of the loop's own, so a table in a cell in a table costs no call. Only a text box nests a call, and the XML depth limit bounds that. The blocks themselves do nest (a cell holds blocks, and a table is a block), so the writers call themselves once for each level of tables; they write into one buffer, so the depth costs no copying.
- **A heading opens a section when its block is handed on, not when its paragraph is read.** Whether a heading in a table cell is a heading of the document depends on what the table turns out to be, and that shows only at the table's end.
- **Text comes only from `w:t` in a run. Every wrapper is passed through.** `w:ins`, `w:moveTo`, `w:smartTag`, `w:customXml`, `w:dir`, `w:bdo`, `w:sdt`, `w:fldSimple` and anything a later version of Word adds are descended into without being named. A reader that lists the wrappers it knows loses text in the ones it forgot; this one cannot.

### Lists and numbering

A list label is worked out the way Word works it out, so that "see clause 4.2" in the text still points somewhere. The standard gives the data but not the counting; the rules below come from the standard, Microsoft's notes on Word ([MS-OI29500] 2.1.1690 and the 17.9 notes, [MS-DOCX] 2.4), and documents built for the purpose and run through LibreOffice. Where those disagree, the choice and the reason are given.

- **Counters belong to the list definition** (`w:abstractNum`), not to the numbering instance (`w:num`) a paragraph names. Two instances of one definition count on from each other. LibreOffice numbers them so, and it is why Word's "continue numbering" works across instances.
- **A `w:startOverride` applies once,** the first time a paragraph uses its instance. After that the instance counts on, and other instances of the same definition count on from the restarted value. LibreOffice agrees.
- **A level above the item that has no number yet takes its start value, and counts as used.** A list that opens at its second level reads `1.1`, and the next first-level item is `2`. LibreOffice agrees.
- **Every paragraph is counted, including an empty one.** Word shows the label of an empty numbered paragraph. The empty paragraph itself is still left out of the output.
- **`w:lvlRestart` follows Microsoft's note:** a level restarts when the level it names or any higher one is used, and never with the value 0. Left out, a level restarts when any higher level is used. LibreOffice ignores the element; Word follows the note (checked in Word), and the fixture `list-restart-levels` records the difference.
- **An override that replaces a level (`w:lvlOverride/w:lvl`) changes its format, not its count.** Word ignores the `w:start` and `w:lvlRestart` inside it (Microsoft's notes on 17.9.10 and 17.9.25), and LibreOffice agrees.
- **A `w:start` left out is 0,** as the standard says. LibreOffice agrees.
- **The level of a paragraph numbered through its style is the style's own `w:ilvl`,** and the first level when the style states none. A level stated on the paragraph wins. The `w:pStyle` that ties a level of the list to a style is not used, though the standard reads as if it decides (17.9.23): Word does not use it (checked in Word: a style tied to the second level with `w:ilvl` 2 numbers `i.`, and with none numbers `2.`), and LibreOffice ignores it too. Word writes the same level in both places, so documents rarely tell them apart. One case is not explained: when the first level of the list is used through another numbered style rather than directly, Word showed no label at all for a tied style with `w:ilvl` 0.
- **A pattern that refers to a deeper level shows nothing at all** (Microsoft's note on 17.9.11). A level that refers to a bullet level writes nothing for it: `%1.%2.%3` over a bullet at the second level reads `1..1`. A document written to test this shows the second as Word's result.
- **`w:isLgl` writes every number of the label in decimal, its own level's included** (Microsoft's note on 17.9.4). A level whose format is `none` still writes nothing.
- **A paragraph at a level the list does not define has no label, and still counts.** What Word does, from six documents built for the purpose: a level past the last one the list defines counts as the level after the one the previous paragraph of the list counted at, or as the first level when it comes first in its list, and counts nothing when that level is past the end too. Two levels defined, "One" then a level-5 paragraph makes the next second-level item `b)`; a level-5 paragraph first makes the first item `2.`; one after a second-level item changes nothing. A level inside the list that the list leaves out (levels 1 and 3 defined, a paragraph at level 2) counts as itself. LibreOffice makes up a decimal label.
- **Numbered paragraphs in text boxes are counted apart from the text,** as Word counts them: all the text boxes of the document are one sequence, and the text around them another. A list that runs on through a text box goes on after it as if the box were not there.
- **`w15:restartNumberingAfterBreak`** ([MS-DOCX] 2.2.10) restarts a list after each section break.
- **A paragraph whose mark is a tracked deletion takes no number,** since with the change accepted it is part of the next paragraph.

Number formats:

- **Every format the corpus uses is written,** and the common ones besides: decimal with and without a zero, Roman, letters (`27` is `AA`, as Word repeats the letter), ordinals and English words, Chicago symbols, hexadecimal, enclosed and full-width digits, Chinese and Japanese counting, the CJK financial digits, kana and Hangul sequences, Hebrew and Arabic letters, and the zero-padded custom formats of Word 2010 (`001, 002, 003, ...`).
- **Word's limits are kept:** words stop after 999,999, Chicago symbols after 116, hexadecimal after 65,535, everything after 2,147,483,647. Past them the number is empty.
- **Formats that repeat a symbol stop at 32 repeats** and fall back to decimal, so that a list starting at a huge number cannot make a huge label. This limit is ours.
- **`chineseCounting` counts up to 99 and writes larger numbers digit by digit** (`一○○`), and `chineseCountingThousand` counts throughout (`一百`). The names Word gives them in [MS-DOCX] 2.4 show this.
- **A format not supported is written in decimal, with a warning that counts the labels.** These are the Thai, Hindi, Vietnamese and Korean counting formats, Russian letters, and the custom Turkish, Bulgarian and Greek sequences of Word 2010, whose rules are not clear enough from the published notes to write them.
- **A bullet glyph in a symbol font is mapped like any symbol;** one with no equivalent, and a picture bullet, become `•`.

How a label is written:

- **The label is a field of the block, not part of its inlines.** `Text` and `Markdown` write it in front of the content, and a heading path includes it (`1.2 Payment`), so a citation can name the clause.
- **A space always follows the label,** whatever the level's `w:suff` says. A label glued to its text (`1.Definitions`) breaks searching for either.
- **Markdown uses its own list syntax only for a bullet, or for a decimal number of the item's own level followed by `.` or `)`.** Any other label is written as text at the start of the paragraph, escaped where Markdown would read it as markup (`01\.`). The choice is made per item, not per list: Word's default numbered list has `a.` and `i.` at its lower levels, and deciding per list would turn every such list into paragraphs.
- **An item with a text label stays inside the Markdown item above it.** It is indented to that item's content, so `4.1` written as text sits inside item `4.`, and is not a code block or the end of the list. It nests nothing itself.
- **Items of one list are on consecutive lines.** A blank line separates them only where Markdown needs one: before an item that is not a bullet and does not start at 1, since only those may begin straight after a line of text.
- **Markdown renumbers an ordered list from its first item,** so where a list restarts straight after another (`3.` then `1.`), an empty HTML comment keeps the two apart. Without it the second list would read `4.`.
- **Plain text indents a list item by two spaces for each level below the first,** which is the only sign of nesting a bullet has.

### Tables

A table is one block, with its rows and cells. The rules below come from the standard, from documents built for the purpose and read with LibreOffice and pandoc, and from the tables of the corpus. Where LibreOffice and pandoc disagree, the choice and the reason are given. Where a rule was checked in Word, that is said.

What a table is:

- **A table is kept until it ends.** Three things show only then: whether it is a table at all, which cells are merged, and whether Markdown can write it.
- **A table with text in only one cell of each row is not a table.** It is a frame around a notice, or a page laid out with empty cells for space, as documents made from HTML are. Its paragraphs are handed on as paragraphs of whatever the table stands in, and a heading among them opens a section. The cost: a form with labels in one column and blanks in the other reads as its labels alone.
- **A table with no text is left out.** An empty row of a table that has text is kept: it is a row someone is meant to fill in.
- **A heading in a cell of a real table keeps its kind and opens no section.** It is written in bold. The blocks in a cell have no heading path of their own.
- **An empty numbered paragraph in a cell is kept,** as its label alone. It is often all the cell holds: the number of the row. Outside a table such a paragraph still only counts.
- **A long table is handed on in parts of 1,000 rows,** so that a table of any length is read in bounded memory: 200,000 rows take 14 MB. Each part is a block of its own, marked as a continuation, and starts with the table's header rows again, as each page of the table does in Word. A cell is merged only with cells of its own part. No table in the corpus is this long (the longest has 948 rows).

Where a cell stands:

- **A cell starts in the column after the cell before it,** or after the columns its row leaves empty (`w:gridBefore`), and covers `w:gridSpan` columns. The number of columns comes from the rows; `w:tblGrid` is read only for its widths.
- **The columns written are the ones a reader sees, not the grid lines of the file.** Every place where a cell ever ended stays a grid line, so the grid of a plain five-column table may have eleven lines, with every cell spanning two. Only the lines where a cell starts or ends count as column edges. Edges closer together than an eighth of an inch are one edge, unless a cell lies between them: Word leaves columns a hair wide behind when cells are dragged, and rows of one corpus document start 11 twentieths of a point apart. Read as they stand, such tables are all merged cells, and pandoc writes them with columns of width 0%. A width the file does not state is taken as wide.
- **An indent that every row has is not a column.**
- **A span is capped at 63 columns,** the most Word allows in a table, so that a cell cannot claim a width the output would have to fill.
- **Rows that the file shifts sideways by a real distance stay shifted.** One corpus document has many tables whose rows each start a third of an inch further right. They are written as the file has them.

Merged cells:

- **A cell marked as continuing a merge down rows is part of the cell above it when that one starts in the same column, covers as many columns and is merged itself, and the two start or end on the same grid line of the file.** The columns are compared as a reader sees them, so rows a hair apart can still merge; the grid lines are compared as the file has them. Word merges a continuation whose start or end lines up with the cell above, and shows one whose start and end are both off as a cell of its own, with its text, even at 20 twentieths of a point (checked in Word). No corpus document has such a cell.
- **Otherwise it is a cell of its own.** LibreOffice reads a continuation that nothing began as a cell with its text. pandoc merges it into the cell above, whatever that is, and drops its text. The first loses nothing.
- **Text in a merged-away cell is left out, with a warning that counts the cells.** Word does not show it either (checked in Word), nor do LibreOffice and pandoc, and no corpus document has any.
- **The older merge across columns (`w:hMerge`) joins the cells and keeps the text of each.** LibreOffice does the same; pandoc ignores the element.
- **A deleted row and a deleted cell (`w:cellDel`) are gone; a merge that is a tracked change (`w:cellMerge`) is made.** A hidden row (`w:hidden`) whose text is hidden too is left out.

Header rows:

- **A header row is a row marked `w:tblHeader` at the top of the table,** at most eight of them. That mark is what Word's "repeat as header row" sets, and it is a statement about the row.
- **The first row is also a header row when the table's style sets first rows apart and the table shows it.** That takes two things: the style, or one it is based on, has formatting for the first row (`w:tblStylePr` of type `firstRow`, with a property in it), and the table has the "header row" option on (`w:tblLook`, in either of the two forms Word writes). Such a row looks like a header on the page, in bold or on a band of colour, and the reader reports what Word shows. A table that names no style has the default table style.
- **The "header row" option alone says nothing,** and pandoc's reading of it is not followed. Word switches it on in every table it makes, so it is set on half the tables of the corpus, and in most of them the style does nothing to the first row. Of the 1,250 corpus tables with two rows or more, 88 have a marked first row, 25 others have a first row their style sets apart, and 502 have the option on with a style that does not use it.
- **Formatting put on the cells of a first row by hand is not looked at.** A bold first row may be a header and may be a row of totals.

Around a table:

- **A paragraph cannot run on into a table, or from one cell into the next.** A paragraph whose mark is deleted, or a drop cap, is handed on at the end of its cell.
- **A content control around a cell that nobody has filled in leaves the cell in place, empty.** Left out with the cell, it would move the cells after it one column to the left. Around rows or a whole table it is left out with them.
- **Rows and cells with no table around them are passed through,** and their paragraphs are paragraphs.
- **Damage inside a table keeps the rows read before it.**

As Markdown:

- **A pipe table where Markdown can write one,** and an HTML table where it cannot: a merged cell, a table in a cell, or more than one header row.
- **In a pipe table the first row is the header,** because the syntax needs one. A later part of a long table that has no header rows gets an empty header, since its first row is a row of data.
- **A pipe column has one alignment.** If the paragraphs that specify one (`w:jc`, directly or through a paragraph style) agree on left, centre or right, the delimiter is `:--`, `:-:` or `--:`. A conflict, an unsupported alignment or no setting leaves it `---`.
- **A cell is one line.** Its paragraphs are joined with `<br>`, a list item starts with its label, and every `|` is escaped, which the syntax asks for even in a code span. In a link address it is written `%7C`.
- **Rows are filled out with empty cells to the table's width,** up to 64 columns. In a wider table, which Word cannot make, only the header is, so that one very long row cannot make every other row long.
- **In an HTML table nothing is Markdown.** A Markdown reader takes the lines of an HTML block as they stand, so bold, links and line breaks are tags, and `<`, `>` and `&` are character references. There is no empty line in it, which would end the block.
- **A column a row leaves empty gets an empty cell in HTML; a column covered by a cell merged from above does not.**

As plain text:

- **A line for each row and a tab between cells,** so that a table can be read as tab-separated values. A cell is in its column whatever is merged above or beside it: a cell that covers three columns is followed by three tabs. Tabs at the end of a line are dropped, and a row with no text has no line.
- **The paragraphs of a cell are joined with a space,** since a line end would end the row.
- **A table in a cell follows the row it stands in.**

### Footnotes and endnotes

A note is a block of its own, and the place in the text that refers to it is an inline of its own. The rules below come from the standard and from documents run through LibreOffice, whose HTML export shows the mark of every reference; where Word may differ, that is said.

Where a note stands:

- **A note follows the block that refers to it,** not the end of the document: after its paragraph, or after the table when the reference is in a cell, since a cell cannot hold a footnote. A program that cuts the document into pieces by blocks gets each note in the piece that refers to it, and output cut at `MaxBytes` keeps the notes of what it kept. The cost is that the words are in another order than in a converter that collects the notes at the end.
- **In a table that only frames text, the note follows its paragraph,** because the paragraphs are handed on as paragraphs.
- **The notes of a paragraph come before its text boxes.**
- **Header rows said again in a later part of a long table do not bring their notes again.**
- **The notes part is read whole, the first time the text refers to a note of its kind.** A document with no notes, or one read only part of the way, pays nothing. Each note is handed on once and then let go. The largest notes part in the corpus is 80 KiB; the limit on the size of a part bounds it.
- **A note is read like the body:** paragraphs, lists, tables, fields, tracked changes, with links looked up in the relationships of its own part. A heading in a note is a paragraph. A reference to a note inside a note is passed over.

The mark:

- **A note has the mark Word shows,** so that "see note 12 above" still points at note 12. Footnotes count 1, 2, 3 and endnotes i, ii, iii unless the section says otherwise (`w:footnotePr` and `w:endnotePr` in its `w:sectPr`: the format, the first number, and where the numbers start again). LibreOffice shows endnotes as i, ii, iii when the document states no format, and that is the format Word offers for endnotes. Checked against LibreOffice: in 41 of the 43 corpus documents with notes the marks are the same, in the same order.
- **Notes are numbered in the order of their references,** not in the order or by the IDs they are stored under.
- **A reference that is not there takes no number and brings no note:** one in deleted or moved-away text, or in a field result that is left out. LibreOffice cannot confirm this: its exports show deleted text, and number the notes in it.
- **A reference in hidden text takes its number and brings its note.** Word does so: it prints the note under the line, with its number, and leaves the mark out of the text. The reference is kept in the text all the same, since a Markdown footnote that nothing refers to is dropped by the programs that render it.
- **A reference to a note that cannot be found is left out and still takes its number,** so that the marks after it stay right. LibreOffice numbers it too. A warning counts such references.
- **A custom mark is the mark** (`w:customMarkFollows`: the rest of the run), and takes no number; LibreOffice agrees. The note has the mark a second time, as ordinary text at its start. That copy is left out when it is followed by white space or is a run of its own.
- **A note referred to twice is written once, and each reference takes a number.** The second reference names the note that is already there. LibreOffice numbers each reference and shows the note again each time. Word makes a cross-reference to a note with a field, not with a second reference, refuses a file with two references to one note as damaged, and no corpus document has one.
- **Numbers that start again in each section do so after the paragraph that ends the section,** as the standard defines `eachSect`, and Word agrees.
- **Numbers that start again on each page are counted through the document,** with a warning: where a page ends is not in the file. The marks are then not the ones Word shows.
- **Each section numbers its own notes, and the settings part says nothing.** Word reads `w:footnotePr` and `w:endnotePr` from the `w:sectPr` of the section a reference is in, and ignores both in the settings part: a format, a first number or a restart stated only there does not change a mark. LibreOffice also reads them only from the sections. A section states its numbering at its end, after the references it governs, so the main part is read a second time, for its sections alone, the first time a note is numbered. That read is quick (see the layers above): a document with no notes does not pay for it, and on the largest corpus document with notes (12 MiB of XML) it adds about 15 percent to the time; read in full, it doubled it. Sections that say the same are kept once, so the memory goes with the number of changes, not of sections. A section in a text box is not a section.
- **How Word counts, found with documents built for the purpose:** a section that starts again numbers its notes from 1, whatever first number it states (`numStart` 7 with `eachSect` gives 1, 2). Any other section numbers a note by its own first number plus the count of every note before it in the document, those of sections that started again included: two notes in a first section that states nothing, then a section that says "start at 5", gives 1, 2, 7, 8; first number 3, then a section that starts again, then one that states nothing, gives 3, 4 / 1, 2 / 5, 6.
- **A first number of 0 numbers every note 0.** Word does this, and any other first number counts on as usual. Two notes marked 0 are named `[^0]` and `[^0-2]`, like any two notes with one mark.
- **What a note puts around its own number is not its text:** an opening bracket before `w:footnoteRef`, and a closing bracket, full stop, colon or slash straight after it. Corpus documents write their notes "(1) See above" and "1/ See above", which would otherwise read "() See above" and "/ See above".
- **A note with nothing to show is left out with its reference.** Today that includes a note that holds only a picture.
- **`ReadOptions.OmitNotes` leaves out the notes and the references to them,** for Markdown and plain text as for blocks (a caller of `Blocks` could always skip the blocks of kind `Note`, but not the marks in the text). A custom mark goes with its note: `w:customMarkFollows` makes the rest of the run the mark, and without the note it would be left standing in the text as an asterisk.

Names in Markdown:

- **The name of a note is its mark:** `[^3]`, `[^iv]`, `[^*]`. Characters that would end a footnote label, a code span, a tag or a table cell are taken out, as is white space, and a name is at most 24 characters. A note with no mark at all is called `note`.
- **Two notes with one mark get different names.** This happens when footnotes and endnotes are both numbered in decimal, when the numbers start again in each section, and with a custom mark used twice. The later note has a number added: `[^1-2]`. Its mark, in `Block.Label`, is still `1`.
- **A note is a footnote definition,** with the paragraphs after its first indented four spaces. A note that begins with a table has its label on a line of its own. pandoc reads these forms in its `gfm`, `markdown` and `commonmark_x` readers; other Markdown readers have not been tried.
- **A note in a nested list waits until the list is back at the margin.** A footnote definition belongs at the margin, and one written there between two nested items ends the list: in pandoc the items after it come out as a new list at the top level. A note between two items at the margin is written in place; the list goes on after it with its number.
- **In an HTML table a reference is the text `[^3]`,** since nothing between the tags of an HTML block is Markdown. A reader still finds the note by it. A program that renders the Markdown may leave such a note out: pandoc does not show a note that is referred to only from an HTML table.

Plain text:

- **The mark is left out of the text that refers to it,** so that the words on either side stay words: "rates rise each year", not "rates rise1 each year", which is what LibreOffice's text export writes. A heading path leaves it out for the same reason.
- **A note is a line after the block that refers to it:** its mark, a space, its text, with a line for each further paragraph.

### Comments

A comment is part of the block whose text it is about: an inline of its own, where Word anchors the comment. The rules below come from the standard, from Microsoft's notes on the part that Word 2013 added for replies ([MS-DOCX] 2.5.1), and from the 101 corpus documents with comments, read with LibreOffice.

Where a comment stands:

- **A comment is written at its reference** (`w:commentReference`), which Word puts straight after the text the comment is about. It is the content of an `Inline` of kind `Comment`.
- **The text it is about is marked** (`Inline.Commented`), from `w:commentRangeStart` to `w:commentRangeEnd`, across paragraphs and table cells. These marks may also stand between paragraphs and between the cells of a row. A comment with a reference and no range is attached to a place. A range that is never ended ends at the reference.
- **Each comment also carries the text it is about** (`CommentData.On`), at most 500 characters of it, and says whether the text of another comment overlaps it (`CommentData.Overlaps`). The marks on the text cannot say which text belongs to which comment where two overlap, and in the corpus 28 of 1,201 ranges begin inside another. Two comments on the very same text do not overlap in this sense, and neither do a comment and its replies. Checked against LibreOffice: 721 of 728 comments are about the same text; the other seven were read, and differ in what LibreOffice adds (the alternative text of a picture, the marks and text of footnotes inside the range).
- **The comments part is read whole, the first time the text has a comment,** like the notes. A range for a comment the part does not have marks nothing: without the check, a mark with no comment behind it would highlight the rest of the document.
- **Where the text refers to each comment is read first,** in one pass over the main part, the footnotes and the endnotes, at the same moment. The pass is quick (see the layers above): on the largest corpus document with comments, 1.7 MB of XML, it takes about 20 ms of the 105 ms the conversion takes; read in full it took 70 ms. A range comes before its reference, and whether the comment will be shown depends on the reference: a range whose comment the text does not refer to, or refers to only in deleted text, marks nothing. Without the pass such a range was highlighted with no comment after it. A document read with comments left out does not pay for it.
- **A comment whose reference is in deleted text is left out,** with a warning that counts them, and so is one in a part that is left out, such as a table of contents. Word removes a comment when its reference is deleted and the deletion is accepted, whether or not the text it is about is kept (checked in Word), and the document is read as accepted by default. The cost: a reviewer's remark on why something was cut is not shown. With changes shown as marks it is, on text marked as deleted; with changes rejected, a comment whose reference is in inserted text is left out instead.
- **Whether the reference is hidden text says nothing.** Word 2003 and earlier hide the reference mark of every comment (`w:vanish` on its run), and three corpus documents have comments on visible text that would otherwise be lost. Text that is hidden or deleted inside a range is still not marked.
- **A comment on the text of a footnote is in the footnote.** A comment has no notes and no comments of its own.
- **A comment on an empty cell does not make a table of a frame.** Whether a table is a table depends on which cells hold text, and a comment is not text.
- **A comment that no reference points to is not shown, and its range marks nothing.** Word does not show it either, nor count it, so `Review` does not.

Replies and the resolved state:

- **A reply belongs to the comment its thread began with.** The extended comments part names the parent of each reply by the ID of a paragraph (`w15:paraIdParent`). A reply to a reply is flattened into the thread, as Word shows it.
- **Replies are in the order of their references in the text,** as Word lists and prints them; not in the order of the comments part, and not by date (checked in Word). A reply the text does not refer to outside deleted text is left out, as any such comment is.
- **A comment is named by any of its paragraphs,** not only by its last, which is the one Microsoft's notes say Word uses. A part written slightly differently still threads.
- **The thread is written once, at the first reference to any comment of it.** Word gives each reply a range and a reference of its own at the same place, which add nothing.
- **Replies that name each other in a circle are cut where the circle closes,** and a reply to a comment that is not there is a comment. A second comment with a number already used is not read.
- **Resolved is a state of the thread:** `w15:done` on the comment it began with.
- **LibreOffice is no check for threads.** It keeps 9 of the 467 replies of the corpus as replies, and reports 36 resolved comments as open. The counts of comments, replies and resolved comments were instead compared with counts made straight from the files by a separate short program: they are the same in 97 of 100 documents, and the other three are a document whose text is all deleted, one with two comments under one number, and one with a reference to a comment it does not have.
- **A comment has the date the file states, in the zone it states.** Word writes the time on the author's machine and marks it as UTC, so only the day is written out.

As Markdown:

- **CriticMarkup, which tracked changes will use too.** The text is highlighted and the comment follows: `{==the text==}{>>Ann Lee, 2026-02-01: the comment<<}`. Markdown itself has nothing for a comment, and an HTML comment would be dropped by most readers.
- **Each reply is a comment of its own straight after,** marked `reply`: `{>>Raj Patel, 2026-02-02, reply: Done.<<}`. A resolved comment says `resolved` after its date. One pair of braces for the whole thread would need a separator that the text of a comment could also contain.
- **A comment is one line.** Its paragraphs are joined with a space, with their formatting and links; a list item starts with its label, and a table is its text. CriticMarkup does not span lines.
- **The highlight is the text of all the comments open there,** not one highlight for each: CriticMarkup cannot nest or overlap. It hugs the text, as bold does, and ends at a line break and at the end of a block. Bold and the other marks that run across the edge of a highlight are ended and begun again there.
- **Where the texts of two comments overlap, each says what it is about:** `{>>Ann Lee, 2026-02-01, on "the first words…": the comment<<}`, with up to 60 characters quoted. Nowhere else: a comment about several paragraphs has every one of them highlighted, and quoting them would repeat words that are there already. A first version quoted there too, and the fixture that wants each phrase of a document once caught it.
- **An angle bracket in a name is escaped,** as in any text: `Ann Lee \<ann@example.com>`. A program that strips HTML tags with a simple pattern, without regard to the backslash, takes what follows for a tag; the comparison harness did.
- **In an HTML table the same marks are written as text,** with `<` and `>` as character references, since nothing between the tags of an HTML block is Markdown.
- **Text of the document that reads as CriticMarkup has its brace escaped:** `\{==`, `==\}`, and the same for `++`, `--`, `~~`, `>>` and `<<`. Otherwise a document could contain text that reads as a reviewer's comment.
- **Not tried in any program that renders CriticMarkup.** The output was read by eye.

Plain text:

- **A comment is a line after the block it is attached to,** in square brackets, and a line for each reply: `[Comment by Ann Lee, 2026-02-01, resolved: the comment]`, `[Reply by Raj Patel, 2026-02-02: Done.]`. The words of the block stay as they are, as they do with a note.
- **It does not say which words the comment is about.** Saying so would repeat those words, and the text of a document should have each of its words once. `CommentData.On` has them.
- **The comments of a table follow its rows,** since a line in the middle would break a row.

`ReadOptions.OmitComments` leaves comments out. The comments part is then not opened, and no text is marked.

### Tracked changes

By default the document is read as it looks with every change accepted. `ReadOptions.TrackedChanges` asks for the changes shown as marks (`ShowMarkup`) or rejected (`RejectAll`) instead. Word's own results of accepting and of rejecting every change were compared with ours on 35 documents built for the purpose and on the 32 corpus documents that have changes: text, list labels and notes agree wherever the comparison is about changes.

- **Deleted and moved-away text is read past, not skipped.** `w:del` and `w:moveFrom` contribute no text, but a field may begin or end inside them, and skipping the element would leave the count of open fields wrong and hide everything after it.
- **Moved text appears once,** where it was moved to. `w:moveFrom` holds ordinary `w:t` runs, which is why simple readers print it twice.
- **A deleted paragraph mark joins two paragraphs.** The joined paragraph takes the style of the second, whose mark survives. A deleted table row is left out.
- **The old formatting inside `w:rPrChange` and `w:pPrChange` is not read as the formatting,** unless the changes are rejected.
- **Rejected, everything is as it was:** inserted text, paragraph marks, rows and cells are gone, deleted text is back, and the properties are the old ones, of runs, paragraphs, rows, cells, tables and the grid. A paragraph whose mark was inserted runs on into the next, as one whose mark was deleted does when accepted, and list numbers follow (checked in Word). A merge that is a change (`w:cellMerge`) is undone.
- **Shown, the document has the shape it will have when accepted,** with the changes marked in CriticMarkup: `{++new++}`, `{--old--}`, and a deletion followed by an insertion as `{~~old~>new~~}`. Each is followed by who made it and when, `{>>Ann Lee, 2026-01-05<<}`, with `moved` for a move. Markdown cannot show two shapes at once, and the one to come is what a reader acts on: the paragraphs, list labels and table shape are those of the accepted document, and a heading's path is its accepted text. A deleted paragraph mark joins the paragraphs unmarked, since a mark around a lone space would be noise. Plain text uses the same marks. In an HTML table they are text, as comments are.
- **Formatting changes are not marked,** nor are changes of paragraph, table and section properties. CriticMarkup has nothing for them, and the text does not change; `Review` counts them.
- **`Block.Inlines` carry the change** of each piece of text when changes are shown: its kind, author, date and whether it moved. A program can do its own marking.
- **A move is a move only inside a move range** (`w:moveFromRangeStart`, `w:moveToRangeStart`). Word treats `w:moveFrom` and `w:moveTo` outside one as a deletion and an insertion, so then it is not marked as moved.
- **A field goes with its start.** When the start of a field (`w:fldChar` begin) was inserted and the changes are rejected, its result is gone too, though the result itself was not inserted; shown, the result is marked as its start is. So Word does.
- **Not read:** the old properties of a section (`w:sectPrChange`), with the old numbering of notes, and changes of numbering definitions (`w:numberingChange`). Text in a text box anchored in changed text is read, but not marked. In one corpus file Word keeps, on rejecting, a full stop that was deleted inside moved text, and we do not.

### Fields

- **A stack of open fields, kept across paragraphs.** Between `begin` and `separate` is the instruction; text there is not document text, and that includes the results of fields nested in the instruction. Between `separate` and `end` is the result that the last program to save the file left, which is what Word shows.
- **A table of contents is a field** whose result repeats the headings. It is left out unless asked for.
- **`HYPERLINK` fields and `w:hyperlink` elements become links** when the address is a web, mail or telephone address. Anything else, such as a script or a file path, stays as plain text and is counted in a warning, because the Markdown may be shown by a program that follows links.
- **Nesting is capped at 64.** Fields begun beyond that are counted, so their ends do not close the wrong field.
- **A legacy form field shows its state, not its result.** A check box (`FORMCHECKBOX`) is ☒ or ☐ and a drop-down list (`FORMDROPDOWN`) the entry chosen, written where the field begins; any result the field holds is left out, since Word draws the state whatever the result says. A check box is ticked by `w:checked` when it is there, whatever `w:default` says, and by `w:default` otherwise. A drop-down shows the entry `w:result` points at, or else the one `w:default` points at, or else the first; an index past the last entry counts as none. A text input (`FORMTEXT`) is its result. All of this was checked in Word.

### Embedded objects

- **An object of another program is named where it stands, and nothing in it is opened.** An OLE object (`w:object` with `o:OLEObject`, `w:objectEmbed` or `w:objectLink`, or an `o:OLEObject` in a VML picture) holds a picture of itself and the other program's data, neither of which is text. Left out, it vanishes from its sentence; an equation of Equation Editor 3.0 or MathType, the most common kind, leaves "where is" behind. So it becomes an inline of its own, `Object`, with what it is, in words, from its ProgID: "equation (MathType)", "Excel worksheet", "Visio drawing", "PDF document", and the ProgID itself for a kind not known. Markdown writes `<!-- embedded Excel worksheet -->`, plain text `[embedded Excel worksheet]`, a linked object says "linked", and the alternative text of its shape follows a colon.
- **An HTML comment never starts a line with more after it.** At the start of a line Markdown takes `<!--` as the start of an HTML block, which runs to the end of the line, so the rest of the line would be read as HTML. When an object starts a line, what follows goes on the next line. A "--" in a title is written "-", so that nothing ends the comment early.
- **An ActiveX control (`w:control`) is not an object** and is passed over, as before. Office Math equations are not OLE objects; they are #14.
- **A chart or a SmartArt diagram is named where it stands, by the same rules,** as an `Object` inline with `ObjectData.Drawing` set: `<!-- chart: Sales by region -->`, `<!-- SmartArt diagram -->`, plain text `[chart: Sales by region]`. Neither is an OLE object: Word draws them itself, from a chart part (`c:chartSpace`) or the parts of a diagram, which a drawing (`a:graphicData` with the chart or diagram URI) refers to. Left out, they leave no trace, and in the corpus there are 59 charts in 27 files and 17 diagrams in 11. The title is the chart's own, the text of `c:title` in `c:chart` (typed, or the cached text of the cell it is taken from), since that is what Word shows above it; else the title or description of the drawing (`wp:docPr`). The titles of axes are not the chart's. The chart part is read once, for its title only; the chart's data and the diagram's text are #14. A chart that Word 2016 and later draws in a newer format (`cx:chart`, inside `mc:AlternateContent`) is read through its fallback, which is a picture, and so is not named.
- **A chart or a diagram that floats is a paragraph of its own after the one it is anchored in,** as a text box is. Where its anchor falls in the text is not where it is on the page, and may be in the middle of a word. One set in the line (`wp:inline`) stays where it stands, even in the middle of a word: one test document of the corpus does that.

### Page breaks

- **Breaks are off by default, and then a page break is a line break,** as it was. A `.docx` does not say where its pages end, only where they are made to, and a model reading the text has little use for either. `ReadOptions.Breaks` marks them.
- **A break between blocks is a block,** of kind `NewPage`, which Markdown writes `<!-- page break -->` or `<!-- section break (next page) -->` and plain text as a form feed. A page break at the start of a paragraph comes before it, one at its end after it (after its notes and text boxes, which are on the page before), and `w:pageBreakBefore`, from the paragraph or its style, before it. Only a page break with text on both sides stays in its paragraph, as an inline of kind `Break` with `Inline.Break` set to `PageBreak`, written ` <!-- page break --> `. Splitting the paragraph there would make two blocks of one paragraph, and the second would have no label.
- **Breaks in a row are one, and none comes first or last.** Word makes an empty page of two breaks in a row; the text has nothing to show for it. Of a page break and a section break together, the section break is kept.
- **A section break is written when the section after it starts on a new page:** next page, odd page or even page. The kind is the `w:type` of the section that follows, read with the numbering of notes on the second, quick pass over the sections. Continuous and next-column sections make no break.
- **In tables, text boxes, notes and comments a page break stays a line break.** A cell or a box cannot hold a block of the document, and Word does not break a page inside a note.
- **`w:lastRenderedPageBreak` is ignored.** It is where the last program to lay the document out happened to end a page.
- Checked in Word: each paragraph starts on the page these rules say, except that two breaks in a row leave an empty page.

### Headers and footers

Off by default (`ReadOptions.HeadersFooters`, CLI `-headers`), because they repeat on every page and are mostly a page number, a title and a company's name; with the option off nothing changes. Which header Word shows on which page was checked in Word, with documents built for the purpose: a section without a reference of a kind, the title page with and without a first-page header, even-page headers with the setting on and off, and numbered paragraphs in a header and a footer.

- **A header is written where its section starts and a footer where its section ends,** in the first section that shows it. In a document of one section that is the top and the bottom. A header that changes with the chapter then sits beside the chapter, and lands in its chunk when a caller cuts by blocks. The other choice, all of them together at the top, loses that. With `ReadOptions.Breaks`, a header comes after the break that starts its section and a footer before the break that ends it.
- **Only the ones Word shows count.** The first-page one where the section has `w:titlePg`, the even-page one where the settings have `w:evenAndOddHeaders`, the default one always: written in that order. A section without a reference of a kind shows the previous section's, and a first section without one shows none. Reading every part a section refers to would show text Word never shows: 88 corpus files refer to a first-page header and 72 have `w:titlePg`; 98 refer to an even-page one and 22 have the setting.
- **Two are the same when their text is the same,** once the page numbers are left out, and each is written once in the document. A header is compared with headers and a footer with footers.
- **The results of PAGE, NUMPAGES, SECTIONPAGES and STYLEREF are left out,** since the saved ones are those of whichever page was last laid out, and none of them is true of a header written once. A space on each side of one is one space, and none is left before a comma or a full stop: `Page 3 of 12` becomes `Page of`, and `page 3, printed` `page, printed`. A header or footer with no letter or digit left is not written. The other choice was to name the fields, `Page {PAGE} of {NUMPAGES}`; the plain words read better and search no worse. DATE, TIME and the like are kept, as in the body.
- **Their blocks are ordinary blocks with `Block.Story` set** to `HeaderStory` or `FooterStory`. `Block.Markdown` writes `<!-- header -->` or `<!-- footer -->` on the line before the block, and `Block.Text` `[header]` or `[footer]`, so that a block taken alone still says where it is; the writers of a whole document write the line once for a run of such blocks. A list in a header does not nest into a list of the text around it.
- **They take no part in the heading path.** A heading in a header is a paragraph, as in a text box, and the blocks have the path of the text around them.
- **Numbered paragraphs in headers and footers are counted apart from those of the text,** and all the headers and footers together are one sequence, as Word counts them: a header item numbered 1. and a footer item 2. on a page whose text counts 1., 2. on its own. Each part is read once, so its numbers are those of its first reading.
- **Everything else is read as in the body:** tables, text boxes, content controls, fields and tracked changes, with links and charts looked up in the relationships of the header's own part. A reference to a footnote or a comment in a header is passed over.
- **The settings part is read for `w:evenAndOddHeaders` only,** quickly, and only with the option on.

### Styles and formatting

- **Headings by outline level, then by name.** The level set on the paragraph wins, then the one set on its style or a style it is based on, then a style named `heading 1` to `heading 9`. The style ID is never used: it is translated, and anyone can give a body style the ID `Heading1`.
- **Toggle properties follow the standard.** Direct formatting states bold outright. A paragraph style and a character style that both say bold cancel out, which is why Strong inside a bold heading is not bold in Word. Within a chain of `basedOn`, the nearest style that speaks wins.
- **Right-to-left text takes bold and italic from `w:bCs` and `w:iCs`.**
- **Code is a monospace font or a style named for code.** The list of fonts is by name; theme fonts are not resolved.
- **Text formatted as all capitals stays as typed.** Word shows it in capitals, but the stored text is what copying it out of Word gives, and it keeps the case of names. pandoc capitalises it when the formatting is direct; agreeing with it there lowered agreement elsewhere, and the gain was not worth the rule.
- **Hidden text is left out**, whether hidden directly or through a style.
- **A paragraph whose mark is hidden runs on into the next one,** as Word shows it: one paragraph, under the first one's label and of its kind, and both count in their list. If nothing of the first paragraph is shown, nothing runs on, and the next keeps its own label: Word prints `1. One`, `2. Two, mark hiddenThree`, `5. Four` when the fourth paragraph's text and mark are both hidden (read from the printed page; what Word reports to a program for the label says `4.`). The mark is hidden by `w:vanish` in the `w:rPr` of the `w:pPr`, or else by the paragraph's style.
- **Unfilled content controls are left out, with a warning that counts them.** Their content is a prompt such as "Click here to enter text". `ReadOptions.Placeholders` keeps them, which a template needs: in the corpus, some templates are nothing but prompts.

### Symbols

- **Symbol-font text is a glyph position, not a character.** `a` in Symbol is alpha. Both `w:sym` and ordinary runs set in a symbol font are mapped, from the position itself or from its private-use twin at F000 plus the position.
- **Symbol uses the Unicode Consortium's table** (see `NOTICE`). **Wingdings uses a short table of our own** for the glyphs documents use most: bullets, arrows, check marks. It was written from knowledge of the font and has not been checked against a published table. Everything else in Wingdings, and all of Webdings and Wingdings 2 and 3, comes out as U+FFFD with a warning that counts them.

### Text clean-up

- **A soft hyphen is dropped; a non-breaking hyphen is a hyphen; a non-breaking space is a space.** A search for "well-known" should find the text whichever hyphen the author typed.
- **Tabs and line ends typed into the XML are spaces.** The tabs and line breaks of the document have elements of their own.

### Markdown

- **Marks hug the text.** `**bold **text` is not bold in Markdown, so white space at the edge of a formatted run is written outside its marks. Runs with the same formatting are joined first, so the way Word split a sentence does not show.
- **Escaping is minimal.** A character is escaped only where Markdown would read it as markup: an underscore at the edge of a word but not inside `snake_case`, `#` or `1.` at the start of a line but not elsewhere. Escaping every punctuation mark is always safe for a renderer and worse for a reader and for search.
- **A line break is a backslash at the end of the line,** which is visible in the source, unlike two trailing spaces.
- **Headings do not mark bold,** since a heading is bold already.

### Damage

- **Damage part of the way through ends the reading without an error.** The blocks before it are kept, including the paragraph that was cut, and a warning says where it stopped. Damage before any text is `ErrDamaged`. A limit or a cancelled context is always an error.

## Testing

- **Fixtures** (`internal/docxtest/fixtures.go`): one document per feature, with the text Word displays and checks on what a reader must and must not output. Every fixture ends with a paragraph after its last table, as Word writes it: LibreOffice hangs on a body that ends with a table.
- **Hostile archives** are built with `docxtest.Zip`, which takes entries as given: repeated names, leading slashes, backslashes, an encryption flag. `docxtest.CompoundFile` writes the container of the older formats, and was checked with two independent readers.
- **`TestFixtures` runs every fixture through `Text` and `Markdown`** and applies its checks. Fixtures whose features are not built yet are listed with the reason; one of them passing is a failure too, so the list cannot go stale.
- **Fuzz targets:** `FuzzDetect` (sniffing and the compound-file directory), `FuzzReader` (the XML reader), `FuzzQuick` (a quick read gives the tags of a full one), `FuzzOpen` in `opc` and `FuzzOpen` on the public API, `FuzzBody` (a main part, a styles part and a numbering part of arbitrary bytes inside a sound package), `FuzzNotes` (the same for the main part, the footnotes and the endnotes, checking that every note has a name of its own and follows a reference to it), `FuzzComments`, and `FuzzFormat` (the number formats). The fuzzing engine spends up to a minute making each new input smaller, and these inputs are large; `-fuzzminimizetime 1s` keeps it fuzzing.
- **`TestHeaderRows` states which rows are header rows,** with a table style that sets the first row apart, one that does not, and the option in both of its forms.
- **`TestTables` and `TestTableGrid` state the table rules,** one small document for each, with both outputs written out. `TestTableTime` guards the costs: a long table, cells that claim to be wide, one very wide row over many short ones, and deep nesting.
- **`TestNotes` states the rules for notes** the same way, and `TestNoteTime` guards their cost: many notes, many notes with one mark, and one note referred to many times.
- **`TestHeadersFooters` states the rules for headers and footers,** with the documents checked in Word, and that with the option off none is read. `TestMarginTime` guards their cost: a long header shown in every one of many sections, and two footers that take turns. `FuzzMargins` reads arbitrary bytes as the main part, a header and a footer, and checks that reading headers and footers leaves the blocks of the text as they were. `TestCharts` states the rules for charts and diagrams.
- **`TestComments` states the rules for comments,** and checks for each that leaving comments out gives the text without them. `TestCommentTime` guards their cost: a comment on every paragraph, a long chain of replies that ends in a circle, ranges that never end, many comments in one paragraph, and one comment over many runs. `FuzzComments` reads arbitrary bytes as the main part, the comments and the part that threads them.
- **Not in this repository:** a corpus of documents written by Word and other programs, a harness that compares against other converters, a check of list labels against LibreOffice's, a check of table grids against pandoc's HTML output, a check of the marks and text of notes against LibreOffice's HTML output, a check of comments against LibreOffice's OpenDocument output and against counts made from the files, and a mutation sweep that damages every corpus file. They are run before each release, and their documents are never committed.
