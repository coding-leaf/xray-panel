package agent

import (
	"bufio"
	"bytes"
	"io"
	"math"
	"strings"
	"sync"
)

type cpuSample struct {
	valid bool
	idle  uint64
	total uint64
}

type nicSample struct {
	valid bool
	rx    uint64
	tx    uint64
}

// MetricsCollector gathers host CPU, memory, and primary NIC byte deltas.
type MetricsCollector struct {
	mu         sync.Mutex
	prevCPU    cpuSample
	prevNIC    nicSample
	readMu     sync.Mutex
	procReader *bufio.Reader
}

// NewMetricsCollector creates a new MetricsCollector.
func NewMetricsCollector() *MetricsCollector {
	return &MetricsCollector{
		procReader: bufio.NewReaderSize(nil, 4096),
	}
}

func (m *MetricsCollector) updateFromSamples(cpuIdle, cpuTotal uint64, hasCPU bool, memPercent float64, nicRx, nicTx uint64, hasNIC bool) HostMetrics {
	m.mu.Lock()
	defer m.mu.Unlock()

	var out HostMetrics
	out.MemPercent = roundTwoDecimals(memPercent)

	if hasCPU {
		if m.prevCPU.valid && cpuTotal > m.prevCPU.total {
			totalDelta := cpuTotal - m.prevCPU.total
			idleDelta := uint64(0)
			if cpuIdle >= m.prevCPU.idle {
				idleDelta = cpuIdle - m.prevCPU.idle
			}
			if totalDelta > 0 && idleDelta <= totalDelta {
				used := float64(totalDelta-idleDelta) / float64(totalDelta) * 100.0
				out.CPUPercent = roundTwoDecimals(used)
			}
		}
		m.prevCPU = cpuSample{valid: true, idle: cpuIdle, total: cpuTotal}
	}

	if hasNIC {
		if m.prevNIC.valid {
			if nicTx >= m.prevNIC.tx {
				out.NicUpDelta = int64(nicTx - m.prevNIC.tx)
			}
			if nicRx >= m.prevNIC.rx {
				out.NicDownDelta = int64(nicRx - m.prevNIC.rx)
			}
		}
		m.prevNIC = nicSample{valid: true, rx: nicRx, tx: nicTx}
	}

	return out
}

func roundTwoDecimals(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	return math.Round(v*100) / 100
}

// parseProcStat parses /proc/stat and returns (idleJiffies, totalJiffies, ok).
func parseProcStat(content string) (uint64, uint64, bool) {
	return parseProcStatReader(bufio.NewReaderSize(strings.NewReader(content), 4096))
}

func parseProcStatReader(br *bufio.Reader) (uint64, uint64, bool) {
	for {
		line, err := readProcLine(br)
		if len(line) > 0 {
			trimmed := trimASCII(line)
			if len(trimmed) >= 4 && trimmed[0] == 'c' && trimmed[1] == 'p' && trimmed[2] == 'u' && (trimmed[3] == ' ' || trimmed[3] == '\t') {
				return parseProcStatCPULine(trimmed[4:])
			}
		}
		if err != nil {
			return 0, 0, false
		}
	}
}

func parseProcStatCPULine(rest []byte) (uint64, uint64, bool) {
	var total uint64
	var idle uint64
	fieldIdx := 0
	pos := 0
	for {
		tok, next, ok := nextASCIIField(rest, pos)
		if !ok {
			break
		}
		pos = next
		val, valid := parseUintASCII(tok)
		if !valid {
			return 0, 0, false
		}
		total += val
		// fields[4] is idle, fields[5] is iowait (index 3 and 4 among numeric columns).
		if fieldIdx == 3 || fieldIdx == 4 {
			idle += val
		}
		fieldIdx++
	}
	if fieldIdx < 4 {
		return 0, 0, false
	}
	return idle, total, true
}

// parseProcMeminfo parses /proc/meminfo and returns memory usage percentage [0..100].
func parseProcMeminfo(content string) (float64, bool) {
	return parseProcMeminfoReader(bufio.NewReaderSize(strings.NewReader(content), 4096))
}

func parseProcMeminfoReader(br *bufio.Reader) (float64, bool) {
	var memTotal, memAvail, memFree, buffers, cached uint64
	var hasTotal, hasAvail bool

	for {
		line, err := readProcLine(br)
		if len(line) > 0 {
			if colon := bytes.IndexByte(line, ':'); colon > 0 {
				key := trimASCII(line[:colon])
				if tok, _, ok := nextASCIIField(line[colon+1:], 0); ok {
					if val, valid := parseUintASCII(tok); valid {
						switch string(key) {
						case "MemTotal":
							memTotal = val
							hasTotal = true
						case "MemAvailable":
							memAvail = val
							hasAvail = true
						case "MemFree":
							memFree = val
						case "Buffers":
							buffers = val
						case "Cached":
							cached = val
						}
					}
				}
			}
			if hasTotal && hasAvail {
				break
			}
		}
		if err != nil {
			break
		}
	}

	if !hasTotal || memTotal == 0 {
		return 0, false
	}
	avail := memAvail
	if !hasAvail {
		avail = memFree + buffers + cached
	}
	if avail > memTotal {
		avail = memTotal
	}
	return float64(memTotal-avail) / float64(memTotal) * 100.0, true
}

// parseProcNetDev parses /proc/net/dev and sums rx/tx bytes across physical/non-loopback interfaces.
func parseProcNetDev(content string) (rxBytes uint64, txBytes uint64, ok bool) {
	return parseProcNetDevReader(bufio.NewReaderSize(strings.NewReader(content), 4096))
}

func parseProcNetDevReader(br *bufio.Reader) (rxBytes uint64, txBytes uint64, ok bool) {
	for {
		line, err := readProcLine(br)
		if len(line) > 0 {
			trimmed := trimASCII(line)
			if colon := bytes.IndexByte(trimmed, ':'); colon >= 0 {
				iface := trimASCII(trimmed[:colon])
				if !shouldSkipInterfaceBytes(iface) {
					if rx, tx, valid := parseProcNetDevMetrics(trimmed[colon+1:]); valid {
						rxBytes += rx
						txBytes += tx
						ok = true
					}
				}
			}
		}
		if err != nil {
			break
		}
	}
	return rxBytes, txBytes, ok
}

func parseProcNetDevMetrics(rest []byte) (rx, tx uint64, ok bool) {
	// /proc/net/dev columns after ':': rx_bytes(0), rx_packets(1)... tx_bytes(8)
	var hasRx, hasTx bool
	pos := 0
	for col := 0; col <= 8; col++ {
		tok, next, found := nextASCIIField(rest, pos)
		if !found {
			return 0, 0, false
		}
		pos = next
		if col == 0 {
			var valid bool
			rx, valid = parseUintASCII(tok)
			if !valid {
				return 0, 0, false
			}
			hasRx = true
		} else if col == 8 {
			var valid bool
			tx, valid = parseUintASCII(tok)
			if !valid {
				return 0, 0, false
			}
			hasTx = true
		}
	}
	return rx, tx, hasRx && hasTx
}

func readProcLine(br *bufio.Reader) ([]byte, error) {
	line, err := br.ReadSlice('\n')
	if err == bufio.ErrBufferFull {
		// Drain oversized lines (e.g., /proc/stat intr on high-core hosts) without heap growth.
		for err == bufio.ErrBufferFull {
			_, err = br.ReadSlice('\n')
		}
		return nil, err
	}
	if err != nil && err != io.EOF {
		return line, err
	}
	if err == io.EOF && len(line) == 0 {
		return nil, io.EOF
	}
	return line, err
}

func trimASCII(b []byte) []byte {
	start := 0
	for start < len(b) && isASCIIWhitespace(b[start]) {
		start++
	}
	end := len(b)
	for end > start && isASCIIWhitespace(b[end-1]) {
		end--
	}
	return b[start:end]
}

func nextASCIIField(b []byte, pos int) ([]byte, int, bool) {
	for pos < len(b) && isASCIIWhitespace(b[pos]) {
		pos++
	}
	if pos >= len(b) {
		return nil, pos, false
	}
	start := pos
	for pos < len(b) && !isASCIIWhitespace(b[pos]) {
		pos++
	}
	return b[start:pos], pos, true
}

func isASCIIWhitespace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\v' || c == '\f'
}

func parseUintASCII(b []byte) (uint64, bool) {
	if len(b) == 0 {
		return 0, false
	}
	var val uint64
	for _, c := range b {
		if c < '0' || c > '9' {
			return 0, false
		}
		d := uint64(c - '0')
		if val > (math.MaxUint64-d)/10 {
			return 0, false
		}
		val = val*10 + d
	}
	return val, true
}

var skipInterfacePrefixes = [...][]byte{
	[]byte("veth"),
	[]byte("docker"),
	[]byte("br-"),
	[]byte("virbr"),
	[]byte("tun"),
	[]byte("tap"),
	[]byte("wg"),
}

func shouldSkipInterfaceBytes(iface []byte) bool {
	if len(iface) == 0 || (len(iface) == 2 && iface[0] == 'l' && iface[1] == 'o') {
		return true
	}
	for _, prefix := range skipInterfacePrefixes {
		if bytes.HasPrefix(iface, prefix) {
			return true
		}
	}
	return false
}
