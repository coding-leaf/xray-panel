package xray

import "strings"

func isTimestamp(s string) bool {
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

func ParseAccessLogLine(line string) *AccessLogEntry {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return nil
	}

	if isTimestamp(trimmed) {
		timeStr := trimmed[:19]
		pos := 19
		if pos < len(trimmed) && trimmed[pos] == '.' {
			pos++
			for pos < len(trimmed) && isDigit(trimmed[pos]) {
				pos++
			}
		}
		if pos < len(trimmed) && trimmed[pos] == ' ' {
			for pos < len(trimmed) && trimmed[pos] == ' ' {
				pos++
			}

			// Check optional "from "
			if strings.HasPrefix(trimmed[pos:], "from ") {
				pos += 5
				for pos < len(trimmed) && trimmed[pos] == ' ' {
					pos++
				}
			}

			// Check optional "tcp:" or "udp:"
			if strings.HasPrefix(trimmed[pos:], "tcp:") || strings.HasPrefix(trimmed[pos:], "udp:") {
				pos += 4
			}

			// FromIP
			spaceIdx := strings.IndexByte(trimmed[pos:], ' ')
			if spaceIdx != -1 {
				fromIP := trimmed[pos : pos+spaceIdx]
				pos += spaceIdx + 1
				for pos < len(trimmed) && trimmed[pos] == ' ' {
					pos++
				}

				// Action
				action := ""
				if strings.HasPrefix(trimmed[pos:], "accepted") {
					action = "accepted"
					pos += 8
				} else if strings.HasPrefix(trimmed[pos:], "rejected") {
					action = "rejected"
					pos += 8
				}

				if action != "" && pos < len(trimmed) && trimmed[pos] == ' ' {
					for pos < len(trimmed) && trimmed[pos] == ' ' {
						pos++
					}

					bracketIdx := strings.Index(trimmed[pos:], " [")
					if bracketIdx != -1 {
						fullTarget := trimmed[pos : pos+bracketIdx]
						pos += bracketIdx + 2 // skip " ["

						closeBracket := strings.IndexByte(trimmed[pos:], ']')
						if closeBracket != -1 {
							route := trimmed[pos : pos+closeBracket]
							rem := trimmed[pos+closeBracket+1:]

							proto := "TCP"
							targetHost := fullTarget
							if strings.HasPrefix(fullTarget, "tcp:") {
								proto = "TCP"
								targetHost = fullTarget[4:]
							} else if strings.HasPrefix(fullTarget, "udp:") {
								proto = "UDP"
								targetHost = fullTarget[4:]
							}

							email := ""
							remTrimmed := strings.TrimSpace(rem)
							const emailPrefix = "email:"
							if strings.HasPrefix(remTrimmed, emailPrefix) {
								email = strings.TrimSpace(remTrimmed[len(emailPrefix):])
							}

							inboundTag := route
							outboundTag := ""
							if idx := strings.Index(route, "->"); idx != -1 {
								inboundTag = strings.TrimSpace(route[:idx])
								outboundTag = strings.TrimSpace(route[idx+2:])
							} else if idx := strings.Index(route, ">>"); idx != -1 {
								inboundTag = strings.TrimSpace(route[:idx])
								outboundTag = strings.TrimSpace(route[idx+2:])
							}

							return &AccessLogEntry{
								Time:        timeStr,
								FromIP:      fromIP,
								Protocol:    proto,
								Target:      targetHost,
								Route:       route,
								InboundTag:  inboundTag,
								OutboundTag: outboundTag,
								Email:       email,
								Action:      action,
								Raw:         trimmed,
							}
						}
					}
				}
			}
		}
	}

	if strings.Contains(trimmed, "DOH") || strings.Contains(trimmed, "answer:") || strings.Contains(trimmed, "dns-out") {
		timeStr := ""
		if len(trimmed) >= 19 {
			timeStr = trimmed[:19]
		}
		target := trimmed
		if idx := strings.Index(trimmed, "answer:"); idx != -1 {
			target = trimmed[idx:]
		}
		return &AccessLogEntry{
			Time:     timeStr,
			FromIP:   "127.0.0.1 (DNS)",
			Protocol: "DNS",
			Target:   target,
			Route:    "dns-resolver",
			Email:    "",
			Action:   "query",
			Raw:      trimmed,
		}
	}

	return nil
}

func ParseErrorLogLine(line string) *ErrorLogEntry {
	trimmed := strings.TrimSpace(line)
	if len(trimmed) < 19 || !isTimestamp(trimmed) {
		return nil
	}

	timeStr := trimmed[:19]
	pos := 19
	if pos < len(trimmed) && trimmed[pos] == '.' {
		pos++
		for pos < len(trimmed) && isDigit(trimmed[pos]) {
			pos++
		}
	}
	if pos >= len(trimmed) || trimmed[pos] != ' ' {
		return nil
	}
	for pos < len(trimmed) && trimmed[pos] == ' ' {
		pos++
	}

	// Expect level in brackets [Level]
	if pos >= len(trimmed) || trimmed[pos] != '[' {
		return nil
	}
	levelClose := strings.IndexByte(trimmed[pos+1:], ']')
	if levelClose == -1 {
		return nil
	}
	levelRaw := trimmed[pos+1 : pos+1+levelClose]
	pos = pos + 1 + levelClose + 1

	if pos >= len(trimmed) || trimmed[pos] != ' ' {
		return nil
	}
	for pos < len(trimmed) && trimmed[pos] == ' ' {
		pos++
	}

	// Optional PID: [12345]
	if pos < len(trimmed) && trimmed[pos] == '[' {
		pidClose := strings.IndexByte(trimmed[pos+1:], ']')
		if pidClose != -1 {
			pidCandidate := trimmed[pos+1 : pos+1+pidClose]
			isPID := len(pidCandidate) > 0
			for i := 0; i < len(pidCandidate); i++ {
				if !isDigit(pidCandidate[i]) {
					isPID = false
					break
				}
			}
			if isPID {
				pos = pos + 1 + pidClose + 1
				if pos >= len(trimmed) || trimmed[pos] != ' ' {
					return nil
				}
				for pos < len(trimmed) && trimmed[pos] == ' ' {
					pos++
				}
			}
		}
	}

	// Module: Message
	colonIdx := strings.IndexByte(trimmed[pos:], ':')
	if colonIdx == -1 {
		return nil
	}
	module := trimmed[pos : pos+colonIdx]
	pos += colonIdx + 1
	for pos < len(trimmed) && (trimmed[pos] == ' ' || trimmed[pos] == '\t') {
		pos++
	}
	message := trimmed[pos:]

	lvl := strings.ToUpper(levelRaw)
	if lvl == "WARNING" {
		lvl = "WARN"
	}

	smartTip := ""
	msgLower := strings.ToLower(message)
	if strings.Contains(msgLower, "client flow is empty") {
		smartTip = "客户端未配置 Vision 流控，或当前入站协议不为 TCP"
	} else if strings.Contains(msgLower, "dns-query") && (strings.Contains(msgLower, "context canceled") || strings.Contains(msgLower, "timeout")) {
		smartTip = "DoH 远端解析握手超时，建议优先使用 8.8.8.8 UDP DNS"
	} else if strings.Contains(msgLower, "nokerneltun") {
		smartTip = "WireGuard WARP 采用用户态 gVisor TUN 启动成功"
	} else if strings.Contains(msgLower, "started") {
		smartTip = "Xray 核心服务已成功初始化并加载配置"
	}

	return &ErrorLogEntry{
		Time:     timeStr,
		Level:    lvl,
		Module:   module,
		Message:  message,
		SmartTip: smartTip,
		Raw:      trimmed,
	}
}
