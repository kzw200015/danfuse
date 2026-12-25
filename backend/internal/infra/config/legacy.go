package config

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/spf13/viper"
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

// DecodeErr 返回指定遗留配置组在加载期解码失败的错误（如有）。
func (s LegacyState) DecodeErr(group LegacyGroup) error {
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
	if err := c.Legacy.DecodeErr(group); err != nil {
		return err
	}
	switch group {
	case LegacyGroupDandanplay:
		c.Dandanplay.Normalize()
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
		return fmt.Errorf("config: unknown legacy group %q", group)
	}
}

func (c *Config) decodeLegacyGroups(v *viper.Viper) map[LegacyGroup]error {
	var errs map[LegacyGroup]error
	recordErr := func(group LegacyGroup, err error) {
		if err == nil {
			return
		}
		if errs == nil {
			errs = make(map[LegacyGroup]error)
		}
		errs[group] = fmt.Errorf("config: decode %s: %w", group, err)
	}

	{
		var dst struct {
			Dandanplay Dandanplay `mapstructure:"dandanplay"`
		}
		if err := v.Unmarshal(&dst); err != nil {
			recordErr(LegacyGroupDandanplay, err)
		} else {
			c.Dandanplay = dst.Dandanplay
			c.Dandanplay.Normalize()
		}
	}
	{
		var dst struct {
			CatalogSource CatalogSource `mapstructure:"catalog_source"`
		}
		if err := v.Unmarshal(&dst); err != nil {
			recordErr(LegacyGroupCatalogSource, err)
		} else {
			c.CatalogSource = dst.CatalogSource
			c.CatalogSource.Normalize()
		}
	}
	{
		var dst struct {
			Sync Sync `mapstructure:"sync"`
		}
		if err := v.Unmarshal(&dst); err != nil {
			recordErr(LegacyGroupSync, err)
		} else {
			c.Sync = dst.Sync
		}
	}
	{
		var dst struct {
			Follow Follow `mapstructure:"follow"`
		}
		if err := v.Unmarshal(&dst); err != nil {
			recordErr(LegacyGroupFollow, err)
		} else {
			c.Follow = dst.Follow
		}
	}
	{
		var dst struct {
			ScheduledFetch ScheduledFetch `mapstructure:"scheduled_fetch"`
		}
		if err := v.Unmarshal(&dst); err != nil {
			recordErr(LegacyGroupScheduledFetch, err)
		} else {
			c.ScheduledFetch = dst.ScheduledFetch
		}
	}
	{
		var dst struct {
			Sources struct {
				Bilibili Bilibili `mapstructure:"bilibili"`
			} `mapstructure:"sources"`
		}
		if err := v.Unmarshal(&dst); err != nil {
			recordErr(LegacyGroupSourceBilibili, err)
		} else {
			c.Sources.Bilibili = dst.Sources.Bilibili
			c.Sources.Bilibili.Normalize()
		}
	}
	{
		var dst struct {
			Sources struct {
				Bahamut Bahamut `mapstructure:"bahamut"`
			} `mapstructure:"sources"`
		}
		if err := v.Unmarshal(&dst); err != nil {
			recordErr(LegacyGroupSourceBahamut, err)
		} else {
			c.Sources.Bahamut = dst.Sources.Bahamut
			c.Sources.Bahamut.Normalize()
		}
	}
	{
		var dst struct {
			Sources struct {
				Animeko Animeko `mapstructure:"animeko"`
			} `mapstructure:"sources"`
		}
		if err := v.Unmarshal(&dst); err != nil {
			recordErr(LegacyGroupSourceAnimeko, err)
		} else {
			c.Sources.Animeko = dst.Sources.Animeko
			c.Sources.Animeko.Normalize()
		}
	}
	{
		var dst struct {
			Sources struct {
				Dandanplay DandanplaySource `mapstructure:"dandanplay"`
			} `mapstructure:"sources"`
		}
		if err := v.Unmarshal(&dst); err != nil {
			recordErr(LegacyGroupSourceDandanplay, err)
		} else {
			c.Sources.Dandanplay = dst.Sources.Dandanplay
			c.Sources.Dandanplay.Normalize()
		}
	}
	{
		var dst struct {
			DanmakuFile DanmakuFile `mapstructure:"danmaku_file"`
		}
		if err := v.Unmarshal(&dst); err != nil {
			recordErr(LegacyGroupDanmakuFile, err)
		} else {
			c.DanmakuFile = dst.DanmakuFile
		}
	}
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
			envKey := envPrefix + "_" + strings.ToUpper(strings.ReplaceAll(key, ".", "_"))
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

func validateKnownYAMLKeys(fileViper *viper.Viper) error {
	defaults := viper.New()
	setDefaults(defaults)
	knownLeaves := make(map[string]bool)
	knownPrefixes := make(map[string]bool)
	for _, key := range defaults.AllKeys() {
		knownLeaves[key] = true
		parts := strings.Split(key, ".")
		for i := 1; i < len(parts); i++ {
			knownPrefixes[strings.Join(parts[:i], ".")] = true
		}
	}
	allKeys := fileViper.AllKeys()
	slices.Sort(allKeys)
	for _, key := range allKeys {
		if !knownLeaves[key] && !knownPrefixes[key] {
			return fmt.Errorf("unmarshal config: unknown config key %q", key)
		}
	}
	return walkYAMLSettings("", fileViper.AllSettings(), knownLeaves, knownPrefixes)
}

func walkYAMLSettings(prefix string, m map[string]any, knownLeaves, knownPrefixes map[string]bool) error {
	keys := slices.Sorted(maps.Keys(m))
	for _, k := range keys {
		full := k
		if prefix != "" {
			full = prefix + "." + k
		}
		val := m[k]
		if sub, ok := val.(map[string]any); ok {
			if !knownPrefixes[full] {
				return fmt.Errorf("unmarshal config: unknown config key %q", full)
			}
			if err := walkYAMLSettings(full, sub, knownLeaves, knownPrefixes); err != nil {
				return err
			}
			continue
		}
		if !knownLeaves[full] && !knownPrefixes[full] {
			return fmt.Errorf("unmarshal config: unknown config key %q", full)
		}
	}
	return nil
}

// checkLegacyBilibiliYAML 拦截配置文件里已废弃的顶层 bilibili 键。
func checkLegacyBilibiliYAML(fileViper *viper.Viper) error {
	// viper 的 AllKeys 会跳过空映射（bilibili: {}），InConfig 与 AllKeys 合并拦截。
	if fileViper.InConfig("bilibili") || slices.Contains(fileViper.AllKeys(), "bilibili") {
		return errors.New(`config: legacy top-level key "bilibili" is no longer supported; use "sources.bilibili" instead`)
	}
	return nil
}

// checkLegacyEnv 拦截仍保留旧 DANFUSE_BILIBILI_* 前缀的非空环境变量，避免升级后静默退化为默认值或未登录状态。
// 完全为空的字符串按未配置忽略（例如 compose 里的 ${VAR:-} 默认空串）。
func checkLegacyEnv() error {
	env := os.Environ()
	slices.Sort(env)
	legacyPrefix := envPrefix + "_BILIBILI_"
	for _, entry := range env {
		key, val, ok := strings.Cut(entry, "=")
		if ok && strings.HasPrefix(key, legacyPrefix) && val != "" {
			return fmt.Errorf("config: legacy environment variable %s is no longer supported; use %s_SOURCES_BILIBILI_* instead", key, envPrefix)
		}
	}
	return nil
}
