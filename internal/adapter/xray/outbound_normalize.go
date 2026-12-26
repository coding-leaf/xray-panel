package xray

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net"
	"sort"
	"strconv"
	"strings"

	"panel/internal/domain"
)

func isProxyOutboundProtocol(proto string) bool {
	switch proto {
	case "vless", "vmess", "trojan", "shadowsocks", "socks", "http":
		return true
	default:
		return false
	}
}

func legacyKeyForProtocol(proto string) string {
	switch proto {
	case "vless", "vmess":
		return "vnext"
	case "trojan", "shadowsocks", "socks", "http":
		return "servers"
	default:
		return ""
	}
}

func managedKeysForProtocol(proto string) []string {
	switch proto {
	case "vless":
		return []string{"address", "port", "id", "encryption", "flow"}
	case "vmess":
		return []string{"address", "port", "id", "security"}
	case "trojan":
		return []string{"address", "port", "password"}
	case "shadowsocks":
		return []string{"address", "port", "method", "password"}
	case "socks", "http":
		return []string{"address", "port", "user", "pass"}
	default:
		return nil
	}
}

func removedKeysForProtocol(proto string) []string {
	switch proto {
	case "vmess":
		return []string{"vnext", "servers", "users", "alterId"}
	case "trojan":
		return []string{"vnext", "servers", "users", "flow"}
	case "shadowsocks":
		return []string{"vnext", "servers", "users", "ivCheck", "uot", "UoTVersion", "ota"}
	default:
		return []string{"vnext", "servers", "users"}
	}
}

func isNullJSON(raw json.RawMessage) bool {
	return len(bytes.TrimSpace(raw)) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func decodeRawString(raw json.RawMessage) string {
	if isNullJSON(raw) {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return ""
	}
	return s
}

func lookupExactOrFold(m map[string]json.RawMessage, name string) (string, json.RawMessage, bool) {
	if v, ok := m[name]; ok {
		return name, v, true
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		if strings.EqualFold(k, name) {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return "", nil, false
	}
	sort.Strings(keys)
	return keys[0], m[keys[0]], true
}

func findLegacyKeys(m map[string]json.RawMessage) []string {
	var matched []string
	for k := range m {
		if strings.EqualFold(k, "vnext") || strings.EqualFold(k, "servers") {
			matched = append(matched, k)
		}
	}
	sort.Strings(matched)
	return matched
}

func findLegacyArray(m map[string]json.RawMessage, targetKey string) (string, []json.RawMessage, bool) {
	if raw, ok := m[targetKey]; ok && !isNullJSON(raw) {
		var entries []json.RawMessage
		if err := json.Unmarshal(raw, &entries); err == nil {
			return targetKey, entries, true
		}
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		if strings.EqualFold(k, targetKey) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		raw := m[k]
		if isNullJSON(raw) {
			continue
		}
		var entries []json.RawMessage
		if err := json.Unmarshal(raw, &entries); err == nil {
			return k, entries, true
		}
	}
	return "", nil, false
}

func matchesAnyFold(key string, list []string) bool {
	for _, candidate := range list {
		if strings.EqualFold(key, candidate) {
			return true
		}
	}
	return false
}

func deleteKeysFold(m map[string]json.RawMessage, keys []string) bool {
	changed := false
	for k := range m {
		if matchesAnyFold(k, keys) {
			delete(m, k)
			changed = true
		}
	}
	return changed
}

func setKeyFold(m map[string]json.RawMessage, key string, val json.RawMessage) {
	for k := range m {
		if k != key && strings.EqualFold(k, key) {
			delete(m, k)
		}
	}
	m[key] = val
}

func copyExtraFields(dst, src map[string]json.RawMessage, excluded []string) {
	keys := make([]string, 0, len(src))
	for k := range src {
		if matchesAnyFold(k, excluded) {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		setKeyFold(dst, k, src[k])
	}
}

func marshalStringRaw(s string) json.RawMessage {
	b, _ := json.Marshal(s)
	return json.RawMessage(b)
}

func logLegacyOutboundWarnings(tag, proto, legacyKey string, entryCount, userCount int) {
	slog.Warn("Deprecated nested outbound settings auto-flattened for Xray v26.12+; please re-save outbound to migrate",
		slog.String("outbound_tag", tag),
		slog.String("protocol", proto),
		slog.String("legacy_field", legacyKey),
		slog.Int("entry_count", entryCount),
	)
	if entryCount > 1 || userCount > 1 {
		slog.Warn("Legacy nested outbound contains multiple entries; keeping index 0 for Xray flat format",
			slog.String("outbound_tag", tag),
			slog.String("protocol", proto),
			slog.String("legacy_field", legacyKey),
			slog.Int("entry_count", entryCount),
			slog.Int("user_count", userCount),
		)
	}
}

// normalizeProxyOutboundSettings converts legacy nested vnext/servers outbound settings
// into Xray v26.12.22 flat format and strips case-insensitive vnext/servers (including null)
// plus per-protocol removed keys. Non-proxy protocols and invalid/non-object JSON pass through untouched.
func normalizeProxyOutboundSettings(tag, protocol, settingsStr string) string {
	proto := strings.ToLower(strings.TrimSpace(protocol))
	if !isProxyOutboundProtocol(proto) {
		return settingsStr
	}
	trimmed := strings.TrimSpace(settingsStr)
	if trimmed == "" || trimmed == "{}" || trimmed == "null" {
		return settingsStr
	}

	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &raw); err != nil || raw == nil {
		return settingsStr
	}

	removedKeys := removedKeysForProtocol(proto)
	legacyKeys := findLegacyKeys(raw)
	_, addrRaw, hasAddr := lookupExactOrFold(raw, "address")
	flatAddr := ""
	if hasAddr {
		flatAddr = strings.TrimSpace(decodeRawString(addrRaw))
	}

	// Flat branch: triggered strictly by non-empty top-level string address.
	if flatAddr != "" {
		if len(legacyKeys) > 0 {
			for _, lk := range legacyKeys {
				entryCount := 0
				if !isNullJSON(raw[lk]) {
					var arr []json.RawMessage
					if err := json.Unmarshal(raw[lk], &arr); err == nil {
						entryCount = len(arr)
					}
				}
				slog.Warn("Removed stale nested outbound key from flat outbound settings",
					slog.String("outbound_tag", strings.TrimSpace(tag)),
					slog.String("protocol", proto),
					slog.String("legacy_field", lk),
					slog.Int("entry_count", entryCount),
				)
			}
		}
		changed := deleteKeysFold(raw, removedKeys)
		if !changed {
			return normalizeVmessOutboundSecurity(strings.TrimSpace(tag), proto, settingsStr)
		}
		b, err := json.Marshal(raw)
		if err != nil {
			return normalizeVmessOutboundSecurity(strings.TrimSpace(tag), proto, settingsStr)
		}
		return normalizeVmessOutboundSecurity(strings.TrimSpace(tag), proto, string(b))
	}

	// Legacy branch: top-level address is absent/empty.
	targetKey := legacyKeyForProtocol(proto)
	matchedKey, entries, hasTargetArray := findLegacyArray(raw, targetKey)
	if !hasTargetArray || len(entries) == 0 {
		if len(legacyKeys) > 0 {
			for _, lk := range legacyKeys {
				entryCount := 0
				if !isNullJSON(raw[lk]) {
					var arr []json.RawMessage
					if err := json.Unmarshal(raw[lk], &arr); err == nil {
						entryCount = len(arr)
					}
				}
				logLegacyOutboundWarnings(strings.TrimSpace(tag), proto, lk, entryCount, 0)
			}
		}
		changed := deleteKeysFold(raw, removedKeys)
		if !changed {
			return normalizeVmessOutboundSecurity(strings.TrimSpace(tag), proto, settingsStr)
		}
		b, err := json.Marshal(raw)
		if err != nil {
			return normalizeVmessOutboundSecurity(strings.TrimSpace(tag), proto, settingsStr)
		}
		return normalizeVmessOutboundSecurity(strings.TrimSpace(tag), proto, string(b))
	}

	var entryMap map[string]json.RawMessage
	if err := json.Unmarshal(entries[0], &entryMap); err != nil {
		entryMap = nil
	}

	var rawUsers []json.RawMessage
	if entryMap != nil {
		if _, usersRaw, ok := lookupExactOrFold(entryMap, "users"); ok && !isNullJSON(usersRaw) {
			_ = json.Unmarshal(usersRaw, &rawUsers)
		}
	}
	var userMap map[string]json.RawMessage
	hasUser0 := false
	if len(rawUsers) > 0 {
		if err := json.Unmarshal(rawUsers[0], &userMap); err == nil && userMap != nil {
			hasUser0 = true
		}
	}

	logLegacyOutboundWarnings(strings.TrimSpace(tag), proto, matchedKey, len(entries), len(rawUsers))

	// Build flat output: copy non-managed extra keys with precedence top-level > entry[0] > users[0].
	managedKeys := managedKeysForProtocol(proto)
	excluded := make([]string, 0, len(managedKeys)+len(removedKeys))
	excluded = append(excluded, managedKeys...)
	excluded = append(excluded, removedKeys...)

	out := make(map[string]json.RawMessage)
	if hasUser0 {
		copyExtraFields(out, userMap, excluded)
	}
	if entryMap != nil {
		copyExtraFields(out, entryMap, excluded)
	}
	copyExtraFields(out, raw, excluded)

	if entryMap != nil {
		if _, v, ok := lookupExactOrFold(entryMap, "address"); ok && !isNullJSON(v) {
			out["address"] = v
		}
		if _, v, ok := lookupExactOrFold(entryMap, "port"); ok && !isNullJSON(v) {
			out["port"] = v
		}
	}

	switch proto {
	case "vless":
		if hasUser0 {
			if _, v, ok := lookupExactOrFold(userMap, "id"); ok && !isNullJSON(v) {
				out["id"] = v
			}
			enc := strings.TrimSpace(decodeRawString(lookupValueOrNil(userMap, "encryption")))
			if enc == "" {
				enc = strings.TrimSpace(decodeRawString(lookupValueOrNil(raw, "encryption")))
			}
			if enc == "" {
				enc = "none"
			}
			out["encryption"] = marshalStringRaw(enc)
		} else if enc := strings.TrimSpace(decodeRawString(lookupValueOrNil(raw, "encryption"))); enc != "" {
			out["encryption"] = marshalStringRaw(enc)
		}

		flow := ""
		if hasUser0 {
			flow = strings.TrimSpace(decodeRawString(lookupValueOrNil(userMap, "flow")))
		}
		if flow == "" {
			flow = strings.TrimSpace(decodeRawString(lookupValueOrNil(raw, "flow")))
		}
		if flow != "" {
			out["flow"] = marshalStringRaw(flow)
		}

	case "vmess":
		if hasUser0 {
			if _, v, ok := lookupExactOrFold(userMap, "id"); ok && !isNullJSON(v) {
				out["id"] = v
			}
			if _, v, ok := lookupExactOrFold(userMap, "security"); ok && !isNullJSON(v) {
				out["security"] = v
			}
		}

	case "trojan":
		if entryMap != nil {
			if _, v, ok := lookupExactOrFold(entryMap, "password"); ok && !isNullJSON(v) {
				out["password"] = v
			}
		}

	case "shadowsocks":
		if entryMap != nil {
			if _, v, ok := lookupExactOrFold(entryMap, "method"); ok && !isNullJSON(v) {
				out["method"] = v
			}
			if _, v, ok := lookupExactOrFold(entryMap, "password"); ok && !isNullJSON(v) {
				out["password"] = v
			}
		}

	case "socks", "http":
		user := ""
		pass := ""
		if hasUser0 {
			user = strings.TrimSpace(decodeRawString(lookupValueOrNil(userMap, "user")))
			pass = decodeRawString(lookupValueOrNil(userMap, "pass"))
		}
		if user == "" {
			user = strings.TrimSpace(decodeRawString(lookupValueOrNil(raw, "user")))
			if pass == "" {
				pass = decodeRawString(lookupValueOrNil(raw, "pass"))
			}
		}
		if user != "" {
			out["user"] = marshalStringRaw(user)
			if pass != "" {
				out["pass"] = marshalStringRaw(pass)
			}
		}
	}

	b, err := json.Marshal(out)
	if err != nil {
		return normalizeVmessOutboundSecurity(strings.TrimSpace(tag), proto, settingsStr)
	}
	return normalizeVmessOutboundSecurity(strings.TrimSpace(tag), proto, string(b))
}

func isDeprecatedVmessSecurity(sec string) bool {
	switch strings.ToLower(strings.TrimSpace(sec)) {
	case "none", "zero":
		return true
	default:
		return false
	}
}

// normalizeVmessOutboundSecurity rewrites deprecated VMess outbound security ("none"/"zero",
// scanning all case-variant and duplicate keys) to canonical "auto" with a redacted warning.
func normalizeVmessOutboundSecurity(tag, proto, settingsStr string) string {
	if proto != "vmess" {
		return settingsStr
	}
	trimmed := strings.TrimSpace(settingsStr)
	if trimmed == "" || trimmed == "{}" || trimmed == "null" {
		return settingsStr
	}
	dec := json.NewDecoder(strings.NewReader(trimmed))
	tok, err := dec.Token()
	if err != nil {
		return settingsStr
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return settingsStr
	}
	deprecatedVal := ""
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return settingsStr
		}
		key, ok := keyTok.(string)
		if !ok {
			return settingsStr
		}
		var rawVal json.RawMessage
		if err := dec.Decode(&rawVal); err != nil {
			return settingsStr
		}
		if !strings.EqualFold(key, "security") {
			continue
		}
		var val string
		if err := json.Unmarshal(rawVal, &val); err != nil {
			continue
		}
		if isDeprecatedVmessSecurity(val) && deprecatedVal == "" {
			deprecatedVal = strings.TrimSpace(val)
		}
	}
	if deprecatedVal == "" {
		return settingsStr
	}

	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &m); err != nil || m == nil {
		return settingsStr
	}
	deleteKeysFold(m, []string{"security"})
	m["security"] = marshalStringRaw("auto")
	b, err := json.Marshal(m)
	if err != nil {
		return settingsStr
	}
	slog.Warn("Deprecated VMess outbound security normalized to auto for Xray-core v26.7.11+",
		slog.String("outbound_tag", tag),
		slog.String("protocol", proto),
		slog.String("legacy_security", deprecatedVal),
	)
	return string(b)
}

var privateOutboundDomainSuffixes = []string{
	"lan",
	"localdomain",
	"example",
	"invalid",
	"localhost",
	"test",
	"local",
	"home.arpa",
	"internal",
}

func isSingleLabelPrivateHostname(d string) bool {
	n := len(d)
	if n == 0 || n > 63 {
		return false
	}
	first := d[0]
	if first < 'a' || first > 'z' {
		return false
	}
	if n == 1 {
		return true
	}
	last := d[n-1]
	if !((last >= 'a' && last <= 'z') || (last >= '0' && last <= '9')) {
		return false
	}
	for i := 1; i < n-1; i++ {
		c := d[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-') {
			return false
		}
	}
	return true
}

// isPrivateOrLocalOutboundHost mirrors Xray-core v26.12.22 requiresTransportSecurity
// and privateDomainMatcher: empty/invalid hosts are treated as public (false).
func isPrivateOrLocalOutboundHost(raw string) bool {
	host := strings.TrimSpace(raw)
	if len(host) >= 2 && host[0] == '[' && host[len(host)-1] == ']' {
		host = strings.TrimSpace(host[1 : len(host)-1])
	}
	if host == "" {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()
	}
	domainName := strings.TrimSuffix(strings.ToLower(host), ".")
	if domainName == "" {
		return false
	}
	for _, suffix := range privateOutboundDomainSuffixes {
		if domainName == suffix || strings.HasSuffix(domainName, "."+suffix) {
			return true
		}
	}
	return isSingleLabelPrivateHostname(domainName)
}

type legacyMuxSpec struct {
	enabled         bool
	concurrency     int16
	xudpConcurrency int16
	xudpProxyUDP443 string
}

var multiplexManagedAndLegacyKeys = []string{
	"maxInnerConns",
	"xudpMaxInnerConns",
	"xudpProxyUDP443",
	"maxReuseTimes",
	"xudpMaxReuseTimes",
	"concurrency",
	"xudpConcurrency",
	"enabled",
}

func isMultiplexProtocol(proto string) bool {
	return proto == "vless" || proto == "vmess"
}

func isValidXudpProxyUDP443(val string) bool {
	switch val {
	case "", "reject", "allow", "skip":
		return true
	default:
		return false
	}
}

func parseStrictJSONInt(raw json.RawMessage, minVal, maxVal int64) (int64, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return 0, fmt.Errorf("empty integer value")
	}
	n, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("expected integer, got %s", trimmed)
	}
	if n < minVal || n > maxVal {
		return 0, fmt.Errorf("integer %d out of range [%d, %d]", n, minVal, maxVal)
	}
	return n, nil
}

func compactRawJSON(raw json.RawMessage) ([]byte, error) {
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func parseLegacyMux(tag, muxStr string) (legacyMuxSpec, error) {
	var spec legacyMuxSpec
	trimmed := strings.TrimSpace(muxStr)
	if trimmed == "" || trimmed == "null" || trimmed == "{}" {
		return spec, nil
	}
	if !json.Valid([]byte(trimmed)) {
		return spec, fmt.Errorf("%w: outbound %s has invalid mux json: %s", domain.ErrInvalidInput, tag, trimmed)
	}
	dec := json.NewDecoder(strings.NewReader(trimmed))
	tok, err := dec.Token()
	if err != nil {
		return spec, fmt.Errorf("%w: outbound %s has invalid mux json: %w", domain.ErrInvalidInput, tag, err)
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return spec, fmt.Errorf("%w: outbound %s has invalid mux json: expected object", domain.ErrInvalidInput, tag)
	}

	seen := make(map[string]bool)
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return spec, fmt.Errorf("%w: outbound %s has invalid mux json: %w", domain.ErrInvalidInput, tag, err)
		}
		key, ok := keyTok.(string)
		if !ok {
			return spec, fmt.Errorf("%w: outbound %s has invalid mux json: expected string key", domain.ErrInvalidInput, tag)
		}
		var rawVal json.RawMessage
		if err := dec.Decode(&rawVal); err != nil {
			return spec, fmt.Errorf("%w: outbound %s has invalid mux json: %w", domain.ErrInvalidInput, tag, err)
		}
		lowerKey := strings.ToLower(key)
		switch lowerKey {
		case "enabled":
			if seen[lowerKey] {
				return spec, fmt.Errorf("%w: outbound %s has duplicate mux field %q", domain.ErrInvalidInput, tag, key)
			}
			seen[lowerKey] = true
			if isNullJSON(rawVal) {
				return spec, fmt.Errorf("%w: outbound %s has invalid mux json: enabled must be boolean", domain.ErrInvalidInput, tag)
			}
			var b bool
			if err := json.Unmarshal(rawVal, &b); err != nil {
				return spec, fmt.Errorf("%w: outbound %s has invalid mux json: %w", domain.ErrInvalidInput, tag, err)
			}
			spec.enabled = b
		case "concurrency":
			if seen[lowerKey] {
				return spec, fmt.Errorf("%w: outbound %s has duplicate mux field %q", domain.ErrInvalidInput, tag, key)
			}
			seen[lowerKey] = true
			if !isNullJSON(rawVal) {
				n, err := parseStrictJSONInt(rawVal, math.MinInt16, math.MaxInt16)
				if err != nil {
					return spec, fmt.Errorf("%w: outbound %s has invalid mux concurrency: %v", domain.ErrInvalidInput, tag, err)
				}
				spec.concurrency = int16(n)
			}
		case "xudpconcurrency":
			if seen[lowerKey] {
				return spec, fmt.Errorf("%w: outbound %s has duplicate mux field %q", domain.ErrInvalidInput, tag, key)
			}
			seen[lowerKey] = true
			if !isNullJSON(rawVal) {
				n, err := parseStrictJSONInt(rawVal, math.MinInt16, math.MaxInt16)
				if err != nil {
					return spec, fmt.Errorf("%w: outbound %s has invalid mux xudpConcurrency: %v", domain.ErrInvalidInput, tag, err)
				}
				spec.xudpConcurrency = int16(n)
			}
		case "xudpproxyudp443":
			if seen[lowerKey] {
				return spec, fmt.Errorf("%w: outbound %s has duplicate mux field %q", domain.ErrInvalidInput, tag, key)
			}
			seen[lowerKey] = true
			if !isNullJSON(rawVal) {
				var s string
				if err := json.Unmarshal(rawVal, &s); err != nil {
					return spec, fmt.Errorf("%w: outbound %s has invalid mux xudpProxyUDP443: %w", domain.ErrInvalidInput, tag, err)
				}
				spec.xudpProxyUDP443 = s
			}
		}
	}

	if spec.enabled && !isValidXudpProxyUDP443(spec.xudpProxyUDP443) {
		return spec, fmt.Errorf("%w: outbound %s has invalid mux xudpProxyUDP443 %q", domain.ErrInvalidInput, tag, spec.xudpProxyUDP443)
	}
	return spec, nil
}

func scanTopLevelMultiplexKeys(settingsStr string) ([]string, []json.RawMessage, bool, error) {
	trimmed := strings.TrimSpace(settingsStr)
	if trimmed == "" || trimmed == "{}" || trimmed == "null" {
		return nil, nil, true, nil
	}
	dec := json.NewDecoder(strings.NewReader(trimmed))
	tok, err := dec.Token()
	if err != nil {
		return nil, nil, false, err
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return nil, nil, false, fmt.Errorf("settings is not a json object")
	}

	var keys []string
	var vals []json.RawMessage
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil, nil, false, err
		}
		key, ok := keyTok.(string)
		if !ok {
			return nil, nil, false, fmt.Errorf("settings object key is not string")
		}
		var rawVal json.RawMessage
		if err := dec.Decode(&rawVal); err != nil {
			return nil, nil, false, err
		}
		if strings.EqualFold(key, "multiplex") {
			keys = append(keys, key)
			vals = append(vals, rawVal)
		}
	}
	return keys, vals, true, nil
}

func normalizeExplicitMultiplex(tag, proto string, mpRaw json.RawMessage) (json.RawMessage, bool, error) {
	if isNullJSON(mpRaw) {
		return nil, false, nil
	}
	trimmed := strings.TrimSpace(string(mpRaw))
	dec := json.NewDecoder(strings.NewReader(trimmed))
	tok, err := dec.Token()
	if err != nil {
		return nil, false, fmt.Errorf("%w: outbound %s has invalid settings.multiplex json: %w", domain.ErrInvalidInput, tag, err)
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return nil, false, fmt.Errorf("%w: outbound %s settings.multiplex must be an object", domain.ErrInvalidInput, tag)
	}

	var (
		hasMaxInner     bool
		maxInner        int16
		hasXudpMaxInner bool
		xudpMaxInner    int16
		hasDraftConc    bool
		draftConc       int16
		hasDraftXudp    bool
		draftXudp       int16
		maxReuse        int32
		xudpMaxReuse    int32
		xudpUDP443      string
		seen            = make(map[string]bool)
		extras          = make(map[string]json.RawMessage)
	)

	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil, false, fmt.Errorf("%w: outbound %s has invalid settings.multiplex json: %w", domain.ErrInvalidInput, tag, err)
		}
		key, ok := keyTok.(string)
		if !ok {
			return nil, false, fmt.Errorf("%w: outbound %s settings.multiplex key must be string", domain.ErrInvalidInput, tag)
		}
		var rawVal json.RawMessage
		if err := dec.Decode(&rawVal); err != nil {
			return nil, false, fmt.Errorf("%w: outbound %s has invalid settings.multiplex json: %w", domain.ErrInvalidInput, tag, err)
		}
		lowerKey := strings.ToLower(key)
		switch lowerKey {
		case "maxinnerconns":
			if seen[lowerKey] {
				return nil, false, fmt.Errorf("%w: outbound %s has duplicate settings.multiplex field %q", domain.ErrInvalidInput, tag, key)
			}
			seen[lowerKey] = true
			if !isNullJSON(rawVal) {
				n, err := parseStrictJSONInt(rawVal, 0, math.MaxInt16)
				if err != nil {
					return nil, false, fmt.Errorf("%w: outbound %s settings.multiplex.maxInnerConns invalid: %v", domain.ErrInvalidInput, tag, err)
				}
				maxInner = int16(n)
				hasMaxInner = true
			}
		case "xudpmaxinnerconns":
			if seen[lowerKey] {
				return nil, false, fmt.Errorf("%w: outbound %s has duplicate settings.multiplex field %q", domain.ErrInvalidInput, tag, key)
			}
			seen[lowerKey] = true
			if !isNullJSON(rawVal) {
				n, err := parseStrictJSONInt(rawVal, 0, math.MaxInt16)
				if err != nil {
					return nil, false, fmt.Errorf("%w: outbound %s settings.multiplex.xudpMaxInnerConns invalid: %v", domain.ErrInvalidInput, tag, err)
				}
				xudpMaxInner = int16(n)
				hasXudpMaxInner = true
			}
		case "maxreusetimes":
			if seen[lowerKey] {
				return nil, false, fmt.Errorf("%w: outbound %s has duplicate settings.multiplex field %q", domain.ErrInvalidInput, tag, key)
			}
			seen[lowerKey] = true
			if !isNullJSON(rawVal) {
				n, err := parseStrictJSONInt(rawVal, 0, math.MaxInt32)
				if err != nil {
					return nil, false, fmt.Errorf("%w: outbound %s settings.multiplex.maxReuseTimes invalid: %v", domain.ErrInvalidInput, tag, err)
				}
				maxReuse = int32(n)
			}
		case "xudpmaxreusetimes":
			if seen[lowerKey] {
				return nil, false, fmt.Errorf("%w: outbound %s has duplicate settings.multiplex field %q", domain.ErrInvalidInput, tag, key)
			}
			seen[lowerKey] = true
			if !isNullJSON(rawVal) {
				n, err := parseStrictJSONInt(rawVal, 0, math.MaxInt32)
				if err != nil {
					return nil, false, fmt.Errorf("%w: outbound %s settings.multiplex.xudpMaxReuseTimes invalid: %v", domain.ErrInvalidInput, tag, err)
				}
				xudpMaxReuse = int32(n)
			}
		case "xudpproxyudp443":
			if seen[lowerKey] {
				return nil, false, fmt.Errorf("%w: outbound %s has duplicate settings.multiplex field %q", domain.ErrInvalidInput, tag, key)
			}
			seen[lowerKey] = true
			if !isNullJSON(rawVal) {
				var s string
				if err := json.Unmarshal(rawVal, &s); err != nil {
					return nil, false, fmt.Errorf("%w: outbound %s settings.multiplex.xudpProxyUDP443 invalid: %w", domain.ErrInvalidInput, tag, err)
				}
				if !isValidXudpProxyUDP443(s) {
					return nil, false, fmt.Errorf("%w: outbound %s settings.multiplex.xudpProxyUDP443 %q must be reject, allow, or skip", domain.ErrInvalidInput, tag, s)
				}
				xudpUDP443 = s
			}
		case "concurrency":
			if seen[lowerKey] {
				return nil, false, fmt.Errorf("%w: outbound %s has duplicate settings.multiplex field %q", domain.ErrInvalidInput, tag, key)
			}
			seen[lowerKey] = true
			if !isNullJSON(rawVal) {
				n, err := parseStrictJSONInt(rawVal, 0, math.MaxInt16)
				if err != nil {
					return nil, false, fmt.Errorf("%w: outbound %s settings.multiplex.concurrency invalid: %v", domain.ErrInvalidInput, tag, err)
				}
				draftConc = int16(n)
				hasDraftConc = true
			}
		case "xudpconcurrency":
			if seen[lowerKey] {
				return nil, false, fmt.Errorf("%w: outbound %s has duplicate settings.multiplex field %q", domain.ErrInvalidInput, tag, key)
			}
			seen[lowerKey] = true
			if !isNullJSON(rawVal) {
				n, err := parseStrictJSONInt(rawVal, 0, math.MaxInt16)
				if err != nil {
					return nil, false, fmt.Errorf("%w: outbound %s settings.multiplex.xudpConcurrency invalid: %v", domain.ErrInvalidInput, tag, err)
				}
				draftXudp = int16(n)
				hasDraftXudp = true
			}
		case "enabled":
			if seen[lowerKey] {
				return nil, false, fmt.Errorf("%w: outbound %s has duplicate settings.multiplex field %q", domain.ErrInvalidInput, tag, key)
			}
			seen[lowerKey] = true
			if !isNullJSON(rawVal) {
				var b bool
				if err := json.Unmarshal(rawVal, &b); err != nil {
					return nil, false, fmt.Errorf("%w: outbound %s settings.multiplex.enabled must be boolean", domain.ErrInvalidInput, tag)
				}
			}
		default:
			extras[key] = rawVal
		}
	}

	usedDraft := false
	if !hasMaxInner && hasDraftConc {
		maxInner = draftConc
		usedDraft = true
	}
	if !hasXudpMaxInner && hasDraftXudp {
		xudpMaxInner = draftXudp
		usedDraft = true
	}
	if usedDraft {
		slog.Warn("Deprecated draft multiplex keys normalized to maxInnerConns/xudpMaxInnerConns",
			slog.String("outbound_tag", tag),
			slog.String("protocol", proto),
			slog.Int("max_inner_conns", int(maxInner)),
			slog.Int("xudp_max_inner_conns", int(xudpMaxInner)),
		)
	}

	if maxInner == 0 && xudpMaxInner == 0 {
		return nil, false, nil
	}

	out := make(map[string]json.RawMessage, len(extras)+5)
	copyExtraFields(out, extras, multiplexManagedAndLegacyKeys)
	bMaxInner, _ := json.Marshal(maxInner)
	bXudpMaxInner, _ := json.Marshal(xudpMaxInner)
	out["maxInnerConns"] = bMaxInner
	out["xudpMaxInnerConns"] = bXudpMaxInner
	if xudpUDP443 != "" {
		out["xudpProxyUDP443"] = marshalStringRaw(xudpUDP443)
	}
	if maxReuse > 0 {
		bReuse, _ := json.Marshal(maxReuse)
		out["maxReuseTimes"] = bReuse
	}
	if xudpMaxReuse > 0 {
		bXudpReuse, _ := json.Marshal(xudpMaxReuse)
		out["xudpMaxReuseTimes"] = bXudpReuse
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		return nil, false, err
	}
	return json.RawMessage(encoded), true, nil
}

// normalizeOutboundMultiplex validates legacy outbound.mux before protocol branching,
// migrates vless/vmess multiplex strictly into settings.multiplex, strips stray multiplex
// from non-supported protocols, and removes multiplex under VLESS Vision flow.
func normalizeOutboundMultiplex(tag, protocol, settingsStr, muxStr string) (string, error) {
	trimmedTag := strings.TrimSpace(tag)
	proto := strings.ToLower(strings.TrimSpace(protocol))

	// 1. Validate legacy ob.Mux before protocol branching (preserves invalid-mux error contract on all protocols).
	legacyMux, err := parseLegacyMux(trimmedTag, muxStr)
	if err != nil {
		return "", err
	}

	// 2. Scan settingsJson top-level multiplex keys (case-insensitive, incl. exact duplicates).
	mpKeys, mpVals, isObj, scanErr := scanTopLevelMultiplexKeys(settingsStr)
	if scanErr != nil || !isObj {
		if isMultiplexProtocol(proto) && legacyMux.enabled {
			return "", fmt.Errorf("%w: outbound %s has invalid settings json for mux migration", domain.ErrInvalidInput, trimmedTag)
		}
		return settingsStr, nil
	}

	// 3. Non-vless/vmess: strip valid legacy ob.Mux and any stray settings.multiplex.
	if !isMultiplexProtocol(proto) {
		if legacyMux.enabled {
			slog.Warn("Legacy outbound.mux ignored and stripped for unsupported protocol",
				slog.String("outbound_tag", trimmedTag),
				slog.String("protocol", proto),
			)
		}
		if len(mpKeys) == 0 {
			return settingsStr, nil
		}
		var raw map[string]json.RawMessage
		if err := json.Unmarshal([]byte(strings.TrimSpace(settingsStr)), &raw); err != nil || raw == nil {
			return settingsStr, nil
		}
		deleteKeysFold(raw, []string{"multiplex"})
		b, err := json.Marshal(raw)
		if err != nil {
			return settingsStr, nil
		}
		slog.Warn("Stray settings.multiplex stripped for unsupported protocol",
			slog.String("outbound_tag", trimmedTag),
			slog.String("protocol", proto),
		)
		return string(b), nil
	}

	var raw map[string]json.RawMessage
	trimmedSettings := strings.TrimSpace(settingsStr)
	if trimmedSettings == "" || trimmedSettings == "{}" || trimmedSettings == "null" {
		raw = make(map[string]json.RawMessage)
	} else if err := json.Unmarshal([]byte(trimmedSettings), &raw); err != nil || raw == nil {
		if legacyMux.enabled {
			return "", fmt.Errorf("%w: outbound %s has invalid settings json for mux migration", domain.ErrInvalidInput, trimmedTag)
		}
		return settingsStr, nil
	}

	hasVision := proto == "vless" && hasVLESSVisionFlow(settingsStr)

	// 4. Explicit settings.multiplex present (even null/{}/zero): NEVER fall back to legacy ob.Mux.
	if len(mpKeys) > 0 {
		firstCompact, err := compactRawJSON(mpVals[0])
		if err != nil {
			return "", fmt.Errorf("%w: outbound %s has invalid settings.multiplex json: %w", domain.ErrInvalidInput, trimmedTag, err)
		}
		for i := 1; i < len(mpVals); i++ {
			otherCompact, err := compactRawJSON(mpVals[i])
			if err != nil || !bytes.Equal(firstCompact, otherCompact) {
				return "", fmt.Errorf("%w: outbound %s has conflicting duplicate settings.multiplex keys", domain.ErrInvalidInput, trimmedTag)
			}
		}

		canonical, keep, err := normalizeExplicitMultiplex(trimmedTag, proto, mpVals[0])
		if err != nil {
			return "", err
		}
		deleteKeysFold(raw, []string{"multiplex"})
		if keep && !hasVision {
			raw["multiplex"] = canonical
		}
		b, err := json.Marshal(raw)
		if err != nil {
			return "", err
		}
		return string(b), nil
	}

	// 5. Legacy ob.Mux migration when no explicit settings.multiplex exists.
	if !legacyMux.enabled || hasVision {
		return settingsStr, nil
	}

	var maxInner int16
	switch {
	case legacyMux.concurrency < 0:
		maxInner = 0
	case legacyMux.concurrency == 0:
		maxInner = 8
	default:
		maxInner = legacyMux.concurrency
	}
	var xudpMaxInner int16
	if legacyMux.xudpConcurrency > 0 {
		xudpMaxInner = legacyMux.xudpConcurrency
	}
	udp443 := legacyMux.xudpProxyUDP443
	if udp443 == "" {
		udp443 = "reject"
	}

	attrs := []any{
		slog.String("outbound_tag", trimmedTag),
		slog.String("protocol", proto),
		slog.Int("max_inner_conns", int(maxInner)),
		slog.Int("xudp_max_inner_conns", int(xudpMaxInner)),
	}
	if legacyMux.concurrency >= 0 && legacyMux.xudpConcurrency < 0 {
		attrs = append(attrs, slog.String("udp_pool_fallback", "shared"))
	}
	slog.Warn("Deprecated top-level outbound.mux migrated to settings.multiplex for Xray-core v26.12+", attrs...)

	if maxInner == 0 && xudpMaxInner == 0 {
		return settingsStr, nil
	}

	mp := map[string]any{
		"maxInnerConns":     maxInner,
		"xudpMaxInnerConns": xudpMaxInner,
		"xudpProxyUDP443":   udp443,
	}
	mpBytes, err := json.Marshal(mp)
	if err != nil {
		return "", err
	}
	raw["multiplex"] = mpBytes
	b, err := json.Marshal(raw)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func lookupValueOrNil(m map[string]json.RawMessage, name string) json.RawMessage {
	if m == nil {
		return nil
	}
	_, v, ok := lookupExactOrFold(m, name)
	if !ok {
		return nil
	}
	return v
}

func hasVLESSVisionFlow(settingsStr string) bool {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(settingsStr), &raw); err != nil || raw == nil {
		return false
	}
	_, flowRaw, ok := lookupExactOrFold(raw, "flow")
	if !ok {
		return false
	}
	flow := strings.TrimSpace(decodeRawString(flowRaw))
	return strings.EqualFold(flow, "xtls-rprx-vision") || strings.EqualFold(flow, "xtls-rprx-vision-udp443")
}
