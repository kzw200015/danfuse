package service

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	"github.com/kzw200015/danfuse/backend/internal/seasonbinding/dao"
)

// OverrideAction 条目覆盖的动作：手动指定到本地集号（pin）或显式忽略（ignore）。
type OverrideAction string

const (
	OverridePin    OverrideAction = "pin"
	OverrideIgnore OverrideAction = "ignore"
)

// Override 季绑定表单里针对单个条目的手动覆盖规则，同时用于详情与预览 JSON 输出。
type Override struct {
	EntryKey string         `json:"entryKey"`
	Action   OverrideAction `json:"action"`
	Episode  *int           `json:"episode,omitempty"` // pin 时非空且 >= 0；ignore 时为 nil 并省略
}

// ValidateOverrides 校验条目覆盖列表的格式合法性；allowPinConflict 为 false 时同时拒绝不同条目 pin 到同一本地集号。
// 校验失败返回 400。
func ValidateOverrides(overrides []Override, allowPinConflict bool) error {
	if len(overrides) == 0 {
		return nil
	}
	seenKeys := make(map[string]bool, len(overrides))
	for _, ov := range overrides {
		if strings.TrimSpace(ov.EntryKey) == "" {
			return apierr.ErrBadRequest.WithMessage("条目覆盖的 entryKey 不能为空")
		}
		if seenKeys[ov.EntryKey] {
			return apierr.ErrBadRequest.WithMessage("条目覆盖中存在重复的条目")
		}
		seenKeys[ov.EntryKey] = true

		switch ov.Action {
		case OverridePin:
			if ov.Episode == nil || *ov.Episode < 0 {
				return apierr.ErrBadRequest.WithMessage("手动指定的本地集号必须是不小于 0 的整数")
			}
		case OverrideIgnore:
			if ov.Episode != nil {
				return apierr.ErrBadRequest.WithMessage("忽略条目不能指定本地集号")
			}
		default:
			return apierr.ErrBadRequest.WithMessage("条目覆盖的 action 只能为 pin 或 ignore")
		}
	}
	if !allowPinConflict {
		return validatePinConflicts(overrides)
	}
	return nil
}

// validatePinConflicts 校验覆盖列表中不存在两条及以上条目 pin 到同一本地集号；冲突返回 400。
func validatePinConflicts(overrides []Override) error {
	seenPinEpisodes := make(map[int]bool, len(overrides))
	for _, ov := range overrides {
		if ov.Action != OverridePin || ov.Episode == nil {
			continue
		}
		if seenPinEpisodes[*ov.Episode] {
			return apierr.ErrBadRequest.WithMessage(reasonPinConflict)
		}
		seenPinEpisodes[*ov.Episode] = true
	}
	return nil
}

func overridesToMap(overrides []Override) map[string]Override {
	if len(overrides) == 0 {
		return nil
	}
	m := make(map[string]Override, len(overrides))
	for _, ov := range overrides {
		m[ov.EntryKey] = ov
	}
	return m
}

// filterOverrides 只保留 entryKey 在当前有效条目 entries 中的覆盖，按 entryKey 排序，用于保存表单时自动清理过期覆盖。
func filterOverrides(overrides []Override, entries []Entry) []Override {
	if len(overrides) == 0 || len(entries) == 0 {
		return nil
	}
	validKeys := make(map[string]bool, len(entries))
	for _, e := range entries {
		validKeys[e.Key] = true
	}
	return filterOverridesByKeys(overrides, validKeys)
}

func filterOverridesByKeys(overrides []Override, validKeys map[string]bool) []Override {
	if len(overrides) == 0 || len(validKeys) == 0 {
		return nil
	}
	filtered := make([]Override, 0, len(overrides))
	for _, ov := range overrides {
		if validKeys[ov.EntryKey] {
			filtered = append(filtered, ov)
		}
	}
	slices.SortFunc(filtered, func(a, b Override) int { return cmp.Compare(a.EntryKey, b.EntryKey) })
	return filtered
}

func overrideFromRow(r dao.SeasonBindingOverride) Override {
	ov := Override{EntryKey: r.EntryKey, Action: OverrideAction(r.Action)}
	if r.EpisodeNumber != nil {
		ov.Episode = new(int(*r.EpisodeNumber))
	}
	return ov
}

func loadOverrides(ctx context.Context, q *dao.Queries, seasonBindingID int64) ([]Override, error) {
	rows, err := q.ListSeasonBindingOverrides(ctx, seasonBindingID)
	if err != nil {
		return nil, fmt.Errorf("list overrides of season binding %d: %w", seasonBindingID, err)
	}
	out := make([]Override, len(rows))
	for i, r := range rows {
		out[i] = overrideFromRow(r)
	}
	return out, nil
}

func loadOverridesBatch(ctx context.Context, q *dao.Queries, seasonBindingIDs []int64) (map[int64][]Override, error) {
	rows, err := q.ListSeasonBindingOverridesBySeasonBindings(ctx, seasonBindingIDs)
	if err != nil {
		return nil, fmt.Errorf("list overrides of season bindings: %w", err)
	}
	out := make(map[int64][]Override, len(seasonBindingIDs))
	for _, r := range rows {
		out[r.SeasonBindingID] = append(out[r.SeasonBindingID], overrideFromRow(r))
	}
	return out, nil
}

// insertOverrides 在写入事务里批量写入季绑定的条目覆盖；空切片不发 SQL。
func insertOverrides(ctx context.Context, q *dao.Queries, seasonBindingID int64, overrides []Override) error {
	if len(overrides) == 0 {
		return nil
	}
	p := dao.InsertSeasonBindingOverridesParams{
		SeasonBindingID: seasonBindingID,
		EntryKeys:       make([]string, len(overrides)),
		Actions:         make([]string, len(overrides)),
		EpisodeNumbers:  make([]int32, len(overrides)),
	}
	for i, ov := range overrides {
		p.EntryKeys[i] = ov.EntryKey
		p.Actions[i] = string(ov.Action)
		if ov.Action == OverridePin && ov.Episode != nil {
			p.EpisodeNumbers[i] = int32(*ov.Episode)
		} else {
			p.EpisodeNumbers[i] = -1
		}
	}
	if err := q.InsertSeasonBindingOverrides(ctx, p); err != nil {
		return fmt.Errorf("insert overrides of season binding %d: %w", seasonBindingID, err)
	}
	return nil
}

// replaceOverrides 在写入事务里替换季绑定的条目覆盖：先删后插避免交换手动指定集号时触发部分唯一索引冲突。
func replaceOverrides(ctx context.Context, q *dao.Queries, seasonBindingID int64, overrides []Override) error {
	if err := q.DeleteSeasonBindingOverrides(ctx, seasonBindingID); err != nil {
		return fmt.Errorf("delete overrides of season binding %d: %w", seasonBindingID, err)
	}
	return insertOverrides(ctx, q, seasonBindingID, overrides)
}
