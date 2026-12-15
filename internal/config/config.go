package config

import (
	"flag"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Config struct {
	Host string `json:"host" yaml:"host"`
	Port int    `json:"port" yaml:"port"`
	// AdminPassword is an optional startup override: when set, it is hashed
	// and persisted on EVERY boot (revoking existing sessions). When empty,
	// the stored credential in <data>/admin.json wins, and a fresh install
	// generates and prints an initial password instead. No credential ships
	// with the binary, so a deployment can never come up protected by a
	// secret that is public in the repository.
	AdminPassword string `json:"admin_password" yaml:"admin_password"`
	DataDir       string `json:"data_dir" yaml:"data_dir"`
	DashboardDir  string `json:"dashboard_dir" yaml:"dashboard_dir"`
	// TrustProxy makes the auth limiter key off X-Forwarded-For. Only enable it
	// when a proxy you control rewrites that header, otherwise any client can
	// pick its own throttle bucket by sending a header.
	TrustProxy bool `json:"trust_proxy" yaml:"trust_proxy"`
	// TemplatesDir holds singbox.json / clash.yaml (or .yml) full-config
	// templates; empty disables full-config delivery entirely.
	TemplatesDir string `json:"templates_dir" yaml:"templates_dir"`
	ShowVersion  bool   `json:"-" yaml:"-"`
}

func DefaultConfig() *Config {
	return &Config{
		Host:          "0.0.0.0",
		Port:          3000,
		AdminPassword: "",
		DataDir:       "./data",
	}
}

// Parse reads CLI flags over environment variables and defaults.
func Parse(args []string) (*Config, error) {
	cfg := DefaultConfig()
	LoadFromEnv(cfg)

	fs := flag.NewFlagSet("cyrene-subrefine", flag.ContinueOnError)
	registerFlags(fs, cfg)
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if cfg.ShowVersion {
		return cfg, nil
	}
	cfg.DataDir = expandHomeDir(strings.TrimSpace(cfg.DataDir))
	if cfg.DataDir == "" {
		cfg.DataDir = DefaultConfig().DataDir
	}
	return cfg, nil
}

func registerFlags(fs *flag.FlagSet, cfg *Config) {
	fs.Usage = func() {
		out := fs.Output()
		fmt.Fprintf(out, "Cyrene SubRefine - Lightweight proxy subscription aggregator and delivery service\n\n")
		fmt.Fprintf(out, "Usage:\n  %s [flags]\n\n", filepath.Base(os.Args[0]))
		fmt.Fprintf(out, "Server Flags:\n")
		fmt.Fprintf(out, "  -host string\n    \tHost/IP to bind (default %q, env: CYRENE_HOST)\n", cfg.Host)
		fmt.Fprintf(out, "  -port int\n    \tPort to bind (default %d, env: CYRENE_PORT)\n", cfg.Port)
		fmt.Fprintf(out, "  -data-dir string\n    \tData directory for database and secrets (default %q, env: CYRENE_DATA_DIR)\n\n", cfg.DataDir)
		fmt.Fprintf(out, "Security Flags:\n")
		fmt.Fprintf(out, "  -admin-password string\n    \tAdmin password override applied on every boot (env: CYRENE_ADMIN_PASSWORD)\n")
		fmt.Fprintf(out, "  -trust-proxy\n    \tTrust reverse-proxy X-Forwarded-For and HTTPS headers (env: CYRENE_TRUST_PROXY)\n\n")
		fmt.Fprintf(out, "Runtime Flags:\n")
		fmt.Fprintf(out, "  -templates string\n    \tFull-config templates directory (env: CYRENE_TEMPLATES)\n")
		fmt.Fprintf(out, "  -dashboard string\n    \tLocal panel directory for dev mode (empty=use embedded, env: CYRENE_DASHBOARD)\n\n")
		fmt.Fprintf(out, "General Flags:\n")
		fmt.Fprintf(out, "  -v, -version\n    \tPrint version and exit\n")
		fmt.Fprintf(out, "  -h, -help\n    \tShow this help message\n")
	}

	fs.StringVar(&cfg.Host, "host", cfg.Host, "Host/IP to bind (env: CYRENE_HOST)")
	fs.IntVar(&cfg.Port, "port", cfg.Port, "Port to bind (env: CYRENE_PORT)")
	fs.StringVar(&cfg.DataDir, "data-dir", cfg.DataDir, "Data directory for database and secrets (env: CYRENE_DATA_DIR)")
	fs.StringVar(&cfg.AdminPassword, "admin-password", cfg.AdminPassword, "Admin password override (env: CYRENE_ADMIN_PASSWORD)")
	fs.BoolVar(&cfg.TrustProxy, "trust-proxy", cfg.TrustProxy, "Trust reverse-proxy X-Forwarded-For and HTTPS headers (env: CYRENE_TRUST_PROXY)")
	fs.StringVar(&cfg.TemplatesDir, "templates", cfg.TemplatesDir, "Full-config templates directory (env: CYRENE_TEMPLATES)")
	fs.StringVar(&cfg.DashboardDir, "dashboard", cfg.DashboardDir, "Local panel directory for dev mode (env: CYRENE_DASHBOARD)")
	fs.BoolVar(&cfg.ShowVersion, "v", false, "Print version and exit")
	fs.BoolVar(&cfg.ShowVersion, "version", false, "Print version and exit")
}

func expandHomeDir(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

// Validate reports configuration that would start an unsafe server. A missing
// admin password is NOT unsafe: startup initializes one (generated on first
// run), so unlike the old static token there is nothing to refuse here.
func (c *Config) Validate() error {
	if c.TemplatesDir != "" {
		if st, err := os.Stat(c.TemplatesDir); err != nil || !st.IsDir() {
			return fmt.Errorf("CYRENE_TEMPLATES=%q is not a readable directory", c.TemplatesDir)
		}
	}
	return nil
}

// LoadFromEnv loads configuration overrides from environment variables.
func LoadFromEnv(cfg *Config) {
	if cfg == nil {
		return
	}
	if host := os.Getenv("CYRENE_HOST"); host != "" {
		cfg.Host = host
	}
	if portStr := os.Getenv("CYRENE_PORT"); portStr != "" {
		if p, err := strconv.Atoi(portStr); err == nil && p > 0 && p <= 65535 {
			cfg.Port = p
		}
	}
	if pw := os.Getenv("CYRENE_ADMIN_PASSWORD"); pw != "" {
		cfg.AdminPassword = pw
	}
	if dataDir := os.Getenv("CYRENE_DATA_DIR"); dataDir != "" {
		cfg.DataDir = dataDir
	}
	if dir := os.Getenv("CYRENE_DASHBOARD"); dir != "" {
		cfg.DashboardDir = dir
	}
	if v := os.Getenv("CYRENE_TRUST_PROXY"); v != "" {
		if trust, err := strconv.ParseBool(v); err == nil {
			cfg.TrustProxy = trust
		}
	}
	if dir := os.Getenv("CYRENE_TEMPLATES"); dir != "" {
		cfg.TemplatesDir = dir
	}
}

func (c *Config) Addr() string {
	return net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
}
