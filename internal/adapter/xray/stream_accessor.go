package xray

import (
	"panel/internal/domain"
	"panel/internal/pkg/crypto"
	"panel/internal/xrayrpc"
)

// StreamSettingsDTO 传输层与安全层配置模型
type (
	StreamSettingsDTO  = xrayrpc.StreamSettingsDTO
	RealitySettingsDTO = xrayrpc.RealitySettingsDTO
	TLSSettingsDTO     = xrayrpc.TLSSettingsDTO
	XHTTPSettingsDTO   = xrayrpc.XHTTPSettingsDTO
	WSSettingsDTO      = xrayrpc.WSSettingsDTO
	GRPCSettingsDTO    = xrayrpc.GRPCSettingsDTO
)

// InboundStreamAccessor 统一强类型解析与访问器，屏蔽弱类型 map[string]interface{}
type InboundStreamAccessor struct {
	*xrayrpc.StreamAccessor
}

func (a *InboundStreamAccessor) unwrap() *xrayrpc.StreamAccessor {
	if a == nil {
		return nil
	}
	return a.StreamAccessor
}

// NewInboundStreamAccessor 创建流配置访问器
func NewInboundStreamAccessor(streamSettingsJSON, settingsJSON string) *InboundStreamAccessor {
	return &InboundStreamAccessor{
		StreamAccessor: xrayrpc.NewStreamAccessor(streamSettingsJSON, settingsJSON),
	}
}

// NewInboundStreamAccessorFromInbound 从 domain.Inbound 创建访问器
func NewInboundStreamAccessorFromInbound(inb *domain.Inbound) *InboundStreamAccessor {
	return &InboundStreamAccessor{
		StreamAccessor: xrayrpc.NewStreamAccessorFromInbound(inb),
	}
}

// GetRealityPublicKey 提取 REALITY 公钥，若缺失则尝试从私钥动态推导
func (a *InboundStreamAccessor) GetRealityPublicKey() string {
	if a == nil || a.StreamAccessor == nil || a.StreamSettings == nil || a.StreamSettings.RealitySettings == nil {
		return ""
	}
	r := a.StreamSettings.RealitySettings
	if r.PublicKey != "" {
		return r.PublicKey
	}
	if r.PrivateKey != "" {
		return crypto.DerivePublicKeyFromPrivate(r.PrivateKey)
	}
	return ""
}
