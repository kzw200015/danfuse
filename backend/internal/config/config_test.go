package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/gokit/configx"
	"github.com/kzw200015/gokit/configx/configtest"
)

const testDSN = "postgres://localhost/danfuse"

// TestExampleMatchesDefaults configs/config.example.yaml 只列出启动配置项（server、log、database），
// 取值与代码里的启动配置默认值一致。
func TestExampleMatchesDefaults(t *testing.T) {
	configtest.AssertExampleSync(t, "../../configs/config.example.yaml", Defaults(),
		configx.Options{EnvPrefix: EnvPrefix},
		map[string]string{"DATABASE_DSN": testDSN},
		func(want *Config) { want.Database.DSN = testDSN },
	)
}

func TestLoadFromEnvAndExtraKnownKeys(t *testing.T) {
	t.Setenv(EnvPrefix+"_DATABASE_DSN", " "+testDSN+"\n")
	t.Setenv(EnvPrefix+"_SERVER_WRITE_TIMEOUT", "30s")
	t.Setenv(EnvPrefix+"_LOG_BUFFER_SIZE", "2500")
	t.Setenv(EnvPrefix+"_DATABASE_MAX_CONNS", "0")

	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("legacy:\n  good: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(path, "legacy.good")
	if err != nil {
		t.Fatal(err)
	}
	want := Defaults()
	want.Database.DSN = testDSN
	want.Server.WriteTimeout = 30 * time.Second
	want.Log.BufferSize = 2500
	want.Database.MaxConns = 0
	if diff := cmp.Diff(want, *cfg); diff != "" {
		t.Errorf("Load (-want +got):\n%s", diff)
	}

	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "legacy") {
		t.Errorf("Load without extraKnownKeys err = %v, want containing %q", err, "legacy")
	}
}

func TestLoadDatabaseIgnoresUnrelatedInvalidConfig(t *testing.T) {
	t.Setenv(EnvPrefix+"_DATABASE_DSN", " "+testDSN+" ")
	t.Setenv(EnvPrefix+"_SERVER_ADDR", " ")

	got, err := LoadDatabase("")
	if err != nil {
		t.Fatal(err)
	}
	if got.DSN != testDSN {
		t.Errorf("DSN = %q, want %q", got.DSN, testDSN)
	}
}
