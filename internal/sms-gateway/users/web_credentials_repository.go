package users

import (
	"errors"
	"fmt"

	"gorm.io/gorm"
)

func (r *repository) GetWebCredential(userID string) (*webCredentialModel, error) {
	credential := new(webCredentialModel)

	if err := r.db.Where("user_id = ?", userID).Take(credential).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("can't get web credentials: %w", err)
	}

	return credential, nil
}

func (r *repository) GetWebCredentialByToken(token string) (*webCredentialModel, error) {
	credential := new(webCredentialModel)

	if err := r.db.Where("webhook_token = ?", token).Take(credential).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("can't get web credentials by token: %w", err)
	}

	return credential, nil
}

func (r *repository) InsertWebCredential(credential *webCredentialModel) error {
	if err := r.db.Create(credential).Error; err != nil {
		return fmt.Errorf("can't create web credentials: %w", err)
	}

	return nil
}
