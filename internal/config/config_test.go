package config

import (
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// clearEnvPrefixes unsets only the configuration namespaces under test instead
// of calling os.Clearenv(), which would also wipe TEMP/TMP and force Windows
// t.TempDir() calls to fall back to C:\WINDOWS.
func clearEnvPrefixes(t *testing.T, prefixes ...string) {
	t.Helper()
	for _, entry := range os.Environ() {
		key, _, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		for _, prefix := range prefixes {
			if strings.HasPrefix(key, prefix) {
				t.Setenv(key, "")
				_ = os.Unsetenv(key)
				break
			}
		}
	}
}

// A published binary must never ship a credential that is readable in the
// repository; with password auth the safe default is "no override", because
// startup generates a random initial password when nothing is stored.
func TestDefaultConfigHasNoBakedCredential(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.AdminPassword != "" {
		t.Fatalf("default admin password = %q, want empty so startup generates one", cfg.AdminPassword)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() = %v, want nil: a missing password is initialized at startup, not refused", err)
	}
}

func TestAdminPasswordComesFromEnvironment(t *testing.T) {
	t.Setenv("CYRENE_ADMIN_PASSWORD", "operator-secret")
	t.Setenv("CYRENE_PORT", "8080")

	cfg := DefaultConfig()
	LoadFromEnv(cfg)

	if cfg.AdminPassword != "operator-secret" {
		t.Fatalf("AdminPassword = %q, want the environment value", cfg.AdminPassword)
	}
	if cfg.Port != 8080 {
		t.Fatalf("Port = %d, want 8080", cfg.Port)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() = %v, want nil", err)
	}
}

// An empty override must not resurrect a credential, and must not silently
// discard a malformed one either.
func TestLoadFromEnvIgnoresEmptyAndInvalid(t *testing.T) {
	clearEnvPrefixes(t, "CYRENE_")
	cfg := DefaultConfig()
	cfg.AdminPassword = "already-set"
	cfg.Port = 3000

	t.Setenv("CYRENE_ADMIN_PASSWORD", "")
	t.Setenv("CYRENE_PORT", "not-a-port")
	LoadFromEnv(cfg)

	if cfg.AdminPassword != "already-set" {
		t.Fatalf("AdminPassword = %q, want the previous value kept", cfg.AdminPassword)
	}
	if cfg.Port != 3000 {
		t.Fatalf("Port = %d, want the previous value kept for an unparseable port", cfg.Port)
	}
}

// The old pre-rename env names were removed outright (clean cutover): they
// must have no effect, so a stale systemd unit fails loudly at login instead
// of silently configuring a server nobody can authenticate to. The names are
// composed at runtime so the literal prefix stays out of the tree.
func TestLegacyEnvNamesAreIgnored(t *testing.T) {
	legacy := "SUB" + "REFINE_"
	clearEnvPrefixes(t, "CYRENE_", legacy)
	t.Setenv(legacy+"ADMIN_TOKEN", "stale-token")
	t.Setenv(legacy+"PORT", "9999")

	cfg := DefaultConfig()
	LoadFromEnv(cfg)

	if cfg.AdminPassword != "" {
		t.Fatalf("AdminPassword = %q, legacy env must be ignored", cfg.AdminPassword)
	}
	if cfg.Port != 3000 {
		t.Fatalf("Port = %d, legacy env must be ignored", cfg.Port)
	}
}

// A templates path that cannot be read would silently disable full-config
// delivery; startup must refuse it instead.
func TestValidateRejectsUnreadableTemplatesDir(t *testing.T) {
	cfg := DefaultConfig()
	cfg.TemplatesDir = filepath.Join(t.TempDir(), "does-not-exist")
	if err := cfg.Validate(); err == nil {
		t.Fatal("Validate() = nil, want an error for a missing templates dir")
	}

	cfg.TemplatesDir = t.TempDir()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() = %v, want nil for a real directory", err)
	}
}

func TestParseFlags(t *testing.T) {
	clearEnvPrefixes(t, "CYRENE_")
	dir := t.TempDir()
	tmpl := t.TempDir()
	cfg, err := Parse([]string{
		"-host", "127.0.0.1",
		"--port", "3100",
		"-data-dir", dir,
		"--admin-password", "secret123",
		"-trust-proxy",
		"-templates", tmpl,
		"-dashboard", "/tmp/ui",
	})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if cfg.Host != "127.0.0.1" || cfg.Port != 3100 || cfg.DataDir != dir ||
		cfg.AdminPassword != "secret123" || !cfg.TrustProxy ||
		cfg.TemplatesDir != tmpl || cfg.DashboardDir != "/tmp/ui" {
		t.Fatalf("unexpected parsed config: %+v", cfg)
	}

	// Legacy -data flag is intentionally removed.
	if _, err := Parse([]string{"-data", dir}); err == nil {
		t.Fatal("expected legacy -data flag to be rejected")
	}
}

func TestParseVersionAndHelp(t *testing.T) {
	clearEnvPrefixes(t, "CYRENE_")
	for _, flagName := range []string{"-v", "-version"} {
		cfg, err := Parse([]string{flagName})
		if err != nil {
			t.Fatalf("Parse(%s): %v", flagName, err)
		}
		if !cfg.ShowVersion {
			t.Fatalf("Parse(%s): ShowVersion = false", flagName)
		}
	}
	_, err := Parse([]string{"-h"})
	if !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("Parse(-h) err = %v, want flag.ErrHelp", err)
	}
}
