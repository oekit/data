package cached

import (
	"context"
	"errors"

	"github.com/oekit/gormx/crud"
	"github.com/oekit/pkg/cache"
	pkgerrors "github.com/oekit/pkg/errors"
)

// GetByIDs 批量点读：后端具备 MGet 批量能力（pkg/cache.BatchGetter，
// LocalCache/RedisCache/SingleFlightCache/twolevel 组合体均已实现）时
// 一次批量往返拿真值，
// 缺席键再逐个走点读缓存路径（真 miss 回源回填、null marker 在后端短路）
// ——N 次网络往返收敛为 1 次批量 + 有限次回源；批量读失败自动降级逐 ID。
//
// 返回 map 中只包含找到的实体；未找到的 ID **不在 map 里且不算错误**
// （与点读缓存的 (nil, nil) 双关语义一致，第二次批量查询同类 ID 时
// 全部走缓存，仓储零调用）。MGet 命中判定同时要求非 nil 真值（#114）：
// BatchGetter 的契约是键存在性语义——显式存入的 nil 真值以 (key, nil)
// 形态在场（#198，LocalCache 即此形态，见 cache.BatchGetter），结果 map
// 只装真值，nil 命中按缺席回退点读路径（marker 在 GetOrLoad 短路，
// 不会重复回源），绝不把 nil 实体塞进 map。
// 单个 ID 的仓储硬错误不阻断其余 ID，
// 以 errors.Join 聚合返回——调用方拿到「部分成功 + 聚合错误」。
//
// bloom 前置门在批量路径下**一次往返**问完（data#408）：缺席键逐个走
// GetByID 时本会各付一次 BF.EXISTS，批量点读改为一次 MEXISTS 给出整批判定
// （后端无 MExists 能力时逐个退化，语义不变）。
func (r *CachedRepository[T, ID]) GetByIDs(ctx context.Context, ids []ID) (map[ID]*T, error) {
	out := make(map[ID]*T, len(ids))
	var errs []error

	// 去重保序（重复 ID 只取一次，map 结果与重复输入语义一致）
	unique := make([]ID, 0, len(ids))
	seen := make(map[ID]struct{}, len(ids))
	for _, id := range ids {
		if _, dup := seen[id]; !dup {
			seen[id] = struct{}{}
			unique = append(unique, id)
		}
	}

	// 快路径：MGet 拿真值，缺席键留给 GetOrLoad（marker 短路/回源回填）
	pending := unique
	scope, scopeErr := r.scope(ctx)
	if scopeErr != nil {
		// 作用域解析失败 ⇒ 跳过批量快路径，逐个 GetByID（各自降级直查仓储）
		r.report(ctx, "scope", nil, scopeErr)
	}
	if scopeErr == nil {
		if bg, ok := r.entity.(cache.BatchGetter[T]); ok {
			keys := make([]string, 0, len(unique))
			keyOf := make(map[ID]string, len(unique))
			for _, id := range unique {
				k, kerr := r.idKey(scope, id)
				if kerr != nil {
					// ID 键段含 ':'（#285）：该 ID 不进批量键，留在 pending
					// 走逐个点读（GetByID 内降级直查并上报 op="encode"）。
					continue
				}
				keys = append(keys, k)
				keyOf[id] = k
			}
			hits, err := bg.MGet(ctx, keys...)
			if err != nil {
				// 批量读失败降级逐 ID（缓存后端故障不放大为批量失败）
				r.report(ctx, "read", keys, err)
			} else {
				pending = pending[:0]
				for _, id := range unique {
					// 命中判定必须同时要求非 nil 真值（#114）：MGet 的键存在性
					// 契约下 nil 真值条目以 (key, nil) 形态在场（#198，契约内
					// 形态而非后端违约），不得把 nil 实体塞进结果 map——按缺席
					// 回退点读路径（marker 在 GetOrLoad 短路，不会重复回源）。
					k, hasKey := keyOf[id]
					if !hasKey {
						// #285：键段非法被跳过的 ID，留在 pending 走逐个点读
						pending = append(pending, id)
						continue
					}
					if v, hit := hits[k]; hit && v != nil {
						out[id] = v
					} else {
						pending = append(pending, id)
					}
				}
			}
		}
	}

	// bloom 批量探测（data#408）：pending 批的 bloom 判定收敛为**一次**
	// MEXISTS 往返，而不是逐 ID 一次 BF.EXISTS——冷启动/批量扫描场景下
	// N 个未热 ID 原先是 N 次 Redis 往返（bloom 本意省 DB，却在批量路径上
	// 把往返数放大 N 倍）。探测不可用（未开 bloom / 后端无 MExists 能力 /
	// 探测失败）⇒ 逐 ID 退化，行为与本改动前逐字一致。
	//
	// 作用域解析失败时每个 GetByID 都直查仓储、根本不问 bloom ⇒ 不探测
	// （省一次往返）。
	if scopeErr == nil {
		if verdict, ok := r.bloomBatchProbe(ctx, pending); ok {
			ctx = withBloomVerdict(ctx, verdict)
		}
	}

	for _, id := range pending {
		v, err := r.GetByID(ctx, id)
		if err != nil {
			if errors.Is(err, crud.ErrNotFound) {
				continue
			}
			errs = append(errs, pkgerrors.Wrapf(err, "cached: id %v", id))
			continue
		}
		out[id] = v
	}
	return out, errors.Join(errs...)
}
