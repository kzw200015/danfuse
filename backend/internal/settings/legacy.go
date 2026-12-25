package settings

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/spf13/viper"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
)

// LegacyGroup 标识一组可自动迁入数据库的遗留业务配置。
type LegacyGroup string

const (
	LegacyGroupDandanplay       LegacyGroup = "dandanplay"
	LegacyGroupCatalogSource    LegacyGroup = "catalog_source"
	LegacyGroupSync             LegacyGroup = "sync"
	LegacyGroupFollow           LegacyGroup = "follow"
	LegacyGroupScheduledFetch   LegacyGroup = "scheduled_fetch"
	LegacyGroupSourceBilibili   LegacyGroup = "sources.bilibili"
	LegacyGroupSourceBahamut    LegacyGroup = "sources.bahamut"
	LegacyGroupSourceAnimeko    LegacyGroup = "sources.animeko"
	LegacyGroupSourceDandanplay LegacyGroup = "sources.dandanplay"
	LegacyGroupDanmakuFile      LegacyGroup = "danmaku_file"
)

type legacyGroupSpec struct {
	group LegacyGroup
	keys  []string
}

// legacyGroupSpecs 按确定性顺序列出全部 10 组遗留业务配置及其键名清单。
var legacyGroupSpecs = []legacyGroupSpec{
	{
		group: LegacyGroupDandanplay,
		keys:  []string{"dandanplay.token"},
	},
	{
		group: LegacyGroupCatalogSource,
		keys: []string{
			"catalog_source.kind",
			"catalog_source.jellyfin.url",
			"catalog_source.jellyfin.public_url",
			"catalog_source.jellyfin.api_key",
			"catalog_source.jellyfin.libraries",
			"catalog_source.jellyfin.list_timeout",
			"catalog_source.jellyfin.poster_timeout",
		},
	},
	{
		group: LegacyGroupSync,
		keys:  []string{"sync.interval", "sync.keep_runs"},
	},
	{
		group: LegacyGroupFollow,
		keys:  []string{"follow.scan_interval", "follow.check_interval"},
	},
	{
		group: LegacyGroupScheduledFetch,
		keys:  []string{"scheduled_fetch.interval", "scheduled_fetch.window"},
	},
	{
		group: LegacyGroupSourceBilibili,
		keys: []string{
			"sources.bilibili.sessdata",
			"sources.bilibili.requests_per_second",
			"sources.bilibili.burst",
			"sources.bilibili.fetch_concurrency",
			"sources.bilibili.request_timeout",
		},
	},
	{
		group: LegacyGroupSourceBahamut,
		keys: []string{
			"sources.bahamut.requests_per_second",
			"sources.bahamut.burst",
			"sources.bahamut.request_timeout",
			"sources.bahamut.proxy",
		},
	},
	{
		group: LegacyGroupSourceAnimeko,
		keys: []string{
			"sources.animeko.base_url",
			"sources.animeko.rate_limit",
			"sources.animeko.proxy",
		},
	},
	{
		group: LegacyGroupSourceDandanplay,
		keys: []string{
			"sources.dandanplay.app_id",
			"sources.dandanplay.app_secret",
			"sources.dandanplay.with_related",
			"sources.dandanplay.base_url",
			"sources.dandanplay.rate_limit",
			"sources.dandanplay.proxy",
		},
	},
	{
		group: LegacyGroupDanmakuFile,
		keys: []string{
			"danmaku_file.max_files",
			"danmaku_file.max_file_mb",
			"danmaku_file.max_upload_mb",
			"danmaku_file.season_max_files",
			"danmaku_file.season_max_upload_mb",
		},
	},
}

// LegacyKeys 返回所有合法的遗留业务 YAML 键名清单，供 config.Load 校验未知键时一并放行。
func LegacyKeys() []string {
	var keys []string
	for _, spec := range legacyGroupSpecs {
		keys = append(keys, spec.keys...)
	}
	return keys
}

// LoadLegacy 从可选配置文件与环境变量兼容加载遗留业务配置并探测非空残留，供启动期 Bootstrap 按行存在判定自动迁库。
// 加载期仅拦截已废弃的顶层 bilibili 键与 DANFUSE_BILIBILI_* 环境变量；其余 10 组遗留配置按组延迟校验，不阻断已迁库实例启动。
func LoadLegacy(path string) (*Config, error) {
	if err := checkLegacyEnv(); err != nil {
		return nil, err
	}

	var fileViper *viper.Viper
	if path != "" {
		fileViper = viper.New()
		fileViper.SetConfigFile(path)
		if err := fileViper.ReadInConfig(); err != nil {
			return nil, fmt.Errorf("read config %s: %w", path, err)
		}
		if err := checkLegacyBilibiliYAML(fileViper); err != nil {
			return nil, err
		}
	}

	v := viper.New()
	setDefaults(v)
	v.SetEnvPrefix(config.EnvPrefix)
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()
	if fileViper != nil {
		if err := v.MergeConfigMap(fileViper.AllSettings()); err != nil {
			return nil, fmt.Errorf("merge config %s: %w", path, err)
		}
	}

	cfg := Defaults()
	decodeErrs := cfg.decodeLegacyGroups(v)
	residuals := detectLegacyResiduals(fileViper)
	if len(residuals) > 0 || len(decodeErrs) > 0 {
		cfg.Legacy = LegacyState{
			residuals:  residuals,
			decodeErrs: decodeErrs,
		}
	}
	return &cfg, nil
}

// LegacyState 记录兼容解析遗留业务配置时的探测结果与按组解码错误。
// 仅在目标设置表尚未写入行（首次迁库）时校验对应组；已有行时跳过导入，若存在非空残留则汇总记录 WARN。
type LegacyState struct {
	residuals  map[LegacyGroup]bool
	decodeErrs map[LegacyGroup]error
}

// HasResidual 返回指定遗留配置组是否探测到外部显式传入的非空值。
func (s LegacyState) HasResidual(group LegacyGroup) bool {
	return s.residuals[group]
}

// ResidualGroups 按固定顺序返回所有探测到非空外部残留的遗留配置组。
func (s LegacyState) ResidualGroups() []LegacyGroup {
	if len(s.residuals) == 0 {
		return nil
	}
	groups := make([]LegacyGroup, 0, len(s.residuals))
	for _, spec := range legacyGroupSpecs {
		if s.residuals[spec.group] {
			groups = append(groups, spec.group)
		}
	}
	return groups
}

// decodeErr 返回指定遗留配置组在加载期解码失败的错误（如有）。
func (s LegacyState) decodeErr(group LegacyGroup) error {
	return s.decodeErrs[group]
}

// Equal 供 go-cmp 比较 LegacyState。
func (s LegacyState) Equal(other LegacyState) bool {
	if !maps.Equal(s.residuals, other.residuals) {
		return false
	}
	if len(s.decodeErrs) != len(other.decodeErrs) {
		return false
	}
	for k, err := range s.decodeErrs {
		otherErr, ok := other.decodeErrs[k]
		if !ok || err.Error() != otherErr.Error() {
			return false
		}
	}
	return true
}

// ValidateLegacyGroup 规整并严格校验指定遗留配置组（包括加载期的类型解码错误），供首次自动迁库使用。
func (c *Config) ValidateLegacyGroup(group LegacyGroup) error {
	if err := c.Legacy.decodeErr(group); err != nil {
		return err
	}
	switch group {
	case LegacyGroupDandanplay:
		return c.Dandanplay.Validate()
	case LegacyGroupCatalogSource:
		c.CatalogSource.Normalize()
		return c.CatalogSource.Validate()
	case LegacyGroupSync:
		return c.Sync.Validate()
	case LegacyGroupFollow:
		return c.Follow.Validate()
	case LegacyGroupScheduledFetch:
		return c.ScheduledFetch.Validate()
	case LegacyGroupSourceBilibili:
		c.Sources.Bilibili.Normalize()
		return c.Sources.Bilibili.Validate()
	case LegacyGroupSourceBahamut:
		c.Sources.Bahamut.Normalize()
		return c.Sources.Bahamut.Validate()
	case LegacyGroupSourceAnimeko:
		c.Sources.Animeko.Normalize()
		return c.Sources.Animeko.Validate()
	case LegacyGroupSourceDandanplay:
		c.Sources.Dandanplay.Normalize()
		return c.Sources.Dandanplay.Validate()
	case LegacyGroupDanmakuFile:
		return c.DanmakuFile.Validate()
	default:
		return fmt.Errorf("settings: unknown legacy group %q", group)
	}
}

func decodeLegacyGroup[W any](v *viper.Viper, group LegacyGroup, errs *map[LegacyGroup]error, apply func(W)) {
	var dst W
	if err := v.Unmarshal(&dst); err != nil {
		if *errs == nil {
			*errs = make(map[LegacyGroup]error)
		}
		(*errs)[group] = fmt.Errorf("settings: decode %s: %w", group, err)
		return
	}
	apply(dst)
}

func (c *Config) decodeLegacyGroups(v *viper.Viper) map[LegacyGroup]error {
	var errs map[LegacyGroup]error
	decodeLegacyGroup(v, LegacyGroupDandanplay, &errs, func(dst struct {
		Dandanplay Dandanplay `mapstructure:"dandanplay"`
	},
	) {
		c.Dandanplay = dst.Dandanplay
	})
	decodeLegacyGroup(v, LegacyGroupCatalogSource, &errs, func(dst struct {
		CatalogSource CatalogSource `mapstructure:"catalog_source"`
	},
	) {
		c.CatalogSource = dst.CatalogSource
		c.CatalogSource.Normalize()
	})
	decodeLegacyGroup(v, LegacyGroupSync, &errs, func(dst struct {
		Sync Sync `mapstructure:"sync"`
	},
	) {
		c.Sync = dst.Sync
	})
	decodeLegacyGroup(v, LegacyGroupFollow, &errs, func(dst struct {
		Follow Follow `mapstructure:"follow"`
	},
	) {
		c.Follow = dst.Follow
	})
	decodeLegacyGroup(v, LegacyGroupScheduledFetch, &errs, func(dst struct {
		ScheduledFetch ScheduledFetch `mapstructure:"scheduled_fetch"`
	},
	) {
		c.ScheduledFetch = dst.ScheduledFetch
	})
	decodeLegacyGroup(v, LegacyGroupSourceBilibili, &errs, func(dst struct {
		Sources struct {
			Bilibili Bilibili `mapstructure:"bilibili"`
		} `mapstructure:"sources"`
	},
	) {
		c.Sources.Bilibili = dst.Sources.Bilibili
		c.Sources.Bilibili.Normalize()
	})
	decodeLegacyGroup(v, LegacyGroupSourceBahamut, &errs, func(dst struct {
		Sources struct {
			Bahamut Bahamut `mapstructure:"bahamut"`
		} `mapstructure:"sources"`
	},
	) {
		c.Sources.Bahamut = dst.Sources.Bahamut
		c.Sources.Bahamut.Normalize()
	})
	decodeLegacyGroup(v, LegacyGroupSourceAnimeko, &errs, func(dst struct {
		Sources struct {
			Animeko Animeko `mapstructure:"animeko"`
		} `mapstructure:"sources"`
	},
	) {
		c.Sources.Animeko = dst.Sources.Animeko
		c.Sources.Animeko.Normalize()
	})
	decodeLegacyGroup(v, LegacyGroupSourceDandanplay, &errs, func(dst struct {
		Sources struct {
			Dandanplay DandanplaySource `mapstructure:"dandanplay"`
		} `mapstructure:"sources"`
	},
	) {
		c.Sources.Dandanplay = dst.Sources.Dandanplay
		c.Sources.Dandanplay.Normalize()
	})
	decodeLegacyGroup(v, LegacyGroupDanmakuFile, &errs, func(dst struct {
		DanmakuFile DanmakuFile `mapstructure:"danmaku_file"`
	},
	) {
		c.DanmakuFile = dst.DanmakuFile
	})
	return errs
}

func detectLegacyResiduals(fileViper *viper.Viper) map[LegacyGroup]bool {
	var residuals map[LegacyGroup]bool
	mark := func(g LegacyGroup) {
		if residuals == nil {
			residuals = make(map[LegacyGroup]bool)
		}
		residuals[g] = true
	}

	for _, spec := range legacyGroupSpecs {
		found := false
		for _, key := range spec.keys {
			envKey := config.EnvPrefix + "_" + strings.ToUpper(strings.ReplaceAll(key, ".", "_"))
			if val, ok := os.LookupEnv(envKey); ok && strings.TrimSpace(val) != "" {
				found = true
				break
			}
			if fileViper != nil && fileViper.InConfig(key) && hasNonEmptyYAMLValue(fileViper.Get(key)) {
				found = true
				break
			}
		}
		// 兼容将整个配置段写成非映射标量的异常残留（如 sync: "bad"）
		if !found && fileViper != nil && fileViper.InConfig(string(spec.group)) {
			val := fileViper.Get(string(spec.group))
			if _, isMap := val.(map[string]any); !isMap && hasNonEmptyYAMLValue(val) {
				found = true
			}
		}
		if found {
			mark(spec.group)
		}
	}
	return residuals
}

func hasNonEmptyYAMLValue(v any) bool {
	switch val := v.(type) {
	case nil:
		return false
	case string:
		return strings.TrimSpace(val) != ""
	case []string:
		return slices.ContainsFunc(val, func(elem string) bool {
			return strings.TrimSpace(elem) != ""
		})
	case []any:
		return slices.ContainsFunc(val, hasNonEmptyYAMLValue)
	case map[string]any:
		for _, elem := range val {
			if hasNonEmptyYAMLValue(elem) {
				return true
			}
		}
		return false
	default:
		return true
	}
}

// checkLegacyBilibiliYAML 拦截配置文件里已废弃的顶层 bilibili 键。
func checkLegacyBilibiliYAML(fileViper *viper.Viper) error {
	// viper 的 AllKeys 会跳过空映射（bilibili: {}），InConfig 与 AllKeys 合并拦截。
	if fileViper.InConfig("bilibili") || slices.Contains(fileViper.AllKeys(), "bilibili") {
		return errors.New(`settings: legacy top-level key "bilibili" is no longer supported; use "sources.bilibili" instead`)
	}
	return nil
}

// checkLegacyEnv 拦截仍保留旧 DANFUSE_BILIBILI_* 前缀的非空环境变量，避免升级后静默退化为默认值或未登录状态。
// 完全为空的字符串按未配置忽略（例如 compose 里的 ${VAR:-} 默认空串）。
func checkLegacyEnv() error {
	env := os.Environ()
	slices.Sort(env)
	legacyPrefix := config.EnvPrefix + "_BILIBILI_"
	for _, entry := range env {
		key, val, ok := strings.Cut(entry, "=")
		if ok && strings.HasPrefix(key, legacyPrefix) && val != "" {
			return fmt.Errorf("settings: legacy environment variable %s is no longer supported; use %s_SOURCES_BILIBILI_* instead", key, config.EnvPrefix)
		}
	}
	return nil
}
