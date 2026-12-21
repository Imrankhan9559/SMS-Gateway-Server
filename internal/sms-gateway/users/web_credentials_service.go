package users

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
)

const (
	apiPasswordLength = 24
	apiPasswordChars  = "abcdefghjkmnpqrstuvwxyzABCDEFGHJKMNPQRSTUVWXYZ23456789"
	webhookTokenBytes = 32
)

// WebCredentials contains the per-user credentials shown on the website
// dashboard and accepted by the third-party API.
type WebCredentials struct {
	UserID string

	APIPassword  string
	WebhookToken string
}

func newWebCredentials(model *webCredentialModel) *WebCredentials {
	return &WebCredentials{
		UserID:       model.UserID,
		APIPassword:  model.APIPassword,
		WebhookToken: model.WebhookToken,
	}
}

func randomString(length int, alphabet string) (string, error) {
	result := make([]byte, length)
	max := big.NewInt(int64(len(alphabet)))

	for i := range result {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", fmt.Errorf("failed to generate random value: %w", err)
		}
		result[i] = alphabet[n.Int64()]
	}

	return string(result), nil
}

func randomToken(size int) (string, error) {
	buf := make([]byte, size)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("failed to generate random token: %w", err)
	}

	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// EnsureWebCredentials returns the user's dashboard API credentials, creating
// them on first use. The webhook token is a high-entropy secret embedded in
// the automatically configured incoming-SMS webhook URL.
func (s *Service) EnsureWebCredentials(ctx context.Context, userID string) (*WebCredentials, error) {
	if creds, err := s.users.GetWebCredential(userID); err == nil {
		return newWebCredentials(creds), nil
	} else if !errors.Is(err, ErrNotFound) {
		return nil, fmt.Errorf("failed to get web credentials: %w", err)
	}

	if _, err := s.users.GetByID(userID); err != nil {
		return nil, fmt.Errorf("failed to get user: %w", err)
	}

	apiPassword, err := randomString(apiPasswordLength, apiPasswordChars)
	if err != nil {
		return nil, err
	}

	webhookToken, err := randomToken(webhookTokenBytes)
	if err != nil {
		return nil, err
	}

	creds := &webCredentialModel{
		UserID:       userID,
		APIPassword:  apiPassword,
		WebhookToken: webhookToken,
	}

	if err := s.users.InsertWebCredential(creds); err != nil {
		// A concurrent request may have created credentials first. If so,
		// return the stored values so all callers see the same password.
		if existing, getErr := s.users.GetWebCredential(userID); getErr == nil {
			return newWebCredentials(existing), nil
		}

		return nil, fmt.Errorf("failed to store web credentials: %w", err)
	}

	return newWebCredentials(creds), nil
}

// GetWebCredentialsByToken resolves the user that owns a webhook token.
func (s *Service) GetWebCredentialsByToken(_ context.Context, token string) (*WebCredentials, error) {
	creds, err := s.users.GetWebCredentialByToken(token)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("failed to get web credentials: %w", err)
	}

	// MySQL may use a case-insensitive collation for the lookup.
	if subtle.ConstantTimeCompare([]byte(creds.WebhookToken), []byte(token)) != 1 {
		return nil, ErrNotFound
	}
	return newWebCredentials(creds), nil
}

func (s *Service) verifyAdditionalPassword(userID, password string) error {
	creds, err := s.users.GetWebCredential(userID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return ErrPasswordInvalid
		}
		return fmt.Errorf("failed to get web credentials: %w", err)
	}

	if subtle.ConstantTimeCompare([]byte(creds.APIPassword), []byte(password)) != 1 {
		return ErrPasswordInvalid
	}

	return nil
}
