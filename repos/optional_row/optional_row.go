// Package optional_row reads one row that may not exist.
package optional_row

import (
	"gorm.io/gorm"
)

// FindOptionalRow returns the first row of rowQuery. It returns nil and no error when no row matches.
func FindOptionalRow[Row any](rowQuery *gorm.DB) (*Row, error) {
	var rows []Row

	err := rowQuery.
		Limit(1).
		Find(&rows).Error
	if err != nil || len(rows) == 0 {
		return nil, err
	}

	return &rows[0], nil
}
