package wml

import (
	"encoding/xml"
	"strconv"
	"strings"

	"github.com/gomcpgo/undocx/internal/xmlstream"
)

// FormKind says what a legacy form field is.
type FormKind int8

const (
	// NotForm is a field that is not a form field.
	NotForm FormKind = iota
	// FormText is a text input (FORMTEXT). Its value is the field's result.
	FormText
	// FormCheckBox is a check box (FORMCHECKBOX).
	FormCheckBox
	// FormDropDown is a drop-down list (FORMDROPDOWN).
	FormDropDown
)

// FormField is what the w:ffData of a legacy form field states, of what the
// reader shows.
type FormField struct {
	Kind FormKind
	// Checked is the state of a check box: w:checked when it is there, and
	// otherwise w:default.
	Checked bool
	// Entry is the entry a drop-down list shows: the one w:result points
	// at, or else the one w:default points at, or else the first, as Word
	// does; an index past the end counts as none. It is empty when the list
	// has no entries.
	Entry string
}

// Bounds on what is kept of a drop-down list. Word allows 25 entries of 255
// characters.
const (
	maxEntries   = 1000
	maxEntryText = 1024
)

// ReadFormField reads the w:fldChar element whose start tag has just been
// read, for the w:ffData of a form field. It returns the zero FormField
// when there is none.
func ReadFormField(x *xmlstream.Reader) (FormField, error) {
	var f FormField
	err := children(x, func(el xml.StartElement) error {
		if el.Name.Local != "ffData" {
			return x.Skip()
		}
		return children(x, func(el xml.StartElement) error {
			switch el.Name.Local {
			case "checkBox":
				f.Kind = FormCheckBox
				return readCheckBox(x, &f)
			case "ddList":
				f.Kind = FormDropDown
				return readDropDown(x, &f)
			case "textInput":
				f.Kind = FormText
			}
			return x.Skip()
		})
	})
	return f, err
}

func readCheckBox(x *xmlstream.Reader, f *FormField) error {
	checked, byDefault := Unset, Unset
	err := children(x, func(el xml.StartElement) error {
		switch el.Name.Local {
		case "checked":
			checked = Bool(el)
		case "default":
			// w:default is an on/off value that the schema requires.
			if Val(el) != "" {
				byDefault = Bool(el)
			}
		}
		return x.Skip()
	})
	if checked == Unset {
		checked = byDefault
	}
	f.Checked = checked == On
	return err
}

func readDropDown(x *xmlstream.Reader, f *FormField) error {
	result, byDefault := -1, -1
	var entries []string
	err := children(x, func(el xml.StartElement) error {
		switch el.Name.Local {
		case "result":
			if n, err := strconv.Atoi(strings.TrimSpace(Val(el))); err == nil && n >= 0 {
				result = n
			}
		case "default":
			if n, err := strconv.Atoi(strings.TrimSpace(Val(el))); err == nil && n >= 0 {
				byDefault = n
			}
		case "listEntry":
			if len(entries) < maxEntries {
				e := Val(el)
				if len(e) > maxEntryText {
					e = strings.ToValidUTF8(e[:maxEntryText], "")
				}
				entries = append(entries, e)
			}
		}
		return x.Skip()
	})
	// An index past the last entry counts as none: Word shows the first
	// entry for a w:result of 7 in a list of three.
	switch {
	case result >= 0 && result < len(entries):
		f.Entry = entries[result]
	case byDefault >= 0 && byDefault < len(entries):
		f.Entry = entries[byDefault]
	case len(entries) > 0:
		f.Entry = entries[0]
	}
	return err
}
