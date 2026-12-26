package xrayrpc

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"panel/internal/domain"
	"panel/internal/xrayrpc/proto"
)

// SupportsDynamicUserManagement reports whether protocol supports dynamic gRPC user updates.
func SupportsDynamicUserManagement(protocol string) bool {
	return domain.SupportsDynamicUser(protocol)
}

// ProtocolAdapter abstracts per-protocol static client compilation, dynamic gRPC account encoding,
// and inbound settings decoration.
type ProtocolAdapter interface {
	Protocol() string
	CompileClients(inbound *domain.Inbound, users []domain.User, accessor *StreamAccessor) ([]XrayClient, error)
	BuildAccount(inbound *domain.Inbound, user *domain.User, accessor *StreamAccessor) (*proto.TypedMessage, error)
	DecorateSettings(inbound *domain.Inbound, settingsMap map[string]interface{})
}

// FilterActiveUsersForInbound returns active users assigned to inbound.Tag.
func FilterActiveUsersForInbound(inbound *domain.Inbound, users []domain.User) []domain.User {
	var result []domain.User
	for _, u := range users {
		if u.IsActive() && u.HasInbound(inbound.Tag) {
			result = append(result, u)
		}
	}
	return result
}

// ProtocolRegistry stores registered ProtocolAdapter strategies keyed by protocol name.
type ProtocolRegistry struct {
	mu       sync.RWMutex
	adapters map[string]ProtocolAdapter
}

// NewProtocolRegistry creates a ProtocolRegistry preloaded with built-in adapters.
func NewProtocolRegistry() *ProtocolRegistry {
	r := &ProtocolRegistry{
		adapters: make(map[string]ProtocolAdapter),
	}
	r.registerBuiltins()
	return r
}

func (r *ProtocolRegistry) registerBuiltins() {
	r.Register(&VLESSAdapter{})
	r.Register(&VMessAdapter{})
	r.Register(&TrojanAdapter{})
	r.Register(&ShadowsocksAdapter{})
	r.Register(&Shadowsocks2022Adapter{})
	r.Register(&SocksAdapter{})
	r.Register(&HTTPAdapter{})
	r.Register(&DokodemoDoorAdapter{})
}

var defaultProtocolRegistry = NewProtocolRegistry()

// DefaultProtocolRegistry returns the process-wide default ProtocolRegistry.
func DefaultProtocolRegistry() *ProtocolRegistry {
	return defaultProtocolRegistry
}

// BuildAccountMessage constructs a gRPC TypedMessage account payload using the default registry.
func BuildAccountMessage(inbound *domain.Inbound, u *domain.User) (*proto.TypedMessage, error) {
	return DefaultProtocolRegistry().BuildAccountMessage(inbound, u)
}

// Register adds or replaces a ProtocolAdapter in the registry.
func (r *ProtocolRegistry) Register(adapter ProtocolAdapter) {
	if adapter == nil {
		return
	}
	p := strings.ToLower(strings.TrimSpace(adapter.Protocol()))
	if p == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.adapters[p] = adapter
}

// Get retrieves the adapter registered for protocol.
func (r *ProtocolRegistry) Get(protocol string) (ProtocolAdapter, bool) {
	p := strings.ToLower(strings.TrimSpace(protocol))
	r.mu.RLock()
	defer r.mu.RUnlock()
	a, ok := r.adapters[p]
	return a, ok
}

// ResolveAdapter resolves the adapter for inbound, distinguishing classic Shadowsocks and SS-2022.
func (r *ProtocolRegistry) ResolveAdapter(inbound *domain.Inbound) (ProtocolAdapter, bool) {
	if inbound == nil {
		return nil, false
	}
	p := strings.ToLower(strings.TrimSpace(inbound.Protocol))
	if p == "shadowsocks" || p == "ss" {
		accessor := NewStreamAccessorFromInbound(inbound)
		method := strings.ToLower(accessor.ResolveShadowsocksMethod())
		if strings.Contains(method, "2022-blake3") {
			if a, ok := r.Get("shadowsocks-2022"); ok {
				return a, true
			}
		}
		return r.Get("shadowsocks")
	}
	if p == "shadowsocks-2022" || p == "ss-2022" || p == "ss2022" {
		if a, ok := r.Get("shadowsocks-2022"); ok {
			return a, true
		}
	}
	return r.Get(p)
}

// BuildAccountMessage constructs a gRPC TypedMessage account payload for inbound and user.
func (r *ProtocolRegistry) BuildAccountMessage(inbound *domain.Inbound, u *domain.User) (*proto.TypedMessage, error) {
	if inbound == nil || u == nil {
		return nil, fmt.Errorf("%w: inbound or user cannot be nil", domain.ErrInvalidInput)
	}

	adapter, ok := r.ResolveAdapter(inbound)
	if !ok {
		return nil, fmt.Errorf("%w: unsupported protocol %s", domain.ErrInvalidInput, inbound.Protocol)
	}

	accessor := NewStreamAccessorFromInbound(inbound)
	return adapter.BuildAccount(inbound, u, accessor)
}

// ResolveVLESSClientFlow resolves the effective per-client flow for a VLESS inbound and user.
func ResolveVLESSClientFlow(inbound *domain.Inbound, accessor *StreamAccessor, userFlow string) string {
	if inbound == nil || !accessor.SupportsVisionFlow(inbound.Protocol) {
		return ""
	}
	trimmedUserFlow := strings.TrimSpace(userFlow)
	if strings.EqualFold(trimmedUserFlow, "none") {
		return ""
	}
	if trimmedUserFlow != "" {
		return trimmedUserFlow
	}
	return accessor.ResolveVisionFlow(inbound.Protocol)
}

// VLESSAdapter implements ProtocolAdapter for VLESS.
type VLESSAdapter struct{}

func (a *VLESSAdapter) Protocol() string { return "vless" }

func (a *VLESSAdapter) CompileClients(inbound *domain.Inbound, users []domain.User, accessor *StreamAccessor) ([]XrayClient, error) {
	activeUsers := FilterActiveUsersForInbound(inbound, users)
	clients := make([]XrayClient, 0, len(activeUsers))
	for _, u := range activeUsers {
		clients = append(clients, XrayClient{
			ID:    u.UUID,
			Flow:  ResolveVLESSClientFlow(inbound, accessor, u.Flow),
			Email: u.Email,
			Level: 0,
		})
	}
	return clients, nil
}

func (a *VLESSAdapter) BuildAccount(inbound *domain.Inbound, user *domain.User, accessor *StreamAccessor) (*proto.TypedMessage, error) {
	flow := ResolveVLESSClientFlow(inbound, accessor, user.Flow)
	return proto.ToTypedMessage(&proto.VLESSAccount{
		Id:   user.UUID,
		Flow: flow,
	})
}

func (a *VLESSAdapter) DecorateSettings(inbound *domain.Inbound, settingsMap map[string]interface{}) {
	if settingsMap["decryption"] == nil {
		settingsMap["decryption"] = "none"
	}
	// Compiled Xray config.json must never emit top-level inbounds[].settings.flow,
	// because Xray-core's VLessInboundConfig.Build() backfills it onto any client
	// whose per-client flow is omitted (""). Flow is emitted strictly per client.
	for k := range settingsMap {
		if strings.EqualFold(k, "flow") {
			delete(settingsMap, k)
		}
	}
}

// VMessAdapter implements ProtocolAdapter for VMess.
type VMessAdapter struct{}

func (a *VMessAdapter) Protocol() string { return "vmess" }

func (a *VMessAdapter) CompileClients(inbound *domain.Inbound, users []domain.User, accessor *StreamAccessor) ([]XrayClient, error) {
	activeUsers := FilterActiveUsersForInbound(inbound, users)
	clients := make([]XrayClient, 0, len(activeUsers))
	for _, u := range activeUsers {
		clients = append(clients, XrayClient{
			ID:    u.UUID,
			Email: u.Email,
			Level: 0,
		})
	}
	return clients, nil
}

func (a *VMessAdapter) BuildAccount(inbound *domain.Inbound, user *domain.User, accessor *StreamAccessor) (*proto.TypedMessage, error) {
	return proto.ToTypedMessage(&proto.VMessAccount{
		Id: user.UUID,
		SecuritySettings: &proto.SecurityConfig{
			Type: proto.SecurityType_AUTO,
		},
	})
}

func (a *VMessAdapter) DecorateSettings(inbound *domain.Inbound, settingsMap map[string]interface{}) {}

// TrojanAdapter implements ProtocolAdapter for Trojan.
type TrojanAdapter struct{}

func (a *TrojanAdapter) Protocol() string { return "trojan" }

func (a *TrojanAdapter) CompileClients(inbound *domain.Inbound, users []domain.User, accessor *StreamAccessor) ([]XrayClient, error) {
	activeUsers := FilterActiveUsersForInbound(inbound, users)
	clients := make([]XrayClient, 0, len(activeUsers)+1)
	for _, u := range activeUsers {
		clients = append(clients, XrayClient{
			Password: u.UUID,
			Email:    u.Email,
			Level:    0,
		})
	}

	var settingsMap map[string]interface{}
	if s := strings.TrimSpace(inbound.SettingsJSON); s != "" && s != "null" && s != "{}" {
		if err := json.Unmarshal([]byte(s), &settingsMap); err != nil {
			return nil, fmt.Errorf("%w: trojan inbound %s has invalid settings json: %w", domain.ErrInvalidInput, inbound.Tag, err)
		}
	}
	if pwd, ok := settingsMap["password"].(string); ok && strings.TrimSpace(pwd) != "" {
		fixedPwd := strings.TrimSpace(pwd)
		hasFixed := false
		for _, c := range clients {
			if c.Password == fixedPwd {
				hasFixed = true
				break
			}
		}
		if !hasFixed {
			clients = append(clients, XrayClient{
				Password: fixedPwd,
				Email:    inbound.Tag + "@trojan.local",
				Level:    0,
			})
		}
	}
	return clients, nil
}

func (a *TrojanAdapter) BuildAccount(inbound *domain.Inbound, user *domain.User, accessor *StreamAccessor) (*proto.TypedMessage, error) {
	return proto.ToTypedMessage(&proto.TrojanAccount{
		Password: user.UUID,
	})
}

func (a *TrojanAdapter) DecorateSettings(inbound *domain.Inbound, settingsMap map[string]interface{}) {}

// ShadowsocksAdapter implements ProtocolAdapter for classic AEAD Shadowsocks.
type ShadowsocksAdapter struct{}

func (a *ShadowsocksAdapter) Protocol() string { return "shadowsocks" }

func (a *ShadowsocksAdapter) CompileClients(inbound *domain.Inbound, users []domain.User, accessor *StreamAccessor) ([]XrayClient, error) {
	ssMethod := accessor.ResolveShadowsocksMethod()
	activeUsers := FilterActiveUsersForInbound(inbound, users)
	clients := make([]XrayClient, 0, len(activeUsers))
	for _, u := range activeUsers {
		clients = append(clients, XrayClient{
			Password: u.UUID,
			Method:   ssMethod,
			Email:    u.Email,
			Level:    0,
		})
	}
	return clients, nil
}

// IsDeprecatedShadowsocksMethod reports whether method is a plaintext Shadowsocks cipher removed in Xray-core v26.7.11+.
func IsDeprecatedShadowsocksMethod(method string) bool {
	switch strings.ToLower(strings.TrimSpace(method)) {
	case "none", "plain":
		return true
	default:
		return false
	}
}

// ValidateShadowsocksSettingsMethod scans every top-level method/cipher key (case-insensitive, including duplicates)
// and rejects deprecated plaintext Shadowsocks ciphers ("none" / "plain").
func ValidateShadowsocksSettingsMethod(settingsJSON string) error {
	trimmed := strings.TrimSpace(settingsJSON)
	if trimmed == "" || trimmed == "{}" || trimmed == "null" {
		return nil
	}
	dec := json.NewDecoder(strings.NewReader(trimmed))
	tok, err := dec.Token()
	if err != nil {
		return nil
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return nil
	}
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil
		}
		key, ok := keyTok.(string)
		if !ok {
			return nil
		}
		var rawVal json.RawMessage
		if err := dec.Decode(&rawVal); err != nil {
			return nil
		}
		if !strings.EqualFold(key, "method") && !strings.EqualFold(key, "cipher") {
			continue
		}
		var val string
		if err := json.Unmarshal(rawVal, &val); err != nil {
			continue
		}
		if IsDeprecatedShadowsocksMethod(val) {
			return fmt.Errorf("%w: shadowsocks cipher %q has been removed in Xray-core v26.7.11+; please switch to an AEAD or SS-2022 cipher", domain.ErrInvalidInput, strings.TrimSpace(val))
		}
	}
	return nil
}

func (a *ShadowsocksAdapter) BuildAccount(inbound *domain.Inbound, user *domain.User, accessor *StreamAccessor) (*proto.TypedMessage, error) {
	if err := ValidateShadowsocksSettingsMethod(inbound.SettingsJSON); err != nil {
		return nil, err
	}
	method := accessor.ResolveShadowsocksMethod()
	if IsDeprecatedShadowsocksMethod(method) {
		return nil, fmt.Errorf("%w: shadowsocks cipher %q has been removed in Xray-core v26.7.11+; please switch to an AEAD or SS-2022 cipher", domain.ErrInvalidInput, strings.TrimSpace(method))
	}
	cipherType := proto.CipherType_AES_128_GCM
	switch strings.ToLower(strings.TrimSpace(method)) {
	case "aes-256-gcm":
		cipherType = proto.CipherType_AES_256_GCM
	case "chacha20-poly1305", "chacha20-ietf-poly1305":
		cipherType = proto.CipherType_CHACHA20_POLY1305
	case "xchacha20-poly1305", "xchacha20-ietf-poly1305":
		cipherType = proto.CipherType_XCHACHA20_POLY1305
	case "aes-128-gcm":
		cipherType = proto.CipherType_AES_128_GCM
	}

	return proto.ToTypedMessage(&proto.ShadowsocksAccount{
		Password:   user.UUID,
		CipherType: cipherType,
	})
}

func (a *ShadowsocksAdapter) DecorateSettings(inbound *domain.Inbound, settingsMap map[string]interface{}) {
	if _, ok := settingsMap["network"]; !ok {
		settingsMap["network"] = "tcp,udp"
	}
}

// Shadowsocks2022Adapter implements ProtocolAdapter for Shadowsocks 2022 multi-user mode.
type Shadowsocks2022Adapter struct{}

func (a *Shadowsocks2022Adapter) Protocol() string { return "shadowsocks-2022" }

func (a *Shadowsocks2022Adapter) CompileClients(inbound *domain.Inbound, users []domain.User, accessor *StreamAccessor) ([]XrayClient, error) {
	if accessor == nil {
		accessor = NewStreamAccessorFromInbound(inbound)
	}
	method := accessor.ResolveShadowsocksMethod()
	switch strings.ToLower(strings.TrimSpace(method)) {
	case "2022-blake3-aes-128-gcm", "2022-blake3-aes-256-gcm":
	default:
		return nil, fmt.Errorf("%w: shadowsocks-2022 multi-user mode only supports 2022-blake3-aes-128-gcm and 2022-blake3-aes-256-gcm, got %q", domain.ErrInvalidInput, method)
	}

	activeUsers := FilterActiveUsersForInbound(inbound, users)
	clients := make([]XrayClient, 0, len(activeUsers))
	for _, u := range activeUsers {
		clients = append(clients, XrayClient{
			Password: u.UUID,
			Email:    u.Email,
			Level:    0,
		})
	}
	return clients, nil
}

func (a *Shadowsocks2022Adapter) BuildAccount(inbound *domain.Inbound, user *domain.User, accessor *StreamAccessor) (*proto.TypedMessage, error) {
	if err := ValidateShadowsocksSettingsMethod(inbound.SettingsJSON); err != nil {
		return nil, err
	}
	if accessor != nil && IsDeprecatedShadowsocksMethod(accessor.ResolveShadowsocksMethod()) {
		return nil, fmt.Errorf("%w: shadowsocks cipher %q has been removed in Xray-core v26.7.11+; please switch to an AEAD or SS-2022 cipher", domain.ErrInvalidInput, strings.TrimSpace(accessor.ResolveShadowsocksMethod()))
	}
	return proto.ToTypedMessage(&proto.Shadowsocks2022Account{
		Key: user.UUID,
	})
}

func (a *Shadowsocks2022Adapter) DecorateSettings(inbound *domain.Inbound, settingsMap map[string]interface{}) {
	accessor := NewStreamAccessorFromInbound(inbound)
	method := accessor.ResolveShadowsocksMethod()
	if !strings.Contains(method, "2022-blake3") {
		method = "2022-blake3-aes-128-gcm"
	}
	settingsMap["method"] = method
	if _, ok := settingsMap["network"]; !ok {
		settingsMap["network"] = "tcp,udp"
	}
}

// SocksAdapter implements ProtocolAdapter for SOCKS.
type SocksAdapter struct{}

func (a *SocksAdapter) Protocol() string { return "socks" }

func (a *SocksAdapter) CompileClients(inbound *domain.Inbound, users []domain.User, accessor *StreamAccessor) ([]XrayClient, error) {
	return nil, nil
}

func (a *SocksAdapter) BuildAccount(inbound *domain.Inbound, user *domain.User, accessor *StreamAccessor) (*proto.TypedMessage, error) {
	return nil, fmt.Errorf("%w: socks protocol does not support dynamic account operations", domain.ErrInvalidInput)
}

func (a *SocksAdapter) DecorateSettings(inbound *domain.Inbound, settingsMap map[string]interface{}) {
	if _, ok := settingsMap["udp"]; !ok {
		settingsMap["udp"] = true
	}
	if _, ok := settingsMap["auth"]; !ok {
		settingsMap["auth"] = "noauth"
	}
}

// HTTPAdapter implements ProtocolAdapter for HTTP.
type HTTPAdapter struct{}

func (a *HTTPAdapter) Protocol() string { return "http" }

func (a *HTTPAdapter) CompileClients(inbound *domain.Inbound, users []domain.User, accessor *StreamAccessor) ([]XrayClient, error) {
	return nil, nil
}

func (a *HTTPAdapter) BuildAccount(inbound *domain.Inbound, user *domain.User, accessor *StreamAccessor) (*proto.TypedMessage, error) {
	return nil, fmt.Errorf("%w: http protocol does not support dynamic account operations", domain.ErrInvalidInput)
}

func (a *HTTPAdapter) DecorateSettings(inbound *domain.Inbound, settingsMap map[string]interface{}) {
	if _, ok := settingsMap["allowTransparent"]; !ok {
		settingsMap["allowTransparent"] = false
	}
}

// DokodemoDoorAdapter implements ProtocolAdapter for dokodemo-door.
type DokodemoDoorAdapter struct{}

func (a *DokodemoDoorAdapter) Protocol() string { return "dokodemo-door" }

func (a *DokodemoDoorAdapter) CompileClients(inbound *domain.Inbound, users []domain.User, accessor *StreamAccessor) ([]XrayClient, error) {
	return nil, nil
}

func (a *DokodemoDoorAdapter) BuildAccount(inbound *domain.Inbound, user *domain.User, accessor *StreamAccessor) (*proto.TypedMessage, error) {
	return nil, fmt.Errorf("%w: dokodemo-door protocol does not support dynamic account operations", domain.ErrInvalidInput)
}

func (a *DokodemoDoorAdapter) DecorateSettings(inbound *domain.Inbound, settingsMap map[string]interface{}) {
	if _, ok := settingsMap["followRedirect"]; !ok {
		settingsMap["followRedirect"] = false
	}
}
