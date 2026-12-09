package wml

import (
	"encoding/xml"
	"io"
	"strings"
	"time"

	"github.com/gomcpgo/undocx/internal/xmlstream"
)

// CommentEx is what the extended comments part says about one comment
// (w15:commentEx, [MS-DOCX] 2.5.1): which comment it replies to, and whether
// it is resolved. It names comments by the ID of a paragraph in them.
type CommentEx struct {
	// ParaID is the ID of the last paragraph of the comment (w14:paraId).
	ParaID string
	// Parent is the ID of the last paragraph of the comment this one is a
	// reply to, or empty.
	Parent string
	// Done reports that the comment is marked as resolved.
	Done bool
}

// ReadCommentsEx reads the extended comments part from x, which must be at
// its start. On an error it returns what was read before it.
func ReadCommentsEx(x *xmlstream.Reader) ([]CommentEx, error) {
	var out []CommentEx
	for {
		tok, err := x.Token()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		el, ok := tok.(xml.StartElement)
		if !ok || x.Depth() == 1 {
			continue
		}
		// The part is in a namespace of Word 2013. The local names are
		// enough to know its elements by.
		if x.Depth() == 2 && el.Name.Local == "commentEx" {
			if id := strings.TrimSpace(Attr(el, "paraId")); id != "" {
				out = append(out, CommentEx{ParaID: id, Parent: strings.TrimSpace(Attr(el, "paraIdParent")), Done: AttrOn(el, "done")})
			}
		}
		if err := x.Skip(); err != nil {
			return out, unexpectedEOF(err)
		}
	}
}

// The forms of date and time that the W3C date and time format allows, and
// that programs are seen to write.
var timeLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02T15:04:05.999999999",
	"2006-01-02T15:04Z07:00",
	"2006-01-02T15:04",
	"2006-01-02",
	"2006-01",
	"2006",
}

// ParseTime parses a date as documents write it, giving the zero time for
// anything it does not recognise. The time keeps the zone it was written
// with, and one without a zone is taken as UTC.
func ParseTime(s string) time.Time {
	s = strings.TrimSpace(s)
	for _, layout := range timeLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

// CommentRefs is where the text of a document refers to its comments
// (w:commentReference): the place Word anchors a comment, and without which
// Word neither shows a comment nor counts it.
type CommentRefs struct {
	// Live gives each comment that the text refers to outside the changes
	// that are gone the place of its first such reference, counted from 0
	// across the parts in the order they were read. Word removes a comment
	// whose reference is deleted when the deletion is accepted, and one whose
	// reference was inserted when the insertion is rejected.
	Live map[string]int
	// Any holds each comment the text refers to, deleted or not.
	Any map[string]bool
	n   int
	// gone is the elements whose content is not part of the text as it is
	// read: w:del and w:moveFrom with the changes accepted.
	gone map[string]bool
}

// NewCommentRefs returns an empty CommentRefs. gone names the elements of
// tracked changes whose content is not part of the text as it is read:
// "del" and "moveFrom" when changes are accepted, "ins" and "moveTo" when
// they are rejected, none when they are shown.
func NewCommentRefs(gone ...string) *CommentRefs {
	r := &CommentRefs{Live: map[string]int{}, Any: map[string]bool{}, gone: map[string]bool{}}
	for _, g := range gone {
		r.gone[g] = true
	}
	return r
}

// CommentRefAttrs reports the elements whose attributes CommentRefs.Read
// reads, for a quick reader (xmlstream.Options.Quick).
func CommentRefAttrs(n xml.Name) bool {
	return n.Space == NS && n.Local == "commentReference"
}

// Read adds the references of a part, read from x at its start; x may be
// quick, with CommentRefAttrs. On an error it keeps those read before it.
func (r *CommentRefs) Read(x *xmlstream.Reader) error {
	deleted := 0 // the depth of the deletion being read, or 0
	for {
		tok, err := x.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		switch el := tok.(type) {
		case xml.EndElement:
			if x.Depth() < deleted {
				deleted = 0
			}
		case xml.StartElement:
			if el.Name.Space != NS {
				continue
			}
			switch el.Name.Local {
			case "del", "moveFrom", "ins", "moveTo":
				if deleted == 0 && r.gone[el.Name.Local] {
					deleted = x.Depth()
				}
			case "commentReference":
				id := strings.TrimSpace(Attr(el, "id"))
				r.Any[id] = true
				if _, seen := r.Live[id]; !seen && deleted == 0 {
					r.Live[id] = r.n
				}
				r.n++
			}
		}
	}
}
