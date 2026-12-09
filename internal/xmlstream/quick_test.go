package xmlstream

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/gomcpgo/undocx/internal/diag"
)

// tags reads everything and lists each start and end tag with its depth and
// attributes, leaving text out, then the error that ended the read, if any.
func tags(r *Reader, skipEvery int) ([]string, error) {
	var out []string
	for i := 0; ; {
		tok, err := r.Token()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			i++
			out = append(out, fmt.Sprintf("%d <%s %s %q>", r.Depth(), t.Name.Space, t.Name.Local, t.Attr))
			if skipEvery > 0 && i%skipEvery == 0 {
				if err := r.Skip(); err != nil {
					return out, err
				}
				out = append(out, "skipped")
			}
		case xml.EndElement:
			out = append(out, fmt.Sprintf("%d </%s %s>", r.Depth(), t.Name.Space, t.Name.Local))
		}
	}
}

func all(xml.Name) bool { return true }

// same checks that a quick Reader returns what a full one does, wherever the
// full one reads the input without an error.
func same(t *testing.T, input []byte, understood func(string) bool, skipEvery int) {
	t.Helper()
	ctx := context.Background()
	quick, qerr := tags(New(ctx, bytes.NewReader(input), Options{Understood: understood, Quick: all}), skipEvery)
	full, ferr := tags(New(ctx, bytes.NewReader(input), Options{Understood: understood}), skipEvery)
	if ferr != nil {
		return
	}
	if qerr != nil {
		t.Fatalf("%q: quick: %v\nfull reads it: %q", input, qerr, full)
	}
	if strings.Join(quick, "\n") != strings.Join(full, "\n") {
		t.Fatalf("%q:\nquick %q\nfull  %q", input, quick, full)
	}
}

func understoodWPS(ns string) bool { return ns == nsWPS }

var quickInputs = []string{
	`<a><b x="1">text</b></a>`,
	`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n" + `<a/>`,
	`<!-- a > b --><a><!-- <b> --><c/></a>`,
	`<a><![CDATA[ <b> ]] > ]]><c/></a>`,
	`<a><?pi with > inside?><c/></a>`,
	`<!DOCTYPE a [ <!ELEMENT a ANY> <!ATTLIST a x CDATA "q>r"> <!-- > --> ]><a/>`,
	`<a x='>' y=">'"><b z="&lt;&amp;&#65;"/></a>`,
	`<a  x = "1"	y="2"  ><b /></a  >`,
	"<a\r\nx=\"1\r\n2\"\r\n/>",
	`<w:a xmlns:w="` + nsW + `"><w:b w:val="1"/><x:c xmlns:x="urn:x" x:y="2" w:z="3"/><w:d xmlns:w="urn:other"/></w:a>`,
	`<a xmlns="urn:d"><b/><c xmlns=""><d/></c><e/></a>`,
	`<a xml:space="preserve" u:k="1"><u:b/></a>`,
	`<a xmlns:p=""><p:b/></a>`,
	`<w:a xmlns:w="http://purl.oclc.org/ooxml/wordprocessingml/main"><w:b w:val="1"/></w:a>`,
	`<w:r xmlns:w="` + nsW + `" xmlns:mc="` + NSMarkupCompatibility + `" xmlns:wps="` + nsWPS + `"><mc:AlternateContent><mc:Choice Requires="wps"><w:a/></mc:Choice><mc:Fallback><w:b/></mc:Fallback></mc:AlternateContent><w:c/></w:r>`,
	`<w:r xmlns:w="` + nsW + `" xmlns:mc="` + NSMarkupCompatibility + `"><mc:AlternateContent><mc:Choice Requires="x" xmlns:x="urn:x"><w:a/></mc:Choice><mc:Fallback><w:b><w:c/></w:b></mc:Fallback></mc:AlternateContent></w:r>`,
	`<a:b:c/>`,
	`<:a/>`,
	`<a:/>`,
	`<a><b></a></b>`,
	`<a>&bogus;</a>`,
	`<a x="&bogus;"/>`,
	`<?xml version="1.0" encoding="ISO-8859-1"?><a x="` + "\xe9" + `"/>`,
	`<?xml version="1.0" encoding="EBCDIC"?><a/>`,
	`<a/><b/>`,
	`<a>`,
}

func TestQuickSameAsFull(t *testing.T) {
	for _, in := range quickInputs {
		for _, skip := range []int{0, 2, 3} {
			same(t, []byte(in), understoodWPS, skip)
			same(t, []byte(in), nil, skip)
		}
	}
	// UTF-16, both orders.
	utf := utf16.Encode([]rune(`<a x="é"><b/></a>`))
	le, be := []byte{0xFF, 0xFE}, []byte{0xFE, 0xFF}
	for _, u := range utf {
		le = append(le, byte(u), byte(u>>8))
		be = append(be, byte(u>>8), byte(u))
	}
	same(t, le, nil, 0)
	same(t, be, nil, 0)
}

// The full reader reads some of these inputs; the quick one must, too.
func TestQuickReads(t *testing.T) {
	for _, in := range quickInputs[:16] {
		if _, err := tags(New(context.Background(), strings.NewReader(in), Options{Quick: all}), 0); err != nil {
			t.Errorf("%q: %v", in, err)
		}
	}
}

func TestQuickAttributesOnRequest(t *testing.T) {
	in := `<w:a xmlns:w="` + nsW + `"><w:b w:val="1"/><w:c w:val="2"/><w:d/></w:a>`
	got, err := tags(New(context.Background(), strings.NewReader(in), Options{Quick: func(n xml.Name) bool {
		return n.Space == nsW && n.Local == "c"
	}}), 0)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		fmt.Sprintf("1 <%s a %q>", nsW, []xml.Attr{{Name: xml.Name{Space: "xmlns", Local: "w"}, Value: nsW}}),
		fmt.Sprintf("2 <%s b []>", nsW),
		fmt.Sprintf("1 </%s b>", nsW),
		fmt.Sprintf("2 <%s c %q>", nsW, []xml.Attr{{Name: xml.Name{Space: nsW, Local: "val"}, Value: "2"}}),
		fmt.Sprintf("1 </%s c>", nsW),
		fmt.Sprintf("2 <%s d []>", nsW),
		fmt.Sprintf("1 </%s d>", nsW),
		fmt.Sprintf("0 </%s a>", nsW),
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestQuickErrors(t *testing.T) {
	for _, c := range []struct {
		in    string
		limit bool
	}{
		{`<a><b>`, false},
		{`<a></b>`, false},
		{`</a>`, false},
		{`<a x="1`, false},
		{`<a><!-- x`, false},
		{`<a x="` + strings.Repeat("y", 100) + `"/>`, true},
		{`<a>` + strings.Repeat("<b>", 20), true},
	} {
		_, err := tags(New(context.Background(), strings.NewReader(c.in), Options{Quick: all, MaxTokenBytes: 64, MaxDepth: 10}), 0)
		var lim *diag.LimitError
		switch {
		case c.limit && !errors.As(err, &lim):
			t.Errorf("%q: got %v, want a limit", c.in, err)
		case !c.limit && !errors.Is(err, diag.ErrDamaged):
			t.Errorf("%q: got %v, want damage", c.in, err)
		}
	}
}

func FuzzQuick(f *testing.F) {
	for _, in := range quickInputs {
		f.Add([]byte(in), 0)
	}
	f.Add([]byte("\xff\xfe<\x00a\x00/\x00>\x00"), 0)
	f.Fuzz(func(t *testing.T, data []byte, skip int) {
		same(t, data, understoodWPS, skip%5)
	})
}

func BenchmarkQuick(b *testing.B) {
	var sb strings.Builder
	sb.WriteString(`<w:document xmlns:w="` + nsW + `"><w:body>`)
	for range 2000 {
		sb.WriteString(`<w:p w:rsidR="00A1B2C3" w:rsidRDefault="00D4E5F6"><w:pPr><w:pStyle w:val="Body"/><w:spacing w:after="120"/></w:pPr><w:r><w:rPr><w:b/><w:sz w:val="24"/></w:rPr><w:t xml:space="preserve">Some text of a paragraph, long enough to be typical. </w:t></w:r></w:p>`)
	}
	sb.WriteString(`</w:body></w:document>`)
	data := []byte(sb.String())
	for _, mode := range []struct {
		name string
		opt  Options
	}{{"full", Options{}}, {"quick", Options{Quick: func(xml.Name) bool { return false }}}} {
		b.Run(mode.name, func(b *testing.B) {
			b.SetBytes(int64(len(data)))
			for b.Loop() {
				r := New(context.Background(), bytes.NewReader(data), mode.opt)
				for {
					if _, err := r.Token(); err != nil {
						break
					}
				}
			}
		})
	}
}
