package users

import (
	"fmt"
	"time"

	"github.com/android-sms-gateway/server/internal/sms-gateway/models"
	"gorm.io/gorm"
)

type userModel struct {
	models.SoftDeletableModel

	ID           string `gorm:"primaryKey;type:varchar(32)"`
	PasswordHash string `gorm:"not null;type:varchar(72)"`
}

// webCredentialModel stores dashboard-only credentials for an account. The API
// password is stored separately from the bcrypt account password so that the
// Android app keeps working with its existing credentials and the dashboard
// can display a recoverable password for third-party services.
type webCredentialModel struct {
	UserID string `gorm:"primaryKey;type:varchar(32)"`

	APIPassword  string `gorm:"not null;type:varchar(64)"`
	WebhookToken string `gorm:"not null;type:varchar(64);uniqueIndex:unq_web_credentials_webhook_token"`

	CreatedAt time.Time `gorm:"not null;autoCreateTime;type:datetime(3)"`
	UpdatedAt time.Time `gorm:"not null;autoUpdateTime;type:datetime(3)"`
}

func (c *webCredentialModel) TableName() string {
	return "web_credentials"
}

func newUserModel(id string, passwordHash string) *userModel {
	//nolint:exhaustruct // partial constructor
	return &userModel{
		ID:           id,
		PasswordHash: passwordHash,
	}
}

func (u *userModel) TableName() string {
	return "users"
}

func Migrate(db *gorm.DB) error {
	if err := db.AutoMigrate(new(userModel), new(webCredentialModel)); err != nil {
		return fmt.Errorf("users migration failed: %w", err)
	}
	return nil
}
