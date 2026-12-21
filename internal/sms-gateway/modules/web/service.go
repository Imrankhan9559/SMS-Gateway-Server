package web

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/android-sms-gateway/client-go/smsgateway"
	"github.com/android-sms-gateway/server/internal/sms-gateway/modules/webhooks"
	"github.com/android-sms-gateway/server/internal/sms-gateway/users"
	"go.uber.org/zap"
)

const (
	SessionTTL = 30 * 24 * time.Hour

	// InternalWebhookID is the deterministic webhook ID used for the
	// automatically managed incoming-SMS sink.
	InternalWebhookID = "dashboard-inbox"

	sessionTokenBytes = 32
	csrfContext       = "sms-gateway-web-csrf-v1"
)

type Service struct {
	repo        *Repository
	usersSvc    *users.Service
	webhooksSvc *webhooks.Service
	logger      *zap.Logger
}

func NewService(
	repo *Repository,
	usersSvc *users.Service,
	webhooksSvc *webhooks.Service,
	logger *zap.Logger,
) *Service {
	return &Service{
		repo:        repo,
		usersSvc:    usersSvc,
		webhooksSvc: webhooksSvc,
		logger:      logger,
	}
}

func (s *Service) Ping(ctx context.Context) error {
	return s.repo.Ping(ctx)
}

// GetWebCredentialsByToken resolves the user that owns a webhook token.
func (s *Service) GetWebCredentialsByToken(ctx context.Context, token string) (*users.WebCredentials, error) {
	return s.usersSvc.GetWebCredentialsByToken(ctx, token)
}

func generateSessionToken() (string, error) {
	buf := make([]byte, sessionTokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("failed to generate session token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func hashSessionToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// CSRFToken derives the expected CSRF token from the raw session token. The
// raw token is only known to the authenticated browser, so the HMAC value
// does not need to be stored in the database.
func (s *Service) CSRFToken(sessionToken string) string {
	mac := hmac.New(sha256.New, []byte(sessionToken))
	_, _ = mac.Write([]byte(csrfContext))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (s *Service) ValidateCSRF(sessionToken, provided string) bool {
	if sessionToken == "" || provided == "" {
		return false
	}
	return hmac.Equal([]byte(s.CSRFToken(sessionToken)), []byte(provided))
}

func (s *Service) CreateSession(ctx context.Context, userID string) (*Session, string, error) {
	now := time.Now()
	if err := s.repo.DeleteExpiredSessions(now); err != nil {
		s.logger.Warn("failed to delete expired sessions", zap.Error(err))
	}

	token, err := generateSessionToken()
	if err != nil {
		return nil, "", err
	}

	model := &sessionModel{
		UserID:    userID,
		TokenHash: hashSessionToken(token),
		ExpiresAt: now.Add(SessionTTL),
	}

	if err := s.repo.InsertSession(model); err != nil {
		return nil, "", fmt.Errorf("failed to create session: %w", err)
	}

	return &Session{UserID: model.UserID, ExpiresAt: model.ExpiresAt}, token, nil
}

func (s *Service) Authenticate(ctx context.Context, token string) (*Session, error) {
	if token == "" {
		return nil, ErrUnauthorized
	}

	model, err := s.repo.GetSessionByHash(hashSessionToken(token))
	if err != nil {
		if errors.Is(err, ErrUnauthorized) {
			return nil, ErrUnauthorized
		}
		return nil, fmt.Errorf("failed to authenticate session: %w", err)
	}

	if !model.ExpiresAt.After(time.Now()) {
		_ = s.repo.DeleteSessionByHash(model.TokenHash)
		return nil, ErrUnauthorized
	}

	return &Session{UserID: model.UserID, ExpiresAt: model.ExpiresAt}, nil
}

func (s *Service) DestroySession(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}

	if err := s.repo.DeleteSessionByHash(hashSessionToken(token)); err != nil {
		return fmt.Errorf("failed to delete session: %w", err)
	}
	return nil
}

// EnsureInbox makes sure the user has stable API/webhook credentials and that
// the server-side incoming webhook for the Android app points at this server's
// authorized sink. The webhook row is only rewritten when its URL/event changes,
// avoiding unnecessary notifications to devices on every dashboard request.
func (s *Service) EnsureInbox(ctx context.Context, userID, apiBaseURL string) (*users.WebCredentials, error) {
	creds, err := s.usersSvc.EnsureWebCredentials(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to ensure web credentials: %w", err)
	}

	incomingURL := strings.TrimRight(apiBaseURL, "/") + "/webhooks/v1/incoming?token=" + url.QueryEscape(creds.WebhookToken)

	existing, err := s.webhooksSvc.Select(userID, webhooks.WithExtID(InternalWebhookID))
	if err != nil {
		return nil, fmt.Errorf("failed to get internal webhook: %w", err)
	}

	if len(existing) > 0 {
		wh := existing[0]
		if wh.URL == incomingURL && wh.Event == smsgateway.WebhookEventSmsReceived && wh.DeviceID == nil {
			return creds, nil
		}
	}

	webhook := &smsgateway.Webhook{
		ID:    InternalWebhookID,
		URL:   incomingURL,
		Event: smsgateway.WebhookEventSmsReceived,
	}

	if err := s.webhooksSvc.Replace(ctx, userID, webhook); err != nil {
		return nil, fmt.Errorf("failed to configure internal webhook: %w", err)
	}

	return creds, nil
}

func (s *Service) SaveIncomingMessage(ctx context.Context, userID string, input IncomingMessageInput) (bool, error) {
	if ctx.Err() != nil {
		return false, ctx.Err()
	}

	if input.ReceivedAt.IsZero() {
		input.ReceivedAt = time.Now()
	}
	if input.ExtID == "" {
		return false, ErrInvalidInput
	}

	inserted, err := s.repo.InsertIncomingMessage(userID, input)
	if err != nil {
		return false, fmt.Errorf("failed to store incoming message: %w", err)
	}
	return inserted, nil
}

func (s *Service) ListIncomingMessages(ctx context.Context, userID string, limit, offset int) ([]IncomingMessage, int64, error) {
	if ctx.Err() != nil {
		return nil, 0, ctx.Err()
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 100 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}

	return s.repo.ListIncomingMessages(userID, limit, offset)
}
