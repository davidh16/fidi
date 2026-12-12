package repos

import (
	"context"

	"gorm.io/gorm"
)

type UnitOfWorkInterface interface {
	RunInTransaction(ctx context.Context, transactionWork func(tx *gorm.DB) error) error
}

type UnitOfWork struct {
	database *gorm.DB
}

func NewUnitOfWork(database *gorm.DB) *UnitOfWork {
	return &UnitOfWork{
		database: database,
	}
}

func (unitOfWork *UnitOfWork) RunInTransaction(ctx context.Context, transactionWork func(tx *gorm.DB) error) error {
	return unitOfWork.database.WithContext(ctx).Transaction(transactionWork)
}
