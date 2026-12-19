package mailapi

// ComposeFontStacks maps the font keys of docs/dev/COMPOSE-HTML.md §4 to the
// font-family value written for them (exactly as in the table there).
var ComposeFontStacks = map[string]string{
	"sans":      "Arial, Helvetica, sans-serif",
	"serif":     "Georgia, 'Times New Roman', serif",
	"mono":      "'Courier New', Courier, monospace",
	"arial":     "Arial, sans-serif",
	"calibri":   "Calibri, Carlito, sans-serif",
	"georgia":   "Georgia, serif",
	"helvetica": "Helvetica, Arial, sans-serif",
	"times":     "'Times New Roman', Times, serif",
	"trebuchet": "'Trebuchet MS', sans-serif",
	"verdana":   "Verdana, Geneva, sans-serif",
}

// ValidComposeFont reports whether key is a §4 font key or "" (the default).
func ValidComposeFont(key string) bool {
	if key == "" {
		return true
	}
	_, ok := ComposeFontStacks[key]
	return ok
}

// ValidComposeFontSize reports whether px is a §4 size or 0 (normal).
func ValidComposeFontSize(px int) bool {
	switch px {
	case 0, 12, 18, 24:
		return true
	}
	return false
}
