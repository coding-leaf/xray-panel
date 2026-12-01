package domain

import (
	"encoding/json"
	"strings"
	"time"
)

type Inbound struct {
	ID             uint      `gorm:"primaryKey;autoIncrement;index:idx_inbounds_node_sort_id,priority:3" json:"id"`
	NodeID         uint      `gorm:"column:node_id;index;index:idx_inbounds_node_sort_id,priority:1;default:0" json:"nodeId"`
	Tag            string    `gorm:"type:varchar(64);uniqueIndex;not null" json:"tag"`
	Port           int       `gorm:"not null" json:"port"`
	Listen         string    `gorm:"type:varchar(64);default:'0.0.0.0'" json:"listen"`
	Protocol       string    `gorm:"type:varchar(32);not null" json:"protocol"` // vless, vmess, trojan, shadowsocks
	SettingsJSON   string    `gorm:"type:text" json:"settingsJson"`
	StreamSettings string    `gorm:"type:text" json:"streamSettings"`
	SniffingJSON   string    `gorm:"type:text" json:"sniffingJson"`
	Remark         string    `gorm:"type:varchar(128)" json:"remark"`
	SortOrder      int       `gorm:"index:idx_inbounds_node_sort_id,priority:2;default:0" json:"sortOrder"`                                                 // 显示排序权重 (越小越靠前)
	ExternalPort   int       `gorm:"column:external_port;default:0" json:"externalPort"`                         // 外部公开端口 (如 Nginx 443)，0表示使用全局设置
	ExternalHost   string    `gorm:"column:external_host;type:varchar(255);default:''" json:"externalHost"`      // 外部连接域名/IP，留空使用全局域名
	RouteID        uint16    `gorm:"column:route_id;default:0" json:"routeId"`                                   // VLESS 协议级 16 位路由编号 (0 为默认不替换)
	SubRoutesJson  string    `gorm:"column:sub_routes_json;type:text" json:"subRoutesJson"`                      // 分流订阅线路 JSON 列表
	BoundUserEmail string    `gorm:"column:bound_user_email;type:varchar(128);default:''" json:"boundUserEmail"` // 废弃兼容字段 (Deprecated, 仅供旧配置/API往返兼容，不参与流量核算或归属)
	UpBytes        int64     `gorm:"default:0" json:"upBytes"`
	DownBytes      int64     `gorm:"default:0" json:"downBytes"`
	Enabled        bool      `gorm:"default:true" json:"enabled"`
	SubExposed     *bool     `gorm:"column:sub_exposed;default:true" json:"subExposed"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`

	// 内存运行时探测状态与派生字段 (不入持久化表)
	LatencyMs        int64  `gorm:"-" json:"latencyMs"`
	IsAlive          bool   `gorm:"-" json:"isAlive"`
	RealityPublicKey string `gorm:"-" json:"realityPublicKey,omitempty"`
}

// IsLocal 判断该入站是否归属主控本机节点 (NodeID == 0)
func (i Inbound) IsLocal() bool {
	return i.NodeID == 0
}

// IsSubExposed 判断该入站是否对外暴露于用户订阅与单节点分享 (nil 默认为 true)
func (i Inbound) IsSubExposed() bool {
	return i.SubExposed == nil || *i.SubExposed
}

// SubRoute 定义入站下的分流订阅线路
type SubRoute struct {
	ID           string   `json:"id"`                     // 唯一标识 (如 nanoid 或 uuid)
	Name         string   `json:"name"`                   // 线路名称 (如 "🇯🇵 日本原生直连", "🇺🇸 美国中转落地")
	RouteID      uint16   `json:"routeId"`                // 16 位路由编号 (1 ~ 65535, 0 为默认直出)
	OutboundTag  string   `json:"outboundTag"`            // 目标出站标签 (如 "direct", "us-test", "warp-out")
	Enabled      bool     `json:"enabled"`                // 是否启用
	AllowedUsers []string `json:"allowedUsers,omitempty"` // 允许访问的用户 Email 列表（为空表示全员开放）
	SortOrder    int      `json:"sortOrder"`                      // 排序权重 (越小越靠前)
}

// CanAccess 校验指定用户是否有权访问此分流线路
func (sr SubRoute) CanAccess(email string) bool {
	if len(sr.AllowedUsers) == 0 {
		return true
	}
	for _, u := range sr.AllowedUsers {
		if u == email {
			return true
		}
	}
	return false
}

// GetSubRoutes 获取反序列化后的分流线路列表
func (in *Inbound) GetSubRoutes() []SubRoute {
	if in.SubRoutesJson == "" {
		return nil
	}
	var routes []SubRoute
	if err := json.Unmarshal([]byte(in.SubRoutesJson), &routes); err != nil {
		return nil
	}
	return routes
}

// TLSSettings 定义 TLS 传输安全层结构
type TLSSettings struct {
	ServerName  string   `json:"serverName,omitempty"`
	ALPN        []string `json:"alpn,omitempty"`
	Fingerprint string   `json:"fingerprint,omitempty"`
}

// SupportsDynamicUser 检查协议是否支持 Xray UserManager 动态热拔插 (AddUser / RemoveUser)
func SupportsDynamicUser(protocol string) bool {
	switch strings.ToLower(strings.TrimSpace(protocol)) {
	case "vless", "vmess", "trojan", "shadowsocks", "shadowsocks-2022", "ss", "ss-2022", "ss2022":
		return true
	default:
		return false
	}
}
