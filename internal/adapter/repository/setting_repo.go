package repository

import (
	"context"
	"time"

	"panel/internal/domain"
	"gorm.io/gorm"
)

type GORMSettingRepository struct {
	readWriteDB
}

func NewSettingRepository(db *gorm.DB) *GORMSettingRepository {
	return &GORMSettingRepository{readWriteDB: newReadWriteDB(db)}
}

// WithReadDB injects the concurrent read-only DB pool (defaults to write db when nil).
func (r *GORMSettingRepository) WithReadDB(readDB *gorm.DB) *GORMSettingRepository {
	r.setReadDB(readDB)
	return r
}

func (r *GORMSettingRepository) Get(ctx context.Context, key string) (string, error) {
	s, err := firstOrNotFound[domain.Setting](r.reader().WithContext(ctx).Where("key = ?", key))
	if err != nil {
		return "", err
	}
	return s.Value, nil
}

func (r *GORMSettingRepository) Set(ctx context.Context, key, value string) error {
	s := domain.Setting{
		Key:       key,
		Value:     value,
		UpdatedAt: time.Now(),
	}
	return r.db.WithContext(ctx).Save(&s).Error
}

func (r *GORMSettingRepository) GetAll(ctx context.Context) (map[string]string, error) {
	var list []domain.Setting
	if err := r.reader().WithContext(ctx).Find(&list).Error; err != nil {
		return nil, err
	}
	m := make(map[string]string)
	for _, item := range list {
		m[item.Key] = item.Value
	}
	return m, nil
}

type GORMAdminRepository struct {
	db *gorm.DB
}

func NewAdminRepository(db *gorm.DB) *GORMAdminRepository {
	return &GORMAdminRepository{db: db}
}

func (r *GORMAdminRepository) GetByUsername(ctx context.Context, username string) (*domain.AdminUser, error) {
	return firstOrNotFound[domain.AdminUser](r.db.WithContext(ctx).Where("username = ?", username))
}

func (r *GORMAdminRepository) Update(ctx context.Context, admin *domain.AdminUser) error {
	return r.db.WithContext(ctx).Save(admin).Error
}

func (r *GORMAdminRepository) Create(ctx context.Context, admin *domain.AdminUser) error {
	return r.db.WithContext(ctx).Create(admin).Error
}
