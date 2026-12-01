package repository

import (
	"context"
	"errors"
	"time"

	"panel/internal/domain"
	"gorm.io/gorm"
)

type GORMInboundRepository struct {
	db     *gorm.DB
	readDB *gorm.DB
}

var (
	_ domain.InboundRepository      = (*GORMInboundRepository)(nil)
	_ domain.InboundQueryRepository = (*GORMInboundRepository)(nil)
)

func NewInboundRepository(db *gorm.DB) *GORMInboundRepository {
	return &GORMInboundRepository{db: db, readDB: db}
}

// WithReadDB injects the concurrent read-only DB pool (defaults to write db when nil).
func (r *GORMInboundRepository) WithReadDB(readDB *gorm.DB) *GORMInboundRepository {
	if readDB != nil {
		r.readDB = readDB
	}
	return r
}

func (r *GORMInboundRepository) reader() *gorm.DB {
	if r.readDB != nil {
		return r.readDB
	}
	return r.db
}

func (r *GORMInboundRepository) Create(ctx context.Context, inbound *domain.Inbound) error {
	return r.db.WithContext(ctx).Create(inbound).Error
}

func (r *GORMInboundRepository) Update(ctx context.Context, inbound *domain.Inbound) error {
	omitCols := []string{"up_bytes", "down_bytes"}
	if inbound.SubExposed == nil {
		omitCols = append(omitCols, "sub_exposed")
	}
	return r.db.WithContext(ctx).Model(inbound).Omit(omitCols...).Save(inbound).Error
}

func (r *GORMInboundRepository) Delete(ctx context.Context, id uint) error {
	return r.db.WithContext(ctx).Delete(&domain.Inbound{}, id).Error
}

func (r *GORMInboundRepository) GetByID(ctx context.Context, id uint) (*domain.Inbound, error) {
	var inbound domain.Inbound
	err := r.reader().WithContext(ctx).First(&inbound, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, domain.ErrNotFound
	}
	return &inbound, err
}

func (r *GORMInboundRepository) GetByTag(ctx context.Context, tag string) (*domain.Inbound, error) {
	var inbound domain.Inbound
	err := r.reader().WithContext(ctx).Where("tag = ?", tag).First(&inbound).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, domain.ErrNotFound
	}
	return &inbound, err
}

func (r *GORMInboundRepository) ListAll(ctx context.Context) ([]domain.Inbound, error) {
	var inbounds []domain.Inbound
	err := r.reader().WithContext(ctx).Find(&inbounds).Error
	return inbounds, err
}

func (r *GORMInboundRepository) FindByNodeID(ctx context.Context, nodeID uint) ([]domain.Inbound, error) {
	var inbounds []domain.Inbound
	err := r.reader().WithContext(ctx).Where("node_id = ?", nodeID).Order("sort_order ASC, id ASC").Find(&inbounds).Error
	return inbounds, err
}

// GetDashboardTrafficSummary aggregates inbound count and total traffic excluding the internal api inbound.
func (r *GORMInboundRepository) GetDashboardTrafficSummary(ctx context.Context) (domain.InboundTrafficSummary, error) {
	var row struct {
		TotalCount int64 `gorm:"column:total_count"`
		TotalUp    int64 `gorm:"column:total_up"`
		TotalDown  int64 `gorm:"column:total_down"`
	}
	err := r.reader().WithContext(ctx).
		Model(&domain.Inbound{}).
		Select(
			"COUNT(*) AS total_count, " +
				"COALESCE(SUM(CASE WHEN tag <> 'api' THEN up_bytes ELSE 0 END), 0) AS total_up, " +
				"COALESCE(SUM(CASE WHEN tag <> 'api' THEN down_bytes ELSE 0 END), 0) AS total_down",
		).
		Scan(&row).Error
	if err != nil {
		return domain.InboundTrafficSummary{}, err
	}
	return domain.InboundTrafficSummary{
		TotalCount: row.TotalCount,
		TotalUp:    row.TotalUp,
		TotalDown:  row.TotalDown,
	}, nil
}

func (r *GORMInboundRepository) AddTraffic(ctx context.Context, tag string, upBytes, downBytes int64) error {
	return r.db.WithContext(ctx).Model(&domain.Inbound{}).
		Where("tag = ?", tag).
		Updates(map[string]interface{}{
			"up_bytes":   gorm.Expr("up_bytes + ?", upBytes),
			"down_bytes": gorm.Expr("down_bytes + ?", downBytes),
			"updated_at": time.Now(),
		}).Error
}
