// Turns a TLR-Win CSV log into a PDF with one line chart per channel.
package core

import (
	"bytes"
	"fmt"
	"math"
	"strconv"
	"strings"
)

type logData struct {
	meta   string    // first line of the CSV (TLR-Win CSV  date  TCU ...)
	times  []string  // clock time per sample (hh:mm:ss)
	names  []string  // channel names (without the time column)
	units  []string  // channel units
	series [][]float64
}

// parseCSVLog reads a TLR-Win CSV recording (semicolon separated, comma decimals).
func parseCSVLog(data []byte) (*logData, error) {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	ld := &logData{}
	hdr := -1
	for i, ln := range lines {
		f := strings.Split(ln, ";")
		if len(f) > 1 && strings.TrimSpace(f[0]) == "time PC" {
			hdr = i
			for _, c := range f[1:] {
				ld.names = append(ld.names, strings.TrimSpace(c))
			}
			break
		}
		if i == 0 {
			ld.meta = strings.TrimSpace(ln)
		}
	}
	if hdr < 0 {
		return nil, tcuErr("This does not look like a TLR-Win CSV log (header line not found).")
	}
	n := len(ld.names)
	ld.units = make([]string, n)
	dataStart := hdr + 1
	if dataStart < len(lines) {
		uf := strings.Split(lines[dataStart], ";")
		if len(uf) > 1 && strings.HasPrefix(strings.TrimSpace(uf[1]), "(") {
			for i := 0; i < n && i+1 < len(uf); i++ {
				ld.units[i] = strings.Trim(strings.TrimSpace(uf[i+1]), "()")
			}
			dataStart++
		}
	}
	ld.series = make([][]float64, n)
	for _, ln := range lines[dataStart:] {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		f := strings.Split(ln, ";")
		if len(f) < 2 {
			continue
		}
		ld.times = append(ld.times, strings.TrimSpace(f[0]))
		for i := 0; i < n; i++ {
			v := math.NaN()
			if i+1 < len(f) {
				s := strings.Replace(strings.TrimSpace(f[i+1]), ",", ".", 1)
				if s != "" {
					if x, err := strconv.ParseFloat(s, 64); err == nil {
						v = x
					}
				}
			}
			ld.series[i] = append(ld.series[i], v)
		}
	}
	if len(ld.times) == 0 {
		return nil, tcuErr("The CSV log contains no data rows.")
	}
	return ld, nil
}

// ------------------------------------------------------------------ nice axis

func niceNum(x float64, round bool) float64 {
	if x <= 0 {
		return 1
	}
	exp := math.Floor(math.Log10(x))
	f := x / math.Pow(10, exp)
	var nf float64
	if round {
		switch {
		case f < 1.5:
			nf = 1
		case f < 3:
			nf = 2
		case f < 7:
			nf = 5
		default:
			nf = 10
		}
	} else {
		switch {
		case f <= 1:
			nf = 1
		case f <= 2:
			nf = 2
		case f <= 5:
			nf = 5
		default:
			nf = 10
		}
	}
	return nf * math.Pow(10, exp)
}

func niceAxis(lo, hi float64, ticks int) (float64, float64, float64) {
	if hi <= lo {
		hi = lo + 1
		lo = lo - 1
	}
	r := niceNum(hi-lo, false)
	d := niceNum(r/float64(ticks-1), true)
	return math.Floor(lo/d) * d, math.Ceil(hi/d) * d, d
}

// ------------------------------------------------------------------ PDF primitives

type pdfCanvas struct{ b bytes.Buffer }

func ef(f float64) string { return strconv.FormatFloat(f, 'f', 2, 64) }

func (c *pdfCanvas) stroke(r, g, bl, w float64) {
	fmt.Fprintf(&c.b, "%s %s %s RG %s w\n", ef(r), ef(g), ef(bl), ef(w))
}
func (c *pdfCanvas) line(x0, y0, x1, y1 float64) {
	fmt.Fprintf(&c.b, "%s %s m %s %s l S\n", ef(x0), ef(y0), ef(x1), ef(y1))
}
func (c *pdfCanvas) rect(x, y, w, h float64) {
	fmt.Fprintf(&c.b, "%s %s %s %s re S\n", ef(x), ef(y), ef(w), ef(h))
}
func (c *pdfCanvas) polyline(xs, ys []float64) {
	started := false
	for i := range xs {
		if math.IsNaN(ys[i]) {
			started = false
			continue
		}
		if !started {
			fmt.Fprintf(&c.b, "%s %s m ", ef(xs[i]), ef(ys[i]))
			started = true
		} else {
			fmt.Fprintf(&c.b, "%s %s l ", ef(xs[i]), ef(ys[i]))
		}
	}
	c.b.WriteString("S\n")
}

func pdfText(s string) string {
	b := latin1(s)
	b = bytes.ReplaceAll(b, []byte(`\`), []byte(`\\`))
	b = bytes.ReplaceAll(b, []byte(`(`), []byte(`\(`))
	b = bytes.ReplaceAll(b, []byte(`)`), []byte(`\)`))
	return string(b)
}
func (c *pdfCanvas) text(x, y, size float64, gray float64, s string) {
	fmt.Fprintf(&c.b, "%s %s %s rg BT /F1 %s Tf %s %s Td (%s) Tj ET\n",
		ef(gray), ef(gray), ef(gray), ef(size), ef(x), ef(y), pdfText(s))
}

// approximate Helvetica text width
func textWidth(s string, size float64) float64 { return float64(len(s)) * size * 0.52 }

// ------------------------------------------------------------------ chart

func fmtTick(v, step float64) string {
	if step >= 1 && v == math.Trunc(v) {
		return strconv.FormatFloat(v, 'f', 0, 64)
	}
	return strconv.FormatFloat(v, 'f', 1, 64)
}

func drawChart(c *pdfCanvas, bx, by, bw, bh float64, name, unit string, times []string, ys []float64) {
	// plot area inside the block
	px, pw := bx+48, bw-48-8
	pTop, pBot := by+bh-20, by+26
	ph := pTop - pBot

	title := name
	if unit != "" {
		title += "  [" + unit + "]"
	}
	c.text(bx, by+bh-12, 10.5, 0.1, title)

	// data range
	mn, mx := math.Inf(1), math.Inf(-1)
	for _, v := range ys {
		if math.IsNaN(v) {
			continue
		}
		mn, mx = math.Min(mn, v), math.Max(mx, v)
	}
	if math.IsInf(mn, 1) {
		mn, mx = 0, 1
	}
	lo, hi, step := niceAxis(mn, mx, 5)
	ymap := func(v float64) float64 { return pBot + (v-lo)/(hi-lo)*ph }
	n := len(ys)
	xmap := func(i int) float64 {
		if n <= 1 {
			return px
		}
		return px + float64(i)/float64(n-1)*pw
	}

	// y gridlines + labels
	for v := lo; v <= hi+step/2; v += step {
		y := ymap(v)
		c.stroke(0.86, 0.86, 0.86, 0.4)
		c.line(px, y, px+pw, y)
		lbl := fmtTick(v, step)
		c.text(px-6-textWidth(lbl, 8), y-3, 8, 0.35, lbl)
	}
	// axes box
	c.stroke(0.35, 0.35, 0.35, 0.8)
	c.rect(px, pBot, pw, ph)

	// x labels (clock time at ~5 positions)
	marks := 5
	if n < marks {
		marks = n
	}
	for m := 0; m < marks; m++ {
		idx := 0
		if marks > 1 {
			idx = m * (n - 1) / (marks - 1)
		}
		x := xmap(idx)
		c.stroke(0.86, 0.86, 0.86, 0.4)
		c.line(x, pBot, x, pBot-3)
		t := times[idx]
		c.text(x-textWidth(t, 7.5)/2, pBot-13, 7.5, 0.35, t)
	}

	// data polyline
	xs := make([]float64, n)
	yy := make([]float64, n)
	for i := range ys {
		xs[i] = xmap(i)
		if math.IsNaN(ys[i]) {
			yy[i] = math.NaN()
		} else {
			yy[i] = ymap(ys[i])
		}
	}
	c.stroke(0.11, 0.62, 0.18, 1.1)
	c.polyline(xs, yy)
}

// ChartsPDF builds the per-channel chart PDF.
func ChartsPDF(ld *logData) []byte {
	const width, height = 595, 842
	const mTop, mBot, mLeft, mRight = 44, 40, 40, 30
	const perPage = 3

	// downsample to keep the file small
	times := ld.times
	series := ld.series
	if len(times) > 1400 {
		stride := (len(times) + 1399) / 1400
		var t2 []string
		s2 := make([][]float64, len(series))
		for i := 0; i < len(times); i += stride {
			t2 = append(t2, times[i])
			for k := range series {
				s2[k] = append(s2[k], series[k][i])
			}
		}
		times, series = t2, s2
	}

	var contents [][]byte
	blockH := float64(height-mTop-mBot) / perPage
	nCh := len(ld.names)
	for start := 0; start < nCh; start += perPage {
		c := &pdfCanvas{}
		// page header
		head := ld.meta
		if head == "" {
			head = "TLR-Win CSV log"
		}
		c.text(mLeft, height-24, 11, 0.1, head)
		c.text(float64(width)-mRight-textWidth(fmt.Sprintf("%d samples", len(times)), 8.5), height-24, 8.5, 0.4,
			fmt.Sprintf("%d samples", len(times)))
		for j := 0; j < perPage && start+j < nCh; j++ {
			ch := start + j
			by := float64(height-mTop) - float64(j+1)*blockH
			drawChart(c, float64(mLeft), by, float64(width-mLeft-mRight), blockH,
				ld.names[ch], ld.units[ch], times, series[ch])
		}
		contents = append(contents, c.b.Bytes())
	}
	return assembleGraphicsPDF(width, height, contents, "TLR-Win log charts")
}

func assembleGraphicsPDF(width, height int, contents [][]byte, title string) []byte {
	var objs [][]byte
	add := func(o []byte) int { objs = append(objs, o); return len(objs) }
	font := add([]byte("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>"))
	pagesID := len(objs) + 2*len(contents) + 1
	var kids []int
	for _, cs := range contents {
		cid := add(append([]byte(fmt.Sprintf("<< /Length %d >>\nstream\n", len(cs))), append(cs, []byte("\nendstream")...)...))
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
