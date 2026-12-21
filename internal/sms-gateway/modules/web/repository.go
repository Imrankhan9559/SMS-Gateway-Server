package web

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/android-sms-gateway/server/pkg/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) Ping(ctx context.Context) error {
	return r.db.WithContext(ctx).Exec("SELECT 1").Error
}

func (r *Repository) InsertSession(model *sessionModel) error {
	if err := r.db.Create(model).Error; err != nil {
		return fmt.Errorf("can't create session: %w", err)
	}
	return nil
}

func (r *Repository) GetSessionByHash(hash string) (*sessionModel, error) {
	model := new(sessionModel)

	if err := r.db.Where("token_hash = ?", hash).Take(model).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrUnauthorized
		}
		return nil, fmt.Errorf("can't get session: %w", err)
	}

	return model, nil
}

func (r *Repository) DeleteSessionByHash(hash string) error {
	if err := r.db.Where("token_hash = ?", hash).Delete(new(sessionModel)).Error; err != nil {
		return fmt.Errorf("can't delete session: %w", err)
	}
	return nil
}

func (r *Repository) DeleteExpiredSessions(now time.Time) error {
	if err := r.db.Where("expires_at <= ?", now).Delete(new(sessionModel)).Error; err != nil {
		return fmt.Errorf("can't delete expired sessions: %w", err)
	}
	return nil
}

func (r *Repository) InsertIncomingMessage(userID string, input IncomingMessageInput) (bool, error) {
	model := &incomingMessageModel{
		UserID:     userID,
		DeviceID:   input.DeviceID,
		ExtID:      input.ExtID,
		Sender:     input.Sender,
		Recipient:  input.Recipient,
		Message:    input.Message,
		SimNumber:  input.SimNumber,
		ReceivedAt: input.ReceivedAt,
	}

	// MariaDB can return the existing row for an upsert, making RowsAffected
	// ambiguous. Let the unique index arbitrate concurrent deliveries.
	// SQL error logs would otherwise include SMS contents on every retry.
	db := r.db.Session(&gorm.Session{Logger: logger.Discard})
	err := db.Create(model).Error
	if mysql.IsDuplicateKeyViolation(err) || errors.Is(err, gorm.ErrDuplicatedKey) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("can't store incoming message: %w", err)
	}

	return true, nil
}

func (r *Repository) ListIncomingMessages(userID string, limit, offset int) ([]IncomingMessage, int64, error) {
	var total int64

	if err := r.db.Model(new(incomingMessageModel)).
		Where("user_id = ?", userID).
		Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("can't count incoming messages: %w", err)
	}

	models := make([]incomingMessageModel, 0)
	if err := r.db.
		Where("user_id = ?", userID).
		Order("received_at DESC, id DESC").
		Limit(limit).
		Offset(offset).
		Find(&models).Error; err != nil {
		return nil, 0, fmt.Errorf("can't list incoming messages: %w", err)
	}

	items := make([]IncomingMessage, len(models))
	for i := range models {
		items[i] = newIncomingMessage(&models[i])
	}

	return items, total, nil
}
