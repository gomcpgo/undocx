package wml

import (
	"encoding/xml"
	"strconv"
	"strings"

	"github.com/gomcpgo/undocx/internal/xmlstream"
)

// MaxSpan is the most grid columns one cell may span, and the most a row
// may leave empty before or after its cells. Word allows 63 columns in a
// table; a larger value in a file is capped, so that a cell cannot claim a
// width that the output would then have to fill.
const MaxSpan = 63

// RowProps is what a w:trPr element states, of the properties the reader
// uses.
type RowProps struct {
	// Deleted reports that the row is a tracked deletion: with the change
	// accepted, it is gone. Inserted reports that it is a tracked
	// insertion: with the change rejected, it is gone. Rev says who made
	// the change.
	Deleted, Inserted bool
	Rev               Revision
	// Header reports that the row is repeated at the top of each page
	// (w:tblHeader), which is how an author marks a header row in Word.
	Header bool
	// Hidden reports that the row's end mark is hidden (w:hidden). A row
	// whose text is hidden too is not shown at all.
	Hidden bool
	// Before and After are the grid columns the row leaves empty before
	// its first cell and after its last (w:gridBefore, w:gridAfter).
	Before, After int
	// Old is the properties the row had before a tracked change of them
	// (w:trPrChange), or nil.
	Old *RowProps
}

// Original returns the properties as they were before any tracked change of
// them. Whether the row itself was inserted or deleted stays.
func (p RowProps) Original() RowProps {
	if p.Old == nil {
		return p
	}
	o := *p.Old
	o.Deleted, o.Inserted, o.Rev, o.Old = p.Deleted, p.Inserted, p.Rev, nil
	return o
}

// Merge says what part a cell plays in a merged group.
type Merge int8

const (
	// MergeNone: the cell is not merged.
	MergeNone Merge = iota
	// MergeRestart: the cell begins a merged group.
	MergeRestart
	// MergeContinue: the cell is part of the group begun before it.
	MergeContinue
)

// CellProps is what a w:tcPr element states, of the properties the reader
// uses.
type CellProps struct {
	// Span is the number of grid columns the cell covers (w:gridSpan), at
	// least 1.
	Span int
	// VMerge is the cell's part in a group merged down rows (w:vMerge).
	VMerge Merge
	// HMerge is its part in a group merged across columns the older way
	// (w:hMerge), which Word still reads.
	HMerge Merge
	// Deleted reports that the cell is a tracked deletion (w:cellDel), and
	// Inserted that it is a tracked insertion (w:cellIns). Rev says who
	// made the change.
	Deleted, Inserted bool
	Rev               Revision
	// Old is the properties the cell had before a tracked change of them
	// (w:tcPrChange, and the merge w:cellMerge records), or nil.
	Old *CellProps
}

// Original returns the properties as they were before any tracked change of
// them. Whether the cell itself was inserted or deleted stays.
func (p CellProps) Original() CellProps {
	if p.Old == nil {
		return p
	}
	o := *p.Old
	o.Deleted, o.Inserted, o.Rev, o.Old = p.Deleted, p.Inserted, p.Rev, nil
	return o
}

// TableProps is what a w:tblPr element states, of the properties the reader
// uses.
type TableProps struct {
	// Style is the ID of the table style (w:tblStyle).
	Style string
	// FirstRow reports that the table shows what its style does to the
	// first row (w:tblLook): Word's "header row" option.
	FirstRow bool
	// Old is the properties the table had before a tracked change of them
	// (w:tblPrChange), or nil.
	Old *TableProps
}

// Original returns the properties as they were before any tracked change of
// them.
func (p TableProps) Original() TableProps {
	if p.Old == nil {
		return p
	}
	return *p.Old
}

// lookFirstRow is the bit that stands for the first row in the older form
// of w:tblLook, which is a number in hexadecimal.
const lookFirstRow = 0x0020

// ReadTableProps reads a w:tblPr element whose start tag has just been read.
func ReadTableProps(x *xmlstream.Reader) (TableProps, error) {
	var p TableProps
	// Only the children: the earlier properties that a tracked change keeps
	// (w:tblPrChange) are not the properties, and are kept apart.
	err := children(x, func(el xml.StartElement) error {
		switch el.Name.Local {
		case "tblPrChange":
			return children(x, func(el xml.StartElement) error {
				if el.Name.Local != "tblPr" || p.Old != nil {
					return x.Skip()
				}
				old, err := ReadTableProps(x)
				old.Old = nil
				p.Old = &old
				return err
			})
		case "tblStyle":
			p.Style = Val(el)
		case "tblLook":
			// Word writes both forms. The attribute is the newer one and
			// wins.
			if s := Attr(el, "firstRow"); s != "" {
				p.FirstRow = s == "1" || s == "true" || s == "on"
			} else if n, err := strconv.ParseUint(strings.TrimSpace(Val(el)), 16, 32); err == nil {
				p.FirstRow = n&lookFirstRow != 0
			}
		}
		return x.Skip()
	})
	return p, err
}

// ReadRowProps reads a w:trPr element whose start tag has just been read.
func ReadRowProps(x *xmlstream.Reader) (RowProps, error) {
	var p RowProps
	// Only the children are looked at: the earlier properties that a
	// tracked change keeps (w:trPrChange) are not the properties.
	err := children(x, func(el xml.StartElement) error {
		switch el.Name.Local {
		case "del":
			p.Deleted, p.Rev = true, ReadRevision(el)
		case "ins":
			p.Inserted, p.Rev = true, ReadRevision(el)
		case "trPrChange":
			return children(x, func(el xml.StartElement) error {
				if el.Name.Local != "trPr" || p.Old != nil {
					return x.Skip()
				}
				old, err := ReadRowProps(x)
				old.Old = nil
				p.Old = &old
				return err
			})
		case "tblHeader":
			p.Header = Bool(el) == On
		case "hidden":
			p.Hidden = Bool(el) == On
		case "gridBefore":
			p.Before = span(el, 0)
		case "gridAfter":
			p.After = span(el, 0)
		}
		return x.Skip()
	})
	return p, err
}

// ReadCellProps reads a w:tcPr element whose start tag has just been read.
func ReadCellProps(x *xmlstream.Reader) (CellProps, error) {
	p := CellProps{Span: 1}
	// A merge that is a tracked change (w:cellMerge) says what the cell is
	// once the change is accepted, and may say what it was before.
	var merged, wasMerged *Merge
	cellMerge := func(s string) *Merge {
		switch s {
		case "rest":
			m := MergeRestart
			return &m
		case "cont":
			m := MergeContinue
			return &m
		}
		return nil
	}
	err := children(x, func(el xml.StartElement) error {
		switch el.Name.Local {
		case "gridSpan":
			p.Span = span(el, 1)
		case "vMerge":
			p.VMerge = merge(Val(el))
		case "hMerge":
			p.HMerge = merge(Val(el))
		case "cellDel":
			p.Deleted, p.Rev = true, ReadRevision(el)
		case "cellIns":
			p.Inserted, p.Rev = true, ReadRevision(el)
		case "cellMerge":
			merged, wasMerged = cellMerge(Attr(el, "vMerge")), cellMerge(Attr(el, "vMergeOrig"))
			if wasMerged == nil {
				none := MergeNone
				wasMerged = &none
			}
		case "tcPrChange":
			return children(x, func(el xml.StartElement) error {
				if el.Name.Local != "tcPr" || p.Old != nil {
					return x.Skip()
				}
				old, err := ReadCellProps(x)
				old.Old = nil
				p.Old = &old
				return err
			})
		}
		return x.Skip()
	})
	if wasMerged != nil {
		if p.Old == nil {
			old := p
			p.Old = &old
		}
		p.Old.VMerge = *wasMerged
	}
	if merged != nil {
		p.VMerge = *merged
	}
	return p, err
}

// merge reads the value of w:vMerge or w:hMerge. Left out, it means the
// cell continues a group (ECMA-376 Part 1, 17.4.85).
func merge(val string) Merge {
	if val == "restart" {
		return MergeRestart
	}
	return MergeContinue
}

// span reads a count of grid columns, between least and MaxSpan.
func span(el xml.StartElement, least int) int {
	n, ok := number(Val(el))
	if !ok {
		return least
	}
	return min(max(n, least), MaxSpan)
}

// MaxGridColumns is the most columns of a w:tblGrid whose widths are kept.
const MaxGridColumns = 1024

// ReadGrid reads a w:tblGrid element whose start tag has just been read,
// and returns the widths of the grid columns in twentieths of a point. A
// width that is missing or not understood is -1. old is the widths before a
// tracked change of the grid (w:tblGridChange), or nil when there is none.
func ReadGrid(x *xmlstream.Reader) (widths, old []int, err error) {
	// Only the children: the earlier grid that a tracked change keeps is
	// not the grid.
	err = children(x, func(el xml.StartElement) error {
		switch el.Name.Local {
		case "gridCol":
			if len(widths) < MaxGridColumns {
				widths = append(widths, twips(Attr(el, "w")))
			}
		case "tblGridChange":
			return children(x, func(el xml.StartElement) error {
				if el.Name.Local != "tblGrid" || old != nil {
					return x.Skip()
				}
				var err error
				old, _, err = ReadGrid(x)
				if old == nil {
					old = []int{}
				}
				return err
			})
		}
		return x.Skip()
	})
	return widths, old, err
}

// twips reads a measure in twentieths of a point: a whole number, or a
// number with a unit, which the standard also allows ("12pt", "0.5in").
// It returns -1 for anything else.
func twips(s string) int {
	s = strings.TrimSpace(s)
	if n, err := strconv.Atoi(s); err == nil {
		if n < 0 {
			return -1
		}
		return n
	}
	if len(s) < 3 {
		return -1
	}
	per := 0.0
	switch s[len(s)-2:] {
	case "pt":
		per = 20
	case "in":
		per = 1440
	case "cm":
		per = 1440 / 2.54
	case "mm":
		per = 1440 / 25.4
	case "pc", "pi":
		per = 240
	default:
		return -1
	}
	f, err := strconv.ParseFloat(s[:len(s)-2], 64)
	if err != nil || f < 0 || f > 1e6 {
		return -1
	}
	return int(f * per)
}
