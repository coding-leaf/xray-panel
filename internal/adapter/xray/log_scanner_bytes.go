package xray

import (
	"bytes"
	"strings"
)

var (
	arrowBytes         = []byte("->")
	doubleGreaterBytes = []byte(">>")
	fromPrefixBytes    = []byte("from ")
	tcpPrefixBytes     = []byte("tcp:")
	udpPrefixBytes     = []byte("udp:")
	acceptedBytes      = []byte("accepted")
	rejectedBytes      = []byte("rejected")
	spaceBracketBytes  = []byte(" [")
)

func isDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func isTimestampBytes(s []byte) bool {
	if len(s) < 19 {
		return false
	}
	return isDigit(s[0]) && isDigit(s[1]) && isDigit(s[2]) && isDigit(s[3]) &&
		s[4] == '/' &&
		isDigit(s[5]) && isDigit(s[6]) &&
		s[7] == '/' &&
		isDigit(s[8]) && isDigit(s[9]) &&
		s[10] == ' ' &&
		isDigit(s[11]) && isDigit(s[12]) &&
		s[13] == ':' &&
		isDigit(s[14]) && isDigit(s[15]) &&
		s[16] == ':' &&
		isDigit(s[17]) && isDigit(s[18])
}

// containsFoldASCII 高性能零分配 ASCII 大小写无关子串匹配
func containsFoldASCII(s []byte, sub string) bool {
	if len(sub) == 0 {
		return true
	}
	if len(s) < len(sub) {
		return false
	}

	for i := 0; i < len(sub); i++ {
		if sub[i] >= 128 {
			return bytes.Contains(bytes.ToLower(s), []byte(strings.ToLower(sub)))
		}
	}

	sub0Lower := sub[0]
	if sub0Lower >= 'A' && sub0Lower <= 'Z' {
		sub0Lower += 'a' - 'A'
	}
	sub0Upper := sub[0]
	if sub0Upper >= 'a' && sub0Upper <= 'z' {
		sub0Upper -= 'a' - 'A'
	}

	max := len(s) - len(sub)
	for i := 0; i <= max; i++ {
		c := s[i]
		if c != sub0Lower && c != sub0Upper {
			continue
		}
		matched := true
		for j := 1; j < len(sub); j++ {
			sc := s[i+j]
			tc := sub[j]
			if sc >= 'A' && sc <= 'Z' {
				sc += 'a' - 'A'
			}
			if tc >= 'A' && tc <= 'Z' {
				tc += 'a' - 'A'
			}
			if sc != tc {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

// equalBytesString 高性能零分配字节切片与字符串比较
func equalBytesString(b []byte, s string) bool {
	if len(b) != len(s) {
		return false
	}
	for i := 0; i < len(b); i++ {
		if b[i] != s[i] {
			return false
		}
	}
	return true
}

// equalFoldBytesString 高性能零分配字节切片与字符串大小写无关比较
func equalFoldBytesString(b []byte, s string) bool {
	if len(b) != len(s) {
		return false
	}
	for i := 0; i < len(b); i++ {
		c1 := b[i]
		c2 := s[i]
		if c1 >= 'A' && c1 <= 'Z' {
			c1 += 'a' - 'A'
		}
		if c2 >= 'A' && c2 <= 'Z' {
			c2 += 'a' - 'A'
		}
		if c1 != c2 {
			return false
		}
	}
	return true
}

// matchInboundTagBytes 高性能零分配入站标签匹配，支持 [tag]、[tag -> ...] 与 [tag >> ...]
func matchInboundTagBytes(line []byte, tag string) bool {
	if tag == "" {
		return true
	}
	offset := 0
	for {
		idx := bytes.IndexByte(line[offset:], '[')
		if idx == -1 {
			return false
		}
		start := offset + idx + 1
		rem := line[start:]
		if len(rem) >= len(tag) && equalBytesString(rem[:len(tag)], tag) {
			after := rem[len(tag):]
			if len(after) > 0 && after[0] == ']' {
				if len(after) == 1 || after[1] != ':' {
					return true
				}
			}
			if len(after) >= 3 && after[0] == ' ' && after[1] == '-' && after[2] == '>' {
				return true
			}
			if len(after) >= 3 && after[0] == ' ' && after[1] == '>' && after[2] == '>' {
				return true
			}
		}
		offset = start
	}
}

// matchOutboundTagBytes 高性能零分配出站标签匹配，支持 [in -> out]、[in >> out] 与独立 [out]
func matchOutboundTagBytes(line []byte, tag string) bool {
	if tag == "" {
		return true
	}
	offset := 0
	for {
		idx := bytes.IndexByte(line[offset:], '[')
		if idx == -1 {
			return false
		}
		start := offset + idx + 1
		closeIdx := bytes.IndexByte(line[start:], ']')
		if closeIdx == -1 {
			return false
		}
		// 跳过 IPv6 host:port 形式的括号（如 [::1]:51234），防止误识别为路由标签
		if start+closeIdx+1 < len(line) && line[start+closeIdx+1] == ':' {
			offset = start + closeIdx + 1
			continue
		}
		bracketContent := line[start : start+closeIdx]

		if arrowIdx := bytes.Index(bracketContent, arrowBytes); arrowIdx != -1 {
			outboundPart := bytes.TrimSpace(bracketContent[arrowIdx+2:])
			if equalBytesString(outboundPart, tag) {
				return true
			}
		} else if arrowIdx := bytes.Index(bracketContent, doubleGreaterBytes); arrowIdx != -1 {
			outboundPart := bytes.TrimSpace(bracketContent[arrowIdx+2:])
			if equalBytesString(outboundPart, tag) {
				return true
			}
		} else {
			outboundPart := bytes.TrimSpace(bracketContent)
			if equalBytesString(outboundPart, tag) {
				return true
			}
		}

		offset = start + closeIdx + 1
	}
}

// matchLevelBytes 高性能零分配错误日志级别匹配，支持 WARN/WARNING, INFO, ERROR, DEBUG 等大小写无关比对
func matchLevelBytes(line []byte, level string) bool {
	level = strings.TrimSpace(level)
	if level == "" {
		return true
	}
	isWarn := strings.EqualFold(level, "WARN") || strings.EqualFold(level, "WARNING")
	var target string
	if isWarn {
		target = "WARN"
	} else if strings.EqualFold(level, "INFO") {
		target = "INFO"
	} else if strings.EqualFold(level, "ERROR") {
		target = "ERROR"
	} else if strings.EqualFold(level, "DEBUG") {
		target = "DEBUG"
	} else if strings.EqualFold(level, "NONE") {
		target = "NONE"
	} else {
		return false
	}

	offset := 0
	for {
		idx := bytes.IndexByte(line[offset:], '[')
		if idx == -1 {
			return false
		}
		start := offset + idx + 1
		closeIdx := bytes.IndexByte(line[start:], ']')
		if closeIdx == -1 {
			return false
		}
		candidate := bytes.TrimSpace(line[start : start+closeIdx])

		if isWarn {
			if equalFoldBytesString(candidate, "WARN") || equalFoldBytesString(candidate, "WARNING") {
				return true
			}
		} else if equalFoldBytesString(candidate, target) {
			return true
		}

		offset = start + closeIdx + 1
	}
}

func matchLineBytes(line []byte, filter LogFilter) bool {
	if filter.InboundTag != "" && !matchInboundTagBytes(line, filter.InboundTag) {
		return false
	}
	if filter.OutboundTag != "" && !matchOutboundTagBytes(line, filter.OutboundTag) {
		return false
	}
	if filter.Level != "" && !matchLevelBytes(line, filter.Level) {
		return false
	}
	if filter.Keyword != "" && !containsFoldASCII(line, filter.Keyword) {
		return false
	}
	return true
}

// scanAccessLogMetaBytes 基于字节切片的高速元信息提取，仅在命中时构造返回字段字符串
func scanAccessLogMetaBytes(b []byte) (timeStr, fromIP, target string) {
	if !isTimestampBytes(b) {
		return "", "", ""
	}
	timeBytes := b[:19]
	pos := 19
	if pos < len(b) && b[pos] == '.' {
		pos++
		for pos < len(b) && isDigit(b[pos]) {
			pos++
		}
	}
	if pos >= len(b) || b[pos] != ' ' {
		return "", "", ""
	}
	for pos < len(b) && b[pos] == ' ' {
		pos++
	}

	// [from ][tcp:|udp:]
	if bytes.HasPrefix(b[pos:], fromPrefixBytes) {
		pos += 5
		for pos < len(b) && b[pos] == ' ' {
			pos++
		}
	}
	if bytes.HasPrefix(b[pos:], tcpPrefixBytes) || bytes.HasPrefix(b[pos:], udpPrefixBytes) {
		pos += 4
	}

	// FromIP
	spaceIdx := bytes.IndexByte(b[pos:], ' ')
	if spaceIdx == -1 {
		return "", "", ""
	}
	ipBytes := b[pos : pos+spaceIdx]
	pos += spaceIdx + 1
	for pos < len(b) && b[pos] == ' ' {
		pos++
	}

	// Action: accepted / rejected
	if bytes.HasPrefix(b[pos:], acceptedBytes) {
		pos += 8
	} else if bytes.HasPrefix(b[pos:], rejectedBytes) {
		pos += 8
	} else {
		return "", "", ""
	}
	if pos >= len(b) || b[pos] != ' ' {
		return "", "", ""
	}
	for pos < len(b) && b[pos] == ' ' {
		pos++
	}

	// Target: followed by " ["
	bracketIdx := bytes.Index(b[pos:], spaceBracketBytes)
	if bracketIdx == -1 {
		return "", "", ""
	}
	targetBytes := b[pos : pos+bracketIdx]

	closeBracket := bytes.IndexByte(b[pos+bracketIdx+2:], ']')
	if closeBracket == -1 {
		return "", "", ""
	}

	return string(timeBytes), string(ipBytes), string(targetBytes)
}

// ParseLogLineFast 基于字节数组的高速过滤与元信息提取；过滤阶段零堆分配
func ParseLogLineFast(raw []byte, filter LogFilter) (matched bool, timeStr, fromIP, target string) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return false, "", "", ""
	}
	if !matchLineBytes(trimmed, filter) {
		return false, "", "", ""
	}
	timeStr, fromIP, target = scanAccessLogMetaBytes(trimmed)
	return true, timeStr, fromIP, target
}
