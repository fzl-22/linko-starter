package audit

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Fields struct {
	CreatedAt time.Time  `json:"-"`
	CreatedBy *uuid.UUID `json:"-"`
	UpdatedAt time.Time  `json:"-"`
	UpdatedBy *uuid.UUID `json:"-"`
	DeletedAt *time.Time `json:"-"`
	DeletedBy *uuid.UUID `json:"-"`
}

type Columns struct {
	CreatedAt time.Time      `gorm:"column:created_at;autoCreateTime"`
	CreatedBy *uuid.UUID     `gorm:"type:uuid;column:created_by"`
	UpdatedAt time.Time      `gorm:"column:updated_at;autoUpdateTime"`
	UpdatedBy *uuid.UUID     `gorm:"type:uuid;column:updated_by"`
	DeletedAt gorm.DeletedAt `gorm:"column:deleted_at;index"`
	DeletedBy *uuid.UUID     `gorm:"type:uuid;column:deleted_by"`
}

func ToFields(c Columns) Fields {
	var deletedAt *time.Time
	if c.DeletedAt.Valid {
		t := c.DeletedAt.Time
		deletedAt = &t
	}
	return Fields{
		CreatedAt: c.CreatedAt,
		CreatedBy: CloneUUID(c.CreatedBy),
		UpdatedAt: c.UpdatedAt,
		UpdatedBy: CloneUUID(c.UpdatedBy),
		DeletedAt: deletedAt,
		DeletedBy: CloneUUID(c.DeletedBy),
	}
}

func CloneUUID(id *uuid.UUID) *uuid.UUID {
	if id == nil || *id == uuid.Nil {
		return nil
	}
	v := *id
	return &v
}
