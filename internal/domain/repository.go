package domain

import (
	"context"
	"time"
)

// UserRepository 定义用户持久化接口
type UserRepository interface {
	Create(ctx context.Context, user *User) error
	Update(ctx context.Context, user *User) error
	UpdateFields(ctx context.Context, id uint, values map[string]interface{}) error
	Delete(ctx context.Context, id uint) error
	GetByID(ctx context.Context, id uint) (*User, error)
	GetByUUID(ctx context.Context, uuid string) (*User, error)
	GetByEmail(ctx context.Context, email string) (*User, error)
	GetBySubToken(ctx context.Context, token string) (*User, error)
	ListByInboundTag(ctx context.Context, tag string) ([]User, error)
	ListAll(ctx context.Context) ([]User, error)
	AddTraffic(ctx context.Context, email string, upBytes, downBytes int64) error
	ResetTraffic(ctx context.Context, id uint) error
}

// UserDashboardStats 保存 Dashboard 所需的 SQL 聚合用户统计
type UserDashboardStats struct {
	TotalUsers  int64
	ActiveUsers int64
}

// UserQueryRepository 定义高频 SQL 聚合与条件过滤查询接口（可选扩展接口）
type UserQueryRepository interface {
	GetDashboardStats(ctx context.Context, nowUnixMilli int64) (UserDashboardStats, error)
	ListQuotaAlertCandidates(ctx context.Context) ([]User, error)
	ListMonthlyResetCandidates(ctx context.Context, currentYearMonth int) ([]User, error)
}

// UserSuspensionRepository 定义用户临时限流单列更新接口（仅更新 suspended_until，保护流量与 enabled 列）
type UserSuspensionRepository interface {
	UpdateSuspendedUntil(ctx context.Context, id uint, suspendedUntil int64) error
}

// InboundTrafficSummary 保存 Dashboard 所需的 SQL 聚合入站流量与数量统计
type InboundTrafficSummary struct {
	TotalCount int64
	TotalUp    int64
	TotalDown  int64
}

// InboundQueryRepository 定义入站统计聚合扩展接口
type InboundQueryRepository interface {
	GetDashboardTrafficSummary(ctx context.Context) (InboundTrafficSummary, error)
}

// InboundRepository 定义入站节点持久化接口
type InboundRepository interface {
	Create(ctx context.Context, inbound *Inbound) error
	Update(ctx context.Context, inbound *Inbound) error
	Delete(ctx context.Context, id uint) error
	GetByID(ctx context.Context, id uint) (*Inbound, error)
	GetByTag(ctx context.Context, tag string) (*Inbound, error)
	ListAll(ctx context.Context) ([]Inbound, error)
	FindByNodeID(ctx context.Context, nodeID uint) ([]Inbound, error)
	AddTraffic(ctx context.Context, tag string, upBytes, downBytes int64) error
}

// TrafficLogRepository 定义每日流量历史持久化接口
type TrafficLogRepository interface {
	RecordTraffic(ctx context.Context, userID uint, email string, upBytes, downBytes int64, date string) error
	GetHistoryByUserID(ctx context.Context, userID uint, days int) ([]TrafficLog, error)
	GetHistoryByEmail(ctx context.Context, email string, days int) ([]TrafficLog, error)
	DeleteByUser(ctx context.Context, userID uint, email string) error
	PruneBefore(ctx context.Context, beforeDate string) error
}

// UserTrafficDelta 表示单次统计周期的用户流量增量
type UserTrafficDelta struct {
	Email string
	Up    int64
	Down  int64
}

// InboundTrafficDelta 表示单次统计周期的入站流量增量
type InboundTrafficDelta struct {
	Tag  string
	Up   int64
	Down int64
}

// TrafficBatchRepository 定义跨实体批量原子同步流量的仓储接口 (单事务批量落盘优化)
type TrafficBatchRepository interface {
	BatchSyncTraffic(ctx context.Context, userDeltas []UserTrafficDelta, inboundDeltas []InboundTrafficDelta, date string) ([]User, error)
}

// SettingRepository 定义系统设置仓储接口
type SettingRepository interface {
	Get(ctx context.Context, key string) (string, error)
	Set(ctx context.Context, key, value string) error
	GetAll(ctx context.Context) (map[string]string, error)
}

// AdminRepository 定义管理员仓储接口
type AdminRepository interface {
	GetByUsername(ctx context.Context, username string) (*AdminUser, error)
	Update(ctx context.Context, admin *AdminUser) error
	Create(ctx context.Context, admin *AdminUser) error
}

// XrayManager 深模块接口：封装 gRPC 与 Xray 进程交互
type XrayManager interface {
	AddUser(ctx context.Context, inboundTag string, user *User) error
	RemoveUser(ctx context.Context, inboundTag string, email string) error
	QueryTrafficStats(ctx context.Context, reset bool) ([]TrafficStat, error)
	ValidateConfig(ctx context.Context, rawJSON []byte) error
	ApplyConfigAndReload(ctx context.Context, rawJSON []byte) error
	GetServiceStatus(ctx context.Context) (ServiceStatus, error)
	RestartService(ctx context.Context) error
	GetVersion(ctx context.Context) (string, error)
}

// HostMonitor 深模块接口：系统与硬件监控
type HostMonitor interface {
	GetSystemMetrics(ctx context.Context) (*SystemMetrics, error)
	GetNetworkSpeed(ctx context.Context) (uint64, uint64, error)
}

// Notifier 深模块接口：多通道通知告警
type Notifier interface {
	SendTrafficAlert(ctx context.Context, alert TrafficAlert) error
	SendSystemAlert(ctx context.Context, alert SystemAlert) error
	SendServiceStatusAlert(ctx context.Context, status ServiceStatus) error
	SendCertAlert(ctx context.Context, alert CertAlert) error
	SendMessage(ctx context.Context, text string) error
}

// AuditLogRepository 操作审查日志仓储契约
type AuditLogRepository interface {
	Create(ctx context.Context, log *AuditLog) error
	List(ctx context.Context, offset, limit int, action, operator, keyword string) ([]AuditLog, int64, error)
	Prune(ctx context.Context, maxKeep int) error
	Clear(ctx context.Context) error
}

// NodeRepository 定义远端节点持久化接口（包含节点元数据、心跳流量批次、配额状态与独立配置）
type NodeRepository interface {
	Create(ctx context.Context, node *Node) error
	Update(ctx context.Context, node *Node) error
	UpdateHeartbeat(ctx context.Context, nodeID uint, req *AgentSyncRequest, seenAt time.Time) error
	Delete(ctx context.Context, id uint) error
	DeleteCascade(ctx context.Context, id uint) ([]string, error)
	GetByID(ctx context.Context, id uint) (*Node, error)
	GetByTokenHash(ctx context.Context, tokenHash string) (*Node, error)
	ListAll(ctx context.Context) ([]Node, error)
	CountInbounds(ctx context.Context, nodeID uint) (int64, error)
	ApplyNodeTrafficBatch(ctx context.Context, nodeID uint, batch *AgentTrafficBatch, date string) (applied bool, affectedUsers []User, err error)
	PruneBatchesBefore(ctx context.Context, before time.Time) error
	UpdateAutoState(ctx context.Context, nodeID uint, desiredState, reason string) error
	ResetCycleTraffic(ctx context.Context, nodeID uint, resetMonth int, restoreActive bool) error
	ListRecentDailyTraffic(ctx context.Context, nodeID uint, days int) ([]NodeTrafficDaily, error)
	ListRecentDailyTrafficByNodes(ctx context.Context, nodeIDs []uint, days int) (map[uint][]NodeTrafficDaily, error)
	UpdateNodeConfig(ctx context.Context, nodeID uint, outboundsJSON, routingJSON, dnsJSON string) error
}
