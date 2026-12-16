// Package service 屏蔽词的业务层。屏蔽词：全局规则，弹弹 API 输出一集的弹幕时去掉正文命中的，保存的弹幕不受影响。
// 匹配规则在 danmaku 包（danmaku.BlockedWord、danmaku.Blocklist），这里只管保存与增删。
package service

import (
	"context"
	"fmt"
	"slices"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/danfuse/backend/internal/blockword/dao"
	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/infra/database"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
)

var (
	errDuplicated      = apierr.ErrConflict.WithMessage("已有相同的屏蔽词")
	errNotFound        = apierr.ErrNotFound.WithMessage("屏蔽词不存在")
	errEpisodeNotFound = apierr.ErrNotFound.WithMessage("集不存在")
)

const maxTestSampleCount = 50

// Service 屏蔽词的增删与读取。
type Service struct {
	pool     *pgxpool.Pool
	q        *dao.Queries
	compiled atomic.Pointer[compiledBlocklist] // 上次编译的结果，屏蔽词没变时直接复用
}

// compiledBlocklist 一组屏蔽词和编译它们得到的 Blocklist。存进去之后不再修改，可以并发读。
type compiledBlocklist struct {
	words     []danmaku.BlockedWord
	blocklist danmaku.Blocklist
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, q: dao.New(pool)}
}

// BlockedWord 管理界面看到的一条屏蔽词。
type BlockedWord struct {
	ID        int64                   `json:"id"`
	Kind      danmaku.BlockedWordKind `json:"kind"` // keyword 关键词、regex 正则
	Pattern   string                  `json:"pattern"`
	CreatedAt time.Time               `json:"createdAt"`
}

// List 全部屏蔽词，新加的在前。
func (s *Service) List(ctx context.Context) ([]BlockedWord, error) {
	rows, err := s.q.ListBlockedWords(ctx)
	if err != nil {
		return nil, fmt.Errorf("list blocked words: %w", err)
	}
	words := make([]BlockedWord, len(rows))
	for i, r := range rows {
		words[i] = BlockedWord{ID: r.ID, Kind: danmaku.BlockedWordKind(r.Kind), Pattern: r.Pattern, CreatedAt: r.CreatedAt}
	}
	return words, nil
}

// Create 新增一条屏蔽词，w 已经过 danmaku.ParseBlockedWord 校验。同类型、Key 相同的已经有了时 409。
func (s *Service) Create(ctx context.Context, w danmaku.BlockedWord) (BlockedWord, error) {
	r, err := s.q.CreateBlockedWord(ctx, dao.CreateBlockedWordParams{Kind: string(w.Kind), Pattern: w.Pattern, DedupKey: w.Key()})
	if database.IsUniqueViolation(err) {
		return BlockedWord{}, errDuplicated
	}
	if err != nil {
		return BlockedWord{}, fmt.Errorf("create blocked word: %w", err)
	}
	return BlockedWord{ID: r.ID, Kind: danmaku.BlockedWordKind(r.Kind), Pattern: r.Pattern, CreatedAt: r.CreatedAt}, nil
}

// BatchResult 批量导入屏蔽词的结果。
type BatchResult struct {
	Created int           `json:"created"`
	Skipped int           `json:"skipped"`
	Items   []BlockedWord `json:"items"`
}

// BatchCreate 单条 SQL 批量新增屏蔽词，自动忽略本批内重复与库中已存在的规则。
func (s *Service) BatchCreate(ctx context.Context, words []danmaku.BlockedWord) (BatchResult, error) {
	res := BatchResult{Items: []BlockedWord{}}
	if len(words) == 0 {
		return res, nil
	}
	kinds := make([]string, 0, len(words))
	patterns := make([]string, 0, len(words))
	dedupKeys := make([]string, 0, len(words))
	seen := make(map[string]struct{}, len(words))
	for _, w := range words {
		k := string(w.Kind) + "\x00" + w.Key()
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		kinds = append(kinds, string(w.Kind))
		patterns = append(patterns, w.Pattern)
		dedupKeys = append(dedupKeys, w.Key())
	}
	rows, err := s.q.BatchCreateBlockedWords(ctx, dao.BatchCreateBlockedWordsParams{
		Kinds:     kinds,
		Patterns:  patterns,
		DedupKeys: dedupKeys,
	})
	if err != nil {
		return BatchResult{}, fmt.Errorf("batch create blocked words: %w", err)
	}
	res.Created = len(rows)
	res.Skipped = len(words) - len(rows)
	res.Items = make([]BlockedWord, len(rows))
	for i, r := range rows {
		res.Items[i] = BlockedWord{
			ID:        r.ID,
			Kind:      danmaku.BlockedWordKind(r.Kind),
			Pattern:   r.Pattern,
			CreatedAt: r.CreatedAt,
		}
	}
	return res, nil
}

// TestSample 屏蔽词试测命中样例。
type TestSample struct {
	TimeMs int32  `json:"timeMs"`
	Text   string `json:"text"`
}

// TestResult 针对指定集试测一条屏蔽词的统计结果。
type TestResult struct {
	Total   int          `json:"total"`
	Matched int          `json:"matched"`
	Samples []TestSample `json:"samples"`
}

// Test 针对指定集的全部弹幕试测一条屏蔽词（不入库），返回总数、命中数与前 50 条命中样例。
func (s *Service) Test(ctx context.Context, w danmaku.BlockedWord, episodeID int64) (TestResult, error) {
	exists, err := s.q.EpisodeExistsForTest(ctx, episodeID)
	if err != nil {
		return TestResult{}, fmt.Errorf("check episode %d: %w", episodeID, err)
	}
	if !exists {
		return TestResult{}, errEpisodeNotFound
	}
	bl, err := danmaku.NewBlocklist([]danmaku.BlockedWord{w})
	if err != nil {
		return TestResult{}, err
	}
	rows, err := s.q.ListEpisodeDanmakuForTest(ctx, episodeID)
	if err != nil {
		return TestResult{}, fmt.Errorf("list episode %d danmaku for blockword test: %w", episodeID, err)
	}
	res := TestResult{Total: len(rows), Samples: []TestSample{}}
	for _, r := range rows {
		if bl.Matches(r.Text) {
			res.Matched++
			if len(res.Samples) < maxTestSampleCount {
				res.Samples = append(res.Samples, TestSample{TimeMs: r.TimeMs, Text: r.Text})
			}
		}
	}
	return res, nil
}

// Delete 删除一条屏蔽词，不存在时 404。
func (s *Service) Delete(ctx context.Context, id int64) error {
	n, err := s.q.DeleteBlockedWord(ctx, id)
	if err != nil {
		return fmt.Errorf("delete blocked word %d: %w", id, err)
	}
	if n == 0 {
		return errNotFound
	}
	return nil
}

// Blocklist 编译好的全部屏蔽词，供弹弹 API 取一集的弹幕时使用。每次都读表，与上次编译时的相同才复用，否则重新编译：
// 屏蔽词改了（包括在别的实例上改的）下次取弹幕就生效。
func (s *Service) Blocklist(ctx context.Context) (danmaku.Blocklist, error) {
	rows, err := s.q.ListBlockedWords(ctx)
	if err != nil {
		return danmaku.Blocklist{}, fmt.Errorf("list blocked words: %w", err)
	}
	words := make([]danmaku.BlockedWord, len(rows))
	for i, r := range rows {
		words[i] = danmaku.BlockedWord{Kind: danmaku.BlockedWordKind(r.Kind), Pattern: r.Pattern}
	}
	if c := s.compiled.Load(); c != nil && slices.Equal(c.words, words) {
		return c.blocklist, nil
	}
	blocklist, err := danmaku.NewBlocklist(words)
	if err != nil {
		return danmaku.Blocklist{}, err
	}
	s.compiled.Store(&compiledBlocklist{words: words, blocklist: blocklist})
	return blocklist, nil
}
