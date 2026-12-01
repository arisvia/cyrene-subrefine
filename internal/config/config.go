package config

import (
	"fmt"
	"net"
	"os"
	"strconv"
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
	// TemplatesDir holds singbox.<mode>.json / clash.<mode>.yaml full-config
	// templates; empty disables full-config delivery entirely.
	TemplatesDir string `json:"templates_dir" yaml:"templates_dir"`
}

func DefaultConfig() *Config {
	return &Config{
		Host:          "0.0.0.0",
		Port:          3000,
		AdminPassword: "",
		DataDir:       "./data",
	}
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
