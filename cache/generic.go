package cache

import (
	"context"

	src "github.com/oekit/pkg/cache"
)

// NewLocalCache 创建本地缓存（泛型函数无法 var re-export，经包装转发）。
func NewLocalCache[T any](cfg LocalConfig[T]) *LocalCache[T] { return src.NewLocalCache(cfg) }

// NewSingleFlightCache 创建并发回源合并装饰器。
func NewSingleFlightCache[T any](inner CacheAside[T]) *SingleFlightCache[T] {
	return src.NewSingleFlightCache(inner)
}

// GetExOrGet 能力探测降级读单源转发（pkg v0.67.0，pkg/cache；2026-12-01 数据族
// 审计条目 3 收编）。源侧为泛型函数，经包装转发（泛型函数无法 var re-export）。
func GetExOrGet[T any](ctx context.Context, c Cache[T], key string) (*T, bool, error) {
	return src.GetExOrGet(ctx, c, key)
}

// MGetExOrMGet 批量能力探测降级读单源转发（pkg v0.90.0，pkg#839）。源侧为
// 泛型函数，经包装转发（泛型函数无法 var re-export）；探测顺序
// BatchGetter → BatchHitGetter → 逐键 GetExOrGet，返回键在场 map。
func MGetExOrMGet[T any](ctx context.Context, c Cache[T], keys ...string) (map[string]*T, error) {
	return src.MGetExOrMGet(ctx, c, keys...)
}
