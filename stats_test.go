package main

import (
	"math"
	"strings"
	"testing"
)

// --- console v2: system stats, :chat, saved logs, folders ---

func TestParseMeminfo(t *testing.T) {
	text := "MemTotal:        8000000 kB\nMemFree:          500000 kB\nMemAvailable:    3000000 kB\nSwapTotal:       2000000 kB\nSwapFree:        1500000 kB\n"
	total, used, swapTotal, swapUsed := parseMeminfo(text)
	if total != 8000000*1024 || used != 5000000*1024 || swapTotal != 2000000*1024 || swapUsed != 500000*1024 {
		t.Errorf("got %d %d %d %d", total, used, swapTotal, swapUsed)
	}

	// Old kernels have no MemAvailable: free + buffers + cache count as available.
	old := "MemTotal: 1000 kB\nMemFree: 100 kB\nBuffers: 50 kB\nCached: 150 kB\n"
	total, used, _, _ = parseMeminfo(old)
	if total != 1000*1024 || used != 700*1024 {
		t.Errorf("fallback: got %d %d", total, used)
	}
}

func TestParseProcStat(t *testing.T) {
	got, ok := parseProcStat("cpu  100 0 50 800 50 0 0 0 0 0\ncpu0 1 2 3 4 5 6 7 8 9 10\n")
	if !ok || got.total != 1000 || got.idle != 850 {
		t.Errorf("got %+v, %v", got, ok)
	}
	if _, ok := parseProcStat("cpu a b c d e f\n"); ok {
		t.Error("garbage should not parse")
	}
	if _, ok := parseProcStat("nothing here"); ok {
		t.Error("no cpu line should not parse")
	}
}

func TestParseCPTime(t *testing.T) {
	got, ok := parseCPTime("100 0 50 10 840\n")
	if !ok || got.total != 1000 || got.idle != 840 {
		t.Errorf("got %+v, %v", got, ok)
	}
	if _, ok := parseCPTime("1 2 3"); ok {
		t.Error("too few numbers should not parse")
	}
}

func TestCPUPercent(t *testing.T) {
	prev := cpuTimes{total: 1000, idle: 850}
	tests := []struct {
		cur  cpuTimes
		want float64
	}{
		{cpuTimes{total: 2000, idle: 1350}, 50},
		{cpuTimes{total: 2000, idle: 1850}, 0},
		{cpuTimes{total: 2000, idle: 850}, 100},
		{cpuTimes{total: 1000, idle: 850}, -1}, // no time has passed
		{cpuTimes{total: 900, idle: 800}, -1},  // counters went backwards
	}
	for _, tt := range tests {
		if got := cpuPercent(prev, tt.cur); math.Abs(got-tt.want) > 1e-9 {
			t.Errorf("cpuPercent(%+v) = %v, want %v", tt.cur, got, tt.want)
		}
	}
}

func TestParseFreeBSDMemory(t *testing.T) {
	total, used := parseFreeBSDMemory("8589934592\n4096\n100000\n200000\n")
	if total != 8589934592 || used != 8589934592-300000*4096 {
		t.Errorf("got %d %d", total, used)
	}
	if total, used := parseFreeBSDMemory("1 2"); total != 0 || used != 0 {
		t.Errorf("too little data should give zeros, got %d %d", total, used)
	}
}

func TestParseSwapinfo(t *testing.T) {
	one := "Device          1K-blocks     Used    Avail Capacity\n/dev/ada0p3       8388608     1024  8387584     0%\n"
	if total, used := parseSwapinfo(one); total != 8388608*1024 || used != 1024*1024 {
		t.Errorf("one device: got %d %d", total, used)
	}
	two := "Device          1K-blocks     Used    Avail Capacity\n/dev/ada0p3 1000 100 900 10%\n/dev/ada1p3 1000 200 800 20%\nTotal 2000 300 1700 15%\n"
	if total, used := parseSwapinfo(two); total != 2000*1024 || used != 300*1024 {
		t.Errorf("two devices: got %d %d", total, used)
	}
	if total, used := parseSwapinfo(""); total != 0 || used != 0 {
		t.Errorf("no swap: got %d %d", total, used)
	}
}

func TestParseNvidiaSmi(t *testing.T) {
	gpus := parseNvidiaSmi("NVIDIA GeForce RTX 3060, 45, 3100, 12288\n\nNVIDIA Tesla, [N/A], 10, 20\n")
	if len(gpus) != 2 {
		t.Fatalf("got %d gpus: %+v", len(gpus), gpus)
	}
	if gpus[0].Name != "NVIDIA GeForce RTX 3060" || gpus[0].Util != 45 || gpus[0].MemUsed != 3100<<20 || gpus[0].MemTotal != 12288<<20 {
		t.Errorf("first gpu: %+v", gpus[0])
	}
	if gpus[1].Util != -1 {
		t.Errorf("an unknown utilization should be -1, got %v", gpus[1].Util)
	}
	if got := parseNvidiaSmi("garbage"); len(got) != 0 {
		t.Errorf("got %+v", got)
	}
}

func TestTextBar(t *testing.T) {
	if got := textBar(0.5, 10); strings.Count(got, "█") != 5 || strings.Count(got, "░") != 5 {
		t.Errorf("got %q", got)
	}
	if got := textBar(0, 4); got != "░░░░" {
		t.Errorf("got %q", got)
	}
	if got := textBar(7, 4); got != "████" {
		t.Errorf("above 1 should clamp, got %q", got)
	}
}

func TestSystemStatsReport(t *testing.T) {
	s := SystemStats{
		CPU: 50, Cores: 4,
		MemTotal: 8 << 30, MemUsed: 4 << 30,
		SwapTotal: 2 << 30, SwapUsed: 1 << 30,
		GPUs: []GPUStat{{Name: "Test GPU", Util: 30, MemUsed: 1 << 30, MemTotal: 4 << 30}},
	}
	report := strings.Join(s.Lines(10), "\n")
	for _, want := range []string{"CPU", "RAM", "Swap", "GPU", "VRAM", "Test GPU", "50%", "4 cores"} {
		if !strings.Contains(report, want) {
			t.Errorf("the report should mention %q:\n%s", want, report)
		}
	}

	bare := strings.Join((SystemStats{CPU: -1}).Lines(10), "\n")
	for _, want := range []string{"CPU   not available", "not detected", "Swap  none"} {
		if !strings.Contains(bare, want) {
			t.Errorf("the bare report should mention %q:\n%s", want, bare)
		}
	}

	inline := s.Inline()
	if !strings.Contains(inline, "CPU 50%") || !strings.Contains(inline, "RAM 50%") || !strings.Contains(inline, "GPU 30%") {
		t.Errorf("unexpected inline text %q", inline)
	}
}
