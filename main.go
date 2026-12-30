package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	radar "github.com/MrWazaby/update-radar/internal/app"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

//go:embed all:web
var embeddedWeb embed.FS

var version = "dev"

type options struct {
	dataDir        string
	listenAddress  string
	port           int
	externalURL    string
	tlsCert        string
	tlsKey         string
	trustedProxies string
	email          string
	password       string
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(args []string) error {
	command := "serve"
	if len(args) > 0 && (args[0] == "serve" || args[0] == "superuser") {
		command = args[0]
		args = args[1:]
	}
	defaults := options{
		dataDir:        env("UPDATE_RADAR_DATA_DIR", "./pb_data"),
		listenAddress:  env("UPDATE_RADAR_LISTEN_ADDRESS", "127.0.0.1"),
		port:           envInt("UPDATE_RADAR_PORT", 8090),
		externalURL:    env("UPDATE_RADAR_EXTERNAL_URL", os.Getenv("UPDATE_RADAR_URL")),
		tlsCert:        os.Getenv("UPDATE_RADAR_TLS_CERT"),
		tlsKey:         os.Getenv("UPDATE_RADAR_TLS_KEY"),
		trustedProxies: os.Getenv("UPDATE_RADAR_TRUSTED_PROXIES"),
		email:          os.Getenv("UPDATE_RADAR_SUPERUSER_EMAIL"),
		password:       os.Getenv("UPDATE_RADAR_SUPERUSER_PASSWORD"),
	}
	flags := flag.NewFlagSet("update-radar", flag.ContinueOnError)
	flags.StringVar(&defaults.dataDir, "data-dir", defaults.dataDir, "PocketBase data directory")
	flags.StringVar(&defaults.listenAddress, "listen-address", defaults.listenAddress, "Listen address")
	flags.IntVar(&defaults.port, "port", defaults.port, "Listen port")
	flags.StringVar(&defaults.externalURL, "external-url", defaults.externalURL, "External HTTP(S) origin")
	flags.StringVar(&defaults.tlsCert, "tls-cert", defaults.tlsCert, "TLS certificate file")
	flags.StringVar(&defaults.tlsKey, "tls-key", defaults.tlsKey, "TLS key file")
	flags.StringVar(&defaults.trustedProxies, "trusted-proxies", defaults.trustedProxies, "Comma-separated trusted proxy IPs or CIDRs")
	flags.StringVar(&defaults.email, "email", defaults.email, "Superuser email")
	flags.StringVar(&defaults.password, "password", defaults.password, "Superuser password")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if command == "superuser" {
		return runSuperuser(defaults)
	}
	return runServer(defaults)
}

func runServer(options options) error {
	web, err := fs.Sub(embeddedWeb, "web")
	if err != nil {
		return err
	}
	config := radar.Config{
		DataDir: options.dataDir, ListenAddress: options.listenAddress, Port: options.port,
		ExternalURL: options.externalURL, TLSCert: options.tlsCert, TLSKey: options.tlsKey,
		Version:        version,
		TrustedProxies: splitList(options.trustedProxies), EncryptionKey: os.Getenv("APP_ENCRYPTION_KEY"),
		GitHubToken: os.Getenv("GITHUB_TOKEN"), GitHubBaseURL: os.Getenv("GITHUB_API_URL"),
		NVDApiKey: os.Getenv("NVD_API_KEY"), NVDBaseURL: os.Getenv("NVD_API_URL"), DebianBaseURL: os.Getenv("DEBIAN_TRACKER_URL"), DebianSearchBaseURL: os.Getenv("DEBIAN_SOURCES_URL"),
		MistralAPIKey: os.Getenv("MISTRAL_API_KEY"), MistralModel: os.Getenv("MISTRAL_MODEL"), MistralBaseURL: os.Getenv("MISTRAL_BASE_URL"), MistralConversationsURL: os.Getenv("MISTRAL_CONVERSATIONS_URL"),
		OpenAIAPIKey: os.Getenv("OPENAI_API_KEY"), OpenAIBaseURL: os.Getenv("OPENAI_BASE_URL"),
		AllowPrivateNotificationTargets: envBool("ALLOW_PRIVATE_NOTIFICATION_TARGETS", false),
		DisableScheduler:                envBool("UPDATE_RADAR_DISABLE_SCHEDULER", false),
		GitHubInterval:                  envDuration("UPDATE_RADAR_GITHUB_INTERVAL", 15*time.Minute),
		NVDInterval:                     envDuration("UPDATE_RADAR_NVD_INTERVAL", 6*time.Hour),
		DebianInterval:                  envDuration("UPDATE_RADAR_DEBIAN_INTERVAL", 6*time.Hour),
		DigestInterval:                  envDuration("UPDATE_RADAR_DIGEST_INTERVAL", 24*time.Hour),
		NVDRequestDelay:                 envDuration("UPDATE_RADAR_NVD_REQUEST_DELAY", 0),
	}
	server, err := radar.New(config, web)
	if err != nil {
		return err
	}
	defer server.Close()
	handler, err := server.Handler()
	if err != nil {
		return err
	}
	httpServer := server.HTTPServer()
	httpServer.Handler = handler
	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(shutdown)
	go func() {
		<-shutdown
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(ctx)
	}()
	log.Printf("Update Radar %s listening on %s", version, httpServer.Addr)
	if options.tlsCert != "" {
		err = httpServer.ListenAndServeTLS(options.tlsCert, options.tlsKey)
	} else {
		err = httpServer.ListenAndServe()
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func runSuperuser(options options) error {
	if options.email == "" || len(options.password) < 12 {
		return errors.New("superuser requires --email and a password of at least 12 characters")
	}
	web, err := fs.Sub(embeddedWeb, "web")
	if err != nil {
		return err
	}
	server, err := radar.New(radar.Config{DataDir: options.dataDir, EncryptionKey: os.Getenv("APP_ENCRYPTION_KEY"), DisableScheduler: true}, web)
	if err != nil {
		return err
	}
	defer server.Close()
	if err := server.App.Bootstrap(); err != nil {
		return err
	}
	if err := server.App.RunAllMigrations(); err != nil {
		return err
	}
	collection, err := server.App.FindCollectionByNameOrId(core.CollectionNameSuperusers)
	if err != nil {
		return err
	}
	record, err := server.App.FindFirstRecordByFilter(collection, "email = {:email}", dbx.Params{"email": strings.ToLower(options.email)})
	if err != nil {
		record = core.NewRecord(collection)
		record.SetEmail(strings.ToLower(options.email))
	}
	record.SetPassword(options.password)
	if err := server.App.Save(record); err != nil {
		return err
	}
	fmt.Println("Superuser saved")
	return nil
}

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func envInt(name string, fallback int) int {
	value, err := strconv.Atoi(os.Getenv(name))
	if err != nil {
		return fallback
	}
	return value
}

func envBool(name string, fallback bool) bool {
	value, err := strconv.ParseBool(os.Getenv(name))
	if err != nil {
		return fallback
	}
	return value
}

func envDuration(name string, fallback time.Duration) time.Duration {
	value, err := time.ParseDuration(os.Getenv(name))
	if err != nil {
		return fallback
	}
	return value
}

func splitList(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}
