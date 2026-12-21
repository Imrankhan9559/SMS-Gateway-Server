package handlers

import (
	"embed"
	"html"
	"path"
	"strings"

	"github.com/gofiber/fiber/v2"
	"go.uber.org/zap"
)

//go:embed webui/*
var webUIFiles embed.FS

type webPagesHandler struct {
	config Config
	logger *zap.Logger
}

func newWebPagesHandler(cfg Config, logger *zap.Logger) *webPagesHandler {
	return &webPagesHandler{
		config: cfg,
		logger: logger,
	}
}

func (h *webPagesHandler) Register(app *fiber.App) {
	app.Get("/login", h.loginPage)
	app.Get("/dashboard", h.dashboardPage)
	app.Get("/guide", h.guidePage)
	app.Get("/assets/:file", h.asset)
}

func (h *webPagesHandler) loginPage(c *fiber.Ctx) error {
	return h.sendPage(c, "login.html")
}

func (h *webPagesHandler) dashboardPage(c *fiber.Ctx) error {
	return h.sendPage(c, "dashboard.html")
}

func (h *webPagesHandler) guidePage(c *fiber.Ctx) error {
	return h.sendPage(c, "guide.html")
}

func (h *webPagesHandler) sendPage(c *fiber.Ctx, filename string) error {
	content, err := webUIFiles.ReadFile("webui/" + filename)
	if err != nil {
		h.logger.Error("failed to read web page", zap.String("file", filename), zap.Error(err))
		return fiber.ErrInternalServerError
	}

	baseURL := publicBaseURL(c, h.config)
	apiBase := apiBaseURLFor(c, h.config)
	apiPath := apiPathFor(h.config)
	rendered := renderWebTemplate(string(content), baseURL, apiBase, apiPath, true)

	c.Set(fiber.HeaderContentType, "text/html; charset=utf-8")
	c.Set(fiber.HeaderCacheControl, "no-store")
	c.Set("X-Content-Type-Options", "nosniff")
	c.Set("Referrer-Policy", "same-origin")

	return c.SendString(rendered)
}

func (h *webPagesHandler) asset(c *fiber.Ctx) error {
	name := c.Params("file")
	if name == "" || strings.ContainsAny(name, `/\`) || strings.HasPrefix(name, ".") {
		return fiber.ErrNotFound
	}

	content, err := webUIFiles.ReadFile("webui/" + name)
	if err != nil {
		return fiber.ErrNotFound
	}

	contentType := "application/octet-stream"
	switch strings.ToLower(path.Ext(name)) {
	case ".css":
		contentType = "text/css; charset=utf-8"
	case ".js":
		contentType = "application/javascript; charset=utf-8"
	case ".svg":
		contentType = "image/svg+xml"
	case ".png":
		contentType = "image/png"
	case ".ico":
		contentType = "image/x-icon"
	}

	c.Set(fiber.HeaderContentType, contentType)
	c.Set(fiber.HeaderCacheControl, "public, max-age=300")
	c.Set("X-Content-Type-Options", "nosniff")

	return c.Send(content)
}

func renderWebTemplate(content, baseURL, apiBaseURL, apiPath string, escape bool) string {
	values := map[string]string{
		"{{BASE_URL}}": baseURL,
		"{{API_BASE}}": apiBaseURL,
		"{{API_PATH}}": apiPath,
	}

	replacements := make([]string, 0, len(values)*2)
	for key, value := range values {
		if escape {
			value = html.EscapeString(value)
		}
		replacements = append(replacements, key, value)
	}

	return strings.NewReplacer(replacements...).Replace(content)
}

func renderGuideMarkdown(c *fiber.Ctx, cfg Config) (string, error) {
	content, err := webUIFiles.ReadFile("webui/guide.md")
	if err != nil {
		return "", err
	}

	baseURL := publicBaseURL(c, cfg)
	apiBase := apiBaseURLFor(c, cfg)
	apiPath := apiPathFor(cfg)
	return renderWebTemplate(string(content), baseURL, apiBase, apiPath, false), nil
}
