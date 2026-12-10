package body

import (
	"strings"

	"github.com/gomcpgo/undocx/internal/model"
	"github.com/gomcpgo/undocx/internal/wml"
)

// object adds an embedded or linked object to the paragraph, when the run
// that holds it is shown.
func (w *walker) object(p *para, obj wml.Object) {
	if !w.shown(p) || p.custom != nil {
		return
	}
	name, equation := objectName(obj.ProgID)
	data := &model.ObjectData{
		Name:     name,
		ProgID:   strings.ToValidUTF8(obj.ProgID, ""),
		Title:    strings.Join(strings.Fields(strings.ToValidUTF8(obj.Title, "")), " "),
		Equation: equation,
		Linked:   obj.Linked,
	}
	if len(data.ProgID) > maxProgID {
		data.ProgID = data.ProgID[:maxProgID]
	}
	if r := []rune(data.Title); len(r) > maxObjectTitle {
		data.Title = string(r[:maxObjectTitle]) + "…"
	}
	w.feed(" ")
	p.inlines = append(p.inlines, model.Inline{Kind: model.Object, Object: data, Commented: w.commented(), Change: w.change(p)})
}

const (
	maxProgID      = 128
	maxObjectTitle = 200
)

// objectKinds names the kinds of object found in Word documents, by their
// ProgID without the version at its end, in lower case.
var objectKinds = map[string]string{
	"excel.sheet":                   "Excel worksheet",
	"excel.sheetmacroenabled":       "Excel worksheet",
	"excel.sheetbinarymacroenabled": "Excel worksheet",
	"excel.chart":                   "Excel chart",
	"excel.template":                "Excel template",
	"word.document":                 "Word document",
	"word.documentmacroenabled":     "Word document",
	"word.template":                 "Word template",
	"word.picture":                  "Word picture",
	"powerpoint.show":               "PowerPoint presentation",
	"powerpoint.showmacroenabled":   "PowerPoint presentation",
	"powerpoint.slide":              "PowerPoint slide",
	"powerpoint.slidemacroenabled":  "PowerPoint slide",
	"visio.drawing":                 "Visio drawing",
	"msproject.project":             "Project plan",
	"acroexch.document":             "PDF document",
	"acrobat.document":              "PDF document",
	"acroexch.document.dc":          "PDF document",
	"package":                       "file",
	"pbrush":                        "Paint picture",
	"paint.picture":                 "Paint picture",
	"msgraph.chart":                 "chart",
	"opendocument.calcdocument":     "spreadsheet",
	"opendocument.writerdocument":   "text document",
	"opendocument.impressdocument":  "presentation",
	"opendocument.drawdocument":     "drawing",
	"opendocument.chartdocument":    "chart",
	"wordpad.document":              "WordPad document",
	"packager.shell":                "file",
}

// objectName returns what an object is, in words, from its ProgID, and
// whether it is an equation. A ProgID that is not known is its own name,
// cut to the characters a ProgID is made of.
func objectName(progID string) (string, bool) {
	id := strings.ToLower(strings.TrimSpace(progID))
	switch {
	case strings.HasPrefix(id, "equation.dsmt"), strings.HasPrefix(id, "mathtype"):
		return "equation (MathType)", true
	case id == "equation" || strings.HasPrefix(id, "equation."):
		return "equation (Equation Editor)", true
	case strings.HasPrefix(id, "opendocument.mathdocument"):
		return "equation (LibreOffice Math)", true
	}
	// The version at the end: Excel.Sheet.12, Visio.Drawing.11.
	base := id
	for {
		i := strings.LastIndexByte(base, '.')
		if i < 0 || strings.Trim(base[i+1:], "0123456789") != "" {
			break
		}
		base = base[:i]
	}
	if name, ok := objectKinds[base]; ok {
		return name, false
	}
	name := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_':
			return r
		}
		return -1
	}, progID)
	if len(name) > 64 {
		name = name[:64]
	}
	if name == "" {
		return "object", false
	}
	return "object (" + name + ")", false
}
