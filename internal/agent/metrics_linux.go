//go:build linux

package agent

import (
	"bufio"
	"context"
	"os"
)

// Collect reads /proc/stat, /proc/meminfo, and /proc/net/dev on Linux to compute HostMetrics.
func (m *MetricsCollector) Collect(_ context.Context) HostMetrics {
	m.readMu.Lock()
	if m.procReader == nil {
		m.procReader = bufio.NewReaderSize(nil, 4096)
	}
	br := m.procReader

	var cpuIdle, cpuTotal uint64
	var hasCPU bool
	if f, err := os.Open("/proc/stat"); err == nil {
		br.Reset(f)
		cpuIdle, cpuTotal, hasCPU = parseProcStatReader(br)
		_ = f.Close()
	}

	var memPercent float64
	if f, err := os.Open("/proc/meminfo"); err == nil {
		br.Reset(f)
		if pct, ok := parseProcMeminfoReader(br); ok {
			memPercent = pct
		}
		_ = f.Close()
	}

	var nicRx, nicTx uint64
	var hasNIC bool
	if f, err := os.Open("/proc/net/dev"); err == nil {
		br.Reset(f)
		nicRx, nicTx, hasNIC = parseProcNetDevReader(br)
		_ = f.Close()
	}
	m.readMu.Unlock()

	return m.updateFromSamples(cpuIdle, cpuTotal, hasCPU, memPercent, nicRx, nicTx, hasNIC)
}
