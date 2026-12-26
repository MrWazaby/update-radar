package app

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/MrWazaby/update-radar/internal/analysis"
	"github.com/MrWazaby/update-radar/internal/notify"
	"github.com/MrWazaby/update-radar/internal/sources"
	_ "github.com/MrWazaby/update-radar/migrations"
	"github.com/pocketbase/pocketbase"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
)

type Config struct {
	DataDir                         string
	ListenAddress                   string
	Port                            int
	ExternalURL                     string
	Version                         string
	RepositoryURL                   string
	TLSCert                         string
	TLSKey                          string
	TrustedProxies                  []string
	EncryptionKey                   string
	GitHubToken                     string
	GitHubBaseURL                   string
	NVDApiKey                       string
	NVDBaseURL                      string
	DebianBaseURL                   string
	DebianSearchBaseURL             string
	MistralAPIKey                   string
	MistralModel                    string
	MistralBaseURL                  string
	AllowPrivateNotificationTargets bool
	DisableScheduler                bool
	GitHubInterval                  time.Duration
	NVDInterval                     time.Duration
	DebianInterval                  time.Duration
	DigestInterval                  time.Duration
	NVDRequestDelay                 time.Duration
}

type Server struct {
	App       core.App
	Config    Config
	WebFS     fs.FS
	Box       *notify.SecretBox
	GitHub    *sources.GitHubClient
	NVD       *sources.NVDClient
	Debian    *sources.DebianClient
	Mistral   *analysis.MistralClient
	Scheduler *sources.Scheduler
	Limiter   *RateLimiter

	mu       sync.Mutex
	handler  http.Handler
	proxies  []net.IPNet
	proxyIPs []net.IP
}

func New(config Config, webFS fs.FS) (*Server, error) {
	if config.DataDir == "" {
		config.DataDir = "./pb_data"
	}
	pb := pocketbase.NewWithConfig(pocketbase.Config{DefaultDataDir: config.DataDir, HideStartBanner: true})
	return NewWithApp(pb.App, config, webFS)
}

func NewWithApp(app core.App, config Config, webFS fs.FS) (*Server, error) {
	if app == nil {
		return nil, errors.New("PocketBase app is required")
	}
	if webFS == nil {
		return nil, errors.New("embedded web filesystem is required")
	}
	setDefaults(&config)
	if err := validateExternalURL(config.ExternalURL); err != nil {
		return nil, err
	}
	if (config.TLSCert == "") != (config.TLSKey == "") {
		return nil, errors.New("TLS certificate and key must be provided together")
	}
	box, err := notify.NewSecretBox(config.EncryptionKey)
	if err != nil {
		return nil, err
	}
	server := &Server{
		App:     app,
		Config:  config,
		WebFS:   webFS,
		Box:     box,
		Limiter: NewRateLimiter(),
		GitHub:  &sources.GitHubClient{BaseURL: config.GitHubBaseURL, Token: config.GitHubToken},
		NVD:     &sources.NVDClient{BaseURL: config.NVDBaseURL, APIKey: config.NVDApiKey, PageDelay: config.NVDRequestDelay},
		Debian:  &sources.DebianClient{BaseURL: config.DebianBaseURL, SearchBaseURL: config.DebianSearchBaseURL},
		Mistral: &analysis.MistralClient{APIKey: config.MistralAPIKey, Model: config.MistralModel, BaseURL: config.MistralBaseURL},
	}
	if err := server.parseTrustedProxies(config.TrustedProxies); err != nil {
		return nil, err
	}
	server.Scheduler = sources.NewScheduler([]sources.Job{
		{Name: "github", Interval: config.GitHubInterval, Jitter: 2 * time.Minute, MaxAttempts: 2, Run: server.runGitHubSource},
		{Name: "nvd", Interval: config.NVDInterval, Jitter: 30 * time.Minute, MaxAttempts: 2, Run: server.runNVDSource},
		{Name: "debian", Interval: config.DebianInterval, Jitter: 30 * time.Minute, MaxAttempts: 2, Run: server.runDebianSource},
		{Name: "digest", Interval: config.DigestInterval, Jitter: 15 * time.Minute, MaxAttempts: 1, Run: server.runDigest},
	})
	return server, nil
}

func setDefaults(config *Config) {
	if config.ListenAddress == "" {
		config.ListenAddress = "127.0.0.1"
	}
	if config.Version == "" {
		config.Version = "dev"
	}
	if config.RepositoryURL == "" {
		config.RepositoryURL = "https://github.com/MrWazaby/update-radar"
	}
	if config.DebianSearchBaseURL == "" {
		config.DebianSearchBaseURL = "https://sources.debian.org/api/src/"
	}
	if config.Port == 0 {
		config.Port = 8090
	}
	if config.GitHubInterval <= 0 {
		config.GitHubInterval = 15 * time.Minute
	}
	if config.NVDInterval <= 0 {
		config.NVDInterval = 6 * time.Hour
	}
	if config.DebianInterval <= 0 {
		config.DebianInterval = 6 * time.Hour
	}
	if config.DigestInterval <= 0 {
		config.DigestInterval = 24 * time.Hour
	}
	if config.MistralModel == "" {
		config.MistralModel = "mistral-small-latest"
	}
	if config.NVDRequestDelay <= 0 {
		if config.NVDApiKey != "" {
			config.NVDRequestDelay = 600 * time.Millisecond
		} else {
			config.NVDRequestDelay = 6 * time.Second
		}
	}
}

func validateExternalURL(value string) error {
	if value == "" {
		return nil
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.User != nil || parsed.Host == "" || parsed.Scheme != "https" && parsed.Scheme != "http" {
		return errors.New("external URL must be a valid HTTP(S) origin without credentials")
	}
	if parsed.Path != "" && parsed.Path != "/" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return errors.New("external URL must contain only an origin")
	}
	return nil
}

func (s *Server) Address() string {
	return net.JoinHostPort(s.Config.ListenAddress, strconv.Itoa(s.Config.Port))
}

func (s *Server) Handler() (http.Handler, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.handler != nil {
		return s.handler, nil
	}
	if !s.App.IsBootstrapped() {
		if err := s.App.Bootstrap(); err != nil {
			return nil, err
		}
	}
	if err := s.App.RunAllMigrations(); err != nil {
		return nil, err
	}
	pbRouter, err := apis.NewRouter(s.App)
	if err != nil {
		return nil, err
	}
	s.registerRoutes(pbRouter)
	pbRouter.BindFunc(s.cookieAuth, s.rateLimit, s.sameOrigin, s.securityHeaders)
	pbRouter.GET("/{path...}", apis.Static(s.WebFS, true))
	handler, err := pbRouter.BuildMux()
	if err != nil {
		return nil, err
	}
	s.handler = handler
	if !s.Config.DisableScheduler {
		s.Scheduler.Start(context.Background())
	}
	return handler, nil
}

func (s *Server) Close() {
	s.Scheduler.Stop()
	if s.App.IsBootstrapped() {
		_ = s.App.ClearBootstrap()
	}
}

func (s *Server) HTTPServer() *http.Server {
	server := &http.Server{
		Addr:              s.Address(),
		ReadHeaderTimeout: 15 * time.Second,
		ReadTimeout:       2 * time.Minute,
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	if s.Config.TLSCert != "" {
		server.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12, NextProtos: []string{"h2", "http/1.1"}}
	}
	return server
}

func (s *Server) registerRoutes(r *router.Router[*core.RequestEvent]) {
	r.POST("/api/v1/auth/register", s.handleRegister)
	r.POST("/api/v1/auth/session", s.requireUser(s.handleSession))
	r.POST("/api/v1/auth/logout", s.requireUser(s.handleLogout))
	r.POST("/api/v1/auth/password", s.requireUser(s.handlePasswordChange))
	r.GET("/api/v1/meta", s.handleMeta)
	r.GET("/api/v1/scripts/update-radar-inventory.sh", s.handleScript)
	r.GET("/api/v1/integrations", s.requireUser(s.handleIntegrations))
	r.GET("/api/v1/preferences", s.requireUser(s.handleGetPreferences))
	r.PUT("/api/v1/preferences", s.requireUser(s.handleSetPreferences))
	r.GET("/api/v1/scheduler", s.requireUser(s.handleSchedulerStatus))
	r.POST("/api/v1/scheduler", s.requireSuperuser(s.handleSchedulerControl))
	r.POST("/api/v1/checks", s.requireUser(s.handleManualChecks))
	r.GET("/api/v1/queue", s.requireUser(s.handleQueue))
	r.GET("/api/v1/updates/{id}", s.requireUser(s.handleUpdateDetail))
	r.PATCH("/api/v1/updates/{id}/state", s.requireUser(s.handleUpdateState))
	r.POST("/api/v1/updates/bulk-state", s.requireUser(s.handleBulkUpdateState))
	r.POST("/api/v1/updates/{id}/analysis", s.requireUser(s.handleAnalyze))
	r.POST("/api/v1/updates/{id}/questions", s.requireUser(s.handleAskQuestion))
	r.GET("/api/v1/updates/{id}/questions", s.requireUser(s.handleListQuestions))
	r.GET("/api/v1/products", s.requireUser(s.handleProducts))
	r.GET("/api/v1/products/discover", s.requireUser(s.handleDiscoverProducts))
	r.GET("/api/v1/products/{id}/review", s.requireUser(s.handleProductReview))
	r.POST("/api/v1/products", s.requireUser(s.handleCreateProduct))
	r.PATCH("/api/v1/products/{id}", s.requireUser(s.handleUpdateProduct))
	r.DELETE("/api/v1/products/{id}", s.requireUser(s.handleDeleteProduct))
	r.PUT("/api/v1/products/{id}/subscription", s.requireUser(s.handleSubscribe))
	r.DELETE("/api/v1/products/{id}/subscription", s.requireUser(s.handleUnsubscribe))
	r.GET("/api/v1/hosts", s.requireUser(s.handleHosts))
	r.POST("/api/v1/imports/preview", s.requireUser(s.handleImportPreview))
	r.POST("/api/v1/imports/confirm", s.requireUser(s.handleImportConfirm))
	r.GET("/api/v1/notifications", s.requireUser(s.handleNotifications))
	r.POST("/api/v1/notifications/channels", s.requireUser(s.handleCreateChannel))
	r.PATCH("/api/v1/notifications/channels/{id}", s.requireUser(s.handleUpdateChannel))
	r.DELETE("/api/v1/notifications/channels/{id}", s.requireUser(s.handleDeleteChannel))
	r.POST("/api/v1/notifications/channels/{id}/test", s.requireUser(s.handleTestChannel))
}

func (s *Server) runGitHubSource(ctx context.Context) error {
	err := s.ingestGitHub(ctx, "")
	s.recordSchedulerResult("github", err)
	return err
}

func (s *Server) runNVDSource(ctx context.Context) error {
	err := s.ingestNVD(ctx, "")
	s.recordSchedulerResult("nvd", err)
	return err
}

func (s *Server) runDebianSource(ctx context.Context) error {
	err := s.ingestDebian(ctx, "")
	s.recordSchedulerResult("debian", err)
	return err
}

func (s *Server) recordSchedulerResult(source string, runErr error) {
	state := "healthy"
	message := ""
	if runErr != nil {
		state = "failed"
		message = notify.SafeError(runErr.Error())
	}
	if err := s.saveSourceState(s.App, source, "", state, message, nil); err != nil {
		s.App.Logger().Error("source state save failed", "source", source, "error", notify.SafeError(err.Error()))
	}
}

func (s *Server) internalError(e *core.RequestEvent, err error) error {
	s.App.Logger().Error("request failed", "path", e.Request.URL.Path, "error", notify.SafeError(err.Error()))
	return e.InternalServerError("The request could not be completed. No changes were applied.", nil)
}

func (s *Server) configuredOrigin() string {
	if s.Config.ExternalURL != "" {
		return strings.TrimRight(s.Config.ExternalURL, "/")
	}
	scheme := "http"
	if s.Config.TLSCert != "" {
		scheme = "https"
	}
	return fmt.Sprintf("%s://%s", scheme, s.Address())
}
