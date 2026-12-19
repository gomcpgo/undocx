package body

import (
	"encoding/xml"
	"errors"
	"io"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gomcpgo/undocx/internal/diag"
	"github.com/gomcpgo/undocx/internal/model"
	"github.com/gomcpgo/undocx/internal/wml"
	"github.com/gomcpgo/undocx/internal/xmlstream"
)

const (
	// WarnComments: the comments could not be read in full, or some were
	// left out because they reuse an ID, are missing or refer to hidden text.
	WarnComments = "comments"

	// maxRanges is how many comments may be open over the same text. Word
	// shows no more than a few, and each costs a look at every other.
	maxRanges = 64
	// maxOn is how many characters of the text a comment is about are kept
	// with the comment.
	maxOn = 500
)

// openRange is a comment whose text is being read.
type openRange struct {
	id   string
	text strings.Builder
	n    int // characters kept
	cut  bool
	// top is the comment its thread began with, and mixed says that the
	// text of a comment of another thread overlaps this one's without being
	// the same text.
	top   *comment
	mixed bool
	// start is where the text began, counted in characters that are not
	// white space. shorter says that a comment of another thread that began
	// at the same place has ended, at shortEnd: if this one ends later, the
	// two are not about the same text.
	start, shortEnd int
	shorter         bool
}

// CommentsPart is the comments part of a document, opened for reading.
type CommentsPart struct {
	X *xmlstream.Reader
	// Links maps the relationship ID of an external hyperlink of the part
	// to its address.
	Links map[string]string
	// Charts maps the relationship ID of a chart of the part to the chart's
	// part.
	Charts map[string]string
	// Threads is what the extended comments part says: which comments are
	// replies to which, and which are resolved. It is empty for a document
	// that has no such part.
	Threads []wml.CommentEx
	// Refs is where the text refers to each comment, or nil when that is
	// not known. When it is known, a comment that the text does not refer
	// to outside deleted text marks no text, and replies are in the order
	// of their references.
	Refs *wml.CommentRefs
	// Close releases the part. It may be nil.
	Close func()
}

// comment is one comment of the comments part.
type comment struct {
	id   string
	data model.CommentData
	// paraIDs is the IDs of its paragraphs, which the extended comments part
	// names it by.
	paraIDs []string
	done    bool
	parent  *comment
	// top is the comment its thread began with, which is itself for a
	// comment that is not a reply.
	top     *comment
	walking bool
	replies []*comment
	// shown says that the thread this comment began was handed on.
	shown bool
	// on is the text the comment is about, once that text has ended, and
	// mixed says that the text of another comment overlaps it.
	on    string
	mixed bool
}

// commentState is what the reader keeps about the comments of a document.
// The reader of the main part and the readers of its notes share one.
//
// The comments part is read whole the first time the text has a comment, so
// a document without comments pays nothing. A comment is handed on once,
// with its replies, where the text first refers to any of them.
type commentState struct {
	loaded bool
	byID   map[string]*comment
	// refs is where the text refers to each comment, or nil.
	refs *wml.CommentRefs

	missing int // references to comments the document does not have
	hidden  int // references in text that is not shown
}

// rangeStart handles w:commentRangeStart: from here on the text is text the
// comment is about.
func (w *walker) rangeStart(el xml.StartElement) error {
	cs := w.comments
	if cs == nil {
		return nil
	}
	// Whether there is such a comment is known only from the part. Without
	// the check, a mark with no comment behind it would highlight the rest
	// of the document.
	if err := w.loadComments(); err != nil {
		return err
	}
	id := strings.TrimSpace(wml.Attr(el, "id"))
	c := cs.byID[id]
	if c == nil || c.top.shown || len(w.ranges) >= maxRanges || w.open(id) >= 0 || !cs.live(id) {
		// Word shows no comment that the text does not refer to, and
		// removes one whose reference is deleted. Its text is not marked.
		return nil
	}
	r := &openRange{id: id, top: c.top, start: w.pos}
	for _, other := range w.ranges {
		// A reply has the text of its comment, which is no overlap. Neither
		// are two comments on the very same text: whether they are shows
		// when they end.
		if other.top != r.top && other.start != r.start {
			other.mixed, r.mixed = true, true
		}
	}
	w.ranges = append(w.ranges, r)
	return nil
}

// live reports whether the text refers to a comment outside deleted text,
// or whether that is not known.
func (cs *commentState) live(id string) bool {
	if cs.refs == nil {
		return true
	}
	_, ok := cs.refs.Live[id]
	return ok
}

// open returns where in w.ranges the comment with the given ID is, or -1.
func (w *walker) open(id string) int {
	return slices.IndexFunc(w.ranges, func(r *openRange) bool { return r.id == id })
}

// rangeEnd ends the text a comment is about: at w:commentRangeEnd, or at the
// reference to the comment when the range was never ended.
func (w *walker) rangeEnd(id string) {
	i := w.open(id)
	if i < 0 {
		return
	}
	r := w.ranges[i]
	w.ranges = slices.Delete(w.ranges, i, i+1)
	if r.shorter && r.shortEnd != w.pos {
		r.mixed = true
	}
	for _, other := range w.ranges {
		if other.top == r.top || other.start != r.start {
			continue
		}
		// The two began together. If the other goes on, or a third ended
		// elsewhere, the other is about more than this one. This one is
		// still the whole of the highlight before it.
		if other.shorter && other.shortEnd != w.pos {
			other.mixed = true
		}
		other.shorter, other.shortEnd = true, w.pos
	}
	if c := w.comments.byID[id]; c != nil {
		c.on, c.mixed = strings.Join(strings.Fields(r.text.String()), " "), r.mixed
		if r.cut {
			c.on += "…"
		}
	}
}

// feed adds text of the document to what the open comments are about.
func (w *walker) feed(s string) {
	if len(w.ranges) == 0 {
		return
	}
	for _, c := range s {
		if !unicode.IsSpace(c) {
			w.pos++
		}
	}
	for _, r := range w.ranges {
		if r.cut {
			continue
		}
		if k := utf8.RuneCountInString(s); r.n+k <= maxOn {
			r.text.WriteString(s)
			r.n += k
			continue
		}
		for _, c := range s {
			if r.n == maxOn {
				break
			}
			r.text.WriteRune(c)
			r.n++
		}
		r.cut = true
	}
}

// commented reports whether text at this point is text a comment is about.
func (w *walker) commented() bool {
	return len(w.ranges) > 0
}

// commentRef handles w:commentReference: the place where a comment is
// anchored, which in Word follows the text it is about. The comment is put
// there, with its replies. Each reply has a reference of its own at the same
// place, which adds nothing.
func (w *walker) commentRef(p *para, el xml.StartElement) error {
	cs := w.comments
	if cs == nil {
		return nil
	}
	id := strings.TrimSpace(wml.Attr(el, "id"))
	w.rangeEnd(id)
	if p.isGone() || !w.visible() {
		// Deleted with the text it was about, or in a part that is left
		// out. Word removes such a comment when the deletion is accepted.
		// Whether the run of the reference is hidden text says nothing:
		// older versions of Word hide the reference mark of every comment.
		cs.hidden++
		return nil
	}
	if err := w.loadComments(); err != nil {
		return err
	}
	c := cs.byID[id]
	if c == nil {
		cs.missing++
		return nil
	}
	top := c.top
	if top.shown {
		return nil
	}
	top.shown = true
	data := top.data
	data.Resolved = top.done
	// Word gives a reply the range of its comment. Should the comment
	// itself have none, the range of the reply that was met stands in.
	if data.On, data.Overlaps = top.on, top.mixed; data.On == "" {
		data.On, data.Overlaps = c.on, c.mixed
	}
	if len(top.replies) > 0 {
		data.Replies = make([]model.CommentData, len(top.replies))
		for i, r := range top.replies {
			data.Replies[i] = r.data
			r.data.Blocks = nil
		}
	}
	// The comment is handed on once, so its content need not be kept.
	top.data.Blocks, top.replies = nil, nil
	p.inlines = append(p.inlines, model.Inline{Kind: model.Comment, Comment: &data})
	return nil
}

// loadComments reads the comments part, the first time it is needed.
func (w *walker) loadComments() error {
	cs := w.comments
	if cs.loaded {
		return nil
	}
	cs.loaded = true
	cs.byID = map[string]*comment{}
	if w.cfg.OpenComments == nil {
		return nil
	}
	part, err := w.cfg.OpenComments()
	if err != nil || part == nil {
		return err
	}
	if part.Close != nil {
		defer part.Close()
	}
	cfg := w.cfg
	// A comment has no notes and no comments of its own.
	cfg.Links, cfg.Charts, cfg.OpenNotes, cfg.OpenComments = part.Links, part.Charts, nil, nil
	child := newWalker(part.X, cfg)
	// A heading in a comment is not a section of the document.
	child.box = 1
	list, err := child.readComments(cs.byID)
	w.merge(child)
	cs.refs = part.Refs
	thread(list, part.Threads, cs)
	if err != nil {
		if !errors.Is(err, diag.ErrDamaged) {
			return err
		}
		w.cfg.Log.Add(WarnComments, "the comments are damaged, and those after the damage were not read: %v", err)
	}
	return nil
}

// ReportDuplicateComment gives the same warning when counting and reading
// comments, so the log keeps it once per ID.
func ReportDuplicateComment(log *diag.Log, id string) {
	log.Add(WarnComments, "several comments share ID %.64q, only the first was kept", id)
}

// readComments reads a comments part: each comment by its ID, and all of
// them in the order of the part. On an error it returns the comments read
// before it.
func (w *walker) readComments(byID map[string]*comment) ([]*comment, error) {
	var list []*comment
	var cur *comment
	var ids []string
	w.paraIDs = &ids
	err := w.stories("comment", func(el xml.StartElement) bool {
		id := strings.TrimSpace(wml.Attr(el, "id"))
		if id == "" {
			return false
		}
		if _, twice := byID[id]; twice {
			ReportDuplicateComment(w.cfg.Log, id)
			return false
		}
		cur = &comment{id: id, data: model.CommentData{
			Author:   strings.TrimSpace(wml.Attr(el, "author")),
			Initials: strings.TrimSpace(wml.Attr(el, "initials")),
			Date:     wml.ParseTime(wml.Attr(el, "date")),
		}}
		ids = nil
		byID[id] = cur
		list = append(list, cur)
		return true
	}, func(blocks []model.Block) {
		cur.data.Blocks, cur.paraIDs = blocks, ids
		ids = nil
	})
	return list, err
}

// stories reads a part whose root holds an element for each note or each
// comment, with block content in it. It calls take with each child of the
// root that has the given name, and when take returns true it reads the
// content and calls done with its blocks. On an error it has called done
// with what was read of the element the error is in.
func (w *walker) stories(name string, take func(xml.StartElement) bool, done func([]model.Block)) error {
	var blocks []model.Block
	w.out = func(b model.Block) bool {
		blocks = append(blocks, b)
		return true
	}
	for {
		tok, err := w.x.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		el, ok := tok.(xml.StartElement)
		if !ok || w.x.Depth() == 1 {
			continue
		}
		// What is read here is a child of the root: a note or a comment,
		// with all that is in it, or something to pass over.
		if el.Name.Space != wml.NS || el.Name.Local != name || !take(el) {
			if err := w.x.Skip(); err != nil {
				return err
			}
			continue
		}
		blocks = nil
		err = w.readBlocks(w.x.Depth())
		w.flushCarry()
		// A field left open in one does not reach into the next, and
		// neither does the text a comment is about.
		w.fields, w.overflow, w.ranges = nil, 0, nil
		done(blocks)
		if err != nil {
			return err
		}
	}
}

// thread works out which comments are replies to which, from what the
// extended comments part says, and which are resolved.
//
// That part names a comment by the ID of its last paragraph. Any paragraph of
// the comment is taken here, so that a part written slightly differently
// still threads. A reply to a reply belongs to the comment the thread began
// with, which is how Word shows it; replies that name each other in a circle
// are cut where the circle closes.
//
// When where the text refers to each comment is known, replies are in the
// order of their references, as Word lists and prints them, and a reply the
// text does not refer to outside deleted text is left out, as Word leaves
// out any such comment. Otherwise replies are in the order of the part.
func thread(list []*comment, ex []wml.CommentEx, cs *commentState) {
	if len(ex) > 0 {
		byPara := map[string]*comment{}
		for _, c := range list {
			for _, id := range c.paraIDs {
				id = strings.ToUpper(id)
				if _, twice := byPara[id]; !twice {
					byPara[id] = c
				}
			}
		}
		for _, e := range ex {
			c := byPara[strings.ToUpper(e.ParaID)]
			if c == nil {
				continue
			}
			c.done = c.done || e.Done
			if p := byPara[strings.ToUpper(e.Parent)]; e.Parent != "" && p != nil && p != c && c.parent == nil {
				c.parent = p
			}
		}
	}
	var path []*comment
	for _, c := range list {
		// Walk up to a comment whose thread is known, or that is no reply,
		// or that this walk has passed already.
		path = path[:0]
		x := c
		for x.top == nil && x.parent != nil && !x.walking {
			x.walking = true
			path = append(path, x)
			x = x.parent
		}
		top := x.top
		if top == nil {
			top = x
			x.top = x
		}
		for _, y := range path {
			y.top, y.walking = top, false
		}
	}
	for _, c := range list {
		c.paraIDs = nil
		if c.top != c && cs.live(c.id) {
			c.top.replies = append(c.top.replies, c)
		}
	}
	if cs.refs == nil {
		return
	}
	for _, c := range list {
		if len(c.replies) > 1 {
			slices.SortStableFunc(c.replies, func(a, b *comment) int {
				return cs.refs.Live[a.id] - cs.refs.Live[b.id]
			})
		}
	}
}

// reportComments turns what was counted about comments into warnings.
func (w *walker) reportComments() {
	cs := w.comments
	if cs == nil {
		return
	}
	if cs.missing > 0 {
		w.cfg.Log.Add(WarnComments, "%d references are to comments that the document does not have, and were left out", cs.missing)
	}
	if cs.hidden > 0 {
		w.cfg.Log.Add(WarnComments, "%d comments are attached to text that is deleted, or that is in a part left out, and were left out with it", cs.hidden)
	}
}
