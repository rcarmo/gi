package web

import (
	"math"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

type metricsCollector struct {
	mu             sync.Mutex
	prevIdleTime   uint64
	prevTotalTime  uint64
	cpuPercent     float64
	cpuSeries      []float64
	ramSeries      []float64
	swapSeries     []float64
	rssSeries      []float64
	cacheSeries    []float64
	ioSomeSeries   []float64
	ioFullSeries   []float64
	maxSamples     int
	sampleInterval time.Duration
	lastSample     time.Time
}

var collector = &metricsCollector{
	maxSamples:     30,
	sampleInterval: 2 * time.Second,
}

func (s *Server) handleSystemMetrics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, collector.sample())
}

func (c *metricsCollector) sample() map[string]any {
	cpuIdle, cpuTotal, cpuOK := readCPUTotals()
	mem, _ := os.ReadFile("/proc/meminfo")
	fields := parseMemInfo(string(mem))
	ram := memoryUsage(fields, "MemTotal", "MemAvailable")
	swap := memoryUsage(fields, "SwapTotal", "SwapFree")
	cache := bufferCacheBytes(fields)
	pressure, _ := os.ReadFile("/proc/pressure/io")
	ioSome, ioFull := parseIOPressure(string(pressure))
	rss := readRSS()

	var memStats runtime.MemStats
	runtime.ReadMemStats(&memStats)

	c.mu.Lock()
	cpu := c.readCPUFromTotals(cpuIdle, cpuTotal, cpuOK)
	c.cpuSeries = pushSample(c.cpuSeries, cpu, c.maxSamples)
	if ram.percent >= 0 {
		c.ramSeries = pushSample(c.ramSeries, ram.percent, c.maxSamples)
	}
	if cache > 0 {
		c.cacheSeries = pushSample(c.cacheSeries, float64(cache), c.maxSamples)
	}
	if ioSome >= 0 {
		c.ioSomeSeries = pushSample(c.ioSomeSeries, ioSome, c.maxSamples)
	}
	if ioFull >= 0 {
		c.ioFullSeries = pushSample(c.ioFullSeries, ioFull, c.maxSamples)
	}
	if swap.percent >= 0 {
		c.swapSeries = pushSample(c.swapSeries, swap.percent, c.maxSamples)
	}
	c.rssSeries = pushSample(c.rssSeries, float64(rss), c.maxSamples)
	c.lastSample = time.Now()
	cpuSeries := append([]float64(nil), c.cpuSeries...)
	ramSeries := append([]float64(nil), c.ramSeries...)
	swapSeries := append([]float64(nil), c.swapSeries...)
	rssSeries := append([]float64(nil), c.rssSeries...)
	cacheSeries := append([]float64(nil), c.cacheSeries...)
	ioSomeSeries := append([]float64(nil), c.ioSomeSeries...)
	ioFullSeries := append([]float64(nil), c.ioFullSeries...)
	sampleIntervalMS := int(c.sampleInterval.Milliseconds())
	c.mu.Unlock()

	return map[string]any{
		"cpu_percent":                    cpu,
		"ram_percent":                    nilIfNeg(ram.percent),
		"swap_percent":                   nilIfNeg(swap.percent),
		"buffer_cache_bytes":             cache,
		"buffer_cache_series_bytes":      cacheSeries,
		"io_pressure_some_percent":       nilIfNeg(ioSome),
		"io_pressure_full_percent":       nilIfNeg(ioFull),
		"io_pressure_some_series":        ioSomeSeries,
		"io_pressure_full_series":        ioFullSeries,
		"cpu_series":                     cpuSeries,
		"ram_series":                     ramSeries,
		"swap_series":                    swapSeries,
		"process_rss_series_bytes":       rssSeries,
		"process_heap_used_series_bytes": []float64{float64(memStats.HeapAlloc)},
		"swap_total_bytes":               swap.totalBytes,
		"swap_used_bytes":                swap.usedBytes,
		"sample_interval_ms":             sampleIntervalMS,
		"platform":                       runtime.GOOS,
		"process_memory": map[string]any{
			"rss_bytes":        rss,
			"heap_total_bytes": memStats.HeapSys,
			"heap_used_bytes":  memStats.HeapAlloc,
		},
	}
}

func readCPUTotals() (idle uint64, total uint64, ok bool) {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, 0, false
	}
	line := strings.SplitN(string(data), "\n", 2)[0]
	fields := strings.Fields(line)
	if len(fields) < 5 || fields[0] != "cpu" {
		return 0, 0, false
	}
	// Linux includes guest and guest_nice in user and nice already.
	for i, f := range fields[1:min(len(fields), 9)] {
		v, _ := strconv.ParseUint(f, 10, 64)
		total += v
		if i == 3 {
			idle = v
		}
	}
	return idle, total, true
}

func (c *metricsCollector) readCPUFromTotals(idle, total uint64, ok bool) float64 {
	if !ok {
		return c.cpuPercent
	}
	if c.prevTotalTime > 0 && total > c.prevTotalTime && idle >= c.prevIdleTime {
		deltaTotal := total - c.prevTotalTime
		deltaIdle := min(deltaTotal, idle-c.prevIdleTime)
		c.cpuPercent = round2(100.0 * float64(deltaTotal-deltaIdle) / float64(deltaTotal))
	}
	c.prevTotalTime = total
	c.prevIdleTime = idle
	return c.cpuPercent
}

type memInfo struct {
	percent    float64
	totalBytes uint64
	usedBytes  uint64
}

func memoryUsage(fields map[string]uint64, totalKey, freeKey string) memInfo {
	total := fields[totalKey]
	free, ok := fields[freeKey]
	if total == 0 || !ok {
		return memInfo{percent: -1}
	}
	used := total - min(total, free)
	return memInfo{
		percent:    round2(100.0 * float64(used) / float64(total)),
		totalBytes: total * 1024,
		usedBytes:  used * 1024,
	}
}

func bufferCacheBytes(fields map[string]uint64) uint64 {
	cache := fields["Buffers"] + fields["Cached"] + fields["SReclaimable"]
	return (cache - min(cache, fields["Shmem"])) * 1024
}

// Linux PSI avg10 is time stalled, not device utilisation. An absent row is not a zero-valued reading.
func parseIOPressure(data string) (some, full float64) {
	some, full = -1, -1
	for _, line := range strings.Split(data, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		for _, field := range fields[1:] {
			raw, ok := strings.CutPrefix(field, "avg10=")
			if !ok {
				continue
			}
			v, err := strconv.ParseFloat(raw, 64)
			if err != nil || math.IsNaN(v) || v < 0 || v > 100 {
				break
			}
			switch fields[0] {
			case "some":
				some = v
			case "full":
				full = v
			}
			break
		}
	}
	return some, full
}

func readRSS() uint64 {
	data, err := os.ReadFile("/proc/self/statm")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(data))
	if len(fields) < 2 {
		return 0
	}
	pages, _ := strconv.ParseUint(fields[1], 10, 64)
	return pages * uint64(os.Getpagesize())
}

func parseMemInfo(data string) map[string]uint64 {
	m := make(map[string]uint64)
	for _, line := range strings.Split(data, "\n") {
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.TrimSpace(parts[0])
		val := strings.TrimSpace(parts[1])
		val = strings.TrimSuffix(val, " kB")
		if v, err := strconv.ParseUint(strings.TrimSpace(val), 10, 64); err == nil {
			m[key] = v
		}
	}
	return m
}

func pushSample(series []float64, value float64, max int) []float64 {
	series = append(series, value)
	if len(series) > max {
		series = series[len(series)-max:]
	}
	return series
}

func round2(v float64) float64 {
	return float64(int(v*100)) / 100
}

func nilIfNeg(v float64) any {
	if v < 0 {
		return nil
	}
	return v
}
