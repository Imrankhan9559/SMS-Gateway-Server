package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/android-sms-gateway/client-go/smsgateway"
	"github.com/android-sms-gateway/server/internal/sms-gateway/handlers/base"
	"github.com/android-sms-gateway/server/internal/sms-gateway/modules/auth"
	"github.com/android-sms-gateway/server/internal/sms-gateway/modules/devices"
	"github.com/android-sms-gateway/server/internal/sms-gateway/modules/messages"
	"github.com/android-sms-gateway/server/internal/sms-gateway/modules/web"
	"github.com/android-sms-gateway/server/internal/sms-gateway/otp"
	"github.com/android-sms-gateway/server/internal/sms-gateway/users"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/limiter"
	"go.uber.org/zap"
)

const (
	webSessionCookie      = "sg_session"
	webSessionLocal       = "webSession"
	webSessionTokenLocal  = "webSessionToken"
	webUptimeRobotAddURL  = "https://uptimerobot.com/dashboard#addMonitor"
	webDefaultPageLimit   = 50
	webMaximumPageLimit   = 100
	webOnlineThreshold    = 20 * time.Minute
	webCodeErrorMessage   = "Login code is invalid or expired. On your Android phone, open SMS Gateway and generate a fresh Login Code, then try again."
	webIdentityMismatch   = "That phone number or Login ID does not match this Login Code. Use the phone number shown in the app or your Login ID (for example ABC123)."
	webInvalidCredentials = "Please enter the phone number shown in the app (or your Login ID) and the one-time Login Code."
)

type webHandler struct {
	base.Handler

	config      Config
	webSvc      *web.Service
	authSvc     *auth.Service
	messagesSvc *messages.Service
	devicesSvc  *devices.Service
}

func newWebHandler(
	cfg Config,
	webSvc *web.Service,
	authSvc *auth.Service,
	messagesSvc *messages.Service,
	devicesSvc *devices.Service,
	logger *zap.Logger,
) *webHandler {
	return &webHandler{
		Handler: base.Handler{
			Logger: logger,
		},
		config:      cfg,
		webSvc:      webSvc,
		authSvc:     authSvc,
		messagesSvc: messagesSvc,
		devicesSvc:  devicesSvc,
	}
}

func (h *webHandler) Register(router fiber.Router) {
	// Public webhook sink and uptime keepalive endpoint.
	router.Post("/webhooks/v1/incoming", h.incomingWebhook)
	router.Get("/webhooks/v1/keepalive", h.keepalive)
	router.Head("/webhooks/v1/keepalive", h.keepaliveHead)

	webAPI := router.Group("/web/v1")
	webAPI.Use(func(c *fiber.Ctx) error {
		c.Set(fiber.HeaderCacheControl, "no-store")
		c.Set("X-Content-Type-Options", "nosniff")
		c.Set("Referrer-Policy", "same-origin")
		return c.Next()
	})

	loginLimiter := limiter.New(limiter.Config{
		Max:               30,
		Expiration:        time.Minute,
		LimiterMiddleware: limiter.SlidingWindow{},
		KeyGenerator: func(c *fiber.Ctx) string {
			return c.IP()
		},
	})

	// Public website endpoints.
	webAPI.Post("/auth/login", loginLimiter, h.login)
	webAPI.Get("/auth/session", h.session)
	webAPI.Get("/guide", h.guideDownload)

	// Everything registered after this middleware requires a valid session and,
	// for mutating requests, a matching CSRF token.
	webAPI.Use(h.requireSession)

	webAPI.Post("/auth/logout", h.logout)
	webAPI.Get("/me", h.me)
	webAPI.Get("/messages/sent", h.listSent)
	webAPI.Get("/messages/received", h.listReceived)
	webAPI.Post("/messages", h.sendMessage)
}

// region Helpers

func writeWebError(c *fiber.Ctx, status int, message string) error {
	return c.Status(status).JSON(fiber.Map{"error": message})
}

func cleanHost(host string) string {
	host = strings.TrimSpace(host)
	if host == "" || strings.ContainsAny(host, "/\\?#@<>\"' \t\r\n") {
		return ""
	}
	return host
}

func normalizeBaseURL(raw string) (string, bool) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if raw == "" {
		return "", false
	}

	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", false
	}

	host := cleanHost(u.Host)
	if host == "" {
		return "", false
	}

	return u.Scheme + "://" + host, true
}

func isLocalHost(host string) bool {
	name := strings.ToLower(strings.TrimSpace(host))
	if h, _, err := net.SplitHostPort(name); err == nil {
		name = h
	}
	name = strings.Trim(name, "[]")

	return name == "localhost" || name == "127.0.0.1" || name == "::1" || strings.HasSuffix(name, ".localhost")
}

func publicBaseURL(c *fiber.Ctx, cfg Config) string {
	for _, key := range []string{"PUBLIC_BASE_URL", "RENDER_EXTERNAL_URL"} {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			if normalized, ok := normalizeBaseURL(value); ok {
				return normalized
			}
		}
	}

	host := cleanHost(cfg.PublicHost)
	if host == "" {
		host = cleanHost(c.Get("Host"))
	}
	if host == "" {
		host = "localhost"
	}

	scheme := "https"
	proto := strings.ToLower(strings.TrimSpace(c.Get("X-Forwarded-Proto")))
	if isLocalHost(host) {
		scheme = strings.ToLower(c.Protocol())
		if scheme != "http" && scheme != "https" {
			scheme = "http"
		}
		if proto == "http" || proto == "https" {
			scheme = proto
		}
	} else if proto == "https" {
		scheme = "https"
	}

	return scheme + "://" + host
}

func apiPathFor(cfg Config) string {
	publicPath := strings.TrimRight(strings.TrimSpace(cfg.PublicPath), "/")
	if publicPath == "" {
		publicPath = "/api"
	}
	if !strings.HasPrefix(publicPath, "/") {
		publicPath = "/" + publicPath
	}
	return publicPath
}

func apiBaseURLFor(c *fiber.Ctx, cfg Config) string {
	base := strings.TrimRight(publicBaseURL(c, cfg), "/")
	publicPath := apiPathFor(cfg)
	if publicPath == "/" {
		return base
	}
	return base + publicPath
}

func (h *webHandler) apiBaseURL(c *fiber.Ctx) string {
	return apiBaseURLFor(c, h.config)
}

func (h *webHandler) isSecure(c *fiber.Ctx) bool {
	return strings.HasPrefix(publicBaseURL(c, h.config), "https://")
}

func (h *webHandler) setSessionCookie(c *fiber.Ctx, token string, expires time.Time) {
	maxAge := int(time.Until(expires).Seconds())
	if maxAge < 0 {
		maxAge = 0
	}

	c.Cookie(&fiber.Cookie{
		Name:     webSessionCookie,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		MaxAge:   maxAge,
		HTTPOnly: true,
		Secure:   h.isSecure(c),
		SameSite: "Lax",
	})
}

func (h *webHandler) clearSessionCookie(c *fiber.Ctx) {
	c.Cookie(&fiber.Cookie{
		Name:     webSessionCookie,
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(1, 0),
		MaxAge:   -1,
		HTTPOnly: true,
		Secure:   h.isSecure(c),
		SameSite: "Lax",
	})
}

func sessionFrom(c *fiber.Ctx) *web.Session {
	session, _ := c.Locals(webSessionLocal).(*web.Session)
	return session
}

func sessionTokenFrom(c *fiber.Ctx) string {
	token, _ := c.Locals(webSessionTokenLocal).(string)
	return token
}

func isMutatingMethod(method string) bool {
	switch method {
	case fiber.MethodGet, fiber.MethodHead, fiber.MethodOptions:
		return false
	default:
		return true
	}
}

func parsePagination(c *fiber.Ctx) (int, int) {
	limit := webDefaultPageLimit
	offset := 0

	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	if limit > webMaximumPageLimit {
		limit = webMaximumPageLimit
	}

	if raw := strings.TrimSpace(c.Query("offset")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 0 {
			offset = parsed
		}
	}

	return limit, offset
}

func isValidMessageState(state string) bool {
	switch messages.ProcessingState(state) {
	case messages.ProcessingStatePending,
		messages.ProcessingStateCancelling,
		messages.ProcessingStateCancelled,
		messages.ProcessingStateProcessed,
		messages.ProcessingStateSent,
		messages.ProcessingStateDelivered,
		messages.ProcessingStateFailed:
		return true
	default:
		return false
	}
}

// endregion

// region Middleware

func (h *webHandler) requireSession(c *fiber.Ctx) error {
	token := c.Cookies(webSessionCookie)
	if token == "" {
		return writeWebError(c, fiber.StatusUnauthorized, "Please sign in to continue.")
	}

	session, err := h.webSvc.Authenticate(c.Context(), token)
	if err != nil {
		if errors.Is(err, web.ErrUnauthorized) {
			h.clearSessionCookie(c)
			return writeWebError(c, fiber.StatusUnauthorized, "Your session has expired. Please sign in again.")
		}

		h.Logger.Error("failed to authenticate web session", zap.Error(err))
		return writeWebError(c, fiber.StatusInternalServerError, "Could not verify your session. Please try again.")
	}

	if isMutatingMethod(c.Method()) && !h.webSvc.ValidateCSRF(token, c.Get("X-CSRF-Token")) {
		return writeWebError(c, fiber.StatusForbidden, "Invalid security token. Refresh the page and try again.")
	}

	c.Locals(webSessionLocal, session)
	c.Locals(webSessionTokenLocal, token)

	return c.Next()
}

// endregion

// region Authentication

type webLoginRequest struct {
	Identifier string `json:"identifier"`
	Phone      string `json:"phone"`
	Code       string `json:"code"`
}

type webSessionResponse struct {
	Authenticated bool      `json:"authenticated"`
	CSRFToken     string    `json:"csrfToken,omitempty"`
	ExpiresAt     time.Time `json:"expiresAt,omitempty"`
	LoginID       string    `json:"loginId,omitempty"`
}

func (h *webHandler) sessionResponse(session *web.Session, rawToken string) webSessionResponse {
	return webSessionResponse{
		Authenticated: true,
		CSRFToken:     h.webSvc.CSRFToken(rawToken),
		ExpiresAt:     session.ExpiresAt,
		LoginID:       session.UserID,
	}
}

func (h *webHandler) login(c *fiber.Ctx) error {
	var req webLoginRequest
	if err := json.Unmarshal(c.Body(), &req); err != nil {
		return writeWebError(c, fiber.StatusBadRequest, webInvalidCredentials)
	}

	identifier := strings.TrimSpace(req.Identifier)
	if identifier == "" {
		identifier = strings.TrimSpace(req.Phone)
	}
	code := strings.ToLower(strings.TrimSpace(req.Code))

	if identifier == "" || code == "" {
		return writeWebError(c, fiber.StatusBadRequest, webInvalidCredentials)
	}

	user, err := h.authSvc.AuthorizeUserByCode(c.Context(), code)
	if err != nil {
		if errors.Is(err, otp.ErrDisabled) {
			return writeWebError(c, fiber.StatusNotImplemented, "One-time Login Code sign-in is disabled on this server.")
		}

		if errors.Is(err, otp.ErrInvalidConfig) || errors.Is(err, otp.ErrInitFailed) {
			h.Logger.Error("login code service is misconfigured", zap.Error(err))
			return writeWebError(c, fiber.StatusInternalServerError, "Login code verification is unavailable. Check the server OTP configuration.")
		}

		return writeWebError(c, fiber.StatusUnauthorized, webCodeErrorMessage)
	}

	matched, err := h.identityMatches(c.Context(), user.ID, identifier)
	if err != nil {
		h.Logger.Error("failed to verify website login identity", zap.Error(err))
		return writeWebError(c, fiber.StatusInternalServerError, "Could not verify your account. Please try again.")
	}
	if !matched {
		return writeWebError(c, fiber.StatusUnauthorized, webIdentityMismatch)
	}

	if _, err := h.webSvc.EnsureInbox(c.Context(), user.ID, h.apiBaseURL(c)); err != nil {
		h.Logger.Error("failed to prepare dashboard inbox", zap.String("user_id", user.ID), zap.Error(err))
		return writeWebError(c, fiber.StatusInternalServerError, "Could not prepare your dashboard. Please try again.")
	}

	session, rawToken, err := h.webSvc.CreateSession(c.Context(), user.ID)
	if err != nil {
		h.Logger.Error("failed to create web session", zap.String("user_id", user.ID), zap.Error(err))
		return writeWebError(c, fiber.StatusInternalServerError, "Could not create your session. Please try again.")
	}

	h.setSessionCookie(c, rawToken, session.ExpiresAt)

	return c.JSON(h.sessionResponse(session, rawToken))
}

func (h *webHandler) session(c *fiber.Ctx) error {
	token := c.Cookies(webSessionCookie)
	if token == "" {
		return writeWebError(c, fiber.StatusUnauthorized, "Not signed in.")
	}

	session, err := h.webSvc.Authenticate(c.Context(), token)
	if err != nil {
		if errors.Is(err, web.ErrUnauthorized) {
			h.clearSessionCookie(c)
			return writeWebError(c, fiber.StatusUnauthorized, "Not signed in.")
		}

		h.Logger.Error("failed to authenticate web session", zap.Error(err))
		return writeWebError(c, fiber.StatusInternalServerError, "Could not verify your session. Please try again.")
	}

	return c.JSON(h.sessionResponse(session, token))
}

func (h *webHandler) logout(c *fiber.Ctx) error {
	token := c.Cookies(webSessionCookie)
	if err := h.webSvc.DestroySession(c.Context(), token); err != nil {
		h.Logger.Error("failed to destroy web session", zap.Error(err))
	}

	h.clearSessionCookie(c)

	return c.JSON(fiber.Map{"ok": true})
}

// endregion

// region Identity matching

func digitsOnly(value string) string {
	var builder strings.Builder
	for _, r := range value {
		if r >= '0' && r <= '9' {
			builder.WriteRune(r)
		}
	}
	return builder.String()
}

func phoneMatches(input, stored string) bool {
	// Android masks all but the final four digits before syncing.
	return len(input) >= 4 && len(stored) >= 4 &&
		(input == stored || (len(stored) == 4 && strings.HasSuffix(input, stored)))
}

func (h *webHandler) identityMatches(ctx context.Context, userID, identifier string) (bool, error) {
	identifier = strings.TrimSpace(identifier)
	if strings.EqualFold(identifier, userID) {
		return true, nil
	}

	inputDigits := digitsOnly(identifier)
	if len(inputDigits) < 4 {
		return false, nil
	}

	list, err := h.devicesSvc.Select(ctx, userID)
	if err != nil {
		return false, fmt.Errorf("failed to load devices: %w", err)
	}

	for _, device := range list {
		for _, sim := range device.SimCards {
			if sim.PhoneNumber == nil {
				continue
			}

			storedDigits := digitsOnly(*sim.PhoneNumber)
			if storedDigits == "" {
				continue
			}

			if phoneMatches(inputDigits, storedDigits) {
				return true, nil
			}
		}
	}

	return false, nil
}

// endregion

// region Dashboard

type webCredentialsDTO struct {
	LoginID    string `json:"loginId"`
	Password   string `json:"password"`
	APIBaseURL string `json:"apiBaseUrl"`
	APIDocsURL string `json:"apiDocsUrl,omitempty"`
	WebhookURL string `json:"webhookUrl"`
}

type webServerDTO struct {
	BaseURL          string `json:"baseUrl"`
	APIBaseURL       string `json:"apiBaseUrl"`
	PingURL          string `json:"pingUrl"`
	GuideURL         string `json:"guideUrl"`
	GuideDownloadURL string `json:"guideDownloadUrl"`
	UptimeRobotURL   string `json:"uptimeRobotUrl"`
}

type webWebhookDTO struct {
	ID         string `json:"id"`
	URL        string `json:"url"`
	Event      string `json:"event"`
	Configured bool   `json:"configured"`
}

type webSimCardDTO struct {
	SlotIndex   int     `json:"slotIndex"`
	SimNumber   int     `json:"simNumber"`
	PhoneNumber *string `json:"phoneNumber"`
	CarrierName *string `json:"carrierName"`
}

type webDeviceDTO struct {
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	LastSeen time.Time       `json:"lastSeen"`
	Online   bool            `json:"online"`
	SimCards []webSimCardDTO `json:"simCards"`
}

type webMeResponse struct {
	LoginID     string            `json:"loginId"`
	Credentials webCredentialsDTO `json:"credentials"`
	Server      webServerDTO      `json:"server"`
	Devices     []webDeviceDTO    `json:"devices"`
	Webhook     webWebhookDTO     `json:"webhook"`
}

func (h *webHandler) me(c *fiber.Ctx) error {
	session := sessionFrom(c)
	if session == nil {
		return writeWebError(c, fiber.StatusUnauthorized, "Please sign in to continue.")
	}

	baseURL := strings.TrimRight(publicBaseURL(c, h.config), "/")
	apiBase := h.apiBaseURL(c)

	creds, err := h.webSvc.EnsureInbox(c.Context(), session.UserID, apiBase)
	if err != nil {
		h.Logger.Error("failed to prepare dashboard inbox", zap.String("user_id", session.UserID), zap.Error(err))
		return writeWebError(c, fiber.StatusInternalServerError, "Could not load your service credentials. Please try again.")
	}

	deviceList, err := h.devicesSvc.Select(c.Context(), session.UserID)
	if err != nil {
		h.Logger.Error("failed to list devices", zap.String("user_id", session.UserID), zap.Error(err))
		return writeWebError(c, fiber.StatusInternalServerError, "Could not load your Android devices. Please try again.")
	}

	sort.Slice(deviceList, func(i, j int) bool {
		return deviceList[i].LastSeen.After(deviceList[j].LastSeen)
	})

	now := time.Now()
	devicesDTO := make([]webDeviceDTO, len(deviceList))
	for i := range deviceList {
		device := deviceList[i]
		name := ""
		if device.Name != nil {
			name = *device.Name
		}

		simCards := make([]webSimCardDTO, len(device.SimCards))
		for j, sim := range device.SimCards {
			simCards[j] = webSimCardDTO{
				SlotIndex:   sim.SlotIndex,
				SimNumber:   sim.SimNumber,
				PhoneNumber: sim.PhoneNumber,
				CarrierName: sim.CarrierName,
			}
		}

		devicesDTO[i] = webDeviceDTO{
			ID:       device.ID,
			Name:     name,
			LastSeen: device.LastSeen,
			Online:   !device.LastSeen.IsZero() && now.Sub(device.LastSeen) <= webOnlineThreshold,
			SimCards: simCards,
		}
	}

	webhookURL := strings.TrimRight(apiBase, "/") + "/webhooks/v1/incoming?token=" + url.QueryEscape(creds.WebhookToken)
	apiBaseURL := apiBase + "/3rdparty/v1"

	apiDocsURL := ""
	if h.config.OpenAPIEnabled {
		apiDocsURL = apiBase + "/docs"
	}

	res := webMeResponse{
		LoginID: session.UserID,
		Credentials: webCredentialsDTO{
			LoginID:    session.UserID,
			Password:   creds.APIPassword,
			APIBaseURL: apiBaseURL,
			APIDocsURL: apiDocsURL,
			WebhookURL: webhookURL,
		},
		Server: webServerDTO{
			BaseURL:          baseURL,
			APIBaseURL:       apiBase,
			PingURL:          apiBase + "/webhooks/v1/keepalive",
			GuideURL:         baseURL + "/guide",
			GuideDownloadURL: apiBase + "/web/v1/guide",
			UptimeRobotURL:   webUptimeRobotAddURL,
		},
		Devices: devicesDTO,
		Webhook: webWebhookDTO{
			ID:         web.InternalWebhookID,
			URL:        webhookURL,
			Event:      smsgateway.WebhookEventSmsReceived,
			Configured: true,
		},
	}

	return c.JSON(res)
}

// endregion

// region Messages

type webRecipientDTO struct {
	PhoneNumber string  `json:"phoneNumber"`
	State       string  `json:"state"`
	Error       *string `json:"error,omitempty"`
}

type webSentMessageDTO struct {
	ID           string            `json:"id"`
	Direction    string            `json:"direction"`
	Text         string            `json:"text"`
	ContentType  string            `json:"contentType"`
	PhoneNumbers []string          `json:"phoneNumbers"`
	Recipients   []webRecipientDTO `json:"recipients"`
	State        string            `json:"state"`
	DeviceID     string            `json:"deviceId"`
	SimNumber    *uint8            `json:"simNumber,omitempty"`
	CreatedAt    time.Time         `json:"createdAt"`
}

type webListResponse[T any] struct {
	Items  []T   `json:"items"`
	Total  int64 `json:"total"`
	Limit  int   `json:"limit"`
	Offset int   `json:"offset"`
}

func sentStateToDTO(state messages.MessageState) webSentMessageDTO {
	recipients := make([]webRecipientDTO, len(state.Recipients))
	phoneNumbers := make([]string, len(state.Recipients))
	for i, recipient := range state.Recipients {
		phoneNumbers[i] = recipient.PhoneNumber
		recipients[i] = webRecipientDTO{
			PhoneNumber: recipient.PhoneNumber,
			State:       string(recipient.State),
			Error:       recipient.Error,
		}
	}

	text := ""
	contentType := "text"
	switch {
	case state.IsHashed:
		contentType = "hashed"
		text = "Message content was hashed and is no longer stored in plain text."
	case state.IsEncrypted:
		contentType = "encrypted"
		text = "Encrypted message"
	case state.TextContent != nil:
		text = state.TextContent.Text
	case state.DataContent != nil:
		contentType = "data"
		text = "[Binary/data SMS]"
	}

	return webSentMessageDTO{
		ID:           state.ID,
		Direction:    "sent",
		Text:         text,
		ContentType:  contentType,
		PhoneNumbers: phoneNumbers,
		Recipients:   recipients,
		State:        string(state.State),
		DeviceID:     state.DeviceID,
		SimNumber:    state.SimNumber,
		CreatedAt:    state.CreatedAt,
	}
}

func (h *webHandler) listSent(c *fiber.Ctx) error {
	session := sessionFrom(c)
	if session == nil {
		return writeWebError(c, fiber.StatusUnauthorized, "Please sign in to continue.")
	}

	limit, offset := parsePagination(c)

	filter := messages.SelectFilter{}
	if state := strings.TrimSpace(c.Query("state")); state != "" {
		if !isValidMessageState(state) {
			return writeWebError(c, fiber.StatusBadRequest, "Invalid message state filter.")
		}
		filter.State = []messages.ProcessingState{messages.ProcessingState(state)}
	}

	items, total, err := h.messagesSvc.SelectStates(
		session.UserID,
		filter,
		messages.SelectOptions{
			WithRecipients: true,
			WithContent:    true,
			SortField:      messages.SortFieldCreatedAtDesc,
			Limit:          limit,
			Offset:         offset,
		},
	)
	if err != nil {
		h.Logger.Error("failed to list sent messages", zap.String("user_id", session.UserID), zap.Error(err))
		return writeWebError(c, fiber.StatusInternalServerError, "Could not load sent messages. Please try again.")
	}

	response := webListResponse[webSentMessageDTO]{
		Items:  make([]webSentMessageDTO, len(items)),
		Total:  total,
		Limit:  limit,
		Offset: offset,
	}
	for i := range items {
		response.Items[i] = sentStateToDTO(items[i])
	}

	return c.JSON(response)
}

type webReceivedMessageDTO struct {
	ID         string    `json:"id"`
	Direction  string    `json:"direction"`
	Text       string    `json:"text"`
	Sender     string    `json:"sender"`
	Recipient  *string   `json:"recipient,omitempty"`
	SimNumber  *uint8    `json:"simNumber,omitempty"`
	DeviceID   string    `json:"deviceId"`
	ReceivedAt time.Time `json:"receivedAt"`
	CreatedAt  time.Time `json:"createdAt"`
}

func (h *webHandler) listReceived(c *fiber.Ctx) error {
	session := sessionFrom(c)
	if session == nil {
		return writeWebError(c, fiber.StatusUnauthorized, "Please sign in to continue.")
	}

	limit, offset := parsePagination(c)

	items, total, err := h.webSvc.ListIncomingMessages(c.Context(), session.UserID, limit, offset)
	if err != nil {
		h.Logger.Error("failed to list received messages", zap.String("user_id", session.UserID), zap.Error(err))
		return writeWebError(c, fiber.StatusInternalServerError, "Could not load received messages. Please try again.")
	}

	response := webListResponse[webReceivedMessageDTO]{
		Items:  make([]webReceivedMessageDTO, len(items)),
		Total:  total,
		Limit:  limit,
		Offset: offset,
	}
	for i, item := range items {
		response.Items[i] = webReceivedMessageDTO{
			ID:         strconv.FormatUint(item.ID, 10),
			Direction:  "received",
			Text:       item.Message,
			Sender:     item.Sender,
			Recipient:  item.Recipient,
			SimNumber:  item.SimNumber,
			DeviceID:   item.DeviceID,
			ReceivedAt: item.ReceivedAt,
			CreatedAt:  item.CreatedAt,
		}
	}

	return c.JSON(response)
}

type webSendRequest struct {
	PhoneNumbers       []string `json:"phoneNumbers"`
	Text               string   `json:"text"`
	DeviceID           string   `json:"deviceId"`
	SimNumber          *uint8   `json:"simNumber"`
	WithDeliveryReport *bool    `json:"withDeliveryReport"`
}

type webSendResponse struct {
	Message webSentMessageDTO `json:"message"`
	Queued  bool              `json:"queued"`
}

func (h *webHandler) sendMessage(c *fiber.Ctx) error {
	session := sessionFrom(c)
	if session == nil {
		return writeWebError(c, fiber.StatusUnauthorized, "Please sign in to continue.")
	}

	var req webSendRequest
	if err := json.Unmarshal(c.Body(), &req); err != nil {
		return writeWebError(c, fiber.StatusBadRequest, "Invalid send request.")
	}

	text := strings.TrimSpace(req.Text)
	if text == "" {
		return writeWebError(c, fiber.StatusBadRequest, "Message text cannot be empty.")
	}
	if len(text) > 65535 {
		return writeWebError(c, fiber.StatusBadRequest, "Message text is too long.")
	}

	phoneNumbers := make([]string, 0, len(req.PhoneNumbers))
	for _, raw := range req.PhoneNumbers {
		phone := strings.TrimSpace(raw)
		if phone != "" {
			phoneNumbers = append(phoneNumbers, phone)
		}
	}
	if len(phoneNumbers) == 0 {
		return writeWebError(c, fiber.StatusBadRequest, "Add at least one recipient phone number.")
	}
	if len(phoneNumbers) > 100 {
		return writeWebError(c, fiber.StatusBadRequest, "Too many recipients. A single message supports up to 100 phone numbers.")
	}
	if req.SimNumber != nil && (*req.SimNumber < 1 || *req.SimNumber > 3) {
		return writeWebError(c, fiber.StatusBadRequest, "SIM number must be 1, 2, or 3.")
	}

	device, err := h.selectSendDevice(c.Context(), session.UserID, strings.TrimSpace(req.DeviceID))
	if err != nil {
		if errors.Is(err, devices.ErrNotFound) {
			if strings.TrimSpace(req.DeviceID) != "" {
				return writeWebError(c, fiber.StatusBadRequest, "The selected Android device was not found on this account.")
			}
			return writeWebError(c, fiber.StatusBadRequest, "No Android device is registered on this account yet. Open the SMS Gateway app, connect it to this server, and register/sign in first.")
		}

		h.Logger.Error("failed to select device for web send", zap.String("user_id", session.UserID), zap.Error(err))
		return writeWebError(c, fiber.StatusInternalServerError, "Could not select an Android device. Please try again.")
	}

	state, err := h.messagesSvc.Enqueue(
		c.Context(),
		*device,
		messages.MessageInput{
			MessageContent: messages.MessageContent{
				TextContent: &smsgateway.TextMessage{Text: text},
			},
			PhoneNumbers:       phoneNumbers,
			SimNumber:          req.SimNumber,
			WithDeliveryReport: req.WithDeliveryReport,
		},
		messages.EnqueueOptions{},
	)
	if err != nil {
		if errors.Is(err, messages.ErrQueueLimitExceeded) {
			return writeWebError(c, fiber.StatusServiceUnavailable, "The sending queue is full. Wait for the Android device to send pending messages, then try again.")
		}

		var validationErr messages.ValidationError
		if errors.As(err, &validationErr) {
			return writeWebError(c, fiber.StatusBadRequest, "Could not queue the message: "+validationErr.Error())
		}

		if errors.Is(err, messages.ErrNoContent) {
			return writeWebError(c, fiber.StatusBadRequest, "Message text cannot be empty.")
		}

		h.Logger.Error("failed to enqueue message from web", zap.String("user_id", session.UserID), zap.Error(err))
		return writeWebError(c, fiber.StatusInternalServerError, "Could not queue the message. Please try again.")
	}

	return c.Status(fiber.StatusAccepted).JSON(webSendResponse{
		Message: sentStateToDTO(*state),
		Queued:  true,
	})
}

func (h *webHandler) selectSendDevice(ctx context.Context, userID, deviceID string) (*devices.Device, error) {
	if deviceID != "" {
		return h.devicesSvc.Get(ctx, userID, devices.WithID(deviceID))
	}

	device, err := h.devicesSvc.GetAny(ctx, userID, "", 15*time.Minute)
	if err == nil {
		return device, nil
	}
	if !errors.Is(err, devices.ErrNotFound) {
		return nil, err
	}

	// If none was recently active, still allow queueing for any registered
	// device so the message is sent when the phone reconnects.
	return h.devicesSvc.GetAny(ctx, userID, "", 0)
}

// endregion

// region Incoming webhook

type incomingWebhookEnvelope struct {
	ID        string          `json:"id"`
	WebhookID string          `json:"webhookId"`
	Event     string          `json:"event"`
	DeviceID  string          `json:"deviceId"`
	Payload   json.RawMessage `json:"payload"`
}

type incomingWebhookPayload struct {
	MessageID   string                   `json:"messageId"`
	Sender      string                   `json:"sender"`
	Recipient   *string                  `json:"recipient"`
	PhoneNumber string                   `json:"phoneNumber"`
	SimNumber   *int                     `json:"simNumber"`
	Message     string                   `json:"message"`
	ReceivedAt  json.RawMessage          `json:"receivedAt"`
	Messages    []incomingWebhookPayload `json:"messages"`
}

func truncateRunes(value string, max int) string {
	if max <= 0 || utf8.RuneCountInString(value) <= max {
		return value
	}
	runes := []rune(value)
	return string(runes[:max])
}

func truncateUTF8Bytes(value string, max int) string {
	if len(value) <= max {
		return value
	}
	// Walk backwards from max until we're at a rune boundary.
	cut := max
	for cut > 0 && !utf8.RuneStart(value[cut]) {
		cut--
	}
	return value[:cut]
}

func parseWebhookTime(raw json.RawMessage) time.Time {
	if len(raw) == 0 || string(raw) == "null" {
		return time.Time{}
	}

	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return time.Time{}
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}
	}

	if parsed, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return parsed
	}

	for _, layout := range []string{
		"2006-01-02T15:04:05.999999999Z0700",
		"2006-01-02T15:04:05Z0700",
		"2006-01-02 15:04:05",
	} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed
		}
	}

	return time.Time{}
}

func normalizeSimNumber(simNumber *int) *uint8 {
	if simNumber == nil || *simNumber < 1 || *simNumber > 3 {
		return nil
	}
	value := uint8(*simNumber)
	return &value
}

func (h *webHandler) incomingWebhook(c *fiber.Ctx) error {
	token := strings.Clone(strings.TrimSpace(c.Query("token")))
	// The HTTP access logger reads the request URI after the handler returns.
	c.Request().SetRequestURI(c.Path())
	if token == "" {
		token = strings.TrimSpace(c.Get("X-Webhook-Token"))
	}
	if token == "" || len(token) > 128 {
		return writeWebError(c, fiber.StatusUnauthorized, "Invalid webhook token.")
	}

	creds, err := h.webSvc.GetWebCredentialsByToken(c.Context(), token)
	if err != nil {
		if errors.Is(err, users.ErrNotFound) || errors.Is(err, web.ErrUnauthorized) {
			return writeWebError(c, fiber.StatusUnauthorized, "Invalid webhook token.")
		}
		h.Logger.Error("failed to resolve webhook token", zap.Error(err))
		return writeWebError(c, fiber.StatusInternalServerError, "Could not verify webhook token.")
	}

	var envelope incomingWebhookEnvelope
	if err := json.Unmarshal(c.Body(), &envelope); err != nil {
		return writeWebError(c, fiber.StatusBadRequest, "Invalid webhook payload.")
	}
	switch strings.TrimSpace(envelope.Event) {
	case "", string(smsgateway.WebhookEventSmsReceived), "sms:batch:received":
	default:
		return writeWebError(c, fiber.StatusBadRequest, "Unsupported webhook event.")
	}
	if len(envelope.Payload) == 0 || string(envelope.Payload) == "null" {
		return writeWebError(c, fiber.StatusBadRequest, "Missing webhook payload.")
	}

	var payload incomingWebhookPayload
	if err := json.Unmarshal(envelope.Payload, &payload); err != nil {
		return writeWebError(c, fiber.StatusBadRequest, "Invalid webhook message payload.")
	}

	items := payload.Messages
	if len(items) == 0 {
		items = []incomingWebhookPayload{payload}
	}
	if len(items) > 500 {
		return writeWebError(c, fiber.StatusBadRequest, "Webhook batch is too large.")
	}

	deviceID := truncateRunes(strings.TrimSpace(envelope.DeviceID), 32)
	eventID := truncateRunes(strings.TrimSpace(envelope.ID), 56)
	now := time.Now()
	stored := 0

	for index, item := range items {
		extID := truncateRunes(strings.TrimSpace(item.MessageID), 64)
		if extID == "" {
			extID = eventID
			if extID == "" {
				return writeWebError(c, fiber.StatusBadRequest, "Missing message or event identifier.")
			}
			if len(items) > 1 {
				extID = truncateRunes(extID+"-"+strconv.Itoa(index), 64)
			}
		}

		sender := truncateRunes(strings.TrimSpace(item.Sender), 64)
		if sender == "" {
			sender = truncateRunes(strings.TrimSpace(item.PhoneNumber), 64)
		}

		var recipient *string
		if item.Recipient != nil && strings.TrimSpace(*item.Recipient) != "" {
			value := truncateRunes(strings.TrimSpace(*item.Recipient), 64)
			recipient = &value
		}

		receivedAt := parseWebhookTime(item.ReceivedAt)
		if receivedAt.IsZero() {
			receivedAt = now
		}

		inserted, err := h.webSvc.SaveIncomingMessage(c.Context(), creds.UserID, web.IncomingMessageInput{
			ExtID:      extID,
			DeviceID:   deviceID,
			Sender:     sender,
			Recipient:  recipient,
			Message:    truncateUTF8Bytes(item.Message, 60000),
			SimNumber:  normalizeSimNumber(item.SimNumber),
			ReceivedAt: receivedAt,
		})
		if err != nil {
			if errors.Is(err, web.ErrInvalidInput) {
				return writeWebError(c, fiber.StatusBadRequest, "Incoming message is missing a message identifier.")
			}
			h.Logger.Error("failed to save incoming message from webhook",
				zap.String("user_id", creds.UserID),
				zap.String("device_id", deviceID),
				zap.Error(err),
			)
			return writeWebError(c, fiber.StatusInternalServerError, "Could not store incoming message.")
		}

		if inserted {
			stored++
		}
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status": "ok",
		"stored": stored,
		"event":  envelope.Event,
		"queued": len(items),
	})
}

// endregion

// region Uptime and guide

type keepaliveResponse struct {
	Status  string `json:"status"`
	Service string `json:"service"`
	Time    string `json:"time"`
}

func (h *webHandler) keepalive(c *fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, "no-store")
	if err := h.webSvc.Ping(c.Context()); err != nil {
		h.Logger.Warn("keepalive database ping failed", zap.Error(err))
		return writeWebError(c, fiber.StatusServiceUnavailable, "Database ping failed.")
	}

	return c.JSON(keepaliveResponse{
		Status:  "ok",
		Service: "sms-gateway",
		Time:    time.Now().UTC().Format(time.RFC3339),
	})
}

func (h *webHandler) keepaliveHead(c *fiber.Ctx) error {
	c.Set("Cache-Control", "no-store")
	if err := h.webSvc.Ping(c.Context()); err != nil {
		return c.SendStatus(fiber.StatusServiceUnavailable)
	}
	return c.SendStatus(fiber.StatusOK)
}

func (h *webHandler) guideDownload(c *fiber.Ctx) error {
	content, err := renderGuideMarkdown(c, h.config)
	if err != nil {
		h.Logger.Error("failed to load guide", zap.Error(err))
		return writeWebError(c, fiber.StatusInternalServerError, "Could not load the setup guide.")
	}

	c.Set("Content-Type", "text/markdown; charset=utf-8")
	c.Set("Content-Disposition", `attachment; filename="sms-gateway-setup-guide.md"`)
	c.Set("Cache-Control", "no-store")

	return c.SendString(content)
}

// endregion
