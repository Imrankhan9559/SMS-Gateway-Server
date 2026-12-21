package web

import (
	"fmt"
	"time"

	"gorm.io/gorm"
)

type sessionModel struct {
	ID        uint64    `gorm:"primaryKey;type:BIGINT UNSIGNED;autoIncrement"`
	UserID    string    `gorm:"not null;type:varchar(32);index:idx_web_sessions_user_id"`
	TokenHash string    `gorm:"not null;type:char(64);uniqueIndex:unq_web_sessions_token_hash"`
	ExpiresAt time.Time `gorm:"not null;type:datetime(3);index:idx_web_sessions_expires_at"`
	CreatedAt time.Time `gorm:"not null;autoCreateTime;type:datetime(3)"`
}

func (m *sessionModel) TableName() string {
	return "web_sessions"
}

type incomingMessageModel struct {
	ID     uint64 `gorm:"primaryKey;type:BIGINT UNSIGNED;autoIncrement"`
	UserID string `gorm:"not null;type:varchar(32);uniqueIndex:unq_incoming_messages_user_device_ext,priority:1;index:idx_incoming_messages_user_received,priority:1;index:idx_incoming_messages_user_device,priority:1"`
	// DeviceID is the Android device ID reported in the webhook. It is stored
	// as text without a foreign key so incoming history survives device removal.
	DeviceID   string    `gorm:"not null;type:varchar(32);default:'';uniqueIndex:unq_incoming_messages_user_device_ext,priority:2;index:idx_incoming_messages_user_device,priority:2"`
	ExtID      string    `gorm:"not null;type:varchar(64);uniqueIndex:unq_incoming_messages_user_device_ext,priority:3"`
	Sender     string    `gorm:"not null;type:varchar(64);default:''"`
	Recipient  *string   `gorm:"type:varchar(64)"`
	Message    string    `gorm:"not null;type:text"`
	SimNumber  *uint8    `gorm:"type:tinyint unsigned"`
	ReceivedAt time.Time `gorm:"not null;type:datetime(3);index:idx_incoming_messages_user_received,priority:2"`
	CreatedAt  time.Time `gorm:"not null;autoCreateTime;type:datetime(3)"`
}

func (m *incomingMessageModel) TableName() string {
	return "incoming_messages"
}

func Migrate(db *gorm.DB) error {
	if err := db.AutoMigrate(new(sessionModel), new(incomingMessageModel)); err != nil {
		return fmt.Errorf("web migration failed: %w", err)
	}
	return nil
}
