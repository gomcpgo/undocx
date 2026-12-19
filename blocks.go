package undocx

import (
	"context"
	"errors"
	"io"
	"iter"
	"strings"

	"github.com/gomcpgo/undocx/internal/body"
	"github.com/gomcpgo/undocx/internal/model"
	"github.com/gomcpgo/undocx/internal/opc"
	"github.com/gomcpgo/undocx/internal/wml"
)

// Block is one paragraph-level piece of a document: a paragraph, a heading,
// a list item, the title, a table, or a footnote or endnote. Its Text and
// Markdown methods render it alone, which is what a caller needs to cut a
// document into chunks on block boundaries.
type Block = model.Block

// NoteData is the content of a Note block: a footnote or an endnote, with
// the name the text refers to it by.
type NoteData = model.NoteData

// CommentData is a comment that someone attached to the text, with the
// replies to it. It is the content of an Inline of kind Comment.
type CommentData = model.CommentData

// TableData is the content of a Table block: its rows, with each cell placed
// on the grid of columns. To cut a long table into chunks, make a Block of
// kind Table from some of its rows and render that.
type TableData = model.TableData

// Row is one row of a table.
type Row = model.Row

// Cell is one cell of a table. Its content is blocks again: paragraphs, list
// items and tables nested in it.
type Cell = model.Cell

// BlockKind says what part a block plays in the document.
type BlockKind = model.BlockKind

// Inline is a piece of a block's content: a run of text with one set of
// formatting, a line break, a reference to a footnote or endnote, a comment
// on the text before it, or an embedded object.
type Inline = model.Inline

// InlineKind says what an Inline is.
type InlineKind = model.InlineKind

// LabelKind says how Markdown writes the label of a list item.
type LabelKind = model.LabelKind

// Change is a tracked change that a piece of content belongs to, when
// changes are shown as marks (ReadOptions.TrackedChanges is ShowMarkup).
type Change = model.Change

// ChangeKind says what a tracked change did to a piece of content.
type ChangeKind = model.ChangeKind

// ObjectData is an object of another program that the document embeds or
// links to, such as a worksheet or an equation of an older equation editor.
// It is the content of an Inline of kind Object.
type ObjectData = model.ObjectData

// BreakKind says what a break is: a line break, a page break or a section
// break.
type BreakKind = model.BreakKind

// Story says which part of the document a block belongs to: the text, a
// header or a footer.
type Story = model.Story

const (
	// Paragraph is body text, and anything not recognised as something
	// else.
	Paragraph = model.Paragraph
	// Heading is a section heading. Block.Level is its rank, from 1.
	Heading = model.Heading
	// Title is the title of the document: a paragraph in the Title style.
	Title = model.Title
	// ListItem is a paragraph of a numbered or bulleted list. Block.Level
	// is its level in the list, from 1, and Block.Label its number or
	// bullet.
	ListItem = model.ListItem
	// Table is a table. Block.Table holds its rows and cells.
	Table = model.Table
	// Note is a footnote or an endnote. It follows the block whose text
	// refers to it. Block.Label is its mark and Block.Note its content.
	Note = model.Note
	// NewPage is a page break, or a section break that starts a new page,
	// between two blocks. Block.Break says which. There are none unless
	// ReadOptions.Breaks asks for them.
	NewPage = model.NewPage

	// LabelText is a label Markdown has no list syntax for, such as "4.2",
	// "(b)" or "Article VII". It is written as text at the start of the
	// paragraph.
	LabelText = model.LabelText
	// LabelBullet is a bullet. Markdown writes the item with "-".
	LabelBullet = model.LabelBullet
	// LabelNumber is a plain number followed by a full stop or a
	// parenthesis, which Markdown writes as an item of an ordered list.
	LabelNumber = model.LabelNumber

	// Text is a run of text.
	Text = model.Text
	// Break is a line break inside a paragraph, or a page break with text
	// on both sides of it. Inline.Break says which.
	Break = model.Break
	// NoteRef is the place in the text where a footnote or an endnote is
	// referred to. Inline.Note names the note.
	NoteRef = model.NoteRef
	// Comment is a comment on the text, with the replies to it, at the end
	// of the text it is about. Inline.Comment holds it.
	Comment = model.Comment
	// Object is an object of another program that the document embeds or
	// links to. Inline.Object holds it.
	Object = model.Object

	// LineBreak is a line break.
	LineBreak = model.LineBreak
	// PageBreak is a page break.
	PageBreak = model.PageBreak
	// SectionBreak is a section break after which the new section starts
	// on the next page.
	SectionBreak = model.SectionBreak
	// SectionOddPage is a section break after which the new section starts
	// on the next odd page.
	SectionOddPage = model.SectionOddPage
	// SectionEvenPage is a section break after which the new section starts
	// on the next even page.
	SectionEvenPage = model.SectionEvenPage

	// Unchanged is content no tracked change touched.
	Unchanged = model.Unchanged
	// Inserted is content added with changes being tracked.
	Inserted = model.Inserted
	// Deleted is content removed with changes being tracked.
	Deleted = model.Deleted

	// MainStory is the text of the document, with its notes.
	MainStory = model.MainStory
	// HeaderStory is a header, which Word shows at the top of each page.
	HeaderStory = model.HeaderStory
	// FooterStory is a footer, which Word shows at the bottom of each page.
	FooterStory = model.FooterStory
)

// More warning codes, for problems met while reading the text.
const (
	// WarnStyles: the styles part is missing or malformed, or paragraphs
	// name styles that are not defined. Headings that rely on those
	// styles are read as paragraphs.
	WarnStyles = "styles"
	// WarnDamagedBody: the document is malformed or cut short part of the
	// way through. The text before the damage was read.
	WarnDamagedBody = "damaged-body"
	// WarnSymbol: characters of a symbol font have no Unicode equivalent
	// and appear as U+FFFD.
	WarnSymbol = body.WarnSymbol
	// WarnLink: links that are not web, mail or telephone addresses were
	// left as plain text.
	WarnLink = body.WarnLink
	// WarnEquation: equations were written as plain text.
	WarnEquation = body.WarnEquation
	// WarnPlaceholders: content controls that nobody has filled in were
	// left out. ReadOptions.Placeholders keeps them.
	WarnPlaceholders = body.WarnPlaceholder
	// WarnEmbedded: the document embeds content in another format, which
	// was not read.
	WarnEmbedded = body.WarnAltChunk
	// WarnNumbering: the numbering part is missing or malformed, or
	// paragraphs refer to numbering it does not define. Those paragraphs
	// are read without their labels.
	WarnNumbering = body.WarnNumbering
	// WarnNumberFormat: list labels use a number format that is not
	// supported, and their numbers were written in decimal.
	WarnNumberFormat = body.WarnNumberFormat
	// WarnMergedCell: table cells that are merged into the cell above them
	// hold text of their own. Word shows only the text of the first cell
	// of a merged group, so the rest was left out.
	WarnMergedCell = body.WarnMergedCell
	// WarnNotes: the footnotes or the endnotes could not be read in full,
	// or the text refers to notes that the document does not have. Those
	// references were left out.
	WarnNotes = body.WarnNotes
	// WarnNoteMarks: the document numbers its notes anew on each page.
	// Where its pages end is not known, so the notes were numbered through
	// the document, and their marks are not the ones Word shows.
	WarnNoteMarks = body.WarnNoteMarks
	// WarnSettings is no longer reported. The settings part was read for how
	// notes are numbered, which Word takes from the sections alone.
	//
	// Deprecated: nothing reports it.
	WarnSettings = "settings"
	// WarnComments: the comments could not be read in full, or some were
	// left out: the text refers to comments that the document does not
	// have, or comments are attached to text that is deleted or hidden.
	WarnComments = body.WarnComments
	// WarnReview: a part could not be read to its end while Review was
	// looking for comments and tracked changes.
	WarnReview = "review"
	// WarnHeadersFooters: a header or a footer could not be read in full,
	// with ReadOptions.HeadersFooters.
	WarnHeadersFooters = body.WarnMargins
)

// ReadOptions says what of a document to read. The zero value reads the
// document as it looks in Word with every tracked change accepted: inserted
// text is kept, deleted text is gone, moved text appears once in its new
// place, and hidden text is left out.
type ReadOptions struct {
	// TrackedChanges says how changes that reviewers made with change
	// tracking on are read: accepted, which is the default, shown as marks,
	// or rejected.
	TrackedChanges ChangeMode
	// TOC keeps a generated table of contents. It is left out by default,
	// because it repeats the headings.
	TOC bool
	// Placeholders keeps the prompt text of content controls that nobody
	// has filled in, such as "Click here to enter text". It is left out by
	// default, so that a form is not read as if the prompts were answers,
	// and a warning says how many controls were left out. A template can
	// consist of little else: read it with Placeholders set to see what it
	// asks for.
	Placeholders bool
	// OmitComments leaves out the comments that reviewers attached to the
	// text. They are kept by default, each where Word anchors it, because a
	// draft is often passed on for the sake of its comments.
	OmitComments bool
	// OmitNotes leaves out the footnotes and the endnotes: both the notes
	// and the marks in the text that refer to them. They are kept by
	// default, each after the block that refers to it.
	OmitNotes bool
	// HeadersFooters reads the headers and footers, which are left out by
	// default: they repeat on every page, and are mostly page numbers, a
	// title and a company's name. A header is written where its section
	// starts, and a footer where its section ends, in the first section
	// that shows it. Only the ones Word shows count: the first page's where
	// the section has a different first page, the even pages' where the
	// document has different odd and even pages, and the default one. A
	// section that has none of a kind shows the previous section's, and one
	// with the same text as one written before is not written again. The
	// numbers of PAGE, NUMPAGES, SECTIONPAGES and STYLEREF fields are left
	// out, since they are those of whichever page was laid out last: "Page
	// 3 of 12" is written "Page of", and one with nothing but a page number
	// is not written at all. Their blocks have Block.Story set; Markdown
	// writes "<!-- header -->" or "<!-- footer -->" on the line before
	// each, and plain text "[header]" or "[footer]". A heading in a header
	// is a paragraph, and numbered paragraphs in headers and footers are
	// counted apart from those of the text, as Word counts them.
	HeadersFooters bool
	// Breaks marks where the document starts a new page: at a page break,
	// and at a section break that starts its section on a new page. Such a
	// break between two blocks is a block of its own, of kind NewPage, which
	// Markdown writes as a comment, "<!-- page break -->" or "<!-- section
	// break (next page) -->", and plain text as a form feed. A page break
	// with text on both sides of it stays in its paragraph, as an Inline of
	// kind Break. Breaks in a row are one, and none comes first or last.
	// Page breaks in tables, text boxes, notes and comments stay line
	// breaks. Off by default, when a page break is a line break: a .docx
	// does not say where its pages end, only where they are made to.
	Breaks bool
}

// ChangeMode says how a document's tracked changes are read.
type ChangeMode int

const (
	// AcceptAll reads the document as it is with every change accepted:
	// inserted text is kept, deleted text is gone, moved text appears once,
	// where it went, and formatting is the new formatting.
	AcceptAll ChangeMode = iota
	// ShowMarkup reads it with the changes marked on the text. The blocks,
	// their kinds and their labels are those of the document with every
	// change accepted; deleted text is kept in its place, and each piece of
	// content that a change touched says so in Inline.Change. Markdown and
	// Text write the changes in CriticMarkup: "{++added++}", "{--removed--}",
	// and "{~~old~>new~~}" for a deletion followed straight by an insertion
	// by the same person on the same day, each followed by who made it and
	// when: "{>>Ann Lee, 2026-01-05<<}". Comments on deleted text are kept.
	// Changes of formatting are not marked.
	ShowMarkup
	// RejectAll reads it as it was before the changes: inserted text is
	// gone, deleted text is kept, moved text appears where it was, and the
	// formatting and the properties of paragraphs, tables and sections
	// are the old ones.
	RejectAll
)

// mode is the reader's form of the mode.
func (m ChangeMode) mode() body.Mode {
	switch m {
	case ShowMarkup:
		return body.Show
	case RejectAll:
		return body.Reject
	}
	return body.Accept
}

// MarkdownOptions configures Markdown and WriteMarkdown.
type MarkdownOptions struct {
	ReadOptions
	// MaxBytes stops the output once it has reached about this size, at
	// the end of a block, and adds a comment saying that it was cut. Zero
	// means no limit.
	MaxBytes int
}

const (
	relStyles    = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles"
	relNumbering = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/numbering"
	relHyperlink = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/hyperlink"
	relFootnotes = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/footnotes"
	relEndnotes  = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/endnotes"
	relComments  = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/comments"
	relHeader    = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/header"
	relFooter    = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/footer"
	relChart     = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/chart"
	relSettings  = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/settings"
	// The part that says which comments are replies and which are resolved
	// is an addition of Word 2013 ([MS-DOCX] 2.1.2).
	relCommentsEx = "http://schemas.microsoft.com/office/2011/relationships/commentsExtended"
)

// prepare loads what reading the body needs: the styles, the list
// definitions and the targets of the links. It does so once.
// The footnotes, the endnotes and the comments are not read here, only
// found.
func (d *Document) prepare(ctx context.Context) error {
	if d.styles != nil {
		return nil
	}
	rels, err := d.pkg.Relationships(ctx, d.main)
	if err != nil {
		if stop(err) {
			return err
		}
		d.log.Add(WarnRelationships, "the relationships of %s could not be read in full: %v", d.main, err)
	}
	links, charts, margins := map[string]string{}, map[string]string{}, map[string]string{}
	stylesPart, numberingPart := "", ""
	first := func(part *string, r opc.Relationship) {
		if !r.External && *part == "" && d.pkg.Has(r.Part) {
			*part = r.Part
		}
	}
	for _, r := range rels {
		switch r.Type {
		case relHyperlink:
			if r.External {
				links[r.ID] = r.Target
			}
		case relStyles:
			first(&stylesPart, r)
		case relNumbering:
			first(&numberingPart, r)
		case relFootnotes:
			first(&d.footnotes, r)
		case relEndnotes:
			first(&d.endnotes, r)
		case relComments:
			first(&d.comments, r)
		case relCommentsEx:
			first(&d.commentsEx, r)
		case relHeader, relFooter:
			if !r.External && d.pkg.Has(r.Part) {
				d.margins = append(d.margins, r.Part)
				margins[r.ID] = r.Part
			}
		case relChart:
			if !r.External {
				charts[r.ID] = r.Part
			}
		case relSettings:
			first(&d.settings, r)
		}
	}
	styles := wml.NoStyles()
	if stylesPart != "" {
		x, c, err := d.pkg.XML(ctx, stylesPart, nil)
		if err == nil {
			styles, err = wml.ReadStyles(x)
			c.Close()
		}
		if err != nil {
			if stop(err) {
				return err
			}
			d.log.Add(WarnStyles, "the styles could not be read in full: %v", err)
		}
	}
	numbering := wml.NoNumbering()
	if numberingPart != "" {
		x, c, err := d.pkg.XML(ctx, numberingPart, nil)
		if err == nil {
			numbering, err = wml.ReadNumbering(x)
			c.Close()
		}
		if err != nil {
			if stop(err) {
				return err
			}
			d.log.Add(WarnNumbering, "the numbering could not be read in full, and some list labels may be missing: %v", err)
		}
	}
	d.styles, d.lists, d.links, d.charts, d.marginIDs = styles, numbering, links, charts, margins
	return nil
}

// partLinks reads the relationships of a part other than the main one for
// the targets of its external hyperlinks and the parts of its charts. A
// failure to read them is a warning, unless it must end the work.
func (d *Document) partLinks(ctx context.Context, part string) (links, charts map[string]string, err error) {
	rels, err := d.pkg.Relationships(ctx, part)
	if err != nil {
		if stop(err) {
			return nil, nil, err
		}
		d.log.Add(WarnRelationships, "the relationships of %s could not be read in full: %v", part, err)
	}
	links, charts = map[string]string{}, map[string]string{}
	for _, r := range rels {
		switch {
		case r.Type == relHyperlink && r.External:
			links[r.ID] = r.Target
		case r.Type == relChart && !r.External:
			charts[r.ID] = r.Part
		}
	}
	return links, charts, nil
}

// evenAndOdd reads the settings for whether even pages have headers and
// footers of their own. A settings part that cannot be read is taken to say
// no, without a warning: the text is read all the same.
func (d *Document) evenAndOdd(ctx context.Context) (bool, error) {
	if d.settings == "" {
		return false, nil
	}
	x, c, err := d.pkg.QuickXML(ctx, d.settings, nil, wml.SettingsAttrs)
	if err != nil {
		if stop(err) {
			return false, err
		}
		return false, nil
	}
	defer c.Close()
	on, err := wml.ReadEvenAndOdd(x)
	if err != nil && stop(err) {
		return false, err
	}
	return on, nil
}

// openMargin opens the header or the footer that the main part refers to by
// the relationship ID, for the reader of the body. It returns nil when there
// is no such part, or when it cannot be opened, which is a warning.
func (d *Document) openMargin(ctx context.Context, id string) (*body.NotesPart, error) {
	part := d.marginIDs[id]
	if part == "" {
		return nil, nil
	}
	links, charts, err := d.partLinks(ctx, part)
	if err != nil {
		return nil, err
	}
	x, c, err := d.pkg.XML(ctx, part, body.Understood)
	if err != nil {
		if stop(err) {
			return nil, err
		}
		d.log.Add(WarnHeadersFooters, "the header or footer %s could not be read: %v", part, err)
		return nil, nil
	}
	return &body.NotesPart{X: x, Links: links, Charts: charts, Close: func() { c.Close() }}, nil
}

// chartTitle returns the title of the chart in a chart part, or "". A part
// that cannot be read has none. Each part is read once.
func (d *Document) chartTitle(ctx context.Context, part string) string {
	if title, ok := d.chartTitles[part]; ok {
		return title
	}
	if d.chartTitles == nil {
		d.chartTitles = map[string]string{}
	}
	title := ""
	if d.pkg.Has(part) {
		if x, c, err := d.pkg.XML(ctx, part, nil); err == nil {
			title, _ = wml.ReadChartTitle(x)
			c.Close()
		}
	}
	d.chartTitles[part] = title
	return title
}

// sections reads the main part again, for how each of its sections numbers
// its notes. Damage is not reported here: the reading of the body meets the
// same damage and reports it, and the sections before it are still used.
func (d *Document) sections(ctx context.Context, reject bool) (wml.Sections, error) {
	x, c, err := d.pkg.QuickXML(ctx, d.main, body.Understood, wml.SectionAttrs)
	if err != nil {
		if stop(err) {
			return wml.Sections{}, err
		}
		return wml.Sections{}, nil
	}
	defer c.Close()
	s, err := wml.ReadSections(x, reject)
	if err != nil && !stop(err) {
		err = nil
	}
	return s, err
}

// openNotes opens the footnotes part or the endnotes part for the reader of
// the body, with the targets of its links. It returns nil when the document
// has no such part, or when the part cannot be opened, which is a warning.
func (d *Document) openNotes(ctx context.Context, endnotes bool) (*body.NotesPart, error) {
	part, what := d.footnotes, "footnotes"
	if endnotes {
		part, what = d.endnotes, "endnotes"
	}
	if part == "" {
		return nil, nil
	}
	links, charts, err := d.partLinks(ctx, part)
	if err != nil {
		return nil, err
	}
	x, c, err := d.pkg.XML(ctx, part, body.Understood)
	if err != nil {
		if stop(err) {
			return nil, err
		}
		d.log.Add(WarnNotes, "the %s could not be read: %v", what, err)
		return nil, nil
	}
	return &body.NotesPart{X: x, Links: links, Charts: charts, Close: func() { c.Close() }}, nil
}

// openComments opens the comments part for the reader of the body, with the
// targets of its links and with what the extended comments part says about
// replies. It returns nil when the document has no comments part, or when
// the part cannot be opened, which is a warning.
func (d *Document) openComments(ctx context.Context, mode body.Mode) (*body.CommentsPart, error) {
	if d.comments == "" {
		return nil, nil
	}
	links, charts, err := d.partLinks(ctx, d.comments)
	if err != nil {
		return nil, err
	}
	var threads []wml.CommentEx
	if d.commentsEx != "" {
		x, c, err := d.pkg.XML(ctx, d.commentsEx, nil)
		if err == nil {
			threads, err = wml.ReadCommentsEx(x)
			c.Close()
		}
		if err != nil {
			if stop(err) {
				return nil, err
			}
			d.log.Add(WarnComments, "which comments are replies, and which are resolved, could not be read in full: %v", err)
		}
	}
	refs, err := d.commentRefs(ctx, mode)
	if err != nil {
		return nil, err
	}
	x, c, err := d.pkg.XML(ctx, d.comments, body.Understood)
	if err != nil {
		if stop(err) {
			return nil, err
		}
		d.log.Add(WarnComments, "the comments could not be read: %v", err)
		return nil, nil
	}
	return &body.CommentsPart{X: x, Links: links, Charts: charts, Threads: threads, Refs: refs, Close: func() { c.Close() }}, nil
}

// commentRefs reads where the text refers to each comment: the main part,
// then the footnotes and the endnotes, which may have comments of their own.
// A reference is live outside the changes that are gone in the mode.
// Damage is not reported here: reading the text meets the same damage and
// reports it, and the references before it are still used.
func (d *Document) commentRefs(ctx context.Context, mode body.Mode) (*wml.CommentRefs, error) {
	refs := wml.NewCommentRefs(mode.Gone()...)
	for _, part := range []string{d.main, d.footnotes, d.endnotes} {
		if part == "" {
			continue
		}
		x, c, err := d.pkg.QuickXML(ctx, part, body.Understood, wml.CommentRefAttrs)
		if err == nil {
			err = refs.Read(x)
			c.Close()
		}
		if err != nil && stop(err) {
			return nil, err
		}
	}
	return refs, nil
}

// Blocks returns an iterator over the blocks of the document, in reading
// order. The document is read as the iteration goes, a paragraph or a table
// at a time, so memory does not grow with its length and stopping early costs
// nothing for what was not visited.
//
// A table is one block, with its rows and cells in Block.Table. A table
// whose rows have one cell each is a frame around text, not a table, and its
// paragraphs come as blocks of their own. A table of several thousand rows
// comes as several Table blocks; see TableData.Continued.
//
// A footnote or an endnote is a block of its own, of kind Note, and comes
// straight after the block whose text refers to it: after the paragraph, or
// after the table when the reference is in a cell. The reference is an
// Inline of kind NoteRef.
//
// A comment is not a block. It is an Inline of kind Comment in the block
// whose text it is about, at the end of that text, and the text has
// Inline.Commented set. ReadOptions.OmitComments leaves comments out.
//
// The iterator yields a non-nil error, and stops, when the context is
// cancelled, when a limit is exceeded, or when the document is damaged from
// its very start. Damage further in ends the iteration without an error and
// is reported through Warnings, so that what could be read is not lost.
func (d *Document) Blocks(ctx context.Context, opts ReadOptions) iter.Seq2[Block, error] {
	return func(yield func(Block, error) bool) {
		if err := d.prepare(ctx); err != nil {
			yield(Block{}, err)
			return
		}
		x, c, err := d.pkg.XML(ctx, d.main, body.Understood)
		if err != nil {
			yield(Block{}, err)
			return
		}
		defer c.Close()
		stopped := false
		cfg := body.Config{
			Styles: d.styles, Numbering: d.lists, Links: d.links, Log: d.log,
			TOC: opts.TOC, Placeholders: opts.Placeholders,
			Breaks:     opts.Breaks,
			Changes:    opts.TrackedChanges.mode(),
			Sections:   func() (wml.Sections, error) { return d.sections(ctx, opts.TrackedChanges == RejectAll) },
			Charts:     d.charts,
			ChartTitle: func(part string) string { return d.chartTitle(ctx, part) },
		}
		if !opts.OmitNotes {
			cfg.OpenNotes = func(endnotes bool) (*body.NotesPart, error) { return d.openNotes(ctx, endnotes) }
		}
		if !opts.OmitComments {
			cfg.OpenComments = func() (*body.CommentsPart, error) { return d.openComments(ctx, cfg.Changes) }
		}
		if opts.HeadersFooters {
			on, err := d.evenAndOdd(ctx)
			if err != nil {
				yield(Block{}, err)
				return
			}
			cfg.EvenAndOdd = on
			cfg.OpenMargin = func(id string) (*body.NotesPart, error) { return d.openMargin(ctx, id) }
		}
		n, err := body.Read(x, cfg, func(b model.Block) bool {
			if !yield(b, nil) {
				stopped = true
			}
			return !stopped
		})
		if err == nil || stopped {
			return
		}
		if errors.Is(err, ErrDamaged) && n > 0 {
			d.log.Add(WarnDamagedBody, "the document is damaged after %d blocks, and the rest was not read: %v", n, err)
			return
		}
		yield(Block{}, err)
	}
}

// WriteMarkdown writes the document to w as Markdown, a block at a time.
// See Block.Markdown for how a block is written. List items are nested, and
// the items of a list are written on consecutive lines. A table is a pipe
// table, or an HTML table when it has merged cells, a table inside a cell or
// more than one header row.
//
// A footnote or an endnote is written as a Markdown footnote, after the
// block that refers to it and not at the end of the document, so that a
// part of the output cut out on its own still has its notes. Inside a
// nested list the note waits until the list is back at the margin, because
// Markdown takes a footnote only there.
//
// A comment is written in CriticMarkup where Word anchors it, with the text
// it is about highlighted: "{==the text==}{>>Ann Lee, 2026-02-01: the
// comment<<}". See Block.Markdown.
func (d *Document) WriteMarkdown(ctx context.Context, w io.Writer, opts MarkdownOptions) error {
	const cut = "\n<!-- The document continues. This output was cut short at the size asked for. -->\n"
	written := 0
	fits := func(md string) bool {
		return opts.MaxBytes <= 0 || written+len(md)+1 <= opts.MaxBytes
	}
	put := func(md string) error {
		n, err := io.WriteString(w, md+"\n")
		written += n
		return err
	}
	var mw model.MarkdownWriter
	for b, err := range d.Blocks(ctx, opts.ReadOptions) {
		if err != nil {
			return err
		}
		md := mw.Block(b)
		if md == "" {
			continue
		}
		if written > 0 {
			md = md[1:] // the newline that ends the block before is written already
		}
		if !fits(md) {
			if written == 0 {
				// Not even the first block fits: cut it.
				md = strings.ToValidUTF8(strings.TrimLeft(md, "\n")[:min(len(md), opts.MaxBytes)], "")
				if _, err := io.WriteString(w, md+"\n"); err != nil {
					return err
				}
			} else if notes := mw.End(); notes != "" && fits(notes[1:]) {
				// The notes of what was written, if there is room.
				if err := put(notes[1:]); err != nil {
					return err
				}
			}
			_, err := io.WriteString(w, cut)
			return err
		}
		if err := put(md); err != nil {
			return err
		}
	}
	// The notes of a list that the document ends with.
	if notes := mw.End(); notes != "" {
		if !fits(notes[1:]) {
			_, err := io.WriteString(w, cut)
			return err
		}
		return put(notes[1:])
	}
	return nil
}

// Markdown returns the document as Markdown: headings, paragraphs, lists,
// tables, footnotes and endnotes, comments, inline formatting and links. On
// an error it returns what was converted before it.
func (d *Document) Markdown(ctx context.Context, opts MarkdownOptions) (string, error) {
	var sb strings.Builder
	err := d.WriteMarkdown(ctx, &sb, opts)
	return sb.String(), err
}

// WriteText writes the document to w as plain text, one block per line. A
// line break inside a paragraph is a line end too. A list item starts with
// its label, and is indented by two spaces for each level below the first.
// A table is one line for each row, with a tab between cells. A footnote or
// an endnote is a line after the block that refers to it: its mark, then its
// text. The mark is left out of the text that refers to it. A comment is a
// line in square brackets after the block it is attached to, with a line for
// each reply; see Block.Text.
// A page break, with ReadOptions.Breaks, is a form feed.
func (d *Document) WriteText(ctx context.Context, w io.Writer, opts ReadOptions) error {
	story := MainStory
	for b, err := range d.Blocks(ctx, opts) {
		if err != nil {
			return err
		}
		line := b.Text()
		if line == "" {
			// A paragraph that holds only the mark of a note.
			continue
		}
		if b.Story != MainStory && b.Story == story {
			// The line that says where it is was written for the block
			// before.
			line = strings.TrimPrefix(line, "["+b.Story.String()+"]\n")
		}
		story = b.Story
		if b.Kind == ListItem && b.Level > 1 {
			pad := strings.Repeat("  ", b.Level-1)
			line = pad + strings.ReplaceAll(line, "\n", "\n"+pad)
		}
		if _, err := io.WriteString(w, line+"\n"); err != nil {
			return err
		}
	}
	return nil
}

// Text returns the document as plain text. On an error it returns what was
// read before it.
func (d *Document) Text(ctx context.Context, opts ReadOptions) (string, error) {
	var sb strings.Builder
	err := d.WriteText(ctx, &sb, opts)
	return sb.String(), err
}
