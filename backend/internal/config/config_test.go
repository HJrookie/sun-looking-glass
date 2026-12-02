package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDisableSpeedtest(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	raw := `server:
  listen: "0.0.0.0:30059"
security:
  enable_speedtest: false
  enable_static_files: false
`
	if err := os.WriteFile(cfgPath, []byte(raw), 0o600); err != nil {
		t.Fatalf("write temp config: %v", err)
	}

	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.Security.EnableSpeedtest {
		t.Fatalf("expected EnableSpeedtest=false, got true")
	}
	if cfg.Security.EnableStaticFiles {
		t.Fatalf("expected EnableStaticFiles=false, got true")
	}
	if cfg.Server.Listen != "0.0.0.0:30059" {
		t.Fatalf("expected listen 0.0.0.0:30059, got %s", cfg.Server.Listen)
	}
}
