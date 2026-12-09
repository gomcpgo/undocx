package xmlstream

import (
	"bytes"
	"encoding/xml"
	"io"

	"github.com/gomcpgo/undocx/internal/diag"
)

// quick finds the tags of XML by looking for angle brackets, for a Reader
// whose Options.Quick is set. It does not decode text, and it parses the
// attributes of a tag only when they are needed: for the namespaces the tag
// declares, for markup compatibility, and when the caller asks for them. The
// names and attributes it gives are those encoding/xml would give, so that a
// quick Reader returns the same tags as a full one; that is tested by
// comparing the two. It checks less of the XML than encoding/xml does: a
// mistake in text, or in the attributes of a tag it does not parse, is not
// noticed.
type quick struct {
	r     io.Reader
	buf   []byte
	i, n  int
	err   error // the error of the last read, seen once the buffer is used up
	max   int
	tag   []byte // the last tag read, between its angle brackets
	names map[string]string
	open  []opened // the elements open, innermost last
	empty bool     // the last start tag was an empty element's: its end is due
}

type opened struct {
	raw  string // the name as written, prefix included
	name xml.Name
}

func newQuick(r io.Reader, max int) *quick {
	return &quick{r: r, buf: make([]byte, 64<<10), max: max, names: map[string]string{}}
}

// more reports whether there are bytes to read, reading when the buffer is
// used up.
func (q *quick) more() bool {
	for tries := 0; q.i >= q.n; tries++ {
		if q.err != nil {
			return false
		}
		if tries == 100 {
			q.err = io.ErrNoProgress
			return false
		}
		q.n, q.err = q.r.Read(q.buf)
		q.i = 0
	}
	return true
}

// stopped returns the error for input that ended or failed to be read.
func (q *quick) stopped(inTag bool) error {
	if q.err == io.EOF {
		if inTag {
			return diag.Damaged("XML ends inside a tag")
		}
		return io.EOF
	}
	return q.err
}

func (q *quick) byte() (byte, error) {
	if !q.more() {
		return 0, q.stopped(true)
	}
	b := q.buf[q.i]
	q.i++
	return b, nil
}

// next reads up to the next start or end tag, leaving its content in q.tag,
// and returns '<' for a start tag and '/' for an end tag. Text, comments,
// CDATA sections, processing instructions and directives are passed over.
func (q *quick) next() (byte, error) {
	for {
		for {
			if !q.more() {
				return 0, q.stopped(false)
			}
			if k := bytes.IndexByte(q.buf[q.i:q.n], '<'); k >= 0 {
				q.i += k + 1
				break
			}
			q.i = q.n
		}
		b, err := q.byte()
		if err != nil {
			return 0, err
		}
		switch b {
		case '/':
			if err := q.read(0); err != nil {
				return 0, err
			}
			for len(q.tag) > 0 && space(q.tag[len(q.tag)-1]) {
				q.tag = q.tag[:len(q.tag)-1]
			}
			return '/', nil
		case '?':
			err = q.instruction()
		case '!':
			err = q.bang()
		default:
			q.i-- // b is the first byte of the name, still in the buffer
			return '<', q.read('"')
		}
		if err != nil {
			return 0, err
		}
	}
}

// read reads a tag up to its closing '>' into q.tag. With quotes set, a '>'
// inside a quoted attribute value does not close it.
func (q *quick) read(quotes byte) error {
	q.tag = q.tag[:0]
	var quote byte
	for {
		if !q.more() {
			return q.stopped(true)
		}
		chunk := q.buf[q.i:q.n]
		for k, b := range chunk {
			switch {
			case quote != 0:
				if b == quote {
					quote = 0
				}
			case b == '>':
				q.tag = append(q.tag, chunk[:k]...)
				q.i += k + 1
				return q.limit()
			case quotes != 0 && (b == '"' || b == '\''):
				quote = b
			}
		}
		q.tag = append(q.tag, chunk...)
		q.i = q.n
		if err := q.limit(); err != nil {
			return err
		}
	}
}

func (q *quick) limit() error {
	if len(q.tag) > q.max {
		return &diag.LimitError{What: "size of one XML token", Limit: int64(q.max)}
	}
	return nil
}

// instruction passes over a processing instruction. The XML declaration may
// name an encoding, which then applies to the rest of the input, as it does
// for encoding/xml.
func (q *quick) instruction() error {
	q.tag = q.tag[:0]
	for !bytes.HasSuffix(q.tag, []byte("?>")) {
		b, err := q.byte()
		if err != nil {
			return err
		}
		q.tag = append(q.tag, b)
		if err := q.limit(); err != nil {
			return err
		}
	}
	target := q.tag[:len(q.tag)-2]
	target = target[:nameEnd(target)]
	if string(target) != "xml" {
		return nil
	}
	label := ""
	d := xml.NewDecoder(bytes.NewReader(append([]byte("<?"), q.tag...)))
	d.CharsetReader = func(l string, in io.Reader) (io.Reader, error) {
		label = l
		return in, nil
	}
	if _, err := d.RawToken(); err != nil {
		return diag.Damaged("%v", err)
	}
	if label == "" {
		return nil
	}
	rest := io.MultiReader(bytes.NewReader(bytes.Clone(q.buf[q.i:q.n])), q.r)
	r, err := charsetReader(label, rest)
	if err != nil {
		return diag.Damaged("opening charset %q: %v", label, err)
	}
	q.r, q.i, q.n, q.err = r, 0, 0, nil
	return nil
}

// bang passes over what starts with "<!": a comment, a CDATA section or a
// directive, as encoding/xml reads them.
func (q *quick) bang() error {
	b, err := q.byte()
	if err != nil {
		return err
	}
	switch b {
	case '-':
		if b, err = q.byte(); err != nil {
			return err
		}
		if b != '-' {
			return diag.Damaged("invalid sequence <!- not part of <!--")
		}
		return q.past("-->")
	case '[':
		for i := 0; i < len("CDATA["); i++ {
			if b, err = q.byte(); err != nil {
				return err
			}
			if b != "CDATA["[i] {
				return diag.Damaged("invalid <![ sequence")
			}
		}
		return q.past("]]>")
	}
	// A directive. Quoted angle brackets do not count for nesting, and a
	// comment inside it is passed over.
	var quote byte
	depth := 0
	for {
		if b, err = q.byte(); err != nil {
			return err
		}
		if quote == 0 && b == '>' && depth == 0 {
			return nil
		}
		for again := true; again; {
			again = false
			switch {
			case b == quote:
				quote = 0
			case quote != 0:
			case b == '\'' || b == '"':
				quote = b
			case b == '>':
				depth--
			case b == '<':
				comment := true
				for i := 0; i < len("!--"); i++ {
					if b, err = q.byte(); err != nil {
						return err
					}
					if b != "!--"[i] {
						depth++
						comment, again = false, true
						break
					}
				}
				if comment {
					if err := q.past("-->"); err != nil {
						return err
					}
				}
			}
		}
	}
}

// past reads up to the end of end, which is three bytes long.
func (q *quick) past(end string) error {
	var b0, b1 byte
	for {
		b, err := q.byte()
		if err != nil {
			return err
		}
		if b0 == end[0] && b1 == end[1] && b == end[2] {
			return nil
		}
		b0, b1 = b1, b
	}
}

// attrs parses the attributes of the last start tag with encoding/xml,
// leaving the names as they are written.
func (q *quick) attrs() ([]xml.Attr, error) {
	b := make([]byte, 0, len(q.tag)+2)
	b = append(append(append(b, '<'), q.tag...), '>')
	tok, err := xml.NewDecoder(bytes.NewReader(b)).RawToken()
	if err != nil {
		return nil, diag.Damaged("%v", err)
	}
	start, ok := tok.(xml.StartElement)
	if !ok {
		return nil, diag.Damaged("a start tag that is not one")
	}
	return start.Attr, nil
}

func (q *quick) intern(b []byte) string {
	if s, ok := q.names[string(b)]; ok {
		return s
	}
	s := string(b)
	if len(q.names) < 1<<12 {
		q.names[s] = s
	}
	return s
}

func (q *quick) close() xml.EndElement {
	n := len(q.open)
	e := q.open[n-1]
	q.open = q.open[:n-1]
	return xml.EndElement{Name: e.name}
}

// quickToken returns the next start or end tag, with its names resolved as
// encoding/xml resolves them. The namespaces a start tag declares are added
// to the scope here, before its name is resolved.
func (r *Reader) quickToken() (xml.Token, error) {
	q := r.quick
	if q.empty {
		q.empty = false
		return q.close(), nil
	}
	kind, err := q.next()
	if err != nil {
		return nil, err
	}
	if kind == '/' {
		n := len(q.open)
		if n == 0 {
			return nil, diag.Damaged("unexpected end element </%s>", q.tag)
		}
		if q.open[n-1].raw != string(q.tag) {
			return nil, diag.Damaged("element <%s> closed by </%s>", q.open[n-1].raw, q.tag)
		}
		return q.close(), nil
	}

	tag := q.tag
	empty := len(tag) > 0 && tag[len(tag)-1] == '/'
	if empty {
		tag = tag[:len(tag)-1]
	}
	end := nameEnd(tag)
	if end == 0 {
		return nil, diag.Damaged("a start tag with no name")
	}
	raw := q.intern(tag[:end])
	var name xml.Name
	switch prefix, local, ok := cut(raw); {
	case !ok:
		return nil, diag.Damaged("invalid element name %q", raw)
	default:
		name = xml.Name{Space: prefix, Local: local}
	}

	var attrs []xml.Attr
	parsed := false
	if bytes.Contains(tag[end:], []byte("xmlns")) {
		if attrs, err = q.attrs(); err != nil {
			return nil, err
		}
		parsed = true
		for _, a := range attrs {
			switch {
			case a.Name.Space == "xmlns":
				r.scope = append(r.scope, binding{r.depth + 1, a.Name.Local, a.Value})
			case a.Name.Space == "" && a.Name.Local == "xmlns":
				r.scope = append(r.scope, binding{r.depth + 1, "", a.Value})
			}
		}
	}
	r.translate(&name, true)
	if !parsed && end < len(tag) {
		ns, _ := Transitional(name.Space)
		if name.Space == NSMarkupCompatibility || r.opt.Quick(xml.Name{Space: ns, Local: name.Local}) {
			if attrs, err = q.attrs(); err != nil {
				return nil, err
			}
			parsed = true
		}
	}
	if parsed {
		for i := range attrs {
			r.translate(&attrs[i].Name, false)
		}
	}
	q.open = append(q.open, opened{raw, name})
	q.empty = empty
	return xml.StartElement{Name: name, Attr: attrs}, nil
}

func space(b byte) bool { return b == ' ' || b == '\t' || b == '\r' || b == '\n' }

// nameEnd returns where the name at the start of a tag ends.
func nameEnd(tag []byte) int {
	for k, b := range tag {
		if space(b) {
			return k
		}
	}
	return len(tag)
}

// cut splits a name at its colon as encoding/xml does: a name with more than
// one colon is not allowed, and one with nothing on a side of its colon has
// no prefix.
func cut(s string) (prefix, local string, ok bool) {
	i := -1
	for k := 0; k < len(s); k++ {
		if s[k] == ':' {
			if i >= 0 {
				return "", "", false
			}
			i = k
		}
	}
	if i <= 0 || i == len(s)-1 {
		return "", s, true
	}
	return s[:i], s[i+1:], true
}

const xmlURL = "http://www.w3.org/XML/1998/namespace"

// translate replaces the prefix of a name by its namespace, by the rules of
// encoding/xml's Decoder.
func (r *Reader) translate(n *xml.Name, element bool) {
	switch {
	case n.Space == "xmlns":
		return
	case n.Space == "" && !element:
		return
	case n.Space == "xml":
		n.Space = xmlURL
	case n.Space == "" && n.Local == "xmlns":
		return
	}
	for i := len(r.scope) - 1; i >= 0; i-- {
		if r.scope[i].prefix == n.Space {
			n.Space = r.scope[i].uri
			return
		}
	}
}
