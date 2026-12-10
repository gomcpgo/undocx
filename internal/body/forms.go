package body

import "github.com/gomcpgo/undocx/internal/wml"

// The glyphs of a legacy check box, as Word draws it ticked and not.
const (
	boxChecked   = "☒"
	boxUnchecked = "☐"
)

// formValue returns what a legacy form field shows in place of its result,
// and whether it shows anything of its own: the state of a check box, or
// the entry chosen in a drop-down list. A text input shows its result, which
// the field holds as text.
func (w *walker) formValue(f wml.FormField) (string, bool) {
	switch f.Kind {
	case wml.FormCheckBox:
		if f.Checked {
			return boxChecked, true
		}
		return boxUnchecked, true
	case wml.FormDropDown:
		return clean(f.Entry), true
	}
	return "", false
}
