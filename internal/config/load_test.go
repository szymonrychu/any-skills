package config_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/migrations"
)

func writeYAML(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "any-skills.yaml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestEnvOverridesFileAndFlagsOverrideEnv(t *testing.T) {
	path := writeYAML(t, "log:\n  level: warn\n  format: json\ntenancy:\n  default_tenant: team\n")
	t.Setenv("ANY_SKILLS_LOG__LEVEL", "error")
	t.Setenv("ANY_SKILLS_LOG__FORMAT", "text")
	flags := map[string]string{"log-format": "json"}

	cfg, _, err := config.Load(config.Options{Path: path, Flags: flags})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Log.Level != "error" {
		t.Errorf("env should beat file: level = %q", cfg.Log.Level)
	}
	if cfg.Log.Format != "json" {
		t.Errorf("flag should beat env: format = %q", cfg.Log.Format)
	}
	if cfg.Tenancy.DefaultTenant != "team" {
		t.Errorf("file should beat defaults: default_tenant = %q", cfg.Tenancy.DefaultTenant)
	}
	if cfg.Server.Listen != "127.0.0.1:8080" {
		t.Errorf("default kept: listen = %q", cfg.Server.Listen)
	}
}

func TestVariablesExpandInYAMLStringsOnly(t *testing.T) {
	t.Setenv("SKILLS_TEST_TOKEN", "s3cret")
	t.Setenv("SKILLS_TEST_EMPTY", "")
	path := writeYAML(t, `
remote:
  token: "${SKILLS_TEST_TOKEN}"
  url: "${SKILLS_TEST_UNSET:-https://skills.example.com}"
ui:
  session_key: "${SKILLS_TEST_EMPTY:-fallback}"
`)
	cfg, _, err := config.Load(config.Options{Path: path})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Remote.Token != "s3cret" || cfg.Remote.URL != "https://skills.example.com" || cfg.UI.SessionKey != "fallback" {
		t.Errorf("expansion: %+v %+v", cfg.Remote, cfg.UI)
	}
}

func TestUnknownKeyIsRejectedByName(t *testing.T) {
	path := writeYAML(t, "log:\n  level: warn\nembedders:\n  e: {kind: openai}\nui:\n  sesion_key: x\n")
	_, _, err := config.Load(config.Options{Path: path})
	if err == nil {
		t.Fatal("want an unknown key error")
	}
	for _, want := range []string{"embedders", "ui.sesion_key", path} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q missing %q", err, want)
		}
	}
	if !errorsIs(err, config.ErrInvalid) {
		t.Errorf("unknown key must be ErrInvalid: %v", err)
	}
}

func TestUnknownEnvNameWarnsWithoutValue(t *testing.T) {
	t.Setenv("ANY_SKILLS_LOG_LEVEL", "topsecretvalue")
	t.Setenv("ANY_SKILLS_A_TYPO", "x")
	t.Setenv("ANY_SKILLS_UI_SESSION_KEY", "also-secret")
	t.Setenv("ANY_SKILLS_KEY_SRC", "src-secret")
	path := writeYAML(t, "remote:\n  token: ${ANY_SKILLS_KEY_SRC}\n")

	_, ignored, err := config.Load(config.Options{Path: path})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if want := []string{"ANY_SKILLS_A_TYPO", "ANY_SKILLS_LOG_LEVEL"}; !slices.Equal(ignored, want) {
		t.Errorf("ignored = %v, want %v", ignored, want)
	}
}

func TestDecodeErrorDoesNotEchoValue(t *testing.T) {
	for name, val := range map[string]string{"string for a list of tenants": "SECRET", "number for a list of tenants": "7.31x"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("ANY_SKILLS_TENANCY__TENANTS", val)
			_, _, err := config.Load(config.Options{Path: writeYAML(t, "log:\n  level: warn\n")})
			if err == nil {
				t.Fatal("want a decode error")
			}
			if strings.Contains(err.Error(), val) {
				t.Errorf("error echoes the raw value: %v", err)
			}
		})
	}
}

func TestMissingExplicitFileIsAnError(t *testing.T) {
	if _, _, err := config.Load(config.Options{Path: filepath.Join(t.TempDir(), "nope.yaml")}); err == nil {
		t.Fatal("want error for missing explicit config file")
	}
}

func TestDataDirMovesDefaultDatabase(t *testing.T) {
	dir := t.TempDir()
	cfg, _, err := config.Load(config.Options{Path: writeYAML(t, "data_dir: "+dir+"\n")})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if want := migrations.FileURI(filepath.Join(dir, "any-skills.db")); cfg.Database.URL != want {
		t.Errorf("database.url = %q, want %q", cfg.Database.URL, want)
	}
}
