package config

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/spf13/viper"
)

const dsn = "postgres://localhost/danfuse"

// setEnv 设置一组环境变量（键不带 DANFUSE_ 前缀），测试结束后自动还原。
func setEnv(t *testing.T, env map[string]string) {
	t.Helper()
	for k, v := range env {
		t.Setenv(EnvPrefix+"_"+k, v)
	}
}

func TestLoadFromEnv(t *testing.T) {
	setEnv(t, map[string]string{
		"DATABASE_DSN":             " " + dsn + "\n",
		"SERVER_WRITE_TIMEOUT":     "30s",
		"LOG_BUFFER_SIZE":          "2500",
		"DATABASE_MAX_CONNS":       "0", // 用 pgx 的默认值
		"DATABASE_CONNECT_TIMEOUT": "1m",
	})

	cfg, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	want := Defaults()
	want.Database.DSN = dsn
	want.Server.WriteTimeout = 30 * time.Second
	want.Log.BufferSize = 2500
	want.Database.MaxConns = 0
	want.Database.ConnectTimeout = time.Minute
	if diff := cmp.Diff(want, *cfg); diff != "" {
		t.Errorf("Load (-want +got):\n%s", diff)
	}
}

func TestLoadRejectsInvalidStartupConfig(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		wantErr string
	}{
		{"缺 addr", map[string]string{"SERVER_ADDR": " "}, "server.addr"},
		{"graceful_timeout 为 0", map[string]string{"SERVER_GRACEFUL_TIMEOUT": "0"}, "server.graceful_timeout"},
		{"read_timeout 为负", map[string]string{"SERVER_READ_TIMEOUT": "-1s"}, "server.read_timeout"},
		{"read_header_timeout 为负", map[string]string{"SERVER_READ_HEADER_TIMEOUT": "-1s"}, "server.read_header_timeout"},
		{"write_timeout 为负", map[string]string{"SERVER_WRITE_TIMEOUT": "-1s"}, "server.write_timeout"},
		{"idle_timeout 为负", map[string]string{"SERVER_IDLE_TIMEOUT": "-1s"}, "server.idle_timeout"},
		{"max_body_bytes 为负", map[string]string{"SERVER_MAX_BODY_BYTES": "-1"}, "server.max_body_bytes"},
		{"log.level 非法", map[string]string{"LOG_LEVEL": "warning"}, "log.level"},
		{"log.format 非法", map[string]string{"LOG_FORMAT": "jsn"}, "log.format"},
		{"log.buffer_size 为 0", map[string]string{"LOG_BUFFER_SIZE": "0"}, "log.buffer_size"},
		{"log.buffer_size 为负", map[string]string{"LOG_BUFFER_SIZE": "-10"}, "log.buffer_size"},
		{"缺 dsn", map[string]string{"DATABASE_DSN": " "}, "database.dsn"},
		{"max_conns 为负", map[string]string{"DATABASE_MAX_CONNS": "-1"}, "database.max_conns"},
		{"min_conns 为负", map[string]string{"DATABASE_MIN_CONNS": "-1"}, "database.min_conns"},
		{"min_conns 大于 max_conns", map[string]string{"DATABASE_MAX_CONNS": "2", "DATABASE_MIN_CONNS": "3"}, "min_conns"},
		{"max_conn_lifetime 为负", map[string]string{"DATABASE_MAX_CONN_LIFETIME": "-1s"}, "database.max_conn_lifetime"},
		{"max_conn_idle_time 为负", map[string]string{"DATABASE_MAX_CONN_IDLE_TIME": "-1s"}, "database.max_conn_idle_time"},
		{"connect_timeout 为 0", map[string]string{"DATABASE_CONNECT_TIMEOUT": "0"}, "database.connect_timeout"},
		{"migrate_timeout 为 0", map[string]string{"DATABASE_MIGRATE_TIMEOUT": "0"}, "database.migrate_timeout"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := map[string]string{"DATABASE_DSN": dsn}
			maps.Copy(env, tt.env)
			setEnv(t, env)

			_, err := Load("")
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("err = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}

// TestLoadRejectsUnknownKey 配置文件里拼错键名时立刻报错，不静默忽略；通过 extraKnownKeys 放行的键允许通过。
func TestLoadRejectsUnknownKey(t *testing.T) {
	tests := []struct {
		name    string
		yaml    string
		extra   []string
		wantErr string
	}{
		{"启动配置未知键", "server:\n  unknown_option: 5s\ndatabase:\n  dsn: " + dsn + "\n", nil, "unknown_option"},
		{"顶层未知空值", "unknown_section:\ndatabase:\n  dsn: " + dsn + "\n", nil, "unknown_section"},
		{"顶层未知空映射", "unknown_section: {}\ndatabase:\n  dsn: " + dsn + "\n", nil, "unknown_section"},
		{"子键未知空值", "server:\n  unknown_null:\ndatabase:\n  dsn: " + dsn + "\n", nil, "unknown_null"},
		{"未放行的额外键", "legacy:\n  key: 1\ndatabase:\n  dsn: " + dsn + "\n", nil, "legacy"},
		{"放行列表外的子键", "legacy:\n  bad: 1\ndatabase:\n  dsn: " + dsn + "\n", []string{"legacy.good"}, "legacy.bad"},
		{"放行列表内的键允许", "legacy:\n  good: 1\ndatabase:\n  dsn: " + dsn + "\n", []string{"legacy.good"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.yaml")
			if err := os.WriteFile(path, []byte(tt.yaml), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := Load(path, tt.extra...)
			if tt.wantErr == "" {
				if err != nil {
					t.Errorf("Load unexpected error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("err = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}

// TestExampleMatchesDefaults configs/config.example.yaml 只列出启动配置项（server、log、database），
// 取值与代码里的启动配置默认值一致。
func TestExampleMatchesDefaults(t *testing.T) {
	const path = "../../../configs/config.example.yaml"
	setEnv(t, map[string]string{"DATABASE_DSN": dsn})

	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	want := Defaults()
	want.Database.DSN = dsn
	if diff := cmp.Diff(want, *cfg); diff != "" {
		t.Errorf("模板的取值与默认值不一致 (-默认值 +模板):\n%s", diff)
	}

	file := viper.New()
	file.SetConfigFile(path)
	if err := file.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	defaults := viper.New()
	setDefaults(defaults)
	if diff := cmp.Diff(defaults.AllKeys(), file.AllKeys(), cmpopts.SortSlices(strings.Compare)); diff != "" {
		t.Errorf("模板与启动配置项不一致 (-启动默认值 +模板):\n%s", diff)
	}
}

func TestLoadDatabase(t *testing.T) {
	for _, tc := range []struct {
		name    string
		env     map[string]string
		wantErr string
	}{
		{"ignores invalid unrelated config", map[string]string{"DATABASE_DSN": " " + dsn + " ", "SERVER_ADDR": " "}, ""},
		{"missing DSN", map[string]string{"DATABASE_DSN": " "}, "database.dsn"},
		{"negative max_conns", map[string]string{"DATABASE_DSN": dsn, "DATABASE_MAX_CONNS": "-1"}, "database.max_conns"},
		{"zero connect_timeout", map[string]string{"DATABASE_DSN": dsn, "DATABASE_CONNECT_TIMEOUT": "0"}, "database.connect_timeout"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setEnv(t, tc.env)
			got, err := LoadDatabase("")
			if tc.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				if got.DSN != dsn {
					t.Errorf("DSN = %q, want %q", got.DSN, dsn)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("err = %v, want containing %q", err, tc.wantErr)
			}
		})
	}
}
