package undocx

import (
	"context"
	"encoding/xml"
	"io"
	"strings"

	"github.com/gomcpgo/undocx/internal/body"
	"github.com/gomcpgo/undocx/internal/wml"
)

// Review says what reviewers have left in a document.
type Review struct {
	// Comments is the number of comments in the document, replies
	// included, as Word counts them: the comments that the text refers to.
	// It includes any that are attached to deleted text, which Blocks
	// leaves out with a warning. A comment that the text does not refer to
	// is neither shown nor counted.
	Comments int
	// TrackedChanges reports that the document has changes that nobody has
	// accepted or rejected yet: text inserted, deleted or moved, or
	// formatting changed, in the body, the footnotes and endnotes, the
	// headers or the footers. Markdown, Text and Blocks read such a document
	// with every change accepted, unless ReadOptions.TrackedChanges says
	// otherwise.
	TrackedChanges bool
	// Changes is the number of tracked changes, counted as Word counts them
	// in its list of changes. Word takes changes that follow each other, of
	// one kind and by one person, as one change: a sentence typed in several
	// goes is one insertion, and so are two new paragraphs in a row. A table
	// row inserted or deleted is one change with its text. Cells inserted,
	// deleted or merged, and changes to the properties of a section, are
	// each one change, and so are all the changes to the properties of one
	// table, its rows and its cells.
	Changes int
	// Insertions, Deletions, Moves and Formatting count the changes by kind:
	// text, paragraphs, table rows and cells inserted or deleted; text
	// moved, counted where it was and where it went, as Word counts a move;
	// and formatting and properties of text, paragraphs, tables and sections
	// changed. They add up to Changes.
	Insertions, Deletions, Moves, Formatting int
	// Authors is who made the changes, in the order their first change
	// comes in the document, with how many each made. A change the file
	// names no author for has the name "".
	Authors []ChangeAuthor
}

// ChangeAuthor is a person who made tracked changes, and how many.
type ChangeAuthor struct {
	Name    string
	Changes int
}

// Review reports what reviewers have left in the document: how many comments,
// and how many tracked changes, of what kind and by whom.
//
// The properties of the file do not say, and neither do its settings: they
// say only whether changes are being tracked now. So the first call reads
// the document through: the body, the notes, the headers and the footers.
// Later calls return what the first found. That is why this is not part of
// Info, which costs nothing.
//
// A part that is damaged is searched as far as it can be read, with a
// warning. The error is non-nil only when a limit is exceeded or the context
// is cancelled.
func (d *Document) Review(ctx context.Context) (Review, error) {
	if err := ctx.Err(); err != nil {
		return Review{}, err
	}
	if d.review != nil {
		return *d.review, nil
	}
	if err := d.prepare(ctx); err != nil {
		return Review{}, err
	}
	var r Review
	if d.comments != "" {
		n, err := d.countComments(ctx)
		if err != nil {
			return Review{}, err
		}
		r.Comments = n
	}
	var revs wml.Revisions
	parts := append([]string{d.main, d.footnotes, d.endnotes}, d.margins...)
	for _, part := range parts {
		if part == "" {
			continue
		}
		if err := d.countChanges(ctx, part, &revs); err != nil {
			return Review{}, err
		}
	}
	r.Changes = revs.Total()
	r.TrackedChanges = r.Changes > 0
	k := revs.ByKind
	r.Insertions = k[wml.RevInsert] + k[wml.RevCellInsert]
	r.Deletions = k[wml.RevDelete] + k[wml.RevCellDelete]
	r.Moves = k[wml.RevMoveFrom] + k[wml.RevMoveTo]
	r.Formatting = k[wml.RevFormat] + k[wml.RevParagraph] + k[wml.RevTable] + k[wml.RevSection] + k[wml.RevCellMerge]
	for _, name := range revs.Authors {
		r.Authors = append(r.Authors, ChangeAuthor{name, revs.ByAuthor[name]})
	}
	d.review = &r
	return r, nil
}

// countComments returns the number of comments in the comments part that
// the text refers to. Word neither shows nor counts a comment without a
// reference.
func (d *Document) countComments(ctx context.Context) (int, error) {
	refs, err := d.commentRefs(ctx, body.Accept)
	if err != nil {
		return 0, err
	}
	n := 0
	seen := map[string]bool{}
	err = d.scan(ctx, d.comments, func(x depther, el xml.StartElement) bool {
		if x.Depth() == 2 && el.Name.Space == wml.NS && el.Name.Local == "comment" {
			// A second comment with an ID already used is not read.
			if id := strings.TrimSpace(wml.Attr(el, "id")); refs.Any[id] && !seen[id] {
				seen[id] = true
				n++
			}
		}
		return false
	})
	return n, err
}

// countChanges adds the tracked changes of a part. Damage in the part ends
// the count with a warning; a limit or a cancelled context is an error.
func (d *Document) countChanges(ctx context.Context, part string, revs *wml.Revisions) error {
	x, c, err := d.pkg.QuickXML(ctx, part, body.Understood, wml.RevisionAttrs)
	if err == nil {
		err = revs.Read(x)
		c.Close()
	}
	if err == nil || err == io.EOF {
		return nil
	}
	if stop(err) {
		return err
	}
	d.log.Add(WarnReview, "%s could not be read to its end while counting tracked changes: %v", part, err)
	return nil
}

type depther interface{ Depth() int }

// scan calls f with each element of a part until f returns true. Damage in
// the part ends the scan with a warning; a limit or a cancelled context is
// an error.
func (d *Document) scan(ctx context.Context, part string, f func(x depther, el xml.StartElement) bool) error {
	x, c, err := d.pkg.XML(ctx, part, nil)
	if err == nil {
		defer c.Close()
		for {
			var tok xml.Token
			if tok, err = x.Token(); err != nil {
				break
			}
			if el, ok := tok.(xml.StartElement); ok && f(x, el) {
				return nil
			}
		}
	}
	if err == io.EOF {
		return nil
	}
	if stop(err) {
		return err
	}
	d.log.Add(WarnReview, "%s could not be read to its end while looking for comments and tracked changes: %v", part, err)
	return nil
}
