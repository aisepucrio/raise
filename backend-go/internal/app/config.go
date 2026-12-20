// Package app is the composition root: it reads configuration, builds every
// dependency and wires packages together. It contains no domain logic.
package app

import (
	"errors"
	"log/slog"
	"os"

	"github.com/caarlos0/env/v11"
)

type Config struct {
	DatabaseURL    string `env:"DATABASE_URL,required"`
	EncryptionKeys string `env:"ENCRYPTION_KEYS,required" envDescription:"credential encryption keys, e.g. 1:<base64>; generate with raisectl keygen"`
	LogLevel       string `env:"LOG_LEVEL" envDefault:"info"`

	// API
	HTTPAddr      string `env:"HTTP_ADDR" envDefault:":8000"`
	SecureCookies bool   `env:"SECURE_COOKIES" envDefault:"false"`
	// Reverse proxies whose X-Forwarded-For is believed: addresses or CIDRs.
	TrustedProxies []string `env:"TRUSTED_PROXIES" envSeparator:","`

	// Git
	GitMirrorDir       string `env:"GIT_MIRROR_DIR" envDefault:"./data/mirrors"`
	GitBinary          string `env:"GIT_BINARY" envDefault:"git"`
	GitCommitBatchSize int    `env:"GIT_COMMIT_BATCH_SIZE" envDefault:"500"`
	GitConcurrency     int    `env:"GIT_CONCURRENCY"`

	// Forges
	GitHubAPIURL      string   `env:"GITHUB_API_URL" envDefault:"https://api.github.com"`
	GitHubGraphQLURL  string   `env:"GITHUB_GRAPHQL_URL"` // derived from GITHUB_API_URL when empty
	GitHubHosts       []string `env:"GITHUB_HOSTS" envDefault:"github.com" envSeparator:","`
	GitHubConcurrency int      `env:"GITHUB_CONCURRENCY" envDefault:"20"`
	GitLabHosts       []string `env:"GITLAB_HOSTS" envDefault:"gitlab.com" envSeparator:","`

	// Sources
	JiraHosts       []string `env:"JIRA_HOSTS" envDefault:"*.atlassian.net" envSeparator:","`
	JiraConcurrency int      `env:"JIRA_CONCURRENCY" envDefault:"10"`
	// Stack Exchange drops all requests from an IP sending more than 30 a second.
	StackOverflowAPIURL      string `env:"STACKOVERFLOW_API_URL" envDefault:"https://api.stackexchange.com/2.3"`
	StackOverflowConcurrency int    `env:"STACKOVERFLOW_CONCURRENCY" envDefault:"5"`

	// First admin, created by the API while the database has no users.
	AdminUsername string `env:"ADMIN_USERNAME"`
	AdminPassword string `env:"ADMIN_PASSWORD"`
}

func LoadConfig() (Config, error) {
	cfg, err := env.ParseAs[Config]()
	if err != nil {
		return cfg, err
	}
	return cfg, cfg.validate()
}

func (c Config) validate() error {
	if (c.AdminUsername == "") != (c.AdminPassword == "") {
		return errors.New("set both ADMIN_USERNAME and ADMIN_PASSWORD, or neither")
	}
	return nil
}

func NewLogger(level string) *slog.Logger {
	var l slog.Level
	if err := l.UnmarshalText([]byte(level)); err != nil {
		l = slog.LevelInfo
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: l}))
	slog.SetDefault(logger)
	return logger
}
