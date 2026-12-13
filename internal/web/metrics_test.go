package web

import "testing"

func TestMetricsCollectorSampleReturnsDetachedSeriesCopies(t *testing.T) {
	c := &metricsCollector{
		cpuPercent:     12.5,
		cpuSeries:      []float64{1, 2},
		ramSeries:      []float64{3, 4},
		swapSeries:     []float64{5, 6},
		rssSeries:      []float64{7, 8},
		maxSamples:     8,
		sampleInterval: 2,
	}

	snapshot := c.sample()
	cpuSeries, ok := snapshot["cpu_series"].([]float64)
	if !ok {
		t.Fatalf("expected cpu_series slice, got %#v", snapshot["cpu_series"])
	}
	ramSeries, ok := snapshot["ram_series"].([]float64)
	if !ok {
		t.Fatalf("expected ram_series slice, got %#v", snapshot["ram_series"])
	}
	swapSeries, ok := snapshot["swap_series"].([]float64)
	if !ok {
		t.Fatalf("expected swap_series slice, got %#v", snapshot["swap_series"])
	}
	rssSeries, ok := snapshot["process_rss_series_bytes"].([]float64)
	if !ok {
		t.Fatalf("expected rss series slice, got %#v", snapshot["process_rss_series_bytes"])
	}

	cpuSeries[0] = 999
	ramSeries[0] = 999
	swapSeries[0] = 999
	rssSeries[0] = 999

	if c.cpuSeries[0] == 999 || c.ramSeries[0] == 999 || c.swapSeries[0] == 999 || c.rssSeries[0] == 999 {
		t.Fatalf("expected snapshot mutation not to affect collector state: %#v %#v %#v %#v", c.cpuSeries, c.ramSeries, c.swapSeries, c.rssSeries)
	}
}

func TestMetricsLinuxIOAndMemory(t *testing.T) {
	some, full := parseIOPressure("some avg10=1.35 avg60=2.00 total=12000\nfull avg10=0.12 avg60=0.40 total=9000\n")
	if some != 1.35 || full != 0.12 {
		t.Fatalf("PSI avg10 = %g/%g, want 1.35/0.12", some, full)
	}
	some, full = parseIOPressure("some avg10=NaN\nfull avg10=101\n")
	if some != -1 || full != -1 {
		t.Fatalf("invalid PSI should be unavailable, got %g/%g", some, full)
	}
	fields := parseMemInfo("MemTotal: 400 kB\nMemAvailable: 100 kB\nBuffers: 10 kB\nCached: 40 kB\nSReclaimable: 15 kB\nShmem: 5 kB\n")
	if cache := bufferCacheBytes(fields); cache != 60*1024 {
		t.Fatalf("cache = %d bytes, want %d", cache, 60*1024)
	}
	if ram := memoryUsage(fields, "MemTotal", "MemAvailable"); ram.percent != 75 {
		t.Fatalf("RAM = %#v, want 75%%", ram)
	}
	if swap := memoryUsage(fields, "SwapTotal", "SwapFree"); swap.percent != -1 {
		t.Fatalf("no swap should be unavailable, got %#v", swap)
	}
}
