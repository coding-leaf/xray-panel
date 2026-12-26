package xray

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"

	"panel/internal/domain"
	"panel/internal/xrayrpc"
)

// XrayCompiler 强类型 Xray 配置单向编译器
type XrayCompiler struct {
	grpcPort int
	registry *xrayrpc.ProtocolRegistry
	logLevel string
	mu       sync.RWMutex
}

func NewXrayCompiler(grpcPort ...int) *XrayCompiler {
	port := 8080
	if len(grpcPort) > 0 && grpcPort[0] > 0 {
		port = grpcPort[0]
	}
	return &XrayCompiler{
		grpcPort: port,
		registry: xrayrpc.DefaultProtocolRegistry(),
		logLevel: "warning",
	}
}

// SetLogLevel 设置 Xray 核心运行日志等级（支持 debug, info, warning, error, none；缺省/非法回退为 warning）
func (c *XrayCompiler) SetLogLevel(lvl string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	lvl = strings.ToLower(strings.TrimSpace(lvl))
	switch lvl {
	case "debug", "info", "warning", "error", "none":
		c.logLevel = lvl
	case "warn":
		c.logLevel = "warning"
	default:
		c.logLevel = "warning"
	}
}

// GetLogLevel 获取当前配置的 Xray 核心运行日志等级，默认 warning
func (c *XrayCompiler) GetLogLevel() string {
	if c == nil {
		return "warning"
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.logLevel == "" {
		return "warning"
	}
	return c.logLevel
}

// WithProtocolRegistry 配置自定义协议适配器注册中心
func (c *XrayCompiler) WithProtocolRegistry(reg *xrayrpc.ProtocolRegistry) *XrayCompiler {
	c.registry = reg
	return c
}

func (c *XrayCompiler) getRegistry() *xrayrpc.ProtocolRegistry {
	if c != nil && c.registry != nil {
		return c.registry
	}
	return xrayrpc.DefaultProtocolRegistry()
}

func newBaseXrayConfig(logLevel string) *XrayConfigFile {
	return &XrayConfigFile{
		Log: &XrayLogConfig{
			Access:   "/var/log/xray/access.log",
			Error:    "/var/log/xray/error.log",
			LogLevel: logLevel,
		},
		API: &XrayAPIConfig{
			Tag:      "api",
			Services: []string{"HandlerService", "StatsService"},
		},
		Stats: &XrayStatsConfig{},
		Policy: &XrayPolicyConfig{
			Levels: map[string]XrayPolicyLevel{
				"0": {
					StatsUserUplink:   true,
					StatsUserDownlink: true,
					StatsUserOnline:   true,
				},
			},
			System: &XrayPolicySystem{
				StatsInboundUplink:    true,
				StatsInboundDownlink:  true,
				StatsOutboundUplink:   true,
				StatsOutboundDownlink: true,
			},
		},
		Inbounds:  make([]XrayInbound, 0),
		Outbounds: make([]XrayOutbound, 0),
	}
}

func appendAPIInbound(cfg *XrayConfigFile, apiPort int) {
	if apiPort <= 0 {
		apiPort = 8080
	}
	apiInboundSettings, _ := json.Marshal(map[string]interface{}{
		"rewriteAddress": "127.0.0.1",
	})
	cfg.Inbounds = append(cfg.Inbounds, XrayInbound{
		Tag:      "api",
		Listen:   "127.0.0.1",
		Port:     apiPort,
		Protocol: "dokodemo-door",
		Settings: apiInboundSettings,
	})
}

// Compile 将系统业务数据编译为合法的 Xray 官方根配置对象
func (c *XrayCompiler) Compile(
	inbounds []domain.Inbound,
	outbounds []domain.Outbound,
	routing *domain.RoutingConfig,
	dns *domain.DNSConfig,
	users []domain.User,
) (*XrayConfigFile, error) {
	cfg := newBaseXrayConfig(c.GetLogLevel())

	// 1. 编译 DNS
	cfg.DNS = compileDNSConfig(dns)

	// 2. 编译本机 Inbounds (NodeID == 0) & 注入用户 Clients
	for _, inb := range inbounds {
		if !inb.Enabled || inb.Tag == "api" || inb.NodeID != 0 {
			continue
		}
		compiledInbound, err := c.compileInbound(&inb, users)
		if err != nil {
			return nil, fmt.Errorf("compile inbound %s failed: %w", inb.Tag, err)
		}
		cfg.Inbounds = append(cfg.Inbounds, *compiledInbound)
	}

	// 注入默认 API Inbound (用于 gRPC 本地通信，动态端口或默认 8080)
	apiPort := 8080
	if c != nil && c.grpcPort > 0 {
		apiPort = c.grpcPort
	}
	appendAPIInbound(cfg, apiPort)

	// 3. 编译 Outbounds
	compiledOutbounds, err := c.compileOutbounds(outbounds)
	if err != nil {
		return nil, err
	}
	cfg.Outbounds = compiledOutbounds

	// 4. 分层编译 Routing 规则 (Layer 1 核心通信 + Layer 2 统一规则池单一事实源)
	cfg.Routing = compileRoutingConfig(routing)

	return cfg, nil
}

// CompileToJSON 编译并输出格式化美化的 JSON 字节流
func (c *XrayCompiler) CompileToJSON(
	inbounds []domain.Inbound,
	outbounds []domain.Outbound,
	routing *domain.RoutingConfig,
	dns *domain.DNSConfig,
	users []domain.User,
) ([]byte, error) {
	cfg, err := c.Compile(inbounds, outbounds, routing, dns, users)
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(cfg, "", "    ")
}

func sortRemoteInputs(inbounds []domain.Inbound, users []domain.User) ([]domain.Inbound, []domain.User) {
	sortedInbounds := make([]domain.Inbound, len(inbounds))
	copy(sortedInbounds, inbounds)
	sort.Slice(sortedInbounds, func(i, j int) bool {
		if sortedInbounds[i].SortOrder != sortedInbounds[j].SortOrder {
			return sortedInbounds[i].SortOrder < sortedInbounds[j].SortOrder
		}
		if sortedInbounds[i].ID != sortedInbounds[j].ID {
			return sortedInbounds[i].ID < sortedInbounds[j].ID
		}
		return sortedInbounds[i].Tag < sortedInbounds[j].Tag
	})

	sortedUsers := make([]domain.User, len(users))
	copy(sortedUsers, users)
	sort.Slice(sortedUsers, func(i, j int) bool {
		return sortedUsers[i].Email < sortedUsers[j].Email
	})
	return sortedInbounds, sortedUsers
}

// remoteAPIPort is the fixed loopback gRPC API port compiled into every remote node config.json
// (127.0.0.1:8080). It must stay aligned with cmd/agent's default --xray-grpc address.
const remoteAPIPort = 8080

// CompileRemoteNode 为远端直连节点编译独立的 Xray 配置（直连 freedom 出站 + 本地 127.0.0.1:8080 API 入站 + 节点启用入站）。
func (c *XrayCompiler) CompileRemoteNode(inbounds []domain.Inbound, users []domain.User) (*XrayConfigFile, error) {
	return c.CompileRemoteNodeFull(inbounds, nil, nil, nil, users, nil)
}

// CompileRemoteNodeToJSON 编译远端直连节点配置并序列化为格式化 JSON。
func (c *XrayCompiler) CompileRemoteNodeToJSON(inbounds []domain.Inbound, users []domain.User) ([]byte, error) {
	cfg, err := c.CompileRemoteNode(inbounds, users)
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(cfg, "", "    ")
}

// CompileRemoteNodeFull 编译远端直连节点的完整 Xray 配置（含自定义 Outbounds/Routing/DNS 与静态中转凭据）。
func (c *XrayCompiler) CompileRemoteNodeFull(
	inbounds []domain.Inbound,
	outbounds []domain.Outbound,
	routing *domain.RoutingConfig,
	dns *domain.DNSConfig,
	users []domain.User,
	staticClients []domain.StaticInboundClient,
) (*XrayConfigFile, error) {
	sortedInbounds, sortedUsers := sortRemoteInputs(inbounds, users)
	cfg := newBaseXrayConfig(c.GetLogLevel())
	cfg.DNS = compileDNSConfig(dns)

	staticByTag := make(map[string][]domain.StaticInboundClient)
	if len(staticClients) > 0 {
		sortedStatic := make([]domain.StaticInboundClient, len(staticClients))
		copy(sortedStatic, staticClients)
		sort.Slice(sortedStatic, func(i, j int) bool {
			if sortedStatic[i].InboundTag != sortedStatic[j].InboundTag {
				return sortedStatic[i].InboundTag < sortedStatic[j].InboundTag
			}
			if sortedStatic[i].Email != sortedStatic[j].Email {
				return sortedStatic[i].Email < sortedStatic[j].Email
			}
			return sortedStatic[i].ID < sortedStatic[j].ID
		})
		for _, sc := range sortedStatic {
			staticByTag[sc.InboundTag] = append(staticByTag[sc.InboundTag], sc)
		}
	}

	for _, inb := range sortedInbounds {
		if !inb.Enabled || inb.Tag == "api" {
			continue
		}
		compiledInbound, err := c.compileInboundWithStatic(&inb, sortedUsers, staticByTag[inb.Tag])
		if err != nil {
			return nil, fmt.Errorf("compile remote inbound %s failed: %w", inb.Tag, err)
		}
		cfg.Inbounds = append(cfg.Inbounds, *compiledInbound)
	}

	appendAPIInbound(cfg, remoteAPIPort)

	compiledOutbounds, err := c.compileOutbounds(outbounds)
	if err != nil {
		return nil, err
	}
	cfg.Outbounds = compiledOutbounds
	cfg.Routing = compileRoutingConfig(routing)

	return cfg, nil
}

// CompileRemoteNodeFullToJSON 编译远端直连节点的完整 Xray 配置并序列化为格式化 JSON。
func (c *XrayCompiler) CompileRemoteNodeFullToJSON(
	inbounds []domain.Inbound,
	outbounds []domain.Outbound,
	routing *domain.RoutingConfig,
	dns *domain.DNSConfig,
	users []domain.User,
	staticClients []domain.StaticInboundClient,
) ([]byte, error) {
	cfg, err := c.CompileRemoteNodeFull(inbounds, outbounds, routing, dns, users, staticClients)
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(cfg, "", "    ")
}

// BuildRemoteNodeUsers 为远端节点的动态用户入站生成按 (inboundTag, email) 排序的活跃授权用户清单。
func (c *XrayCompiler) BuildRemoteNodeUsers(inbounds []domain.Inbound, users []domain.User) ([]domain.AgentSyncUser, error) {
	sortedInbounds, sortedUsers := sortRemoteInputs(inbounds, users)
	result := make([]domain.AgentSyncUser, 0)

	for _, inb := range sortedInbounds {
		if !inb.Enabled || inb.Tag == "api" || !domain.SupportsDynamicUser(inb.Protocol) {
			continue
		}
		proto := strings.ToLower(strings.TrimSpace(inb.Protocol))
		accessor := xrayrpc.NewStreamAccessorFromInbound(&inb)
		method := ""
		switch proto {
		case "shadowsocks", "shadowsocks-2022", "ss", "ss-2022", "ss2022":
			if err := xrayrpc.ValidateShadowsocksSettingsMethod(inb.SettingsJSON); err != nil {
				return nil, fmt.Errorf("inbound %s: %w", inb.Tag, err)
			}
			method = accessor.ResolveShadowsocksMethod()
		}
		for _, u := range xrayrpc.FilterActiveUsersForInbound(&inb, sortedUsers) {
			flow := ""
			if proto == "vless" {
				flow = xrayrpc.ResolveVLESSClientFlow(&inb, accessor, u.Flow)
			}
			result = append(result, domain.AgentSyncUser{
				InboundTag: inb.Tag,
				Protocol:   proto,
				Email:      u.Email,
				UUID:       u.UUID,
				Flow:       flow,
				Method:     method,
			})
		}
	}

	return result, nil
}
