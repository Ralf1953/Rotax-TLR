// Program logic: connection, monitor/CSV recording, memory, calibration, setup, throttle.
package core

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const defaultINI = `[tlr]
; COM port of the TCU, e.g. COM3 (empty = select at start)
port =
; Control lines when opening the port (1 = on, 0 = off)
dtr = 1
rts = 0
; Order of the two pressures in the live data record of the TCU:
;   ambient_first = word 3 ambient pressure, word 4 airbox pressure (as in the TLR log file)
;   airbox_first  = reversed (as displayed by BUDS)
pressure_order = ambient_first
; Monitor polling interval in seconds
poll_interval = 0.15
; Interval between lines in the CSV file in seconds (0 = every poll)
log_interval = 0.3
; Lines per CSV file, then a new file is started (TLR: 4000)
log_max_lines = 4000
`

type Job struct {
	mu       sync.Mutex
	Name     string  `json:"name"`
	Progress float64 `json:"progress"`
	Message  string  `json:"message"`
	Done     bool    `json:"done"`
	Error    *string `json:"error"`
	Result   any     `json:"result"`
}

func (j *Job) set(p float64, msg string) {
	j.mu.Lock()
	j.Progress, j.Message = p, msg
	j.mu.Unlock()
}

func (j *Job) snapshot() map[string]any {
	j.mu.Lock()
	defer j.mu.Unlock()
	return map[string]any{"name": j.Name, "progress": j.Progress, "message": j.Message,
		"done": j.Done, "error": j.Error, "result": j.Result}
}

type MonitorData struct {
	Speed    int     `json:"speed"`
	Load     float64 `json:"load"`
	Ambient  int     `json:"ambient"`
	Airbox   int     `json:"airbox"`
	Setpoint int     `json:"setpoint"`
	Servo    float64 `json:"servo"`
	Temp     float64 `json:"temp"`
	Raw      []int   `json:"raw"`
}

type App struct {
	baseDir, dataDir, logDir, memDir, iniPath string
	cfg                                       map[string]string

	mu        sync.Mutex
	port      Port
	tcu       *TCU
	portName  string
	demo      bool
	version   string
	dataset   string
	busy      sync.Mutex
	job       *Job
	mem       []byte
	memSource string
	memBase   string
	monOn     bool
	monStop   chan struct{}
	monDone   chan struct{}
	monData   *MonitorData
	monErr    string
	monStamp  time.Time
	logMu     sync.Mutex
	logFile   *os.File
	logW      *bufio.Writer
	logName   string
	logLines  int
	logLast   time.Time
}

// writable checks whether files can be created in dir.
func writable(dir string) bool {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false
	}
	f, err := os.CreateTemp(dir, ".tlrwin-*")
	if err != nil {
		return false
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	return true
}

func NewApp(base string) *App {
	a := &App{baseDir: base}
	if !writable(base) {
		// e.g. started from a read-only folder or C:\Program Files -> use the user profile
		if la := os.Getenv("LOCALAPPDATA"); la != "" {
			a.baseDir = filepath.Join(la, "TLR-Win")
		} else if h, err := os.UserHomeDir(); err == nil {
			a.baseDir = filepath.Join(h, "TLR-Win")
		}
	}
	a.dataDir = filepath.Join(a.baseDir, "Data")
	a.logDir = filepath.Join(a.dataDir, "Logs")
	a.memDir = filepath.Join(a.dataDir, "Memory")
	os.MkdirAll(a.logDir, 0o755)
	os.MkdirAll(a.memDir, 0o755)
	a.iniPath = filepath.Join(a.baseDir, "tlr_win.ini")
	if _, err := os.Stat(a.iniPath); err != nil {
		os.WriteFile(a.iniPath, []byte(strings.ReplaceAll(defaultINI, "\n", "\r\n")), 0o644)
	}
	a.cfg = parseINI(defaultINI)
	if b, err := os.ReadFile(a.iniPath); err == nil {
		for k, v := range parseINI(string(b)) {
			a.cfg[k] = v
		}
	}
	return a
}

func parseINI(s string) map[string]string {
	m := map[string]string{}
	for _, ln := range strings.Split(s, "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" || ln[0] == ';' || ln[0] == '#' || ln[0] == '[' {
			continue
		}
		if k, v, ok := strings.Cut(ln, "="); ok {
			m[strings.TrimSpace(strings.ToLower(k))] = strings.TrimSpace(v)
		}
	}
	return m
}

func (a *App) cfgFloat(k string, def float64) float64 {
	if v, err := strconv.ParseFloat(a.cfg[k], 64); err == nil {
		return v
	}
	return def
}

func (a *App) cfgInt(k string, def int) int {
	if v, err := strconv.Atoi(a.cfg[k]); err == nil {
		return v
	}
	return def
}

func (a *App) savePort(name string) {
	a.cfg["port"] = name
	b, err := os.ReadFile(a.iniPath)
	if err != nil {
		return
	}
	lines := strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
	for i, ln := range lines {
		t := strings.TrimSpace(ln)
		if strings.HasPrefix(t, "port") && strings.Contains(t, "=") && !strings.HasPrefix(t, "port_") {
			lines[i] = "port = " + name
		}
	}
	os.WriteFile(a.iniPath, []byte(strings.Join(lines, "\r\n")), 0o644)
}

// ------------------------------------------------------------------ connection

func (a *App) Connect(name string) (map[string]any, error) {
	a.Disconnect()
	var p Port
	if name == "DEMO" {
		p = NewSimPort()
		a.demo = true
	} else {
		var err error
		p, err = OpenSerial(name, a.cfgInt("dtr", 1) != 0, a.cfgInt("rts", 0) != 0)
		if err != nil {
			return nil, tcuErr("%v", err)
		}
		a.demo = false
		a.savePort(name)
	}
	a.mu.Lock()
	a.port, a.tcu, a.portName = p, NewTCU(p), name
	a.mu.Unlock()
	v, err := a.tcu.Version()
	if err != nil {
		a.version, a.dataset = "", ""
		return map[string]any{"ok": true, "warning": "Port open, but the TCU does not respond: " + err.Error()}, nil
	}
	a.version = v
	a.dataset, _ = a.tcu.Dataset()
	var warn any
	if v != expectedVersion {
		warn = fmt.Sprintf("WRONG TCU VERSION ! The TCU reports '%s' (expected %s).", v, expectedVersion)
	}
	return map[string]any{"ok": true, "warning": warn}, nil
}

// Scan probes every available serial port for a responding TCU and connects to
// the first one that answers with the expected version. found=false if none did.
func (a *App) Scan() (map[string]any, error) {
	a.Disconnect()
	ports := ListPorts()
	dtr, rts := a.cfgInt("dtr", 1) != 0, a.cfgInt("rts", 0) != 0
	for _, pi := range ports {
		p, err := OpenSerial(pi.Device, dtr, rts)
		if err != nil {
			continue
		}
		tcu := NewTCU(p)
		tcu.timeout = 800 * time.Millisecond // quick probe, no retries (USB adapters can be sluggish)
		tcu.retries = 0
		v, err := tcu.Version()
		if err != nil || v != expectedVersion {
			p.Close()
			continue
		}
		tcu.timeout = time.Second // keep it connected with normal timeouts
		tcu.retries = 2
		a.mu.Lock()
		a.port, a.tcu, a.portName, a.demo, a.version = p, tcu, pi.Device, false, v
		a.mu.Unlock()
		a.dataset, _ = tcu.Dataset()
		a.savePort(pi.Device)
		return map[string]any{"found": true, "port": pi.Device, "version": v,
			"dataset": a.dataset, "scanned": len(ports)}, nil
	}
	return map[string]any{"found": false, "scanned": len(ports)}, nil
}

func (a *App) Disconnect() {
	a.StopMonitor()
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.port != nil {
		a.port.Close()
	}
	a.port, a.tcu, a.portName, a.version, a.dataset = nil, nil, "", "", ""
}

func (a *App) needTCU() (*TCU, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.tcu == nil {
		return nil, tcuErr("No connection to the TCU. Please select a COM port first.")
	}
	return a.tcu, nil
}

func (a *App) busyLocked() bool {
	if a.busy.TryLock() {
		a.busy.Unlock()
		return false
	}
	return true
}

func (a *App) Status() map[string]any {
	a.mu.Lock()
	connected := a.tcu != nil
	a.mu.Unlock()
	a.logMu.Lock()
	logOn, logName, logLines := a.logFile != nil, a.logName, a.logLines
	a.logMu.Unlock()
	return map[string]any{"connected": connected, "port": a.portName, "demo": a.demo,
		"version": a.version, "dataset": a.dataset, "monitor": a.monOn, "log": logOn,
		"log_name": logName, "log_lines": logLines, "busy": a.busyLocked(),
		"memory": a.mem != nil, "memory_source": a.memSource, "data_dir": a.dataDir}
}

// ------------------------------------------------------------------ monitor

func (a *App) decodeMonitor(w [7]int) *MonitorData {
	amb, air := w[2], w[3]
	if a.cfg["pressure_order"] == "airbox_first" {
		amb, air = w[3], w[2]
	}
	return &MonitorData{Speed: w[0], Load: float64(w[1]) / 100, Ambient: amb, Airbox: air,
		Setpoint: w[4], Servo: float64(w[5]) / 10, Temp: float64(w[6]) / 10, Raw: w[:]}
}

func (a *App) StartMonitor() error {
	if _, err := a.needTCU(); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.monOn {
		return nil
	}
	a.monOn, a.monErr = true, ""
	a.monStop, a.monDone = make(chan struct{}), make(chan struct{})
	go a.monitorLoop(a.monStop, a.monDone)
	return nil
}

func (a *App) StopMonitor() {
	a.StopLog()
	a.mu.Lock()
	if !a.monOn {
		a.mu.Unlock()
		return
	}
	a.monOn = false
	stop, done := a.monStop, a.monDone
	a.mu.Unlock()
	close(stop)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
}

func (a *App) monitorLoop(stop, done chan struct{}) {
	defer close(done)
	interval := time.Duration(a.cfgFloat("poll_interval", 0.15) * float64(time.Second))
	if interval < 50*time.Millisecond {
		interval = 50 * time.Millisecond
	}
	for {
		select {
		case <-stop:
			return
		default:
		}
		t0 := time.Now()
		a.mu.Lock()
		tcu := a.tcu
		a.mu.Unlock()
		if tcu == nil || a.busyLocked() {
			time.Sleep(100 * time.Millisecond)
			continue
		}
		w, err := tcu.Monitor()
		a.mu.Lock()
		if err != nil {
			a.monErr = "SERIAL I/O: " + err.Error()
		} else {
			a.monData, a.monStamp, a.monErr = a.decodeMonitor(w), time.Now(), ""
		}
		d := a.monData
		a.mu.Unlock()
		if err == nil {
			a.logSample(d)
		}
		if dt := time.Since(t0); dt < interval {
			time.Sleep(interval - dt)
		}
	}
}

func (a *App) MonitorState() map[string]any {
	a.mu.Lock()
	var age any
	if !a.monStamp.IsZero() {
		age = time.Since(a.monStamp).Seconds()
	}
	var errv any
	if a.monErr != "" {
		errv = a.monErr
	}
	data := a.monData
	on := a.monOn
	a.mu.Unlock()
	a.logMu.Lock()
	defer a.logMu.Unlock()
	return map[string]any{"on": on, "data": data, "age": age, "error": errv,
		"log": a.logFile != nil, "log_name": a.logName, "log_lines": a.logLines}
}

// ------------------------------------------------------------------ CSV recording (M > L)

const logHeader = "time PC;speed;load throttle;ambient pressure;airbox pressure;setpoint airbox p.;servo position;airbox temp.\r\n" +
	"(hh:mm:ss);(1/min);(0-115%);(hPa);(hPa);(hPa);(%);(\u00b0C)\r\n"

func (a *App) openLog() error {
	n := time.Now()
	base := n.Format("01021504")
	name := base + ".CSV"
	for i := 1; ; i++ {
		if _, err := os.Stat(filepath.Join(a.logDir, name)); err != nil {
			break
		}
		name = fmt.Sprintf("%s_%d.CSV", base, i)
	}
	f, err := os.Create(filepath.Join(a.logDir, name))
	if err != nil {
		return tcuErr("DISK NOT READY OR DISK FULL: %v", err)
	}
	w := bufio.NewWriter(f)
	w.Write(latin1(fmt.Sprintf("TLR-Win CSV  %s  TCU %s  Port %s\r\n", n.Format("02.01.2006 15:04:05"), a.version, a.portName)))
	w.Write(latin1(logHeader))
	w.Flush()
	a.logFile, a.logW, a.logName, a.logLines = f, w, name, 0
	return nil
}

func (a *App) StartLog() (string, error) {
	if _, err := a.needTCU(); err != nil {
		return "", err
	}
	if err := a.StartMonitor(); err != nil {
		return "", err
	}
	a.logMu.Lock()
	defer a.logMu.Unlock()
	if a.logFile == nil {
		if err := a.openLog(); err != nil {
			return "", err
		}
	}
	return a.logName, nil
}

func (a *App) StopLog() {
	a.logMu.Lock()
	defer a.logMu.Unlock()
	if a.logFile != nil {
		a.logW.Flush()
		a.logFile.Close()
	}
	a.logFile, a.logW = nil, nil
}

func dec1(v float64) string { return strings.Replace(strconv.FormatFloat(v, 'f', 1, 64), ".", ",", 1) }

func (a *App) logSample(d *MonitorData) {
	a.logMu.Lock()
	defer a.logMu.Unlock()
	if a.logFile == nil || d == nil {
		return
	}
	if time.Since(a.logLast).Seconds() < a.cfgFloat("log_interval", 0.3) {
		return
	}
	a.logLast = time.Now()
	if a.logLines >= a.cfgInt("log_max_lines", 4000) {
		a.logW.Flush()
		a.logFile.Close()
		if err := a.openLog(); err != nil {
			a.logFile = nil
			return
		}
	}
	fmt.Fprintf(a.logW, "%s;%d;%s;%d;%d;%d;%s;%s\r\n", time.Now().Format("15:04:05"), d.Speed, dec1(d.Load),
		d.Ambient, d.Airbox, d.Setpoint, dec1(d.Servo), dec1(d.Temp))
	a.logW.Flush()
	a.logLines++
}

// ------------------------------------------------------------------ background jobs

func (a *App) runJob(name string, work func(j *Job) (any, error)) (map[string]any, error) {
	a.logMu.Lock()
	logging := a.logFile != nil
	a.logMu.Unlock()
	if logging {
		return nil, tcuErr("SERIAL ACCESS DENIED - please stop the LOG recording first.")
	}
	if !a.busy.TryLock() {
		return nil, tcuErr("Another operation is already running.")
	}
	j := &Job{Name: name}
	a.mu.Lock()
	a.job = j
	a.mu.Unlock()
	go func() {
		defer a.busy.Unlock()
		res, err := work(j)
		j.mu.Lock()
		j.Result, j.Done = res, true
		if err != nil {
			s := err.Error()
			j.Error = &s
		} else {
			j.Progress = 1
		}
		j.mu.Unlock()
	}()
	return j.snapshot(), nil
}

func (a *App) JobState() any {
	a.mu.Lock()
	j := a.job
	a.mu.Unlock()
	if j == nil {
		return nil
	}
	return j.snapshot()
}

// short runs a quick serial operation, waiting up to 5 s for a running operation.
func (a *App) short(f func() error) error {
	end := time.Now().Add(5 * time.Second)
	for !a.busy.TryLock() {
		if time.Now().After(end) {
			return tcuErr("The port is busy at the moment.")
		}
		time.Sleep(50 * time.Millisecond)
	}
	defer a.busy.Unlock()
	return f()
}

func (a *App) waitReset(j *Job, tcu *TCU) error {
	j.set(j.Progress, "!!! RESETTING CONTROL UNIT !!!")
	tcu.Reset()
	time.Sleep(4 * time.Second)
	for i := 0; i < 10; i++ {
		if tcu.CheckVersion() == nil {
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return tcuErr("TCU does not respond after the restart.")
}

// ------------------------------------------------------------------ C > R  READ_DATA

func (a *App) ReadMemory() (map[string]any, error) {
	tcu, err := a.needTCU()
	if err != nil {
		return nil, err
	}
	return a.runJob("read_memory", func(j *Job) (any, error) {
		j.set(0, "READING EEPROM")
		if err := tcu.CheckVersion(); err != nil {
			return nil, err
		}
		mem := make([]byte, 0, eepromSize)
		for addr := 0; addr < eepromSize; addr += blockSize {
			d, err := tcu.ReadEEPROM(uint16(addr), blockSize)
			if err != nil {
				return nil, err
			}
			mem = append(mem, d...)
			p := float64(len(mem)) / eepromSize
			j.set(p, fmt.Sprintf("READING EEPROM: %d %%", int(p*100+0.5)))
		}
		d := ParseEEPROM(mem)
		eng := "unknown"
		if d.EngineValid {
			eng = fmt.Sprint(d.Engine)
		}
		base := fmt.Sprintf("TCU_%s_%s", eng, time.Now().Format("20060102_150405"))
		os.WriteFile(filepath.Join(a.memDir, base+".txt"), latin1(ProtocolText(d)), 0o644)
		a.mu.Lock()
		a.mem, a.memBase = mem, base
		a.memSource = fmt.Sprintf("TCU %s, read %s", a.portName, time.Now().Format("02.01.2006 15:04"))
		a.mu.Unlock()
		j.set(1, fmt.Sprintf("100 %% - saved as Data\\Memory\\%s.txt", base))
		return map[string]any{"file": base}, nil
	})
}

func (a *App) MemoryView() map[string]any {
	a.mu.Lock()
	mem, src := a.mem, a.memSource
	a.mu.Unlock()
	if mem == nil {
		return map[string]any{"loaded": false}
	}
	d := ParseEEPROM(mem)
	var eng, hours any
	if d.EngineValid {
		eng = d.Engine
	}
	if d.HoursValid {
		hours = ticksHMM(d.HoursTicks)
	}
	// split long pages the same way the PDF does, so VIEW and PRINT have matching pages
	return map[string]any{"loaded": true, "source": src, "engine": eng, "hours": hours, "pages": splitPages(ProtocolPages(d), pdfMaxLines)}
}

func (a *App) MemoryPDF() ([]byte, string, error) {
	a.mu.Lock()
	mem, base := a.mem, a.memBase
	a.mu.Unlock()
	if mem == nil {
		return nil, "", tcuErr("No data has been read yet (C > R).")
	}
	pdf := TextPDF(ProtocolPages(ParseEEPROM(mem)), "TURBO CONTROL UNIT PROTOCOL")
	name := base + ".pdf"
	os.WriteFile(filepath.Join(a.memDir, name), pdf, 0o644)
	return pdf, name, nil
}

// ------------------------------------------------------------------ C > C  CALIBRATE

func (a *App) readCal(tcu *TCU) (map[string]int, error) {
	vals := map[string]int{}
	for _, f := range calibrationFields {
		v, err := tcu.ReadInt(f.id)
		if err != nil {
			return nil, err
		}
		vals[f.Key] = v
	}
	return vals, nil
}

func (a *App) ReadCalibration() (map[string]any, error) {
	tcu, err := a.needTCU()
	if err != nil {
		return nil, err
	}
	var vals map[string]int
	err = a.short(func() error {
		if err := tcu.CheckVersion(); err != nil {
			return err
		}
		var e error
		vals, e = a.readCal(tcu)
		return e
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"values": vals, "fields": calibrationFields, "standard": calibrationStandard}, nil
}

func validateCalibration(v map[string]int) []string {
	var errs []string
	for _, f := range calibrationFields {
		x, ok := v[f.Key]
		if !ok {
			errs = append(errs, f.Label+" missing")
		} else if x < -32768 || x > 32767 {
			errs = append(errs, f.Label+" outside -32768..32767")
		}
	}
	if len(errs) > 0 {
		return errs
	}
	for _, p := range []string{"servo", "throttle"} {
		off, rng := v[p+"_offset"], v[p+"_range"]
		name := strings.ToUpper(p)
		if rng <= 0 {
			errs = append(errs, name+" RANGE MISSING (must be greater than 0)")
		} else if off < 0 || off+rng > 1023 {
			errs = append(errs, name+" RANGE OUT OF LIMITS (OFFSET + RANGE must be between 0 and 1023)")
		}
	}
	for _, p := range []string{"airbox", "ambient"} {
		if v[p+"_a"] == 0 {
			errs = append(errs, "PRESSURE SENSOR PARAMETER MISSING ("+p+" A = 0)")
		}
	}
	return errs
}

func (a *App) TransmitCalibration(v map[string]int) (map[string]any, error) {
	tcu, err := a.needTCU()
	if err != nil {
		return nil, err
	}
	if errs := validateCalibration(v); len(errs) > 0 {
		return nil, tcuErr("%s", strings.Join(errs, "; "))
	}
	return a.runJob("calibration", func(j *Job) (any, error) {
		j.set(0, "TRANSMITTING CONTROL UNIT CALIBRATION")
		if err := tcu.CheckVersion(); err != nil {
			return nil, err
		}
		cur, err := a.readCal(tcu)
		if err != nil {
			return nil, err
		}
		writes := calibrationWrites(v)
		var changed []eeWrite
		for i, g := range calGroups {
			if cur[g.f1] != v[g.f1] || cur[g.f2] != v[g.f2] {
				changed = append(changed, writes[i])
			}
		}
		if len(changed) == 0 {
			j.set(1, "No change - nothing transmitted.")
			return map[string]any{"values": cur, "changed": 0}, nil
		}
		for i, w := range changed {
			if err := tcu.WriteEEPROM(w.addr, w.data); err != nil {
				return nil, err
			}
			pct := (i + 1) * 100 / len(changed)
			j.set(0.6*float64(i+1)/float64(len(changed)), fmt.Sprintf("Transmitting Calibration Data ...  %d %%", pct))
		}
		if err := a.waitReset(j, tcu); err != nil {
			return nil, err
		}
		after, err := a.readCal(tcu)
		if err != nil {
			return nil, err
		}
		var diff []string
		for k, x := range v {
			if after[k] != x {
				diff = append(diff, k)
			}
		}
		if len(diff) > 0 {
			return nil, tcuErr("Values differ after the restart: %s", strings.Join(diff, ", "))
		}
		j.set(1, "Transmitting Calibration Data ... 100 % done")
		return map[string]any{"values": after, "changed": len(changed)}, nil
	})
}

// ------------------------------------------------------------------ C > S  SETUP

func readSetupMem(tcu *TCU) (*Parsed, error) {
	var mem []byte
	for _, addr := range []uint16{0x00, 0x20, 0x40} {
		d, err := tcu.ReadEEPROM(addr, blockSize)
		if err != nil {
			return nil, err
		}
		mem = append(mem, d...)
	}
	return ParseEEPROM(mem), nil
}

func (a *App) ReadSetup() (map[string]any, error) {
	tcu, err := a.needTCU()
	if err != nil {
		return nil, err
	}
	var d *Parsed
	err = a.short(func() error {
		if err := tcu.CheckVersion(); err != nil {
			return err
		}
		var e error
		d, e = readSetupMem(tcu)
		return e
	})
	if err != nil {
		return nil, err
	}
	min := d.HoursTicks / (ticksPerSecond * 60)
	return map[string]any{"engine": d.Engine, "engine_valid": d.EngineValid, "hours": min / 60,
		"minutes": min % 60, "hours_text": ticksHMM(d.HoursTicks), "hours_valid": d.HoursValid}, nil
}

func (a *App) TransmitSetup(engine, hours, minutes int, clear bool) (map[string]any, error) {
	tcu, err := a.needTCU()
	if err != nil {
		return nil, err
	}
	if engine < 1 || engine > 9999999 {
		return nil, tcuErr("SERIAL NUMBER not valid (1 to 7 digits)")
	}
	if hours < 0 || hours > 99999 || minutes < 0 || minutes > 59 {
		return nil, tcuErr("TOTAL HOURS OF OPERATION not valid")
	}
	ticks := hmToTicks(hours, minutes)
	return a.runJob("setup", func(j *Job) (any, error) {
		j.set(0, "TRANSMITTING CONTROL UNIT CONFIGURATION")
		if err := tcu.CheckVersion(); err != nil {
			return nil, err
		}
		cur, err := readSetupMem(tcu)
		if err != nil {
			return nil, err
		}
		extra := 0
		if cur.HoursValid {
			extra = cur.HoursExtra
		}
		if clear {
			n := (eepromSize - 0x20) / blockSize
			for i, addr := 0, 0x20; addr < eepromSize; i, addr = i+1, addr+blockSize {
				if err := tcu.WriteEEPROM(uint16(addr), make([]byte, blockSize)); err != nil {
					return nil, err
				}
				j.set(0.8*float64(i+1)/float64(n), fmt.Sprintf("Clearing Control Unit EEPROM ...  %d %%", (i+1)*100/n))
			}
			extra = 0
		}
		writes := setupWrites(uint32(engine), ticks, extra)
		for i, w := range writes {
			if err := tcu.WriteEEPROM(w.addr, w.data); err != nil {
				return nil, err
			}
			j.set(0.8+0.1*float64(i+1)/float64(len(writes)),
				fmt.Sprintf("Transmitting Configuration Data ...  %d %%", (i+1)*100/len(writes)))
		}
		if err := a.waitReset(j, tcu); err != nil {
			return nil, err
		}
		after, err := readSetupMem(tcu)
		if err != nil {
			return nil, err
		}
		if after.Engine != uint32(engine) || after.HoursTicks != ticks {
			return nil, tcuErr("Check after the restart failed (read: %d / %s)", after.Engine, ticksHMM(after.HoursTicks))
		}
		j.set(1, "Transmitting Configuration Data ... 100 % done")
		return map[string]any{"engine": engine, "hours_text": ticksHMM(ticks)}, nil
	})
}

// ------------------------------------------------------------------ T  THROTTLE

func (a *App) ThrottleAD() (map[string]any, error) {
	tcu, err := a.needTCU()
	if err != nil {
		return nil, err
	}
	var ad int
	err = a.short(func() error {
		var e error
		ad, e = tcu.ThrottleAD()
		return e
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"ad": ad}, nil
}

func (a *App) ThrottleSave(idle, full int) (map[string]any, error) {
	tcu, err := a.needTCU()
	if err != nil {
		return nil, err
	}
	rng := full - idle
	if rng <= 0 {
		return nil, tcuErr("THROTTLE RANGE MISSING - full load value must be greater than idle value.")
	}
	if idle < 0 || full > 1023 || rng < 100 {
		return nil, tcuErr("THROTTLE RANGE OUT OF LIMITS (OFFSET %d, RANGE %d)", idle, rng)
	}
	var co, cr int
	err = a.short(func() error {
		if err := tcu.CheckVersion(); err != nil {
			return err
		}
		if err := tcu.WriteThrottle(idle, rng); err != nil {
			return err
		}
		var e error
		if co, e = tcu.ReadInt(varThrottleOffset); e != nil {
			return e
		}
		cr, e = tcu.ReadInt(varThrottleRange)
		return e
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"offset": idle, "range": rng, "check_offset": co, "check_range": cr}, nil
}

// ------------------------------------------------------------------ log charts

type logInfo struct {
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	Modified string `json:"modified"`
}

// ListLogs returns the CSV recordings in Data\Logs, newest first.
func (a *App) ListLogs() []logInfo {
	entries, _ := os.ReadDir(a.logDir)
	out := []logInfo{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToUpper(e.Name()), ".CSV") {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, logInfo{e.Name(), fi.Size(), fi.ModTime().Format("2006-01-02 15:04")})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out
}

// LogChartPDF builds the chart PDF for a recording in Data\Logs.
func (a *App) LogChartPDF(name string) ([]byte, string, error) {
	name = filepath.Base(name)
	data, err := os.ReadFile(filepath.Join(a.logDir, name))
	if err != nil {
		return nil, "", tcuErr("Cannot read log file: %v", err)
	}
	return a.chartPDF(name, data)
}

// LogChartPDFPath builds the chart PDF for a log at an arbitrary path (from the file dialog).
func (a *App) LogChartPDFPath(path string) ([]byte, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", tcuErr("Cannot read log file: %v", err)
	}
	return a.chartPDF(filepath.Base(path), data)
}

// BrowseLogFile opens the native Open dialog, starting in Data\Logs.
func (a *App) BrowseLogFile() (map[string]any, error) {
	path, err := pickFile(a.logDir)
	if err != nil {
		return nil, err
	}
	return map[string]any{"path": path}, nil
}

// chartPDF parses CSV content and builds the chart PDF (also saved in Data\Memory).
func (a *App) chartPDF(name string, data []byte) ([]byte, string, error) {
	ld, err := parseCSVLog(data)
	if err != nil {
		return nil, "", err
	}
	pdf := ChartsPDF(ld)
	base := filepath.Base(name)
	out := strings.TrimSuffix(base, filepath.Ext(base)) + "_charts.pdf"
	os.WriteFile(filepath.Join(a.memDir, out), pdf, 0o644)
	return pdf, out, nil
}
