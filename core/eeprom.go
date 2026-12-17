// Layout of the 4 KB EEPROM of the TCU and the printout "TURBO CONTROL UNIT PROTOCOL".
//
// All numbers little endian. Times are counters in 20 ms steps (180 000 per hour).
// Check byte = (sum of data bytes + 0x55) & 0xFF.
//
//	000 block checksum (maintained by the TCU, never written)
//	002 airbox A,B   006 check | 007 ambient A,B 00B check | 00C servo off,rng 010 check
//	011 throttle off,rng 015 check | 016 engine number u32 01A check
//	020 hours u32, u16 unknown, 026 check | 040 copy
//	080 lifetime maxima 4 x (u16 value + u32 time), 098 check | 0A0 copy
//	0C0 alerts 3 x (u16 count + u32 time), u32 boost time, 0D6 check | 0E0 copy
//	100 interval memory 20 x 32 bytes | 380 alarm memory 100 x 32 bytes
package core

import (
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"strings"
)

const (
	eepromSize     = 0x1000
	blockSize      = 0x20
	ticksPerSecond = 50
	addrEngine     = 0x16
	addrHours      = 0x20
	addrHoursCopy  = 0x40
	addrLifetime   = 0x80
	addrAlerts     = 0xC0
	addrInterval   = 0x100
	nInterval      = 20
	addrAlarm      = 0x380
	nAlarm         = 100
)

type calGroup struct {
	addr   int
	f1, f2 string
}

var calGroups = []calGroup{
	{0x02, "airbox_a", "airbox_b"},
	{0x07, "ambient_a", "ambient_b"},
	{0x0C, "servo_offset", "servo_range"},
	{0x11, "throttle_offset", "throttle_range"},
}

func checkByte(data []byte) byte { return checksum(data) + 0x55 }

func withCheck(data []byte) []byte { return append(append([]byte{}, data...), checkByte(data)) }

func okAt(m []byte, a, n int) bool { return checkByte(m[a:a+n]) == m[a+n] }

func u16(m []byte, a int) int { return int(binary.LittleEndian.Uint16(m[a:])) }
func s16(m []byte, a int) int { return int(int16(binary.LittleEndian.Uint16(m[a:]))) }
func u32(m []byte, a int) uint32 { return binary.LittleEndian.Uint32(m[a:]) }

func ticksHMM(t uint32) string {
	min := t / (ticksPerSecond * 60)
	return fmt.Sprintf("%d:%02d", min/60, min%60)
}

func ticksHMMSS(t uint32) string {
	s := t / ticksPerSecond
	return fmt.Sprintf("%d:%02d:%02d", s/3600, (s/60)%60, s%60)
}

func hmToTicks(h, m int) uint32 { return uint32((h*60 + m) * 60 * ticksPerSecond) }

type Record struct {
	Mode  int
	Time  uint32
	Ch    [8]int
	Valid bool
}

type LifeEntry struct {
	Max  int
	Time uint32
}
type AlertEntry struct {
	Count int
	Time  uint32
}

type Parsed struct {
	Cal           map[string]int
	CalValid      map[string]bool
	Engine        uint32
	EngineValid   bool
	HoursTicks    uint32
	HoursExtra    int
	HoursValid    bool
	Lifetime      [4]LifeEntry
	LifetimeValid bool
	Alerts        [3]AlertEntry
	BoostTime     uint32
	AlertsValid   bool
	Interval      []*Record
	Alarm         []*Record
}

func pick(m []byte, primary, copyAddr, n int) int {
	if okAt(m, primary, n) {
		return primary
	}
	if copyAddr >= 0 && okAt(m, copyAddr, n) {
		return copyAddr
	}
	return -1
}

func readRecord(m []byte, a int) *Record {
	empty := true
	for _, b := range m[a : a+0x18] {
		if b != 0 {
			empty = false
			break
		}
	}
	if empty {
		return nil
	}
	r := &Record{Mode: u16(m, a), Time: u32(m, a+2), Valid: okAt(m, a, 0x17)}
	for i := 0; i < 8; i++ {
		r.Ch[i] = u16(m, a+6+2*i)
	}
	r.Ch[1] = s16(m, a+8)
	return r
}

func ParseEEPROM(mem []byte) *Parsed {
	m := make([]byte, eepromSize)
	copy(m, mem)
	d := &Parsed{Cal: map[string]int{}, CalValid: map[string]bool{}}
	for _, g := range calGroups {
		ok := okAt(m, g.addr, 4)
		d.Cal[g.f1], d.Cal[g.f2] = s16(m, g.addr), s16(m, g.addr+2)
		d.CalValid[g.f1], d.CalValid[g.f2] = ok, ok
	}
	d.EngineValid = okAt(m, addrEngine, 4)
	d.Engine = u32(m, addrEngine)

	a := pick(m, addrHours, addrHoursCopy, 6)
	d.HoursValid = a >= 0
	if a < 0 {
		a = addrHours
	}
	d.HoursTicks, d.HoursExtra = u32(m, a), u16(m, a+4)

	a = pick(m, addrLifetime, addrLifetime+0x20, 24)
	d.LifetimeValid = a >= 0
	if a < 0 {
		a = addrLifetime
	}
	for i := 0; i < 4; i++ {
		d.Lifetime[i] = LifeEntry{u16(m, a+6*i), u32(m, a+6*i+2)}
	}

	a = pick(m, addrAlerts, addrAlerts+0x20, 22)
	d.AlertsValid = a >= 0
	if a < 0 {
		a = addrAlerts
	}
	for i := 0; i < 3; i++ {
		d.Alerts[i] = AlertEntry{u16(m, a+6*i), u32(m, a+6*i+2)}
	}
	d.BoostTime = u32(m, a+18)

	for i := 0; i < nInterval; i++ {
		d.Interval = append(d.Interval, readRecord(m, addrInterval+blockSize*i))
	}
	for i := 0; i < nAlarm; i++ {
		d.Alarm = append(d.Alarm, readRecord(m, addrAlarm+blockSize*i))
	}
	return d
}

// ------------------------------------------------------------------ printout

var sep = strings.Repeat("=", 66)

func roundDiv(v, d int) int { return int(math.Round(float64(v) / float64(d))) }

func fmtRecord(r *Record) string {
	if r == nil {
		return " -"
	}
	if !r.Valid {
		return fmt.Sprintf(" -  %9s       n.v.", ticksHMM(r.Time))
	}
	mode := r.Mode
	if mode == 1 || mode == 2 {
		mode--
	}
	c := r.Ch
	vals := fmt.Sprintf("%6d%6d%6d%6d%6d%6d%6s%6d", c[0], roundDiv(c[1], 100), c[2], c[3],
		roundDiv(c[4], 10), roundDiv(c[5], 10), "-", c[7])
	return fmt.Sprintf(" %d %9s    %s", mode, ticksHMM(r.Time), vals)
}

func sortedRecords(recs []*Record) []*Record {
	var empty, full []*Record
	for _, r := range recs {
		if r == nil {
			empty = append(empty, r)
		} else {
			full = append(full, r)
		}
	}
	sort.SliceStable(full, func(i, j int) bool { return full[i].Time < full[j].Time })
	return append(empty, full...)
}

// ProtocolPages returns the printout as pages of lines.
func ProtocolPages(d *Parsed) [][]string {
	hdr := " Mode/Time      Ch.    1     2     3     4     5     6     7     8"
	engine, hours := "n.v.", "n.v."
	if d.EngineValid {
		engine = fmt.Sprint(d.Engine)
	}
	if d.HoursValid {
		hours = ticksHMM(d.HoursTicks)
	}
	p1 := []string{
		sep,
		"TURBO CONTROL UNIT PROTOCOL",
		sep,
		"",
		fmt.Sprintf("TCU Serial Number ........:   %9s", engine),
		fmt.Sprintf("Hours of Operation [h:mm].:   %9s", hours),
		"",
		strings.Repeat(".", 66),
		"",
		" Channel   Input                         [Unit]",
		"",
		"    1      SPEED                         [rpm ]",
		"    2      LOAD (Throttle-Pos.)          [%   ]",
		"    3      AIR_PRESSURE                  [mbar]",
		"    4      AIRBOX_PRESSURE               [mbar]",
		"    5      AIRBOX_TEMPERATURE            [°C  ]",
		"    6      SERVO_POSITION                [%   ]",
		"    7      (reserved)                    [    ]",
		"    8      BOOST_TIME                    [s   ]",
		"",
		"================ INTERVAL MEMORY (1 Minute Maxima) ===============",
		"",
		hdr,
		"",
	}
	for _, r := range sortedRecords(d.Interval) {
		p1 = append(p1, fmtRecord(r))
	}
	p1 = append(p1, "", "========================== LIFETIME DATA ==========================", "",
		"Channel          [Unit]   Maximum  Oper.time   Alerts   Alerttime", "")
	names := [][2]string{{"SPEED", "[rpm ]"}, {"AIRBOX_PRESS.", "[mbar]"}, {"AIRBOX_TEMP.", "[°C  ]"}, {"BOOST", "[%/h ]"}}
	for i, n := range names {
		lf := d.Lifetime[i]
		mx, ot := "n.v.", "n.v."
		if d.LifetimeValid {
			switch i {
			case 2:
				mx = fmt.Sprint(roundDiv(lf.Max, 10))
			case 3:
				mx = fmt.Sprintf("%.1f", float64(lf.Max)/10)
			default:
				mx = fmt.Sprint(lf.Max)
			}
			ot = ticksHMM(lf.Time)
		}
		var tail string
		if i < 3 {
			if d.AlertsValid {
				tail = fmt.Sprintf("%8d %11s", d.Alerts[i].Count, ticksHMMSS(d.Alerts[i].Time))
			} else {
				tail = fmt.Sprintf("%8s %11s", "n.v.", "n.v.")
			}
		} else {
			tail = "  xxxxxx   xxxxxxxxx"
		}
		p1 = append(p1, fmt.Sprintf("%-16s %-6s %9s %10s %s", n[0], n[1], mx, ot, tail))
	}
	p1 = append(p1, "")
	if d.AlertsValid {
		pct := 0.0
		if d.HoursTicks > 0 {
			pct = 100 * float64(d.BoostTime) / float64(d.HoursTicks)
		}
		p1 = append(p1, fmt.Sprintf("BOOSTTIME        [h:mm]:  %7s   (= %5.1f%% of Op.hours)", ticksHMM(d.BoostTime), pct))
	} else {
		p1 = append(p1, "BOOSTTIME        [h:mm]:     n.v.")
	}

	p2 := []string{"================ ALARM RECORDS (1 Minute Maxima) =================", "", hdr, ""}
	for _, r := range sortedRecords(d.Alarm) {
		p2 = append(p2, fmtRecord(r))
	}
	p2 = append(p2, "", hdr, "", strings.Repeat(" ", 30)+"END")
	return [][]string{p1, p2}
}

func ProtocolText(d *Parsed) string {
	var parts []string
	for _, p := range ProtocolPages(d) {
		parts = append(parts, strings.Join(p, "\r\n"))
	}
	return strings.Join(parts, "\r\n\r\n") + "\r\n"
}

// ------------------------------------------------------------------ writing

type eeWrite struct {
	addr uint16
	data []byte
}

func i16le(v int) []byte {
	b := make([]byte, 2)
	binary.LittleEndian.PutUint16(b, uint16(int16(v)))
	return b
}

func calibrationWrites(cal map[string]int) []eeWrite {
	var out []eeWrite
	for _, g := range calGroups {
		data := append(i16le(cal[g.f1]), i16le(cal[g.f2])...)
		out = append(out, eeWrite{uint16(g.addr), withCheck(data)})
	}
	return out
}

// setupWrites: as BUDS does it - hours to 0x20 and copy 0x40, engine number to 0x16.
func setupWrites(engine uint32, ticks uint32, extra int) []eeWrite {
	h := make([]byte, 6)
	binary.LittleEndian.PutUint32(h, ticks)
	binary.LittleEndian.PutUint16(h[4:], uint16(extra))
	e := make([]byte, 4)
	binary.LittleEndian.PutUint32(e, engine)
	hc := withCheck(h)
	return []eeWrite{{addrHours, hc}, {addrHoursCopy, hc}, {addrEngine, withCheck(e)}}
}
