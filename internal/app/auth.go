package app

import (
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/MrWazaby/update-radar/internal/inventory"
	"github.com/MrWazaby/update-radar/internal/sources"
	"github.com/pocketbase/pocketbase/core"
)

func (s *Server) handleRegister(e *core.RequestEvent) error {
	var body struct {
		Email           string `json:"email"`
		Password        string `json:"password"`
		PasswordConfirm string `json:"passwordConfirm"`
		Name            string `json:"name"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError("Enter a valid account registration.", nil)
	}
	body.Email = strings.ToLower(strings.TrimSpace(body.Email))
	body.Name = strings.TrimSpace(body.Name)
	address, err := mail.ParseAddress(body.Email)
	if err != nil || address.Address != body.Email || len(body.Email) > 255 {
		return e.BadRequestError("Enter a valid email address.", nil)
	}
	if len(body.Password) < 12 || len(body.Password) > 128 {
		return e.BadRequestError("Password must contain 12 to 128 characters.", nil)
	}
	if body.Password != body.PasswordConfirm {
		return e.BadRequestError("Password confirmation does not match.", nil)
	}
	if len(body.Name) > 120 {
		return e.BadRequestError("Name must not exceed 120 characters.", nil)
	}
	collection, err := s.App.FindCollectionByNameOrId("users")
	if err != nil {
		return s.internalError(e, err)
	}
	record := core.NewRecord(collection)
	record.SetEmail(body.Email)
	record.Set("name", body.Name)
	record.SetEmailVisibility(false)
	record.SetVerified(false)
	record.SetPassword(body.Password)
	if err := s.App.Save(record); err != nil {
		return e.BadRequestError("An account with this email may already exist or the password was rejected.", nil)
	}
	return e.JSON(http.StatusCreated, map[string]any{"id": record.Id, "email": record.Email(), "name": record.GetString("name")})
}

func (s *Server) handleSession(e *core.RequestEvent) error {
	var body struct {
		Remember bool `json:"remember"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError("Invalid session preference.", nil)
	}
	token := bearerToken(e.Request)
	if token == "" {
		if cookie, err := e.Request.Cookie(sessionCookie); err == nil {
			token = cookie.Value
		}
	}
	if token == "" {
		return e.UnauthorizedError("Sign in to continue.", nil)
	}
	maxAge := 0
	if body.Remember {
		rememberedToken, err := e.Auth.NewStaticAuthToken(30 * 24 * time.Hour)
		if err != nil {
			return s.internalError(e, err)
		}
		token = rememberedToken
		maxAge = int((30 * 24 * time.Hour).Seconds())
	}
	secure := e.Request.TLS != nil || s.Config.TLSCert != "" || strings.HasPrefix(s.Config.ExternalURL, "https://")
	e.SetCookie(&http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/api/v1",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteStrictMode,
	})
	result := map[string]any{"ok": true}
	if body.Remember {
		result["token"] = token
	}
	return e.JSON(http.StatusOK, result)
}

func (s *Server) handleLogout(e *core.RequestEvent) error {
	e.Auth.RefreshTokenKey()
	if err := s.App.Save(e.Auth); err != nil {
		return s.internalError(e, err)
	}
	e.SetCookie(&http.Cookie{Name: sessionCookie, Value: "", Path: "/api/v1", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	return e.JSON(http.StatusOK, map[string]any{"ok": true})
}

func bearerToken(request *http.Request) string {
	value := strings.TrimSpace(request.Header.Get("Authorization"))
	if len(value) > 7 && strings.EqualFold(value[:7], "Bearer ") {
		return strings.TrimSpace(value[7:])
	}
	return value
}

func (s *Server) handleScript(e *core.RequestEvent) error {
	e.Response.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	e.Response.Header().Set("Content-Disposition", `attachment; filename="update-radar-inventory.sh"`)
	e.Response.Header().Set("Cache-Control", "private, no-store")
	return e.Blob(http.StatusOK, "text/x-shellscript; charset=utf-8", inventory.Script)
}

func (s *Server) handleMeta(e *core.RequestEvent) error {
	return e.JSON(http.StatusOK, map[string]any{
		"version":    s.Config.Version,
		"repository": s.Config.RepositoryURL,
	})
}

func (s *Server) handlePasswordChange(e *core.RequestEvent) error {
	var body struct {
		CurrentPassword string `json:"current_password"`
		Password        string `json:"password"`
		PasswordConfirm string `json:"password_confirm"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError("Enter a valid password change request.", nil)
	}
	if len(body.Password) < 12 || len(body.Password) > 128 {
		return e.BadRequestError("Password must contain 12 to 128 characters.", nil)
	}
	if body.Password != body.PasswordConfirm {
		return e.BadRequestError("Password confirmation does not match.", nil)
	}
	if !e.Auth.ValidatePassword(body.CurrentPassword) {
		return e.BadRequestError("The current password is incorrect.", nil)
	}
	e.Auth.SetPassword(body.Password)
	if err := s.App.Save(e.Auth); err != nil {
		return s.internalError(e, err)
	}
	return e.JSON(http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleIntegrations(e *core.RequestEvent) error {
	return e.JSON(http.StatusOK, map[string]any{
		"github_token_configured":      s.Config.GitHubToken != "",
		"nvd_key_configured":           s.Config.NVDApiKey != "",
		"mistral_configured":           s.Config.MistralAPIKey != "",
		"mistral_model":                s.Config.MistralModel,
		"openai_configured":            s.Config.OpenAIAPIKey != "",
		"encryption_configured":        s.Box != nil,
		"private_notification_targets": s.Config.AllowPrivateNotificationTargets,
		"external_url":                 s.Config.ExternalURL,
		"scheduler_paused":             s.Scheduler.Paused(),
		"sources":                      s.sourceHealth(),
	})
}

func (s *Server) handleSchedulerStatus(e *core.RequestEvent) error {
	return e.JSON(http.StatusOK, map[string]any{"paused": s.Scheduler.Paused(), "sources": s.sourceHealth()})
}

func (s *Server) handleSchedulerControl(e *core.RequestEvent) error {
	var body struct {
		Paused bool `json:"paused"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError("Invalid scheduler state.", nil)
	}
	s.Scheduler.SetPaused(body.Paused)
	return e.JSON(http.StatusOK, map[string]any{"paused": s.Scheduler.Paused()})
}

func (s *Server) sourceHealth() []sources.Health {
	return s.loadSourceHealth()
}
