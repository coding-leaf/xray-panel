package xray

import (
	"encoding/json"

	"panel/internal/xrayrpc"
)

// XrayConfigFile 代表 Xray-core 官方根配置
type XrayConfigFile struct {
	Log       *XrayLogConfig     `json:"log,omitempty"`
	API       *XrayAPIConfig     `json:"api,omitempty"`
	Stats     *XrayStatsConfig   `json:"stats,omitempty"`
	Policy    *XrayPolicyConfig  `json:"policy,omitempty"`
	DNS       *XrayDNSConfig     `json:"dns,omitempty"`
	Routing   *XrayRoutingConfig `json:"routing,omitempty"`
	Inbounds  []XrayInbound      `json:"inbounds"`
	Outbounds []XrayOutbound     `json:"outbounds"`
}

type XrayLogConfig struct {
	Access   string `json:"access,omitempty"`
	Error    string `json:"error,omitempty"`
	LogLevel string `json:"loglevel,omitempty"` // debug, info, warning, error, none
}

type XrayAPIConfig struct {
	Tag      string   `json:"tag"`
	Services []string `json:"services"`
}

type XrayStatsConfig struct{}

type XrayPolicyConfig struct {
	Levels map[string]XrayPolicyLevel `json:"levels,omitempty"`
	System *XrayPolicySystem          `json:"system,omitempty"`
}

type XrayPolicyLevel struct {
	StatsUserUplink   bool `json:"statsUserUplink,omitempty"`
	StatsUserDownlink bool `json:"statsUserDownlink,omitempty"`
	StatsUserOnline   bool `json:"statsUserOnline,omitempty"`
}

type XrayPolicySystem struct {
	StatsInboundUplink    bool `json:"statsInboundUplink,omitempty"`
	StatsInboundDownlink  bool `json:"statsInboundDownlink,omitempty"`
	StatsOutboundUplink   bool `json:"statsOutboundUplink,omitempty"`
	StatsOutboundDownlink bool `json:"statsOutboundDownlink,omitempty"`
}

type XrayClient = xrayrpc.XrayClient

type XrayInboundSettings struct {
	Clients    []XrayClient   `json:"clients,omitempty"`
	Decryption string         `json:"decryption,omitempty"`
	Fallbacks  []XrayFallback `json:"fallbacks,omitempty"`
}

type XrayFallback struct {
	Alpn string `json:"alpn,omitempty"`
	Path string `json:"path,omitempty"`
	Dest string `json:"dest"`
	Xver int    `json:"xver,omitempty"`
}

type XraySniffingConfig struct {
	Enabled         bool     `json:"enabled"`
	DestOverride    []string `json:"destOverride,omitempty"` // ["http", "tls", "quic"]
	MetadataOnly    bool     `json:"metadataOnly,omitempty"`
	RouteOnly       bool     `json:"routeOnly,omitempty"`
	DomainsExcluded []string `json:"domainsExcluded,omitempty"`
	IPsExcluded     []string `json:"ipsExcluded,omitempty"`
}

type XrayStreamSettings struct {
	Network             string                   `json:"network,omitempty"`  // tcp, xhttp, ws, grpc, httpupgrade, mkcp
	Security            string                   `json:"security,omitempty"` // reality, tls, none
	RealitySettings     *XrayRealitySettings     `json:"realitySettings,omitempty"`
	TLSSettings         *XrayTLSSettings         `json:"tlsSettings,omitempty"`
	TCPSettings         json.RawMessage          `json:"tcpSettings,omitempty"`
	RAWSettings         json.RawMessage          `json:"rawSettings,omitempty"`
	SplitHTTPSettings   json.RawMessage          `json:"splithttpSettings,omitempty"`
	XHTTPSettings       json.RawMessage          `json:"xhttpSettings,omitempty"`
	WSSettings          *XrayWSSettings          `json:"wsSettings,omitempty"`
	GRPCSettings        *XrayGRPCSettings        `json:"grpcSettings,omitempty"`
	HTTPUpgradeSettings *XrayHTTPUpgradeSettings `json:"httpupgradeSettings,omitempty"`
	KCPSettings         *XrayKCPSettings         `json:"kcpSettings,omitempty"`
	Sockopt             *XraySockopt             `json:"sockopt,omitempty"`
}

type XrayHTTPUpgradeSettings struct {
	Path                string            `json:"path,omitempty"`
	Host                string            `json:"host,omitempty"`
	Headers             map[string]string `json:"headers,omitempty"`
	AcceptProxyProtocol bool              `json:"acceptProxyProtocol,omitempty"`
}

type XrayKCPSettings struct {
	Mtu              int            `json:"mtu,omitempty"`
	Tti              int            `json:"tti,omitempty"`
	UplinkCapacity   int            `json:"uplinkCapacity,omitempty"`
	DownlinkCapacity int            `json:"downlinkCapacity,omitempty"`
	Congestion       bool           `json:"congestion,omitempty"`
	ReadBufferSize   int            `json:"readBufferSize,omitempty"`
	WriteBufferSize  int            `json:"writeBufferSize,omitempty"`
	Header           *XrayKCPHeader `json:"header,omitempty"`
	Seed             string         `json:"seed,omitempty"`
}

type XrayKCPHeader struct {
	Type string `json:"type,omitempty"` // none, srtp, utp, wechat-video, dtls, wireguard
}

type XrayRealitySettings struct {
	Show                  bool                  `json:"show,omitempty"`
	Dest                  xrayrpc.RealityTarget `json:"dest,omitempty"`
	Target                xrayrpc.RealityTarget `json:"target,omitempty"`
	Password              string          `json:"password,omitempty"`
	Mldsa65Seed           string          `json:"mldsa65Seed,omitempty"`
	Mldsa65Verify         string          `json:"mldsa65Verify,omitempty"`
	LimitFallbackUpload   json.RawMessage `json:"limitFallbackUpload,omitempty"`
	LimitFallbackDownload json.RawMessage `json:"limitFallbackDownload,omitempty"`
	Xver                  int             `json:"xver,omitempty"`
	ServerNames           []string        `json:"serverNames,omitempty"` // 服务端专属 (复数)
	ServerName            string          `json:"serverName,omitempty"`  // 客户端专属 (单数)
	PrivateKey            string          `json:"privateKey,omitempty"`  // 服务端专属
	PublicKey             string          `json:"publicKey,omitempty"`   // 客户端专属
	ShortIds              []string        `json:"shortIds,omitempty"`    // 服务端专属 (复数)
	ShortId               string          `json:"shortId,omitempty"`     // 客户端专属 (单数)
	Fingerprint           string          `json:"fingerprint,omitempty"` // 客户端专属
	SpiderX               string          `json:"spiderX,omitempty"`     // 客户端专属
	MinClientVer          string          `json:"minClientVer,omitempty"`
	MaxClientVer          string          `json:"maxClientVer,omitempty"`
	MaxTimeDiff           int             `json:"maxTimeDiff,omitempty"`
}

type XrayTLSSettings struct {
	ServerName   string            `json:"serverName,omitempty"`
	Certificates []XrayCertificate `json:"certificates,omitempty"`
	ALPN         []string          `json:"alpn,omitempty"`
	Fingerprint  string            `json:"fingerprint,omitempty"`
}

type XrayCertificate struct {
	CertificateFile string `json:"certificateFile,omitempty"`
	KeyFile         string `json:"keyFile,omitempty"`
}

type XrayXHTTPSettings struct {
	Path  string          `json:"path,omitempty"`
	Mode  string          `json:"mode,omitempty"` // auto, stream-up, stream-one, packet-up
	Host  string          `json:"host,omitempty"`
	Extra json.RawMessage `json:"extra,omitempty"`
}

type XrayWSSettings struct {
	Path                string            `json:"path,omitempty"`
	Host                string            `json:"host,omitempty"`
	Headers             map[string]string `json:"headers,omitempty"`
	AcceptProxyProtocol bool              `json:"acceptProxyProtocol,omitempty"`
	HeartbeatPeriod     uint32            `json:"heartbeatPeriod,omitempty"`
}

type XrayGRPCSettings struct {
	ServiceName string `json:"serviceName,omitempty"`
	MultiMode   bool   `json:"multiMode,omitempty"`
}

type XraySockopt struct {
	Mark                 int    `json:"mark,omitempty"`
	Tproxy               string `json:"tproxy,omitempty"`
	TCPFastOpen          bool   `json:"tcpFastOpen,omitempty"`
	DialerProxy          string `json:"dialerProxy,omitempty"`
	AcceptProxyProtocol  bool   `json:"acceptProxyProtocol,omitempty"`
	DomainStrategy       string `json:"domainStrategy,omitempty"`
	TCPKeepAliveInterval int32  `json:"tcpKeepAliveInterval,omitempty"`
	TCPKeepAliveIdle     int32  `json:"tcpKeepAliveIdle,omitempty"`
	TCPUserTimeout       int32  `json:"tcpUserTimeout,omitempty"`
	TCPCongestion        string `json:"tcpCongestion,omitempty"`
	Interface            string `json:"interface,omitempty"`
	TcpMptcp             bool   `json:"tcpMptcp,omitempty"`
	TcpNoDelay           bool   `json:"tcpNoDelay,omitempty"`
}

// XrayMultiplexConfig represents Xray-core v26.12.22+ settings.multiplex for vless/vmess outbounds.
type XrayMultiplexConfig struct {
	MaxInnerConns     int16  `json:"maxInnerConns,omitempty"`
	XudpMaxInnerConns int16  `json:"xudpMaxInnerConns,omitempty"`
	XudpProxyUDP443   string `json:"xudpProxyUDP443,omitempty"`
	MaxReuseTimes     int32  `json:"maxReuseTimes,omitempty"`
	XudpMaxReuseTimes int32  `json:"xudpMaxReuseTimes,omitempty"`
}

// Deprecated: XrayMuxConfig is retained only for parsing legacy top-level outbound.mux payloads.
type XrayMuxConfig struct {
	Enabled         bool   `json:"enabled"`
	Concurrency     int16  `json:"concurrency,omitempty"`
	XudpConcurrency int16  `json:"xudpConcurrency,omitempty"`
	XudpProxyUDP443 string `json:"xudpProxyUDP443,omitempty"`
}

type XrayInbound struct {
	Tag            string              `json:"tag"`
	Listen         string              `json:"listen,omitempty"`
	Port           int                 `json:"port"`
	Protocol       string              `json:"protocol"`
	Settings       json.RawMessage     `json:"settings,omitempty"`
	StreamSettings *XrayStreamSettings `json:"streamSettings,omitempty"`
	Sniffing       *XraySniffingConfig `json:"sniffing,omitempty"`
}

type XrayOutbound struct {
	Tag            string              `json:"tag"`
	Protocol       string              `json:"protocol"`
	SendThrough    string              `json:"sendThrough,omitempty"`
	TargetStrategy string              `json:"targetStrategy,omitempty"`
	Settings       json.RawMessage     `json:"settings,omitempty"`
	StreamSettings *XrayStreamSettings `json:"streamSettings,omitempty"`
	Mux            json.RawMessage     `json:"mux,omitempty"`
}

type XrayRoutingRule struct {
	Type          string   `json:"type"` // field
	Tag           string   `json:"tag,omitempty"`
	InboundTag    []string `json:"inboundTag,omitempty"`
	OutboundTag   string   `json:"outboundTag,omitempty"`
	BalancerTag   string   `json:"balancerTag,omitempty"`
	DomainMatcher string   `json:"domainMatcher,omitempty"`
	VlessRoute    string   `json:"vlessRoute,omitempty"` // 16-bit 协议级路由
	User          []string `json:"user,omitempty"`       // 指定匹配的用户 Email 列表
	Domain        []string `json:"domain,omitempty"`
	IP            []string `json:"ip,omitempty"`
	Port          string   `json:"port,omitempty"`
	Network       string   `json:"network,omitempty"`
	Protocol      []string `json:"protocol,omitempty"`
	Attrs         string   `json:"attrs,omitempty"`
	Source        []string `json:"source,omitempty"`
	SourcePort    string   `json:"sourcePort,omitempty"`
}

type XrayRoutingConfig struct {
	DomainStrategy string            `json:"domainStrategy,omitempty"` // AsIs, IPIfNonMatch, IPOnDemand
	Rules          []XrayRoutingRule `json:"rules"`
}

type XrayDNSConfig struct {
	Tag             string                 `json:"tag,omitempty"`
	ClientIP        string                 `json:"clientIp,omitempty"`
	QueryStrategy   string                 `json:"queryStrategy,omitempty"`
	DisableCache    bool                   `json:"disableCache,omitempty"`
	DisableFallback bool                   `json:"disableFallback,omitempty"`
	Servers         []interface{}          `json:"servers,omitempty"`
	Hosts           map[string]interface{} `json:"hosts,omitempty"`
}
