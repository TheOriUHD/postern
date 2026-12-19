package attext

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"sort"
	"strconv"
	"strings"
)

// paragraphEnds are elements after which a line break separates the words
// (Word w:p, DrawingML a:p, OpenDocument text:p/text:h, spreadsheet cells).
var paragraphEnds = map[string]bool{"p": true, "h": true, "br": true, "tab": true, "c": true, "si": true, "tc": true, "row": true, "table-cell": true}

// zipXMLText reads the character data of the zip entries that want selects,
// in a stable order (slide2 before slide10).
func zipXMLText(data []byte, want func(name string) bool) string {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return ""
	}
	var files []*zip.File
	for _, f := range zr.File {
		if want(f.Name) && strings.HasSuffix(f.Name, ".xml") {
			files = append(files, f)
		}
	}
	if len(files) > 2000 {
		files = files[:2000]
	}
	sort.SliceStable(files, func(i, j int) bool { return naturalLess(files[i].Name, files[j].Name) })
	var b strings.Builder
	budget := int64(maxTotalUnpacked)
	for _, f := range files {
		if budget <= 0 || b.Len() >= MaxText {
			break
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		lim := int64(maxUnpacked)
		if lim > budget {
			lim = budget
		}
		lr := &io.LimitedReader{R: rc, N: lim}
		xmlText(lr, &b)
		budget -= lim - lr.N
		rc.Close()
		b.WriteByte('\n')
	}
	return b.String()
}

// xmlText appends the character data of an XML document. Numbers in
// spreadsheet cells (<v>) are left out unless they are inline strings:
// shared strings come from sharedStrings.xml.
func xmlText(r io.Reader, b *strings.Builder) {
	d := xml.NewDecoder(r)
	d.Strict = false
	d.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
	skip := 0
	for b.Len() < MaxText {
		tok, err := d.Token()
		if err != nil {
			return
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "v", "f", "instrText", "delText":
				skip++
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "v", "f", "instrText", "delText":
				if skip > 0 {
					skip--
				}
			}
			if paragraphEnds[t.Name.Local] {
				b.WriteByte('\n')
			}
		case xml.CharData:
			if skip == 0 {
				b.Write(t)
			}
		}
	}
}

// naturalLess orders names with embedded numbers numerically.
func naturalLess(a, b string) bool {
	for a != "" && b != "" {
		da, db := digits(a), digits(b)
		if da > 0 && db > 0 {
			na, _ := strconv.Atoi(a[:da])
			nb, _ := strconv.Atoi(b[:db])
			if na != nb {
				return na < nb
			}
			a, b = a[da:], b[db:]
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func digits(s string) int {
	n := 0
	for n < len(s) && n < 9 && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	return n
}
