package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSaveLoadPermissionsAndPrecedence(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "druido", "config.yaml")

	timeout := 45.0
	if err := Save(cfgPath, FileConfig{
		APIKey:         "drd_file_secret_1234",
		BaseURL:        "https://file.example.com/",
		RequestTimeout: &timeout,
	}); err != nil {
		t.Fatalf("Save: %v", err)
	}

	if runtime.GOOS != "windows" {
		st, err := os.Stat(cfgPath)
		if err != nil {
			t.Fatalf("Stat config: %v", err)
		}
		if got := st.Mode().Perm(); got != 0o600 {
			t.Fatalf("config file mode = %o, want 0600", got)
		}
	}

	// File values take effect when env and flags are unset.
	t.Setenv(EnvAPIKey, "")
	t.Setenv(EnvBaseURL, "")
	res, err := Resolve(Overrides{ConfigPath: cfgPath})
	if err != nil {
		t.Fatalf("Resolve(file): %v", err)
	}
	if res.APIKey != "drd_file_secret_1234" || res.APIKeySource != "config" {
		t.Fatalf("got apiKey=%q (%s)", res.APIKey, res.APIKeySource)
	}
	if res.BaseURL != "https://file.example.com" || res.BaseURLSource != "config" {
		t.Fatalf("got baseURL=%q (%s)", res.BaseURL, res.BaseURLSource)
	}
	if res.RequestTimeout != 45.0 || res.RequestTimeoutSource != "config" {
		t.Fatalf("got timeout=%v (%s)", res.RequestTimeout, res.RequestTimeoutSource)
	}

	// Env overrides config file.
	t.Setenv(EnvAPIKey, "drd_env_key")
	t.Setenv(EnvBaseURL, "https://env.example.com///")
	res, err = Resolve(Overrides{ConfigPath: cfgPath})
	if err != nil {
		t.Fatalf("Resolve(env): %v", err)
	}
	if res.APIKey != "drd_env_key" || res.APIKeySource != "env" {
		t.Fatalf("got apiKey=%q (%s)", res.APIKey, res.APIKeySource)
	}
	if res.BaseURL != "https://env.example.com" || res.BaseURLSource != "env" {
		t.Fatalf("got baseURL=%q (%s)", res.BaseURL, res.BaseURLSource)
	}

	// Flags override env.
	res, err = Resolve(Overrides{
		ConfigPath:        cfgPath,
		APIKey:            "drd_flag_key",
		BaseURL:           "http://localhost:9090/",
		RequestTimeout:    15,
		HasRequestTimeout: true,
	})
	if err != nil {
		t.Fatalf("Resolve(flags): %v", err)
	}
	if res.APIKey != "drd_flag_key" || res.APIKeySource != "flag" {
		t.Fatalf("got apiKey=%q (%s)", res.APIKey, res.APIKeySource)
	}
	if res.BaseURL != "http://localhost:9090" || res.BaseURLSource != "flag" {
		t.Fatalf("got baseURL=%q (%s)", res.BaseURL, res.BaseURLSource)
	}
	if res.RequestTimeout != 15 || res.RequestTimeoutSource != "flag" {
		t.Fatalf("got timeout=%v (%s)", res.RequestTimeout, res.RequestTimeoutSource)
	}
}

func TestMaskAPIKey(t *testing.T) {
	if got := MaskAPIKey(""); got != "(not set)" {
		t.Fatalf("MaskAPIKey('') = %q", got)
	}
	if got := MaskAPIKey("short"); got != "****" {
		t.Fatalf("MaskAPIKey('short') = %q", got)
	}
	if got := MaskAPIKey("drd_1234567890abcd"); got != "drd_****abcd" {
		t.Fatalf("MaskAPIKey = %q", got)
	}
}
