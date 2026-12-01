package xray

import (
	"fmt"
	"strings"
	"sync"

	"panel/internal/adapter/xray/proto"
	"panel/internal/domain"
	"panel/internal/xrayrpc"
)

// SupportsDynamicUserManagement 辅助函数：判断协议是否支持动态用户热拔插
func SupportsDynamicUserManagement(protocol string) bool {
	return xrayrpc.SupportsDynamicUserManagement(protocol)
}

// ProtocolAdapter 统一协议适配器接口，覆盖静态 clients 编译、动态 gRPC 账户构建与 settings 规范化调整
type ProtocolAdapter interface {
	Protocol() string
	CompileClients(inbound *domain.Inbound, users []domain.User, accessor *InboundStreamAccessor) ([]XrayClient, error)
	BuildAccount(inbound *domain.Inbound, user *domain.User, accessor *InboundStreamAccessor) (*proto.TypedMessage, error)
	DecorateSettings(inbound *domain.Inbound, settingsMap map[string]interface{})
}

func filterActiveUsersForInbound(inbound *domain.Inbound, users []domain.User) []domain.User {
	return xrayrpc.FilterActiveUsersForInbound(inbound, users)
}

func resolveVLESSClientFlow(inbound *domain.Inbound, accessor *InboundStreamAccessor, userFlow string) string {
	return xrayrpc.ResolveVLESSClientFlow(inbound, accessor.unwrap(), userFlow)
}

type rpcAdapterWrapper struct {
	inner xrayrpc.ProtocolAdapter
}

func (w rpcAdapterWrapper) Protocol() string {
	return w.inner.Protocol()
}

func (w rpcAdapterWrapper) CompileClients(inbound *domain.Inbound, users []domain.User, accessor *InboundStreamAccessor) ([]XrayClient, error) {
	return w.inner.CompileClients(inbound, users, accessor.unwrap())
}

func (w rpcAdapterWrapper) BuildAccount(inbound *domain.Inbound, user *domain.User, accessor *InboundStreamAccessor) (*proto.TypedMessage, error) {
	return w.inner.BuildAccount(inbound, user, accessor.unwrap())
}

func (w rpcAdapterWrapper) DecorateSettings(inbound *domain.Inbound, settingsMap map[string]interface{}) {
	w.inner.DecorateSettings(inbound, settingsMap)
}

// ProtocolRegistry 协议适配器策略注册中心
type ProtocolRegistry struct {
	rpcReg   *xrayrpc.ProtocolRegistry
	mu       sync.RWMutex
	adapters map[string]ProtocolAdapter
}

// NewProtocolRegistry 创建并初始化内置适配器的注册中心
func NewProtocolRegistry() *ProtocolRegistry {
	return &ProtocolRegistry{
		rpcReg:   xrayrpc.NewProtocolRegistry(),
		adapters: make(map[string]ProtocolAdapter),
	}
}

var defaultProtocolRegistry = &ProtocolRegistry{
	rpcReg:   xrayrpc.DefaultProtocolRegistry(),
	adapters: make(map[string]ProtocolAdapter),
}

// DefaultProtocolRegistry 获取全局默认协议适配器注册中心
func DefaultProtocolRegistry() *ProtocolRegistry {
	return defaultProtocolRegistry
}

// Register 注册协议适配策略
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

// Get 获取指定协议名的适配策略
func (r *ProtocolRegistry) Get(protocol string) (ProtocolAdapter, bool) {
	p := strings.ToLower(strings.TrimSpace(protocol))
	r.mu.RLock()
	custom, ok := r.adapters[p]
	r.mu.RUnlock()
	if ok {
		return custom, true
	}
	if rpcAdapter, found := r.rpcReg.Get(p); found {
		return rpcAdapterWrapper{inner: rpcAdapter}, true
	}
	return nil, false
}

// ResolveAdapter 根据 Inbound 配置智能解析对应的协议适配器 (如识别 SS2022 与传统 SS)
func (r *ProtocolRegistry) ResolveAdapter(inbound *domain.Inbound) (ProtocolAdapter, bool) {
	if inbound == nil {
		return nil, false
	}
	p := strings.ToLower(strings.TrimSpace(inbound.Protocol))
	if p == "shadowsocks" || p == "ss" {
		accessor := NewInboundStreamAccessorFromInbound(inbound)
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

// BuildAccountMessage 使用该注册中心根据 Inbound 与 User 构造 gRPC TypedMessage
func (r *ProtocolRegistry) BuildAccountMessage(inbound *domain.Inbound, u *domain.User) (*proto.TypedMessage, error) {
	if inbound == nil || u == nil {
		return nil, fmt.Errorf("%w: inbound or user cannot be nil", domain.ErrInvalidInput)
	}
	adapter, ok := r.ResolveAdapter(inbound)
	if !ok {
		return nil, fmt.Errorf("%w: unsupported protocol %s", domain.ErrInvalidInput, inbound.Protocol)
	}
	accessor := NewInboundStreamAccessorFromInbound(inbound)
	return adapter.BuildAccount(inbound, u, accessor)
}

// ---------------- 内置核心协议适配器薄转发 ----------------

type VLESSAdapter struct{ inner xrayrpc.VLESSAdapter }

func (a *VLESSAdapter) Protocol() string { return a.inner.Protocol() }
func (a *VLESSAdapter) CompileClients(inbound *domain.Inbound, users []domain.User, accessor *InboundStreamAccessor) ([]XrayClient, error) {
	return a.inner.CompileClients(inbound, users, accessor.unwrap())
}
func (a *VLESSAdapter) BuildAccount(inbound *domain.Inbound, user *domain.User, accessor *InboundStreamAccessor) (*proto.TypedMessage, error) {
	return a.inner.BuildAccount(inbound, user, accessor.unwrap())
}
func (a *VLESSAdapter) DecorateSettings(inbound *domain.Inbound, settingsMap map[string]interface{}) {
	a.inner.DecorateSettings(inbound, settingsMap)
}

type VMessAdapter struct{ inner xrayrpc.VMessAdapter }

func (a *VMessAdapter) Protocol() string { return a.inner.Protocol() }
func (a *VMessAdapter) CompileClients(inbound *domain.Inbound, users []domain.User, accessor *InboundStreamAccessor) ([]XrayClient, error) {
	return a.inner.CompileClients(inbound, users, accessor.unwrap())
}
func (a *VMessAdapter) BuildAccount(inbound *domain.Inbound, user *domain.User, accessor *InboundStreamAccessor) (*proto.TypedMessage, error) {
	return a.inner.BuildAccount(inbound, user, accessor.unwrap())
}
func (a *VMessAdapter) DecorateSettings(inbound *domain.Inbound, settingsMap map[string]interface{}) {
	a.inner.DecorateSettings(inbound, settingsMap)
}

type TrojanAdapter struct{ inner xrayrpc.TrojanAdapter }

func (a *TrojanAdapter) Protocol() string { return a.inner.Protocol() }
func (a *TrojanAdapter) CompileClients(inbound *domain.Inbound, users []domain.User, accessor *InboundStreamAccessor) ([]XrayClient, error) {
	return a.inner.CompileClients(inbound, users, accessor.unwrap())
}
func (a *TrojanAdapter) BuildAccount(inbound *domain.Inbound, user *domain.User, accessor *InboundStreamAccessor) (*proto.TypedMessage, error) {
	return a.inner.BuildAccount(inbound, user, accessor.unwrap())
}
func (a *TrojanAdapter) DecorateSettings(inbound *domain.Inbound, settingsMap map[string]interface{}) {
	a.inner.DecorateSettings(inbound, settingsMap)
}

type ShadowsocksAdapter struct{ inner xrayrpc.ShadowsocksAdapter }

func (a *ShadowsocksAdapter) Protocol() string { return a.inner.Protocol() }
func (a *ShadowsocksAdapter) CompileClients(inbound *domain.Inbound, users []domain.User, accessor *InboundStreamAccessor) ([]XrayClient, error) {
	return a.inner.CompileClients(inbound, users, accessor.unwrap())
}
func (a *ShadowsocksAdapter) BuildAccount(inbound *domain.Inbound, user *domain.User, accessor *InboundStreamAccessor) (*proto.TypedMessage, error) {
	return a.inner.BuildAccount(inbound, user, accessor.unwrap())
}
func (a *ShadowsocksAdapter) DecorateSettings(inbound *domain.Inbound, settingsMap map[string]interface{}) {
	a.inner.DecorateSettings(inbound, settingsMap)
}

type Shadowsocks2022Adapter struct{ inner xrayrpc.Shadowsocks2022Adapter }

func (a *Shadowsocks2022Adapter) Protocol() string { return a.inner.Protocol() }
func (a *Shadowsocks2022Adapter) CompileClients(inbound *domain.Inbound, users []domain.User, accessor *InboundStreamAccessor) ([]XrayClient, error) {
	return a.inner.CompileClients(inbound, users, accessor.unwrap())
}
func (a *Shadowsocks2022Adapter) BuildAccount(inbound *domain.Inbound, user *domain.User, accessor *InboundStreamAccessor) (*proto.TypedMessage, error) {
	return a.inner.BuildAccount(inbound, user, accessor.unwrap())
}
func (a *Shadowsocks2022Adapter) DecorateSettings(inbound *domain.Inbound, settingsMap map[string]interface{}) {
	a.inner.DecorateSettings(inbound, settingsMap)
}

type SocksAdapter struct{ inner xrayrpc.SocksAdapter }

func (a *SocksAdapter) Protocol() string { return a.inner.Protocol() }
func (a *SocksAdapter) CompileClients(inbound *domain.Inbound, users []domain.User, accessor *InboundStreamAccessor) ([]XrayClient, error) {
	return a.inner.CompileClients(inbound, users, accessor.unwrap())
}
func (a *SocksAdapter) BuildAccount(inbound *domain.Inbound, user *domain.User, accessor *InboundStreamAccessor) (*proto.TypedMessage, error) {
	return a.inner.BuildAccount(inbound, user, accessor.unwrap())
}
func (a *SocksAdapter) DecorateSettings(inbound *domain.Inbound, settingsMap map[string]interface{}) {
	a.inner.DecorateSettings(inbound, settingsMap)
}

type HTTPAdapter struct{ inner xrayrpc.HTTPAdapter }

func (a *HTTPAdapter) Protocol() string { return a.inner.Protocol() }
func (a *HTTPAdapter) CompileClients(inbound *domain.Inbound, users []domain.User, accessor *InboundStreamAccessor) ([]XrayClient, error) {
	return a.inner.CompileClients(inbound, users, accessor.unwrap())
}
func (a *HTTPAdapter) BuildAccount(inbound *domain.Inbound, user *domain.User, accessor *InboundStreamAccessor) (*proto.TypedMessage, error) {
	return a.inner.BuildAccount(inbound, user, accessor.unwrap())
}
func (a *HTTPAdapter) DecorateSettings(inbound *domain.Inbound, settingsMap map[string]interface{}) {
	a.inner.DecorateSettings(inbound, settingsMap)
}

type DokodemoDoorAdapter struct{ inner xrayrpc.DokodemoDoorAdapter }

func (a *DokodemoDoorAdapter) Protocol() string { return a.inner.Protocol() }
func (a *DokodemoDoorAdapter) CompileClients(inbound *domain.Inbound, users []domain.User, accessor *InboundStreamAccessor) ([]XrayClient, error) {
	return a.inner.CompileClients(inbound, users, accessor.unwrap())
}
func (a *DokodemoDoorAdapter) BuildAccount(inbound *domain.Inbound, user *domain.User, accessor *InboundStreamAccessor) (*proto.TypedMessage, error) {
	return a.inner.BuildAccount(inbound, user, accessor.unwrap())
}
func (a *DokodemoDoorAdapter) DecorateSettings(inbound *domain.Inbound, settingsMap map[string]interface{}) {
	a.inner.DecorateSettings(inbound, settingsMap)
}
