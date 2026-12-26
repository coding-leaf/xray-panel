package domain

import (
	"encoding/json"
	"strings"
	"time"
)

type User struct {
	ID          uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	UUID        string    `gorm:"type:varchar(64);uniqueIndex" json:"uuid"`
	Email       string    `gorm:"type:varchar(128);uniqueIndex" json:"email"` // 唯一用户名/邮箱
	InboundTag  string    `gorm:"type:varchar(64);index" json:"inboundTag"`   // 兼容旧字段
	InboundTags string    `gorm:"type:text" json:"inboundTags"`              // 授权的 Inbound Tags (逗号隔开)
	Flow        string    `gorm:"type:varchar(32)" json:"flow"`
	SubToken    string    `gorm:"type:varchar(64);uniqueIndex" json:"subToken"`
	Remark      string    `gorm:"type:varchar(255)" json:"remark"`
	TotalBytes  int64     `gorm:"index:idx_users_enabled_total_bytes,priority:2;default:0" json:"totalBytes"` // 0 为不限制
	UpBytes     int64     `gorm:"default:0" json:"upBytes"`
	DownBytes   int64     `gorm:"default:0" json:"downBytes"`
	ExpireTime  int64     `gorm:"default:0" json:"expireTime"` // 毫秒时间戳，0 为永不过期
	ResetDay    int       `gorm:"column:reset_day;index:idx_users_reset_day_month,priority:1;default:0" json:"resetDay"` // 每月几号重置流量 (0为不重置, 1-31)
	LastResetMonth int    `gorm:"column:last_reset_month;index:idx_users_reset_day_month,priority:2;default:0" json:"lastResetMonth"` // 最近一次重置年月 (格式如 202608)
	IPLimit        int       `gorm:"column:ip_limit;default:0" json:"ipLimit"`                  // 并发连接限制 (0为不限制)
	SuspendedUntil int64     `gorm:"column:suspended_until;default:0" json:"suspendedUntil"`    // IP 超限临时限流截止时间 (Unix 毫秒, 0 为未限流)
	Enabled        bool      `gorm:"index:idx_users_enabled_total_bytes,priority:1;default:true" json:"enabled"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`

	// 内存运行时实时速率与在线状态 (不入持久化表)
	UpSpeed       int64    `gorm:"-" json:"upSpeed"`       // Bytes/s
	DownSpeed     int64    `gorm:"-" json:"downSpeed"`     // Bytes/s
	LastActive    int64    `gorm:"-" json:"lastActive"`    // Unix 毫秒
	IsOnline      bool     `gorm:"-" json:"isOnline"`
	OnlineIPCount int      `gorm:"-" json:"onlineIpCount"`
	OnlineIPs     []string `gorm:"-" json:"onlineIps"`
}

// GetInboundTagList 获取该用户所属的所有节点 Tag 列表
func (u *User) GetInboundTagList() []string {
	if u.InboundTags != "" {
		parts := strings.Split(u.InboundTags, ",")
		var tags []string
		for _, p := range parts {
			trimmed := strings.TrimSpace(p)
			if trimmed != "" {
				tags = append(tags, trimmed)
			}
		}
		if len(tags) > 0 {
			return tags
		}
	}
	if u.InboundTag != "" {
		return []string{u.InboundTag}
	}
	return nil
}

// FilterDeletedInboundTags 从用户授权的 InboundTags 与遗留 InboundTag 中移除已删除的入站标签集合。
func FilterDeletedInboundTags(rawTags, rawLegacyTag string, deletedSet map[string]struct{}) (string, string, bool) {
	var remaining []string
	tagsChanged := false
	if rawTags != "" {
		parts := strings.Split(rawTags, ",")
		remaining = make([]string, 0, len(parts))
		for _, part := range parts {
			tag := strings.TrimSpace(part)
			if tag == "" {
				continue
			}
			if _, removed := deletedSet[tag]; removed {
				tagsChanged = true
				continue
			}
			remaining = append(remaining, tag)
		}
	}

	legacyTag := strings.TrimSpace(rawLegacyTag)
	legacyRemoved := false
	if legacyTag != "" {
		if _, removed := deletedSet[legacyTag]; removed {
			legacyRemoved = true
		}
	}

	if !tagsChanged && !legacyRemoved {
		return rawTags, rawLegacyTag, false
	}

	newTags := rawTags
	if tagsChanged {
		newTags = strings.Join(remaining, ",")
	}

	newLegacyTag := rawLegacyTag
	if legacyRemoved {
		if len(remaining) > 0 {
			newLegacyTag = remaining[0]
		} else {
			newLegacyTag = ""
		}
	}
	return newTags, newLegacyTag, true
}

// RenameInboundTag 在用户授权的 InboundTags 与遗留 InboundTag 中精确替换指定入站标签（命中时保序去重）。
func RenameInboundTag(rawTags, rawLegacyTag, oldTag, newTag string) (string, string, bool) {
	oldTag = strings.TrimSpace(oldTag)
	newTag = strings.TrimSpace(newTag)
	if oldTag == "" || newTag == "" || oldTag == newTag {
		return rawTags, rawLegacyTag, false
	}

	tagsChanged := false
	newTags := rawTags
	if rawTags != "" {
		parts := strings.Split(rawTags, ",")
		renamed := make([]string, 0, len(parts))
		seen := make(map[string]struct{}, len(parts))
		for _, part := range parts {
			tag := strings.TrimSpace(part)
			if tag == "" {
				continue
			}
			if tag == oldTag {
				tag = newTag
				tagsChanged = true
			}
			if _, exists := seen[tag]; exists {
				continue
			}
			seen[tag] = struct{}{}
			renamed = append(renamed, tag)
		}
		if tagsChanged {
			newTags = strings.Join(renamed, ",")
		}
	}

	legacyChanged := false
	newLegacyTag := rawLegacyTag
	if strings.TrimSpace(rawLegacyTag) == oldTag {
		newLegacyTag = newTag
		legacyChanged = true
	}

	if !tagsChanged && !legacyChanged {
		return rawTags, rawLegacyTag, false
	}
	return newTags, newLegacyTag, true
}


// HasInbound 检查用户是否拥有指定节点的权限
func (u *User) HasInbound(tag string) bool {
	for _, t := range u.GetInboundTagList() {
		if t == tag {
			return true
		}
	}
	return false
}

// IsTrafficExceeded 检查是否超出流量限额
func (u *User) IsTrafficExceeded() bool {
	return u.TotalBytes > 0 && (u.UpBytes+u.DownBytes) >= u.TotalBytes
}

// IsExpired 检查是否已过期
func (u *User) IsExpired() bool {
	return u.IsExpiredAt(time.Now().UnixMilli())
}

// IsExpiredAt 检查用户在给定毫秒时间戳是否已过期
func (u *User) IsExpiredAt(nowMs int64) bool {
	return u.ExpireTime > 0 && nowMs > u.ExpireTime
}

// IsSuspendedAt 检查用户在给定毫秒时间戳是否处于 IP 超限临时限流期
func (u *User) IsSuspendedAt(nowMs int64) bool {
	return u.SuspendedUntil > 0 && nowMs < u.SuspendedUntil
}

// IsActiveAt 检查用户在给定毫秒时间戳是否处于正常可用状态（未禁用、未超额、未过期、未处于临时限流期）
func (u *User) IsActiveAt(nowMs int64) bool {
	if !u.Enabled {
		return false
	}
	if u.IsTrafficExceeded() {
		return false
	}
	if u.IsExpiredAt(nowMs) {
		return false
	}
	if u.IsSuspendedAt(nowMs) {
		return false
	}
	return true
}

// IsActive 检查用户是否处于正常可用状态（未禁用、未超额、未过期、未处于临时限流期）
func (u *User) IsActive() bool {
	return u.IsActiveAt(time.Now().UnixMilli())
}

type NodeShareInfo struct {
	Tag        string `json:"tag"`
	Protocol   string `json:"protocol"`
	Remark     string `json:"remark"`
	ShareLink  string `json:"shareLink"`
	SingleSub  string `json:"singleSub"`
}

type UserShareResponse struct {
	UserID     uint            `json:"userId"`
	Email      string          `json:"email"`
	SubToken   string          `json:"subToken"`
	AllSubURL  string          `json:"allSubUrl"`
	Nodes      []NodeShareInfo `json:"nodes"`
}

type CreateUserDTO struct {
	Email       string   `json:"email" binding:"required"`
	UUID        string   `json:"uuid"`
	SubToken    string   `json:"subToken"`
	Remark      string   `json:"remark"`
	InboundTag  string   `json:"inboundTag"`
	InboundTags []string `json:"inboundTags"`
	Flow        string   `json:"flow"`
	TotalBytes  int64    `json:"totalBytes"`
	ExpireDays  int      `json:"expireDays"`
	ExpireTime  int64    `json:"expireTime"`
	ResetDay    int      `json:"resetDay"`
	IPLimit     int      `json:"ipLimit"`
}

type UpdateUserDTO struct {
	Email       string   `json:"email"`
	UUID        string   `json:"uuid"`
	SubToken    string   `json:"subToken"`
	Remark      string   `json:"remark"`
	InboundTags []string `json:"inboundTags"`
	InboundTag  string   `json:"inboundTag"`
	Flow        string   `json:"flow"`
	TotalBytes  int64    `json:"totalBytes"`
	ExpireTime  int64    `json:"expireTime"`
	ResetDay    int      `json:"resetDay"`
	IPLimit     int      `json:"ipLimit"`
	Enabled     *bool    `json:"enabled"`
}

func (u *UpdateUserDTO) UnmarshalJSON(data []byte) error {
	type Alias UpdateUserDTO
	aux := &struct {
		RawInboundTags interface{} `json:"inboundTags"`
		*Alias
	}{
		Alias: (*Alias)(u),
	}
	if err := json.Unmarshal(data, aux); err != nil {
		return err
	}
	if aux.RawInboundTags != nil {
		switch v := aux.RawInboundTags.(type) {
		case string:
			if v != "" {
				parts := strings.Split(v, ",")
				var tags []string
				for _, p := range parts {
					trimmed := strings.TrimSpace(p)
					if trimmed != "" {
						tags = append(tags, trimmed)
					}
				}
				u.InboundTags = tags
			} else {
				u.InboundTags = nil
			}
		case []interface{}:
			var tags []string
			for _, item := range v {
				if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
					tags = append(tags, strings.TrimSpace(s))
				}
			}
			u.InboundTags = tags
		}
	}
	return nil
}


