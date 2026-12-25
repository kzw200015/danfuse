// Package service 弹弹 API 的业务层：识别、搜索、取季与取一集合并后的弹幕。返回的类型是内部结构，不含任何协议格式，
// 协议的结构与转换在同级的 handler 包；查询（基于 pg_trgm 与规范化搜索列的检索、取季和集）在 dao 包，读的是目录的表。
// 文件：search.go 搜索、match.go 按文件名识别、filename.go 文件名 Token 流解析、season.go 取季（季与集的结构）、comment.go 取弹幕。
package service

import (
	"github.com/jackc/pgx/v5/pgxpool"

	bindingsvc "github.com/kzw200015/danfuse/backend/internal/binding/service"
	blockwordsvc "github.com/kzw200015/danfuse/backend/internal/blockword/service"
	"github.com/kzw200015/danfuse/backend/internal/chconvert"
	"github.com/kzw200015/danfuse/backend/internal/dandan/dao"
)

// ChConvertPolicyGetter 无锁同步读取当前简繁转换默认策略。
type ChConvertPolicyGetter func() chconvert.Policy

// StaticChConvertPolicy 返回固定简繁转换策略读取函数，主要供测试使用。
func StaticChConvertPolicy(policy chconvert.Policy) ChConvertPolicyGetter {
	return func() chconvert.Policy { return policy }
}

// Service 弹弹 API 背后的查询：在目录里搜索季、按名称识别一集、按 ID 取季，读取一集所有绑定的弹幕。
// 返回的是系统内部的结构，不是弹弹play 的 JSON：协议参数的转换与格式化归 handler。
type Service struct {
	q            *dao.Queries
	bindings     *bindingsvc.Service   // 一集各绑定的弹幕
	blockedWords *blockwordsvc.Service // 取弹幕时要去掉的屏蔽词
	chConvert    ChConvertPolicyGetter // 简繁转换默认策略
}

func NewService(pool *pgxpool.Pool, bindings *bindingsvc.Service, blockedWords *blockwordsvc.Service, chConvert ChConvertPolicyGetter) *Service {
	if chConvert == nil {
		panic("dandan: nil chConvert policy getter")
	}
	return &Service{q: dao.New(pool), bindings: bindings, blockedWords: blockedWords, chConvert: chConvert}
}

func int32Ptr(v *int) *int32 {
	if v == nil {
		return nil
	}
	return new(int32(*v))
}

// emptyIfNull null 读作空串。
func emptyIfNull(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
