// Package app is the composition root: it reads configuration, builds every
// dependency and wires packages together. It contains no domain logic.
package app

import (
	"errors"
	"log/slog"
	"os"
	"runtime"
	"slices"

	"github.com/caarlos0/env/v11"
)

type Config struct {
	DatabaseURL    string `env:"DATABASE_URL,required"`
	DBMaxConns     int32  `env:"DB_MAX_CONNS"`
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
	GitLabConcurrency int      `env:"GITLAB_CONCURRENCY" envDefault:"10"`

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
	if c.DBMaxConns < 0 {
		return errors.New("DB_MAX_CONNS must not be negative")
	}
	return nil
}

// APIDBMaxConns returns the connection pool size for the API process.
func (c Config) APIDBMaxConns() int32 {
	if c.DBMaxConns > 0 {
		return c.DBMaxConns
	}
	return max(int32(16), int32(4*runtime.NumCPU()))
}

// WorkerDBMaxConns returns the connection pool size for the worker process,
// sized for the configured queues plus headroom for River's internal
// connections.
func (c Config) WorkerDBMaxConns(activeQueues []string) int32 {
	if c.DBMaxConns > 0 {
		return c.DBMaxConns
	}
	gitWorkers := c.GitConcurrency
	if gitWorkers <= 0 {
		gitWorkers = runtime.NumCPU()
	}
	ghWorkers := c.GitHubConcurrency
	if ghWorkers <= 0 {
		ghWorkers = 20
	}
	glWorkers := c.GitLabConcurrency
	if glWorkers <= 0 {
		glWorkers = 10
	}
	jiraWorkers := c.JiraConcurrency
	if jiraWorkers <= 0 {
		jiraWorkers = 10
	}
	soWorkers := c.StackOverflowConcurrency
	if soWorkers <= 0 {
		soWorkers = 5
	}
	queueWorkers := map[string]int{
		"default":       5,
		"git":           gitWorkers,
		"github":        ghWorkers,
		"gitlab":        glWorkers,
		"jira":          jiraWorkers,
		"stackoverflow": soWorkers,
	}
	total := 0
	for name, n := range queueWorkers {
		if len(activeQueues) == 0 || slices.Contains(activeQueues, name) {
			total += n
		}
	}
	return max(int32(32), int32(total+16))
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
