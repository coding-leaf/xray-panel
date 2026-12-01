package xrayrpc

import (
	"panel/internal/domain"
	"panel/internal/xrayrpc/proto"
)

// AccountBuilder builds gRPC account TypedMessage payloads for a protocol.
type AccountBuilder interface {
	Protocol() string
	BuildAccount(inbound *domain.Inbound, user *domain.User, accessor *StreamAccessor) (*proto.TypedMessage, error)
}

type accountBuilderAdapter struct {
	builder AccountBuilder
}

func (a *accountBuilderAdapter) Protocol() string {
	return a.builder.Protocol()
}

func (a *accountBuilderAdapter) BuildAccount(inbound *domain.Inbound, user *domain.User, accessor *StreamAccessor) (*proto.TypedMessage, error) {
	return a.builder.BuildAccount(inbound, user, accessor)
}

func (a *accountBuilderAdapter) CompileClients(inbound *domain.Inbound, users []domain.User, accessor *StreamAccessor) ([]XrayClient, error) {
	return nil, nil
}

func (a *accountBuilderAdapter) DecorateSettings(inbound *domain.Inbound, settingsMap map[string]interface{}) {
}

// AccountRegistry adapts ProtocolRegistry to the legacy AccountBuilder interface.
type AccountRegistry struct {
	protoRegistry *ProtocolRegistry
}

// NewAccountRegistry creates an AccountRegistry backed by a fresh ProtocolRegistry.
func NewAccountRegistry() *AccountRegistry {
	return &AccountRegistry{
		protoRegistry: NewProtocolRegistry(),
	}
}

var defaultAccountRegistry = &AccountRegistry{
	protoRegistry: DefaultProtocolRegistry(),
}

// DefaultAccountRegistry returns the global default AccountRegistry.
func DefaultAccountRegistry() *AccountRegistry {
	return defaultAccountRegistry
}

// RegisterAccountBuilder registers a custom AccountBuilder on the default registry.
func RegisterAccountBuilder(b AccountBuilder) {
	defaultAccountRegistry.Register(b)
}

// Register adds an AccountBuilder to the registry.
func (r *AccountRegistry) Register(b AccountBuilder) {
	if b == nil {
		return
	}
	if pa, ok := b.(ProtocolAdapter); ok {
		r.protoRegistry.Register(pa)
		return
	}
	r.protoRegistry.Register(&accountBuilderAdapter{builder: b})
}

// Get retrieves the AccountBuilder for protocol.
func (r *AccountRegistry) Get(protocol string) (AccountBuilder, bool) {
	return r.protoRegistry.Get(protocol)
}

// BuildAccountMessage constructs a gRPC TypedMessage account using the default registry.
func BuildAccountMessage(inbound *domain.Inbound, u *domain.User) (*proto.TypedMessage, error) {
	return DefaultProtocolRegistry().BuildAccountMessage(inbound, u)
}

// BuildAccountMessage constructs a gRPC TypedMessage account using this registry.
func (r *AccountRegistry) BuildAccountMessage(inbound *domain.Inbound, u *domain.User) (*proto.TypedMessage, error) {
	return r.protoRegistry.BuildAccountMessage(inbound, u)
}

// Compatibility aliases.
type (
	VLESSAccountBuilder           = VLESSAdapter
	VMessAccountBuilder           = VMessAdapter
	TrojanAccountBuilder          = TrojanAdapter
	ShadowsocksAccountBuilder     = ShadowsocksAdapter
	Shadowsocks2022AccountBuilder = Shadowsocks2022Adapter
)
