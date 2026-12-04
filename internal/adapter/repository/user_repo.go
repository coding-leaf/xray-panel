package repository

import (
	"context"
	"errors"
	"time"

	"panel/internal/domain"
	"gorm.io/gorm"
)

type GORMUserRepository struct {
	db     *gorm.DB
	readDB *gorm.DB
}

var (
	_ domain.UserRepository           = (*GORMUserRepository)(nil)
	_ domain.UserQueryRepository      = (*GORMUserRepository)(nil)
	_ domain.UserSuspensionRepository = (*GORMUserRepository)(nil)
	_ domain.TrafficBatchRepository   = (*GORMUserRepository)(nil)
)

func NewUserRepository(db *gorm.DB) *GORMUserRepository {
	return &GORMUserRepository{db: db, readDB: db}
}

// WithReadDB injects the concurrent read-only DB pool (defaults to write db when nil).
func (r *GORMUserRepository) WithReadDB(readDB *gorm.DB) *GORMUserRepository {
	if readDB != nil {
		r.readDB = readDB
	}
	return r
}

func (r *GORMUserRepository) reader() *gorm.DB {
	if r.readDB != nil {
		return r.readDB
	}
	return r.db
}

func (r *GORMUserRepository) Create(ctx context.Context, user *domain.User) error {
	return r.db.WithContext(ctx).Create(user).Error
}

func (r *GORMUserRepository) Update(ctx context.Context, user *domain.User) error {
	return r.db.WithContext(ctx).Model(user).Omit("up_bytes", "down_bytes").Save(user).Error
}

func (r *GORMUserRepository) Delete(ctx context.Context, id uint) error {
	return r.db.WithContext(ctx).Delete(&domain.User{}, id).Error
}

func (r *GORMUserRepository) GetByID(ctx context.Context, id uint) (*domain.User, error) {
	var user domain.User
	err := r.reader().WithContext(ctx).First(&user, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, domain.ErrNotFound
	}
	return &user, err
}

func (r *GORMUserRepository) GetByUUID(ctx context.Context, uuid string) (*domain.User, error) {
	var user domain.User
	err := r.reader().WithContext(ctx).Where("uuid = ?", uuid).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, domain.ErrNotFound
	}
	return &user, err
}

func (r *GORMUserRepository) GetByEmail(ctx context.Context, email string) (*domain.User, error) {
	var user domain.User
	err := r.reader().WithContext(ctx).Where("email = ?", email).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, domain.ErrNotFound
	}
	return &user, err
}

func (r *GORMUserRepository) GetBySubToken(ctx context.Context, token string) (*domain.User, error) {
	var user domain.User
	err := r.reader().WithContext(ctx).Where("sub_token = ?", token).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, domain.ErrNotFound
	}
	return &user, err
}

func (r *GORMUserRepository) UpdateFields(ctx context.Context, id uint, values map[string]interface{}) error {
	return r.db.WithContext(ctx).Model(&domain.User{}).Where("id = ?", id).Updates(values).Error
}

// UpdateSuspendedUntil updates only suspended_until (and updated_at) without touching traffic counters or enabled.
func (r *GORMUserRepository) UpdateSuspendedUntil(ctx context.Context, id uint, suspendedUntil int64) error {
	res := r.db.WithContext(ctx).Model(&domain.User{}).
		Where("id = ?", id).
		Updates(map[string]interface{}{
			"suspended_until": suspendedUntil,
			"updated_at":      time.Now(),
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *GORMUserRepository) ListByInboundTag(ctx context.Context, tag string) ([]domain.User, error) {
	var candidates []domain.User
	err := r.reader().WithContext(ctx).Where("inbound_tag = ? OR inbound_tags LIKE ?", tag, "%"+tag+"%").Find(&candidates).Error
	if err != nil {
		return nil, err
	}
	matched := make([]domain.User, 0, len(candidates))
	for _, u := range candidates {
		if u.HasInbound(tag) {
			matched = append(matched, u)
		}
	}
	return matched, nil
}

func (r *GORMUserRepository) ListAll(ctx context.Context) ([]domain.User, error) {
	var users []domain.User
	err := r.reader().WithContext(ctx).Find(&users).Error
	return users, err
}

// GetDashboardStats computes total and active user counts directly via SQL aggregation.
func (r *GORMUserRepository) GetDashboardStats(ctx context.Context, nowUnixMilli int64) (domain.UserDashboardStats, error) {
	var row struct {
		TotalUsers  int64 `gorm:"column:total_users"`
		ActiveUsers int64 `gorm:"column:active_users"`
	}
	err := r.reader().WithContext(ctx).
		Model(&domain.User{}).
		Select(
			"COUNT(*) AS total_users, "+
				"COALESCE(SUM(CASE WHEN enabled = 1 AND (total_bytes <= 0 OR (up_bytes + down_bytes) < total_bytes) AND (expire_time <= 0 OR expire_time > ?) AND (suspended_until <= 0 OR suspended_until <= ?) THEN 1 ELSE 0 END), 0) AS active_users",
			nowUnixMilli, nowUnixMilli,
		).
		Scan(&row).Error
	if err != nil {
		return domain.UserDashboardStats{}, err
	}
	return domain.UserDashboardStats{
		TotalUsers:  row.TotalUsers,
		ActiveUsers: row.ActiveUsers,
	}, nil
}

// ListQuotaAlertCandidates returns only enabled users with a positive traffic quota limit.
func (r *GORMUserRepository) ListQuotaAlertCandidates(ctx context.Context) ([]domain.User, error) {
	var users []domain.User
	err := r.reader().WithContext(ctx).
		Where("enabled = 1 AND total_bytes > 0").
		Find(&users).Error
	return users, err
}

// ListMonthlyResetCandidates returns users configured for monthly reset that have not yet reset in currentYearMonth.
func (r *GORMUserRepository) ListMonthlyResetCandidates(ctx context.Context, currentYearMonth int) ([]domain.User, error) {
	var users []domain.User
	err := r.reader().WithContext(ctx).
		Where("reset_day > 0 AND last_reset_month != ?", currentYearMonth).
		Find(&users).Error
	return users, err
}

func (r *GORMUserRepository) AddTraffic(ctx context.Context, email string, upBytes, downBytes int64) error {
	return r.db.WithContext(ctx).Model(&domain.User{}).
		Where("email = ?", email).
		Updates(map[string]interface{}{
			"up_bytes":   gorm.Expr("up_bytes + ?", upBytes),
			"down_bytes": gorm.Expr("down_bytes + ?", downBytes),
			"updated_at": time.Now(),
		}).Error
}

func (r *GORMUserRepository) ResetTraffic(ctx context.Context, id uint) error {
	return r.db.WithContext(ctx).Model(&domain.User{}).
		Where("id = ?", id).
		Updates(map[string]interface{}{
			"up_bytes":   0,
			"down_bytes": 0,
			"updated_at": time.Now(),
		}).Error
}

// BatchSyncTraffic 在单一原子事务中批量累加用户和入站流量增量，并记录每日流量日志
func (r *GORMUserRepository) BatchSyncTraffic(
	ctx context.Context,
	userDeltas []domain.UserTrafficDelta,
	inboundDeltas []domain.InboundTrafficDelta,
	date string,
) ([]domain.User, error) {
	if date == "" {
		date = time.Now().Format("2006-01-02")
	}
	now := time.Now()
	var updatedUsers []domain.User

	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 1. 聚合用户流量并分批 CASE 批量更新
		emails := make([]string, 0, len(userDeltas))
		deltaMap := make(map[string]domain.UserTrafficDelta, len(userDeltas))
		for _, d := range userDeltas {
			if d.Up <= 0 && d.Down <= 0 {
				continue
			}
			if existing, ok := deltaMap[d.Email]; ok {
				existing.Up += d.Up
				existing.Down += d.Down
				deltaMap[d.Email] = existing
			} else {
				emails = append(emails, d.Email)
				deltaMap[d.Email] = d
			}
		}
		if len(emails) > 0 {
			userRows := make([]trafficDeltaRow, 0, len(emails))
			for _, email := range emails {
				d := deltaMap[email]
				userRows = append(userRows, trafficDeltaRow{key: email, up: d.Up, down: d.Down})
			}
			if err := batchIncrementTraffic(tx, "users", "email", userRows, now, ""); err != nil {
				return err
			}
		}

		// 2. 查询受影响的最新用户信息并按 200 条分批原子 ON CONFLICT UPSERT 每日 TrafficLog
		if len(emails) > 0 {
			var findErr error
			updatedUsers, findErr = findUsersByEmailsChunked(tx, emails)
			if findErr != nil {
				return findErr
			}

			logsToUpsert := make([]domain.TrafficLog, 0, len(updatedUsers))
			for _, u := range updatedUsers {
				d, ok := deltaMap[u.Email]
				if !ok || (d.Up <= 0 && d.Down <= 0) {
					continue
				}
				logsToUpsert = append(logsToUpsert, domain.TrafficLog{
					UserID:    u.ID,
					UserEmail: u.Email,
					UpBytes:   d.Up,
					DownBytes: d.Down,
					Date:      date,
					CreatedAt: now,
				})
			}
			if len(logsToUpsert) > 0 {
				if err := tx.Clauses(trafficLogOnConflictClause()).CreateInBatches(logsToUpsert, 200).Error; err != nil {
					return err
				}
			}
		}

		// 3. 聚合入站流量并分批 CASE 批量更新
		if len(inboundDeltas) > 0 {
			inboundTags := make([]string, 0, len(inboundDeltas))
			inboundMap := make(map[string]domain.InboundTrafficDelta, len(inboundDeltas))
			for _, d := range inboundDeltas {
				if d.Up <= 0 && d.Down <= 0 {
					continue
				}
				if existing, ok := inboundMap[d.Tag]; ok {
					existing.Up += d.Up
					existing.Down += d.Down
					inboundMap[d.Tag] = existing
				} else {
					inboundTags = append(inboundTags, d.Tag)
					inboundMap[d.Tag] = d
				}
			}
			if len(inboundTags) > 0 {
				inboundRows := make([]trafficDeltaRow, 0, len(inboundTags))
				for _, tag := range inboundTags {
					d := inboundMap[tag]
					inboundRows = append(inboundRows, trafficDeltaRow{key: tag, up: d.Up, down: d.Down})
				}
				if err := batchIncrementTraffic(tx, "inbounds", "tag", inboundRows, now, ""); err != nil {
					return err
				}
			}
		}

		return nil
	})

	if err != nil {
		return nil, err
	}
	return updatedUsers, nil
}
