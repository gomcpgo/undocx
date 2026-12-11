package wml

import (
	"encoding/xml"
	"strings"

	"github.com/gomcpgo/undocx/internal/xmlstream"
)

// Namespaces of the markup around an embedded object.
const (
	NSOffice = "urn:schemas-microsoft-com:office:office"
	nsVML    = "urn:schemas-microsoft-com:vml"
	nsWP     = "http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing"
)

// Object is an object of another program embedded in the document, or
// linked to it (OLE): a worksheet, a drawing, an equation of an older
// equation editor.
type Object struct {
	// ProgID names the program and the kind of object, such as
	// "Excel.Sheet.12" or "Equation.3". It may be empty.
	ProgID string
	// Linked reports that the object is kept in another file, which the
	// document refers to.
	Linked bool
	// Title is what the shape that shows the object says it is, or empty.
	Title string
}

// OLEObject returns the object an o:OLEObject element states.
func OLEObject(el xml.StartElement) Object {
	return Object{ProgID: Attr(el, "ProgID"), Linked: strings.EqualFold(Attr(el, "Type"), "Link")}
}

// ReadObject reads the w:object element whose start tag has just been read,
// and returns the object it holds. ok is false when it holds none, as when
// it is an ActiveX control.
func ReadObject(x *xmlstream.Reader) (obj Object, ok bool, err error) {
	depth := x.Depth()
	for {
		tok, err := x.Token()
		if err != nil {
			return obj, ok, unexpectedEOF(err)
		}
		switch el := tok.(type) {
		case xml.EndElement:
			if x.Depth() < depth {
				return obj, ok, nil
			}
		case xml.StartElement:
			switch {
			case el.Name.Space == NSOffice && el.Name.Local == "OLEObject":
				title := obj.Title
				obj, ok = OLEObject(el), true
				obj.Title = title
			case el.Name.Space == NS && (el.Name.Local == "objectEmbed" || el.Name.Local == "objectLink"):
				obj.ProgID, obj.Linked, ok = Attr(el, "progId"), el.Name.Local == "objectLink", true
			case el.Name.Space == nsVML && obj.Title == "":
				obj.Title = Attr(el, "alt")
			case el.Name.Space == nsWP && el.Name.Local == "docPr" && obj.Title == "":
				obj.Title = Attr(el, "title")
				if obj.Title == "" {
					obj.Title = Attr(el, "descr")
				}
			}
		}
	}
}
