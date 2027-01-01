package mailmime

// File names come from the sender. What is shown, saved and forwarded must
// not be able to pretend to be something else.

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// invisibleRune reports a character that changes how a name looks without
// being seen: controls, direction overrides and other format characters.
// The two joiners stay, emoji and Persian need them.
func invisibleRune(r rune) bool {
	switch {
	case r == 0x200c || r == 0x200d || r >= 0xe0020 && r <= 0xe007f:
		return false
	}
	return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == 0x2028 || r == 0x2029
}

// CleanFilename makes a sender's file name safe: the last path element,
// without invisible characters, at most 255 bytes. "" when nothing is left.
func CleanFilename(s string) string {
	s = strings.ToValidUTF8(s, "")
	if i := strings.LastIndexAny(s, `/\`); i >= 0 {
		s = s[i+1:]
	}
	s = strings.Map(func(r rune) rune {
		if invisibleRune(r) {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if s == "." || s == ".." {
		return ""
	}
	if len(s) > 255 {
		// keep the extension
		ext := ""
		if i := strings.LastIndexByte(s, '.'); i >= 0 && len(s)-i <= 16 {
			ext = s[i:]
		}
		cut := 255 - len(ext)
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut] + ext
	}
	return s
}

// programExt are endings the system runs rather than opens.
var programExt = map[string]bool{
	"exe": true, "scr": true, "com": true, "pif": true, "bat": true, "cmd": true, "msi": true, "cpl": true,
	"js": true, "jse": true, "vbs": true, "vbe": true, "wsf": true, "wsh": true, "ps1": true, "hta": true,
	"jar": true, "lnk": true, "reg": true, "app": true, "command": true, "pkg": true, "dmg": true, "apk": true,
	"sh": true, "iso": true, "img": true,
}

// documentExt are the endings a program is dressed up as.
var documentExt = map[string]bool{
	"pdf": true, "doc": true, "docx": true, "xls": true, "xlsx": true, "ppt": true, "pptx": true, "odt": true,
	"ods": true, "txt": true, "rtf": true, "csv": true, "jpg": true, "jpeg": true, "png": true, "gif": true,
	"heic": true, "mp3": true, "mp4": true, "mov": true, "zip": true, "html": true,
}

// Disguised reports a program that the name, as the sender wrote it, makes
// look like a document: "invoice.pdf.exe", or an ending turned around by a
// right-to-left override.
func Disguised(raw string) bool {
	name := strings.TrimRight(CleanFilename(raw), ". ")
	parts := strings.Split(strings.ToLower(name), ".")
	if len(parts) < 2 || !programExt[parts[len(parts)-1]] {
		return false
	}
	if strings.ContainsFunc(raw, func(r rune) bool { return r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 }) {
		return true
	}
	return len(parts) > 2 && documentExt[strings.TrimSpace(parts[len(parts)-2])]
}

func fallbackName(ordinal int, mediaType string) string {
	return fmt.Sprintf("attachment-%d%s", ordinal, extFor(mediaType))
}
