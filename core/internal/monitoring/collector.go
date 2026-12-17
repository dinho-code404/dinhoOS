// Package monitoring samples real Linux system metrics.
//
// No value in this package is fabricated: if a sensor or counter is missing,
// the corresponding field is empty or zero and consumers display it as
// unavailable.
package monitoring

import (
	"context"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/dinhoos/dinhoos/core/internal/platform"
)

// HistoryLength is the number of samples retained (1 hour at 2s intervals).
const HistoryLength = 1800

// DiskUsage is usage for one mounted path.
type DiskUsage struct {
	Path        string  `json:"path"`
	TotalBytes  uint64  `json:"totalBytes"`
	UsedBytes   uint64  `json:"usedBytes"`
	FreeBytes   uint64  `json:"freeBytes"`
	UsedPercent float64 `json:"usedPercent"`
}

// NetworkRate is aggregate throughput and totals.
type NetworkRate struct {
	RxBytesPerSec float64 `json:"rxBytesPerSec"`
	TxBytesPerSec float64 `json:"txBytesPerSec"`
	TotalRxBytes  uint64  `json:"totalRxBytes"`
	TotalTxBytes  uint64  `json:"totalTxBytes"`
}

// CPUInfo describes processor capacity and current utilization.
type CPUInfo struct {
	Model        string  `json:"model"`
	Cores        int     `json:"cores"`
	UsagePercent float64 `json:"usagePercent"`
	LoadOne      float64 `json:"loadOne"`
	LoadFive     float64 `json:"loadFive"`
	LoadFifteen  float64 `json:"loadFifteen"`
}

// Snapshot is one point-in-time metric sample.
type Snapshot struct {
	Timestamp     time.Time               `json:"timestamp"`
	Hostname      string                  `json:"hostname"`
	OS            string                  `json:"os"`
	Kernel        string                  `json:"kernel"`
	Architecture  string                  `json:"architecture"`
	UptimeSeconds float64                 `json:"uptimeSeconds"`
	CPU           CPUInfo                 `json:"cpu"`
	Memory        platform.MemoryStats    `json:"memory"`
	Disk          []DiskUsage             `json:"disk"`
	Network       NetworkRate             `json:"network"`
	Interfaces    map[string]NetInterface `json:"interfaces"`
	Temperatures  []platform.Temperature  `json:"temperatures"`
	ProcessCount  int                     `json:"processCount"`
	RunningProcs  int                     `json:"runningProcesses"`
}

// NetInterface combines counters with rates for one interface.
type NetInterface struct {
	Name          string  `json:"name"`
	RxBytes       uint64  `json:"rxBytes"`
	TxBytes       uint64  `json:"txBytes"`
	RxBytesPerSec float64 `json:"rxBytesPerSec"`
	TxBytesPerSec float64 `json:"txBytesPerSec"`
	Errors        uint64  `json:"errors"`
	Dropped       uint64  `json:"dropped"`
}

// Collector runs a sampling loop and keeps a bounded history.
type Collector struct {
	logger    *slog.Logger
	interval  time.Duration
	diskPaths []string
	maxProcs  int

	mu       sync.RWMutex
	latest   Snapshot
	history  []Snapshot
	prevCPU  platform.CPUStats
	prevNet  map[string]platform.NetCounters
	prevTime time.Time
	procCPU  map[int]procCPU
	started  bool

	subMu     sync.Mutex
	subs      map[chan Snapshot]struct{}
	now       func() time.Time
}

type procCPU struct {
	ticks uint64
	at    time.Time
}

// NewCollector creates a collector. diskPaths should contain mount points to
// report; duplicates are removed.
func NewCollector(logger *slog.Logger, interval time.Duration, diskPaths []string) *Collector {
	if interval <= 0 {
		interval = 2 * time.Second
	}
	seen := map[string]bool{}
	var paths []string
	for _, p := range diskPaths {
		if p != "" && !seen[p] {
			seen[p] = true
			paths = append(paths, p)
		}
	}
	if len(paths) == 0 {
		paths = []string{"/"}
	}
	return &Collector{
		logger:    logger,
		interval:  interval,
		diskPaths: paths,
		maxProcs:  512,
		prevNet:   map[string]platform.NetCounters{},
		procCPU:   map[int]procCPU{},
		subs:      map[chan Snapshot]struct{}{},
		now:       func() time.Time { return time.Now().UTC() },
	}
}

// SetClock overrides the clock for tests.
func (c *Collector) SetClock(fn func() time.Time) { c.now = fn }

// Start samples immediately and then on the configured interval until ctx is
// cancelled. It is safe to call once.
func (c *Collector) Start(ctx context.Context) {
	c.mu.Lock()
	if c.started {
		c.mu.Unlock()
		return
	}
	c.started = true
	c.mu.Unlock()

	c.Sample()
	ticker := time.NewTicker(c.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.Sample()
		}
	}
}

// Sample takes one measurement synchronously and broadcasts it.
func (c *Collector) Sample() Snapshot {
	now := c.now()
	snap := Snapshot{Timestamp: now}

	// CPU: usage requires a delta between two samples.
	cpuStats, err := platform.ReadCPUStats()
	if err == nil {
		c.mu.RLock()
		prev := c.prevCPU
		c.mu.RUnlock()
		var usage float64
		if prev.Total > 0 && cpuStats.Total > prev.Total {
			totalDelta := cpuStats.Total - prev.Total
			idleDelta := cpuStats.Idle - prev.Idle
			if totalDelta > 0 {
				usage = (1 - float64(idleDelta)/float64(totalDelta)) * 100
			}
		} else if cpuStats.Total > 0 {
			usage = (1 - float64(cpuStats.Idle)/float64(cpuStats.Total)) * 100
		}
		if usage < 0 {
			usage = 0
		}
		if usage > 100 {
			usage = 100
		}
		snap.CPU.UsagePercent = platform.Round1(usage)
		c.mu.Lock()
		c.prevCPU = cpuStats
		c.mu.Unlock()
	}

	if model, cores := platform.CPUModel(); cores > 0 {
		snap.CPU.Model = model
		snap.CPU.Cores = cores
	}
	if load, err := platform.ReadLoadAvg(); err == nil {
		snap.CPU.LoadOne = load.One
		snap.CPU.LoadFive = load.Five
		snap.CPU.LoadFifteen = load.Fifteen
		snap.RunningProcs = load.Running
		snap.ProcessCount = load.Total
	}
	if mem, err := platform.ReadMemory(); err == nil {
		snap.Memory = mem
	}
	if up, err := platform.ReadUptime(); err == nil {
		snap.UptimeSeconds = platform.Round1(up.Seconds())
	}
	snap.Hostname = platform.ReadHostname()
	osr := platform.OSRelease()
	snap.OS = osr["PRETTY_NAME"]
	if snap.OS == "" {
		snap.OS = osr["NAME"]
	}
	snap.Kernel = platform.KernelVersion()
	snap.Architecture = platform.Architecture()
	snap.Temperatures = platform.ReadTemperatures()

	// Network counters and rates.
	nowNet, netErr := platform.ReadNetCounters()
	c.mu.RLock()
	prevNet := c.prevNet
	prevTime := c.prevTime
	c.mu.RUnlock()
	elapsed := now.Sub(prevTime).Seconds()
	snap.Interfaces = map[string]NetInterface{}
	var rxTotal, txTotal uint64
	if netErr == nil {
		names := make([]string, 0, len(nowNet))
		for name := range nowNet {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			cur := nowNet[name]
			iface := NetInterface{
				Name: name, RxBytes: cur.RxBytes, TxBytes: cur.TxBytes,
				Errors: cur.RxErrors + cur.TxErrors,
				Dropped: cur.RxDropped + cur.TxDropped,
			}
			if p, ok := prevNet[name]; ok && elapsed > 0 {
				if cur.RxBytes >= p.RxBytes {
					iface.RxBytesPerSec = platform.Round1(float64(cur.RxBytes-p.RxBytes) / elapsed)
				}
				if cur.TxBytes >= p.TxBytes {
					iface.TxBytesPerSec = platform.Round1(float64(cur.TxBytes-p.TxBytes) / elapsed)
				}
			}
			snap.Interfaces[name] = iface
			if isPhysicalIface(name) {
				rxTotal += cur.RxBytes
				txTotal += cur.TxBytes
				snap.Network.RxBytesPerSec += iface.RxBytesPerSec
				snap.Network.TxBytesPerSec += iface.TxBytesPerSec
			}
		}
		snap.Network.RxBytesPerSec = platform.Round1(snap.Network.RxBytesPerSec)
		snap.Network.TxBytesPerSec = platform.Round1(snap.Network.TxBytesPerSec)
		snap.Network.TotalRxBytes = rxTotal
		snap.Network.TotalTxBytes = txTotal
		c.mu.Lock()
		c.prevNet = nowNet
		c.mu.Unlock()
	}

	// Disk usage per configured mount point.
	for _, p := range c.diskPaths {
		total, used, free, err := platform.DiskUsage(p)
		if err != nil || total == 0 {
			continue
		}
		snap.Disk = append(snap.Disk, DiskUsage{
			Path: p, TotalBytes: total, UsedBytes: used, FreeBytes: free,
			UsedPercent: platform.Round1(float64(used) / float64(total) * 100),
		})
	}

	c.mu.Lock()
	c.prevTime = now
	c.latest = snap
	c.history = append(c.history, snap)
	if len(c.history) > HistoryLength {
		// Trim in chunks to avoid per-sample copying.
		c.history = append([]Snapshot(nil), c.history[len(c.history)-HistoryLength:]...)
	}
	c.mu.Unlock()

	c.broadcast(snap)
	return snap
}

// Latest returns the most recent sample (zero value before the first sample).
func (c *Collector) Latest() Snapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.latest
}

// History returns samples newer than since, down-sampled to at most max points.
func (c *Collector) History(since time.Time, max int) []Snapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	var out []Snapshot
	for _, s := range c.history {
		if s.Timestamp.After(since) || s.Timestamp.Equal(since) {
			out = append(out, s)
		}
	}
	if max > 0 && len(out) > max {
		step := float64(len(out)) / float64(max)
		sampled := make([]Snapshot, 0, max)
		for i := 0; i < max; i++ {
			idx := int(float64(i) * step)
			if idx >= len(out) {
				idx = len(out) - 1
			}
			sampled = append(sampled, out[idx])
		}
		out = sampled
	}
	return out
}

// Subscribe returns a channel of samples and an unsubscribe function.
func (c *Collector) Subscribe() (<-chan Snapshot, func()) {
	ch := make(chan Snapshot, 1)
	c.subMu.Lock()
	c.subs[ch] = struct{}{}
	c.subMu.Unlock()
	return ch, func() {
		c.subMu.Lock()
		if _, ok := c.subs[ch]; ok {
			delete(c.subs, ch)
			close(ch)
		}
		c.subMu.Unlock()
	}
}

func (c *Collector) broadcast(s Snapshot) {
	c.subMu.Lock()
	defer c.subMu.Unlock()
	for ch := range c.subs {
		select {
		case ch <- s:
		default: // slow consumer: drop this sample rather than block sampling
		}
	}
}

// Processes returns the current process table with CPU percentages computed
// from the previous sample.
func (c *Collector) Processes(limit int) ([]platform.Process, error) {
	procs, err := platform.ProcessList(0)
	if err != nil {
		return nil, err
	}
	now := c.now()
	c.mu.RLock()
	prev := make(map[int]procCPU, len(c.procCPU))
	for k, v := range c.procCPU {
		prev[k] = v
	}
	prevTime := c.prevTime
	c.mu.RUnlock()

	// Total CPU jiffies delta for the window.
	cpuStats, _ := platform.ReadCPUStats()
	c.mu.RLock()
	prevCPU := c.prevCPU
	c.mu.RUnlock()
	var totalDelta uint64
	if cpuStats.Total > prevCPU.Total && prevCPU.Total > 0 {
		totalDelta = cpuStats.Total - prevCPU.Total
	}
	_ = prevTime

	newSamples := make(map[int]procCPU, len(procs))
	for i := range procs {
		ticks := procTicks(procs[i].PID)
		newSamples[procs[i].PID] = procCPU{ticks: ticks, at: now}
		if old, ok := prev[procs[i].PID]; ok && totalDelta > 0 && ticks >= old.ticks {
			procs[i].CPUPercent = platform.Round1(float64(ticks-old.ticks) / float64(totalDelta) * 100)
		}
	}
	c.mu.Lock()
	c.procCPU = newSamples
	c.mu.Unlock()

	sort.Slice(procs, func(i, j int) bool {
		if procs[i].CPUPercent == procs[j].CPUPercent {
			return procs[i].MemoryMB > procs[j].MemoryMB
		}
		return procs[i].CPUPercent > procs[j].CPUPercent
	})
	if limit > 0 && len(procs) > limit {
		procs = procs[:limit]
	}
	return procs, nil
}

func isPhysicalIface(name string) bool {
	if name == "lo" {
		return false
	}
	for _, prefix := range []string{"veth", "docker", "br-", "virbr", "tun", "tap", "wg", "tailscale"} {
		if len(name) >= len(prefix) && name[:len(prefix)] == prefix {
			return false
		}
	}
	return true
}
