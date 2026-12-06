package repository

import (
	"errors"

	"panel/internal/domain"

	"gorm.io/gorm"
)

type readWriteDB struct {
	db     *gorm.DB
	readDB *gorm.DB
}

func newReadWriteDB(db *gorm.DB) readWriteDB {
	return readWriteDB{db: db, readDB: db}
}

func (r *readWriteDB) setReadDB(readDB *gorm.DB) {
	if readDB != nil {
		r.readDB = readDB
	}
}

func (r *readWriteDB) reader() *gorm.DB {
	if r.readDB != nil {
		return r.readDB
	}
	return r.db
}

func mapNotFoundErr(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.ErrNotFound
	}
	return err
}

func firstOrNotFound[T any](q *gorm.DB) (*T, error) {
	var entity T
	if err := q.First(&entity).Error; err != nil {
		return nil, mapNotFoundErr(err)
	}
	return &entity, nil
}
