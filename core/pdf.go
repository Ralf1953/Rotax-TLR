// Small PDF generator for Courier text (no extra libraries).
package core

import (
	"bytes"
	"fmt"
)

// latin1 converts a string to Windows-1252/Latin-1 bytes ('?' for other characters).
func latin1(s string) []byte {
	out := make([]byte, 0, len(s))
	for _, r := range s {
		if r < 256 {
			out = append(out, byte(r))
		} else {
			out = append(out, '?')
		}
	}
	return out
}

func pdfEscape(s string) []byte {
	b := latin1(s)
	b = bytes.ReplaceAll(b, []byte(`\`), []byte(`\\`))
	b = bytes.ReplaceAll(b, []byte(`(`), []byte(`\(`))
	return bytes.ReplaceAll(b, []byte(`)`), []byte(`\)`))
}

// pdfMaxLines is how many monospaced lines fit on one A4 page (also used by VIEW_DATA).
const pdfMaxLines = (842 - 2*60) * 10 / 110 // 65 lines with 11 pt leading

// splitPages breaks each page into chunks of at most maxLines lines.
func splitPages(pages [][]string, maxLines int) [][]string {
	var out [][]string
	for _, p := range pages {
		if len(p) == 0 {
			out = append(out, p)
			continue
		}
		for i := 0; i < len(p); i += maxLines {
			end := i + maxLines
			if end > len(p) {
				end = len(p)
			}
			out = append(out, p[i:end])
		}
	}
	return out
}

// TextPDF renders pages of monospaced text on A4. Long pages are split automatically.
func TextPDF(pages [][]string, title string) []byte {
	const width, height = 595, 842
	const fontSize, leading, marginLeft, marginTop = 9.0, 11.0, 56, 60
	flat := splitPages(pages, pdfMaxLines)
	var objs [][]byte
	add := func(o []byte) int { objs = append(objs, o); return len(objs) }

	font := add([]byte("<< /Type /Font /Subtype /Type1 /BaseFont /Courier /Encoding /WinAnsiEncoding >>"))
	pagesID := len(objs) + 2*len(flat) + 1
	var kids []int
	for _, lines := range flat {
		var st bytes.Buffer
		fmt.Fprintf(&st, "BT /F1 %.1f Tf %.1f TL %d %d Td\n", fontSize, leading, marginLeft, height-marginTop)
		for _, ln := range lines {
			st.WriteString("(")
			st.Write(pdfEscape(ln))
			st.WriteString(") Tj T*\n")
		}
		st.WriteString("ET")
		cid := add([]byte(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", st.Len(), st.String())))
		pid := add([]byte(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 %d %d] "+
			"/Resources << /Font << /F1 %d 0 R >> >> /Contents %d 0 R >>", pagesID, width, height, font, cid)))
		kids = append(kids, pid)
	}
	var kb bytes.Buffer
	for i, k := range kids {
		if i > 0 {
			kb.WriteString(" ")
		}
		fmt.Fprintf(&kb, "%d 0 R", k)
	}
	add([]byte(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", kb.String(), len(kids))))
	info := add(append(append([]byte("<< /Title ("), pdfEscape(title)...), []byte(") /Producer (TLR-Win) >>")...))
	catalog := add([]byte(fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesID)))

	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n", i+1)
		out.Write(o)
		out.WriteString("\nendobj\n")
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root %d 0 R /Info %d 0 R >>\nstartxref\n%d\n%%%%EOF\n",
		len(objs)+1, catalog, info, xref)
	return out.Bytes()
}
