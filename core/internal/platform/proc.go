package platform

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// CPUStats is an aggregate CPU time snapshot.
type CPUStats struct {
	Total uint64
	Idle  uint64
}

// MemoryStats is a memory snapshot in bytes.
type MemoryStats struct {
	Total       uint64 `json:"total"`
	Free        uint64 `json:"free"`
	Available   uint64 `json:"available"`
	Buffers     uint64 `json:"buffers"`
	Cached      uint64 `json:"cached"`
	SwapTotal   uint64 `json:"swapTotal"`
	SwapFree    uint64 `json:"swapFree"`
	SwapUsed    uint64 `json:"swapUsed"`
	Used        uint64 `json:"used"`
	UsedPercent float64 `json:"usedPercent"`
}

// LoadAvg is the kernel load average and runnable process count.
type LoadAvg struct {
	One     float64 `json:"one"`
	Five    float64 `json:"five"`
	Fifteen float64 `json:"fifteen"`
	Running int     `json:"running"`
	Total   int     `json:"total"`
}

// NetCounters is per-interface cumulative traffic.
type NetCounters struct {
	RxBytes   uint64 `json:"rxBytes"`
	TxBytes   uint64 `json:"txBytes"`
	RxPackets uint64 `json:"rxPackets"`
	TxPackets uint64 `json:"txPackets"`
	RxErrors  uint64 `json:"rxErrors"`
	TxErrors  uint64 `json:"txErrors"`
	RxDropped uint64 `json:"rxDropped"`
	TxDropped uint64 `json:"txDropped"`
}

// Temperature is one hardware sensor reading.
type Temperature struct {
	Name    string  `json:"name"`
	Label   string  `json:"label"`
	Celsius float64 `json:"celsius"`
	Chip    string  `json:"chip,omitempty"`
}

// Process is one running process.
type Process struct {
	PID        int     `json:"pid"`
	PPID       int     `json:"ppid"`
	Name       string  `json:"name"`
	Command    string  `json:"command,omitempty"`
	State      string  `json:"state"`
	CPUPercent float64 `json:"cpuPercent"`
	MemoryMB   float64 `json:"memoryMB"`
	StartedAt  string  `json:"startedAt,omitempty"`
	User       string  `json:"user,omitempty"`
}

// ReadCPUStats reads aggregate jiffies from /proc/stat.
func ReadCPUStats() (CPUStats, error) {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return CPUStats{}, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			return CPUStats{}, errors.New("malformed /proc/stat cpu line")
		}
		var total uint64
		for _, f := range fields[1:] {
			v, err := strconv.ParseUint(f, 10, 64)
			if err != nil {
				return CPUStats{}, fmt.Errorf("parse /proc/stat: %w", err)
			}
			total += v
		}
		idle, _ := strconv.ParseUint(fields[4], 10, 64)
		if len(fields) > 5 { // iowait counts as idle for utilization
			io, _ := strconv.ParseUint(fields[5], 10, 64)
			idle += io
		}
		return CPUStats{Total: total, Idle: idle}, nil
	}
	if err := sc.Err(); err != nil {
		return CPUStats{}, err
	}
	return CPUStats{}, errors.New("cpu counters not found")
}

// ReadMemory parses /proc/meminfo.
func ReadMemory() (MemoryStats, error) {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return MemoryStats{}, err
	}
	vals := map[string]uint64{}
	for _, line := range strings.Split(string(data), "\n") {
		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}
		key := strings.TrimSuffix(parts[0], ":")
		n, err := strconv.ParseUint(parts[1], 10, 64)
		if err != nil {
			continue
		}
		if len(parts) >= 3 && parts[2] == "kB" {
			n *= 1024
		}
		vals[key] = n
	}
	m := MemoryStats{
		Total:    vals["MemTotal"],
		Free:     vals["MemFree"],
		Buffers:  vals["Buffers"],
		Cached:   vals["Cached"] + vals["SReclaimable"],
		SwapTotal: vals["SwapTotal"],
		SwapFree: vals["SwapFree"],
	}
	if v, ok := vals["MemAvailable"]; ok {
		m.Available = v
	} else {
		m.Available = m.Free + m.Buffers + m.Cached
	}
	if m.Total == 0 {
		return m, errors.New("MemTotal missing from /proc/meminfo")
	}
	if m.Available > m.Total {
		m.Available = m.Total
	}
	m.Used = m.Total - m.Available
	m.UsedPercent = round1(float64(m.Used) / float64(m.Total) * 100)
	if m.SwapTotal >= m.SwapFree {
		m.SwapUsed = m.SwapTotal - m.SwapFree
	}
	return m, nil
}

// ReadLoadAvg parses /proc/loadavg.
func ReadLoadAvg() (LoadAvg, error) {
	data, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return LoadAvg{}, err
	}
	fields := strings.Fields(string(data))
	if len(fields) < 5 {
		return LoadAvg{}, errors.New("malformed /proc/loadavg")
	}
	var l LoadAvg
	l.One, _ = strconv.ParseFloat(fields[0], 64)
	l.Five, _ = strconv.ParseFloat(fields[1], 64)
	l.Fifteen, _ = strconv.ParseFloat(fields[2], 64)
	if parts := strings.SplitN(fields[3], "/", 2); len(parts) == 2 {
		l.Running, _ = strconv.Atoi(parts[0])
		l.Total, _ = strconv.Atoi(parts[1])
	}
	return l, nil
}

// ReadUptime returns system uptime.
func ReadUptime() (time.Duration, error) {
	data, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0, err
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return 0, errors.New("malformed /proc/uptime")
	}
	secs, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0, err
	}
	return time.Duration(secs * float64(time.Second)), nil
}

// ReadNetCounters parses /proc/net/dev.
func ReadNetCounters() (map[string]NetCounters, error) {
	f, err := os.Open("/proc/net/dev")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]NetCounters{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if !strings.Contains(line, ":") {
			continue
		}
		parts := strings.SplitN(line, ":", 2)
		name := strings.TrimSpace(parts[0])
		if name == "" || name == "Inter-|" || name == "face" {
			continue
		}
		fields := strings.Fields(parts[1])
		if len(fields) < 16 {
			continue
		}
		atoi := func(i int) uint64 { v, _ := strconv.ParseUint(fields[i], 10, 64); return v }
		out[name] = NetCounters{
			RxBytes: atoi(0), RxPackets: atoi(1), RxErrors: atoi(2), RxDropped: atoi(3),
			TxBytes: atoi(8), TxPackets: atoi(9), TxErrors: atoi(10), TxDropped: atoi(11),
		}
	}
	return out, sc.Err()
}

// ReadTemperatures scans hwmon for usable temperature inputs.
// Missing sensors return an empty slice, never fabricated values.
func ReadTemperatures() []Temperature {
	dirs, err := filepath.Glob("/sys/class/hwmon/hwmon*/")
	if err != nil {
		return nil
	}
	var out []Temperature
	for _, dir := range dirs {
		chip := strings.TrimSpace(readSmallFile(filepath.Join(dir, "name")))
		inputs, _ := filepath.Glob(filepath.Join(dir, "temp*_input"))
		for _, in := range inputs {
			raw := strings.TrimSpace(readSmallFile(in))
			if raw == "" {
				continue
			}
			milli, err := strconv.ParseInt(raw, 10, 64)
			if err != nil {
				continue
			}
			c := float64(milli) / 1000
			if c < -40 || c > 150 {
				continue
			}
			base := strings.TrimSuffix(filepath.Base(in), "_input")
			label := strings.TrimSpace(readSmallFile(filepath.Join(dir, base+"_label")))
			if label == "" {
				label = strings.ToUpper(base)
			}
			out = append(out, Temperature{
				Name: base, Label: label, Celsius: round1(c), Chip: chip,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Chip == out[j].Chip {
			return out[i].Label < out[j].Label
		}
		return out[i].Chip < out[j].Chip
	})
	return out
}

func readSmallFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil || len(data) > 4096 {
		return ""
	}
	return string(data)
}

// TinyFileString reads a single sysfs file, returning "" on error.
func TinyFileString(path string) string { return strings.TrimSpace(readSmallFile(path)) }

// DiskUsage returns total, used and free bytes for a mounted path.
func DiskUsage(path string) (total, used, free uint64, err error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, 0, 0, err
	}
	bs := uint64(st.Bsize)
	total = st.Blocks * bs
	free = st.Bavail * bs
	if total >= free {
		used = total - st.Bfree*bs
	}
	return total, used, free, nil
}

// ProcessList returns the current process table. CPUPercent is filled by the
// monitoring collector using deltas; it is zero here.
func ProcessList(limit int) ([]Process, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	procs := make([]Process, 0, 128)
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		p, err := readProcess(pid)
		if err != nil {
			continue // process exited while scanning
		}
		procs = append(procs, p)
	}
	// Sort by memory usage as a stable default.
	sort.Slice(procs, func(i, j int) bool { return procs[i].MemoryMB > procs[j].MemoryMB })
	if limit > 0 && len(procs) > limit {
		procs = procs[:limit]
	}
	return procs, nil
}

func readProcess(pid int) (Process, error) {
	base := filepath.Join("/proc", strconv.Itoa(pid))
	data, err := os.ReadFile(filepath.Join(base, "stat"))
	if err != nil {
		return Process{}, err
	}
	// comm may contain spaces and parentheses; split around the last ')'.
	s := string(data)
	open := strings.Index(s, "(")
	closeIdx := strings.LastIndex(s, ")")
	if open < 0 || closeIdx < open {
		return Process{}, errors.New("malformed stat")
	}
	p := Process{PID: pid, Name: s[open+1 : closeIdx]}
	rest := strings.Fields(s[closeIdx+1:])
	if len(rest) < 22 {
		return Process{}, errors.New("short stat")
	}
	p.State = rest[0]
	p.PPID, _ = strconv.Atoi(rest[1])
	utime, _ := strconv.ParseUint(rest[11], 10, 64)
	stime, _ := strconv.ParseUint(rest[12], 10, 64)
	// utime+stime are in jiffies (typically 100 Hz).
	const hz = 100
	cpuSeconds := float64(utime+stime) / hz
	p.StartedAt = cpuSecondsLabel(cpuSeconds)
	rssPages, _ := strconv.ParseUint(rest[21], 10, 64)
	p.MemoryMB = round1(float64(rssPages) * float64(os.Getpagesize()) / (1 << 20))
	if cmd, err := os.ReadFile(filepath.Join(base, "cmdline")); err == nil && len(cmd) > 0 {
		p.Command = strings.TrimSpace(strings.ReplaceAll(string(cmd), "\x00", " "))
		if len(p.Command) > 256 {
			p.Command = p.Command[:256]
		}
	}
	if st, err := os.Stat(base); err == nil {
		_ = st
	}
	// Read owner from /proc/<pid>/status (Uid line).
	if status, err := os.ReadFile(filepath.Join(base, "status")); err == nil {
		for _, line := range strings.Split(string(status), "\n") {
			if strings.HasPrefix(line, "Uid:") {
				fields := strings.Fields(line)
				if len(fields) >= 2 {
					p.User = uidName(fields[1])
				}
				break
			}
		}
	}
	return p, nil
}

func cpuSecondsLabel(seconds float64) string {
	// Interpreted by the collector; exposed as total CPU seconds consumed.
	return strconv.FormatFloat(round1(seconds), 'f', 1, 64) + "s"
}

func uidName(uid string) string {
	data, err := os.ReadFile("/etc/passwd")
	if err != nil {
		return uid
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Split(line, ":")
		if len(fields) > 2 && fields[2] == uid {
			return fields[0]
		}
	}
	return uid
}

// ReadHostname returns the kernel hostname.
func ReadHostname() string {
	h, err := os.Hostname()
	if err != nil {
		return "unknown"
	}
	return h
}

// OSRelease parses /etc/os-release into a map.
func OSRelease() map[string]string {
	out := map[string]string{}
	data, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		out[k] = strings.Trim(v, `"'`)
	}
	return out
}

// CPUModel returns the first processor model name and core count.
func CPUModel() (string, int) {
	data, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return "", 0
	}
	model := ""
	cores := 0
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "processor") {
			cores++
		}
		if model == "" && strings.HasPrefix(line, "model name") {
			if _, v, ok := strings.Cut(line, ":"); ok {
				model = strings.TrimSpace(v)
			}
		}
	}
	return model, cores
}

// KernelVersion returns the running kernel release.
func KernelVersion() string {
	if b, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		return strings.TrimSpace(string(b))
	}
	return "unknown"
}

// Architecture returns the machine architecture.
func Architecture() string {
	b, err := os.ReadFile("/proc/sys/kernel/arch")
	if err == nil && strings.TrimSpace(string(b)) != "" {
		return strings.TrimSpace(string(b))
	}
	var uts syscall.Utsname
	if err := syscall.Uname(&uts); err == nil {
		return charsToString(uts.Machine[:])
	}
	return "unknown"
}

func charsToString(ca []int8) string {
	b := make([]byte, 0, len(ca))
	for _, c := range ca {
		if c == 0 {
			break
		}
		b = append(b, byte(c))
	}
	return string(b)
}

// round1 rounds to one decimal place for display-friendly numbers.
func round1(v float64) float64 {
	return float64(int64(v*10+0.5)) / 10
}

// Round1 is exported for collectors.
func Round1(v float64) float64 { return round1(v) }
