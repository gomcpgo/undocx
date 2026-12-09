package undocx

import (
	"context"
	"encoding/xml"
	"io"
	"strings"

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
	// headers or the footers. Markdown, Text and Blocks show such a
	// document as it reads with every change accepted.
	TrackedChanges bool
}

// Review reports whether reviewers have left comments or tracked changes in
// the document.
//
// The properties of the file do not say, and neither do its settings: they
// say only whether changes are being tracked now. So the first call reads
// the document through, looking for a change, and stops at the first one it
// finds. Later calls return what the first found. That is why this is not
// part of Info, which costs nothing.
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
	parts := append([]string{d.main, d.footnotes, d.endnotes}, d.margins...)
	for _, part := range parts {
		if part == "" {
			continue
		}
		found, err := d.hasChanges(ctx, part)
		if err != nil {
			return Review{}, err
		}
		if found {
			r.TrackedChanges = true
			break
		}
	}
	d.review = &r
	return r, nil
}

// countComments returns the number of comments in the comments part that
// the text refers to. Word neither shows nor counts a comment without a
// reference.
func (d *Document) countComments(ctx context.Context) (int, error) {
	refs, err := d.commentRefs(ctx)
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

// hasChanges reports whether a part has a tracked change in it.
func (d *Document) hasChanges(ctx context.Context, part string) (bool, error) {
	found := false
	err := d.scan(ctx, part, func(_ depther, el xml.StartElement) bool {
		found = el.Name.Space == wml.NS && revisions[el.Name.Local]
		return found
	})
	return found, err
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

// revisions is the elements that record a tracked change (ECMA-376 Part 1,
// 17.13.5): text and paragraph marks inserted, deleted and moved, table rows
// and cells inserted, deleted and merged, and properties changed.
var revisions = map[string]bool{
	"ins": true, "del": true, "moveFrom": true, "moveTo": true,
	"cellIns": true, "cellDel": true, "cellMerge": true,
	"rPrChange": true, "pPrChange": true, "sectPrChange": true, "numberingChange": true,
	"tblPrChange": true, "tblPrExChange": true, "tblGridChange": true, "trPrChange": true, "tcPrChange": true,
	"customXmlInsRangeStart": true, "customXmlDelRangeStart": true,
	"customXmlMoveFromRangeStart": true, "customXmlMoveToRangeStart": true,
}
