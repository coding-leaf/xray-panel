package xrayrpc

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"panel/internal/domain"
)

// XrayClient represents an outbound-serializable Xray inbound client entry.
type XrayClient struct {
	ID       string `json:"id,omitempty"`       // VLESS / VMess UUID
	Password string `json:"password,omitempty"` // Trojan / Shadowsocks
	Method   string `json:"method,omitempty"`   // Shadowsocks cipher method
	Email    string `json:"email,omitempty"`
	Flow     string `json:"flow,omitempty"` // xtls-rprx-vision
	Level    int    `json:"level,omitempty"`
}

// StreamSettingsDTO represents transport and security settings parsed from inbound JSON.
type StreamSettingsDTO struct {
	Network             string                  `json:"network,omitempty"`  // tcp, xhttp, ws, grpc
	Security            string                  `json:"security,omitempty"` // reality, tls, none
	RealitySettings     *RealitySettingsDTO     `json:"realitySettings,omitempty"`
	TLSSettings         *TLSSettingsDTO         `json:"tlsSettings,omitempty"`
	XHTTPSettings       *XHTTPSettingsDTO       `json:"xhttpSettings,omitempty"`
	WSSettings          *WSSettingsDTO          `json:"wsSettings,omitempty"`
	GRPCSettings        *GRPCSettingsDTO        `json:"grpcSettings,omitempty"`
	HTTPUpgradeSettings *HTTPUpgradeSettingsDTO `json:"httpupgradeSettings,omitempty"`
	KCPSettings         *KCPSettingsDTO         `json:"kcpSettings,omitempty"`
}

// RealityTarget accepts either a JSON string or a uint16 numeric port (e.g. 443 -> "443").
type RealityTarget string

func (t *RealityTarget) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*t = ""
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		*t = RealityTarget(s)
		return nil
	}
	port, err := strconv.ParseUint(trimmed, 10, 16)
	if err != nil {
		return fmt.Errorf("reality target must be a string or uint16 port, got %s", trimmed)
	}
	*t = RealityTarget(strconv.FormatUint(port, 10))
	return nil
}

func (t RealityTarget) MarshalJSON() ([]byte, error) {
	return json.Marshal(string(t))
}

// RealitySettingsDTO holds REALITY stream settings fields.
type RealitySettingsDTO struct {
	Dest        RealityTarget `json:"dest,omitempty"`
	Target      RealityTarget `json:"target,omitempty"`
	ServerNames []string      `json:"serverNames,omitempty"`
	ServerName  string        `json:"serverName,omitempty"`
	PrivateKey  string        `json:"privateKey,omitempty"`
	PublicKey   string        `json:"publicKey,omitempty"`
	ShortIds    []string      `json:"shortIds,omitempty"`
	ShortId     string        `json:"shortId,omitempty"`
	Fingerprint string        `json:"fingerprint,omitempty"`
	SpiderX     string        `json:"spiderX,omitempty"`
}

// TLSSettingsDTO holds TLS stream settings fields.
type TLSSettingsDTO struct {
	ServerName  string   `json:"serverName,omitempty"`
	ALPN        []string `json:"alpn,omitempty"`
	Fingerprint string   `json:"fingerprint,omitempty"`
}

// XHTTPSettingsDTO holds xHTTP transport settings fields.
type XHTTPSettingsDTO struct {
	Path    string            `json:"path,omitempty"`
	Mode    string            `json:"mode,omitempty"`
	Host    string            `json:"host,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

// WSSettingsDTO holds WebSocket transport settings fields.
type WSSettingsDTO struct {
	Path    string            `json:"path,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	Host    string            `json:"host,omitempty"`
}

// GRPCSettingsDTO holds gRPC transport settings fields.
type GRPCSettingsDTO struct {
	ServiceName string `json:"serviceName,omitempty"`
	MultiMode   bool   `json:"multiMode,omitempty"`
}

// HTTPUpgradeSettingsDTO holds HTTPUpgrade transport settings fields.
type HTTPUpgradeSettingsDTO struct {
	Path    string            `json:"path,omitempty"`
	Host    string            `json:"host,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

// KCPHeaderDTO holds mKCP header disguise settings.
type KCPHeaderDTO struct {
	Type string `json:"type,omitempty"`
}

// KCPSettingsDTO holds mKCP transport settings fields.
type KCPSettingsDTO struct {
	Header *KCPHeaderDTO `json:"header,omitempty"`
	Seed   string        `json:"seed,omitempty"`
}

// StreamAccessor provides typed access to parsed inbound stream and protocol settings
// without pulling in heavy crypto or compiler dependencies.
type StreamAccessor struct {
	StreamSettings *StreamSettingsDTO
	RawSettings    string
	settingsMap    map[string]interface{}
}

// NewStreamAccessor parses streamSettingsJSON and settingsJSON into a StreamAccessor.
func NewStreamAccessor(streamSettingsJSON, settingsJSON string) *StreamAccessor {
	accessor := &StreamAccessor{
		RawSettings: settingsJSON,
	}

	streamStr := strings.TrimSpace(streamSettingsJSON)
	if streamStr != "" && streamStr != "null" && streamStr != "{}" {
		var s StreamSettingsDTO
		if err := json.Unmarshal([]byte(streamStr), &s); err == nil {
			accessor.StreamSettings = &s
		}
	}

	settingsStr := strings.TrimSpace(settingsJSON)
	if settingsStr != "" && settingsStr != "null" && settingsStr != "{}" {
		var sm map[string]interface{}
		if err := json.Unmarshal([]byte(settingsStr), &sm); err == nil {
			accessor.settingsMap = sm
		}
	}

	return accessor
}

// NewStreamAccessorFromInbound creates a StreamAccessor from a domain.Inbound.
func NewStreamAccessorFromInbound(inb *domain.Inbound) *StreamAccessor {
	if inb == nil {
		return NewStreamAccessor("", "")
	}
	return NewStreamAccessor(inb.StreamSettings, inb.SettingsJSON)
}

// Network returns the normalized transport network name, defaulting to "tcp".
func (a *StreamAccessor) Network() string {
	if a == nil || a.StreamSettings == nil || a.StreamSettings.Network == "" {
		return "tcp"
	}
	return strings.ToLower(strings.TrimSpace(a.StreamSettings.Network))
}

// Security returns the normalized security layer name, defaulting to "none".
func (a *StreamAccessor) Security() string {
	if a == nil || a.StreamSettings == nil || a.StreamSettings.Security == "" {
		return "none"
	}
	return strings.ToLower(strings.TrimSpace(a.StreamSettings.Security))
}

// SupportsVisionFlow reports whether the inbound supports XTLS Vision flow.
func (a *StreamAccessor) SupportsVisionFlow(protocol string) bool {
	if a == nil || !strings.EqualFold(strings.TrimSpace(protocol), "vless") {
		return false
	}

	net := a.Network()
	sec := a.Security()
	return (net == "" || net == "tcp") && (sec == "reality" || sec == "tls")
}

// ResolveVisionFlow resolves the effective VLESS Vision flow for the inbound.
func (a *StreamAccessor) ResolveVisionFlow(protocol string) string {
	if !a.SupportsVisionFlow(protocol) {
		return ""
	}

	customFlow := ""
	if a.settingsMap != nil {
		if f, ok := a.settingsMap["flow"].(string); ok {
			customFlow = strings.TrimSpace(f)
		}
	}

	if strings.EqualFold(customFlow, "none") {
		return ""
	}
	if customFlow != "" {
		return customFlow
	}
	return "xtls-rprx-vision"
}

// ResolveShadowsocksMethod resolves the Shadowsocks cipher method, defaulting to "aes-128-gcm".
func (a *StreamAccessor) ResolveShadowsocksMethod() string {
	if a == nil || a.settingsMap == nil {
		return "aes-128-gcm"
	}
	if m, ok := a.settingsMap["method"].(string); ok && strings.TrimSpace(m) != "" {
		return strings.TrimSpace(m)
	}
	if c, ok := a.settingsMap["cipher"].(string); ok && strings.TrimSpace(c) != "" {
		return strings.TrimSpace(c)
	}
	return "aes-128-gcm"
}

// GetRealityServerName returns the configured REALITY server name.
func (a *StreamAccessor) GetRealityServerName() string {
	if a == nil || a.StreamSettings == nil || a.StreamSettings.RealitySettings == nil {
		return ""
	}
	r := a.StreamSettings.RealitySettings
	if r.ServerName != "" {
		return r.ServerName
	}
	if len(r.ServerNames) > 0 && r.ServerNames[0] != "" {
		return r.ServerNames[0]
	}
	return ""
}

// GetRealityShortID returns the configured REALITY short ID.
func (a *StreamAccessor) GetRealityShortID() string {
	if a == nil || a.StreamSettings == nil || a.StreamSettings.RealitySettings == nil {
		return ""
	}
	r := a.StreamSettings.RealitySettings
	if r.ShortId != "" {
		return r.ShortId
	}
	if len(r.ShortIds) > 0 && r.ShortIds[0] != "" {
		return r.ShortIds[0]
	}
	return ""
}

// GetRealityFingerprint returns the configured REALITY fingerprint, defaulting to "chrome".
func (a *StreamAccessor) GetRealityFingerprint() string {
	if a == nil || a.StreamSettings == nil || a.StreamSettings.RealitySettings == nil {
		return "chrome"
	}
	if r := a.StreamSettings.RealitySettings; r.Fingerprint != "" {
		return r.Fingerprint
	}
	return "chrome"
}

// GetRealitySpiderX returns the configured REALITY spiderX value.
func (a *StreamAccessor) GetRealitySpiderX() string {
	if a == nil || a.StreamSettings == nil || a.StreamSettings.RealitySettings == nil {
		return ""
	}
	return a.StreamSettings.RealitySettings.SpiderX
}

// GetTLSServerName returns the configured TLS server name.
func (a *StreamAccessor) GetTLSServerName() string {
	if a == nil || a.StreamSettings == nil || a.StreamSettings.TLSSettings == nil {
		return ""
	}
	return a.StreamSettings.TLSSettings.ServerName
}

// GetTLSALPN returns the configured TLS ALPN list.
func (a *StreamAccessor) GetTLSALPN() []string {
	if a == nil || a.StreamSettings == nil || a.StreamSettings.TLSSettings == nil {
		return nil
	}
	return a.StreamSettings.TLSSettings.ALPN
}

// GetWSPath returns the configured WebSocket path.
func (a *StreamAccessor) GetWSPath() string {
	if a == nil || a.StreamSettings == nil || a.StreamSettings.WSSettings == nil {
		return ""
	}
	return a.StreamSettings.WSSettings.Path
}

// GetRealityTarget returns the trimmed REALITY target (preferring target over legacy dest).
func (a *StreamAccessor) GetRealityTarget() string {
	if a == nil || a.StreamSettings == nil || a.StreamSettings.RealitySettings == nil {
		return ""
	}
	r := a.StreamSettings.RealitySettings
	if t := strings.TrimSpace(string(r.Target)); t != "" {
		return t
	}
	return strings.TrimSpace(string(r.Dest))
}

// GetWSHost returns the configured WebSocket Host header (preferring wsSettings.host over headers.Host).
func (a *StreamAccessor) GetWSHost() string {
	if a == nil || a.StreamSettings == nil || a.StreamSettings.WSSettings == nil {
		return ""
	}
	ws := a.StreamSettings.WSSettings
	if h := strings.TrimSpace(ws.Host); h != "" {
		return h
	}
	return FirstHeaderHost(ws.Headers)
}

// GetGRPCServiceName returns the configured gRPC serviceName.
func (a *StreamAccessor) GetGRPCServiceName() string {
	if a == nil || a.StreamSettings == nil || a.StreamSettings.GRPCSettings == nil {
		return ""
	}
	return a.StreamSettings.GRPCSettings.ServiceName
}

// GetXHTTPPath returns the configured xHTTP path.
func (a *StreamAccessor) GetXHTTPPath() string {
	if a == nil || a.StreamSettings == nil || a.StreamSettings.XHTTPSettings == nil {
		return ""
	}
	return a.StreamSettings.XHTTPSettings.Path
}

// GetXHTTPMode returns the configured xHTTP mode.
func (a *StreamAccessor) GetXHTTPMode() string {
	if a == nil || a.StreamSettings == nil || a.StreamSettings.XHTTPSettings == nil {
		return ""
	}
	return a.StreamSettings.XHTTPSettings.Mode
}

// GetXHTTPHost returns the configured xHTTP host.
func (a *StreamAccessor) GetXHTTPHost() string {
	if a == nil || a.StreamSettings == nil || a.StreamSettings.XHTTPSettings == nil {
		return ""
	}
	x := a.StreamSettings.XHTTPSettings
	if h := strings.TrimSpace(x.Host); h != "" {
		return h
	}
	return FirstHeaderHost(x.Headers)
}

// GetSettingsMap returns a shallow copy of the parsed settings JSON map.
func (a *StreamAccessor) GetSettingsMap() map[string]interface{} {
	if a == nil || a.settingsMap == nil {
		return make(map[string]interface{})
	}
	clone := make(map[string]interface{}, len(a.settingsMap))
	for k, v := range a.settingsMap {
		clone[k] = v
	}
	return clone
}

// FirstHeaderHost deterministically resolves a Host header value:
// exact "Host" > exact "host" > remaining case-insensitive "host" keys sorted lexically.
func FirstHeaderHost(headers map[string]string) string {
	if len(headers) == 0 {
		return ""
	}
	if h := strings.TrimSpace(headers["Host"]); h != "" {
		return h
	}
	if h := strings.TrimSpace(headers["host"]); h != "" {
		return h
	}
	var otherKeys []string
	for k := range headers {
		if k != "Host" && k != "host" && strings.EqualFold(k, "host") {
			otherKeys = append(otherKeys, k)
		}
	}
	sort.Strings(otherKeys)
	for _, k := range otherKeys {
		if h := strings.TrimSpace(headers[k]); h != "" {
			return h
		}
	}
	return ""
}
