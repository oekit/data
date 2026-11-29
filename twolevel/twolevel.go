package twolevel

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/oekit/logx"
	"github.com/oekit/pkg/cache"
	"github.com/oekit/pkg/contextx"
)

// TwoLevelCache 是两级缓存装饰器：L1 本地缓存 + L2 远端 CacheAside
// （如 redisx/cache.RedisCache）读穿写透组合。实现 cache.CacheAside[T]，
// 可作为 cached.NewRepository 的后端工厂产物，也可独立使用。
//
// 全部公开入口（Get/Set/SetWithTTL/Del/DelBatch/Exists/GetOrLoad/MGet/
// Refresh/Start/Close）对 nil ctx 归一为 context.Background()
// （pkg/contextx.OrBackground；cachetest 契约第 9 场景
// nil_ctx_treated_as_background，pkg#554）：nil 接口值若原样透传给 L2
// （go-redis 连接池在 pool.waitTurn 处 nil 解引用 panic）或 L1/Bus，堆栈
// 离「传错了」的调用点很远。只做 nil 归一，不复活取消信号——已取消的
// ctx 原样透传。
//
// 语义分层见包文档；Del 先远后本的理由、null marker 委托 L2 的机制、
// SetWithTTL 双层传导的必要性均在类型与包文档中固化。
type TwoLevelCache[T any] struct {
	local  cache.Cache[T]
	remote cache.CacheAside[T]
	bus    *Bus
	busSub *busSubscription // 本实例自己的订阅（#140：Close 只关自己的）

	// mu 守护 busSub 的建立与注销：运行中重复 Start 幂等（已有订阅不追加），
	// Close 后 busSub 归 nil，再次 Start 建立全新订阅（startOnce 无法表达
	// 「可重复的 once」，Close→Start 重建必须靠状态复位）。
	mu sync.Mutex
	// localCloseOnce 守护 L1 关停（仓规「Close + sync.Once」，2026-11-28
	// 治理波 B1 契约燃尽）：**只包 local.Close 委托段**——L1 的清扫循环是
	// 终态（LocalCache.Close 内部 closeOnce，重启不了），而广播订阅段
	// （busSub）必须保持状态复位以支持 Close→Start 重建（#140，bus_test
	// 钉住），整段 Once 会把「重建后的新订阅」永远留在场外。
	localCloseOnce sync.Once
}

// 编译期接口契约：组合体必须完整满足 CacheAside。
var _ cache.CacheAside[int] = (*TwoLevelCache[int])(nil)

// CachedOption 配置 TwoLevelCache（命名对齐仓内硬规则，避免裸 Option）。
type CachedOption[T any] func(*config[T])

type config[T any] struct {
	bus *Bus
}

// WithBus 挂接失效广播：Del/DelBatch 时向 Redis 频道发布失效消息，
// Start 后订阅循环驱逐本实例（及其他实例）的 L1 副本。多实例部署必备；
// 单实例可不挂。
func WithBus[T any](bus *Bus) CachedOption[T] {
	return func(c *config[T]) { c.bus = bus }
}

// NewTwoLevelCache 创建两级缓存。local/remote 均必填，构造期 nil 检查
// fail-fast（而非首个操作时深层 panic）；remote 必须自带 Source
// （Cache-Aside 回源配置在远端实现上，本类型不重复持有回源函数）。
func NewTwoLevelCache[T any](
	local cache.Cache[T],
	remote cache.CacheAside[T],
	opts ...CachedOption[T],
) (*TwoLevelCache[T], error) {
	if local == nil {
		return nil, errors.New("twolevel: local 不得为 nil")
	}
	if remote == nil {
		return nil, errors.New("twolevel: remote 不得为 nil")
	}
	cfg := config[T]{}
	for _, o := range opts {
		o(&cfg)
	}
	if cfg.bus != nil && cfg.bus.client == nil {
		return nil, errors.New("twolevel: bus 未初始化（NewBus 的 client 不得为 nil）")
	}
	return &TwoLevelCache[T]{local: local, remote: remote, bus: cfg.bus}, nil
}

// Start 建立本实例自己的失效广播订阅（无 bus 时为 no-op；运行中重复调用
// 幂等——重复 Start 不追加订阅，Close 后再 Start 建立全新订阅，互不影响）。
// 调用方负责在应用生命周期内持有 ctx；Close 或 ctx 取消都只停止本实例的
// 订阅——共享同一 Bus 的其他实例不受影响（#140）。
//
// 父 ctx 取消后允许重建（#185）：watcher release 只关订阅、不复位 busSub
// 字段，幂等检查若把僵尸订阅当活订阅，后续 Start 将静默 no-op，L1 失效
// 广播永久死亡且无信号——Start 检测到僵尸订阅即复位并重建。
//
// 注意：订阅错误本身不报错——go-redis 的订阅错误是异步的，Redis 不可达时
// 循环会静默重连（Channel 自带重连）；可观测性靠 Bus 内部日志。
func (c *TwoLevelCache[T]) Start(ctx context.Context) error {
	ctx = contextx.OrBackground(ctx)
	if c.bus == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.busSub != nil {
		if !c.busSub.dead() {
			return nil // 运行中重复 Start 幂等：已有活订阅，不追加
		}
		// 父 ctx 取消 ⇒ watcher 已 release（release 幂等），复位僵尸后重建。
		c.busSub = nil
	}
	s, err := c.bus.acquire(ctx, c.evictLocal)
	if err != nil {
		return err
	}
	c.busSub = s
	return nil
}

// Close 关闭本实例自己的广播订阅（若有；共享同一 Bus 的其他实例不受
// 影响，#140）并透传 L1 的 Close(ctx) error（Once 幂等，重复调用安全；
// L1 不实现 Close 时为 no-op）。
//
// 幂等分层（2026-11-28 治理波 B1 契约燃尽）：广播订阅段走状态复位
// （release 内部 sync.Once + busSub 归 nil，可重复的 once——保 Close→Start
// 重建，#140）；L1 关停段收编组件自身 localCloseOnce（终态，与
// LocalCache.Close 内建 closeOnce 双层守卫，行为等价）。
func (c *TwoLevelCache[T]) Close(ctx context.Context) error {
	ctx = contextx.OrBackground(ctx)
	c.mu.Lock()
	if c.busSub != nil {
		c.busSub.release() // release 内部 sync.Once 幂等，重复 Close 安全
		c.busSub = nil     // 复位：Close 后再 Start 可建立全新订阅（#140）
	}
	c.mu.Unlock()
	var err error
	c.localCloseOnce.Do(func() {
		if lc, ok := c.local.(interface{ Close(context.Context) error }); ok {
			err = lc.Close(ctx)
		}
	})
	return err
}

// evictLocal 广播订阅回调：驱逐本实例 L1 副本（含发布者自身消息，幂等）。
func (c *TwoLevelCache[T]) evictLocal(key string) {
	// 订阅循环生命周期独立于请求 ctx，驱逐用背景上下文
	if err := c.local.Del(context.Background(), key); err != nil {
		// 驱逐失败必须留信号（#168，AGENTS.md「所有 error 禁止 `_` 忽略」）：
		// 本方法是跨实例失效的唯一执行点，静默失败时该实例继续对外提供
		// 陈旧 L1 值、仅靠 TTL 兜底——与 backfillLocal 同口径记 Warn。
		twoLevelLog.Warn("two-level cache local evict failed", "key", key, logx.ErrKey, err)
	}
}

// Get 读穿获取：L1 命中直接返回；L2 命中后回填 L1 并返回。
func (c *TwoLevelCache[T]) Get(ctx context.Context, key string) (*T, error) {
	ctx = contextx.OrBackground(ctx)
	v, err := c.local.Get(ctx, key)
	if err != nil || v != nil {
		return v, err
	}

	v, err = c.remote.Get(ctx, key)
	if err != nil || v == nil {
		return v, err
	}
	c.backfillLocal(ctx, key, v)
	return v, nil
}

// Set 写穿两级（各自使用实现的默认 TTL）。
func (c *TwoLevelCache[T]) Set(ctx context.Context, key string, value *T) error {
	ctx = contextx.OrBackground(ctx)
	if err := c.remote.Set(ctx, key, value); err != nil {
		return err
	}
	return c.local.Set(ctx, key, value)
}

// SetWithTTL 写穿两级，显式 TTL 同时作用于 L1 与 L2（否则 L1 长驻会
// 吞掉显式短 TTL 的过期语义）。
func (c *TwoLevelCache[T]) SetWithTTL(ctx context.Context, key string, value *T, ttl time.Duration) error {
	ctx = contextx.OrBackground(ctx)
	if err := c.remote.SetWithTTL(ctx, key, value, ttl); err != nil {
		return err
	}
	return c.local.SetWithTTL(ctx, key, value, ttl)
}

// Del 双删两级（先远端后本地，理由见包文档）；挂 bus 时发布失效消息
// （best-effort，发布失败由远端实例 TTL 兜底；发布不随调用方 ctx 取消，
// #252）。key 不存在时幂等不报错。
func (c *TwoLevelCache[T]) Del(ctx context.Context, key string) error {
	ctx = contextx.OrBackground(ctx)
	// errors.Join 的参数按从左到右求值：远端先删（见包文档的顺序论证）
	err := errors.Join(c.remote.Del(ctx, key), c.local.Del(ctx, key))
	if c.bus != nil {
		c.bus.publish(ctx, []string{key})
	}
	return err
}

// DelBatch 双删两级（批量口径同 Del，广播同样不随调用方 ctx 取消）。
// 空 keys 为幂等 no-op。
func (c *TwoLevelCache[T]) DelBatch(ctx context.Context, keys ...string) error {
	ctx = contextx.OrBackground(ctx)
	err := errors.Join(c.remote.DelBatch(ctx, keys...), c.local.DelBatch(ctx, keys...))
	if c.bus != nil {
		c.bus.publish(ctx, keys)
	}
	return err
}

// Exists 存在性检查：L1 命中为 true，否则查 L2（L2 的 null marker 计存在）。
func (c *TwoLevelCache[T]) Exists(ctx context.Context, key string) (bool, error) {
	ctx = contextx.OrBackground(ctx)
	ok, err := c.local.Exists(ctx, key)
	if err != nil || ok {
		return ok, err
	}
	return c.remote.Exists(ctx, key)
}

// GetOrLoad 读穿回源：L1 命中直接返回；L1 miss 时 L2 负责回源与 null
// marker 防穿透，拿到真值后回填 L1。Source 返回 (nil, nil) 时透传
// (nil, nil)，L1 不缓存 null。
func (c *TwoLevelCache[T]) GetOrLoad(ctx context.Context, key string) (*T, error) {
	ctx = contextx.OrBackground(ctx)
	v, err := c.local.Get(ctx, key)
	if err != nil || v != nil {
		return v, err
	}

	v, err = c.remote.GetOrLoad(ctx, key)
	if err != nil || v == nil {
		return v, err
	}
	c.backfillLocal(ctx, key, v)
	return v, nil
}

// MGet 跨层批量读：L1 具备批量能力则单次锁区间取回，缺席键交 L2 单次
// 批量（两层都不具备时退化为逐键读），L2 命中逐键回填 L1。缺席语义与
// (nil, nil) 双关一致：不存在与 null marker 一律缺席——L2 的 marker 短路
// 不参与 MGet（纯读），缺席键的消费方应回退 GetOrLoad。
//
// 两条路径对 nil 真值条目同算命中（键进结果 map、值为 nil、不回源 L2），
// 口径与 LocalCache.MGet 一致（data#123）：非批量路径优先经 HitGetter
// （GetEx）的 hit 标志判定；L1 连 HitGetter 也不具备时退化为值非空判定
// （Get 的 (nil, nil) 双关无法区分 nil 真值与 miss，nil 只能当 miss 回源）。
func (c *TwoLevelCache[T]) MGet(ctx context.Context, keys ...string) (map[string]*T, error) {
	ctx = contextx.OrBackground(ctx)
	out := make(map[string]*T, len(keys))
	var misses []string

	if lg, ok := c.local.(cache.BatchGetter[T]); ok {
		l1, err := lg.MGet(ctx, keys...)
		if err != nil {
			return nil, err
		}
		for k, v := range l1 {
			out[k] = v
		}
		for _, k := range keys {
			if _, hit := l1[k]; !hit {
				misses = append(misses, k)
			}
		}
	} else {
		// 命中判定与批量路径同口径（data#123）：hit 而非值非空。
		hg, hasHit := c.local.(cache.HitGetter[T])
		for _, k := range keys {
			var (
				v   *T
				hit bool
			)
			if hasHit {
				var err error
				v, hit, err = hg.GetEx(ctx, k)
				if err != nil {
					return nil, err
				}
			} else {
				var err error
				v, err = c.local.Get(ctx, k)
				if err != nil {
					return nil, err
				}
				hit = v != nil
			}
			if hit {
				out[k] = v
			} else {
				misses = append(misses, k)
			}
		}
	}

	if len(misses) == 0 {
		return out, nil
	}
	l2, err := c.remoteMGet(ctx, misses)
	if err != nil {
		return nil, err
	}
	for k, v := range l2 {
		out[k] = v
		c.backfillLocal(ctx, k, v)
	}
	return out, nil
}

// 编译期能力契约：两级组合体透传批量能力。
var _ cache.BatchGetter[int] = (*TwoLevelCache[int])(nil)

// remoteMGet L2 批量读：远端具备批量能力则单次管道往返，否则逐键退化。
func (c *TwoLevelCache[T]) remoteMGet(ctx context.Context, keys []string) (map[string]*T, error) {
	if bg, ok := c.remote.(cache.BatchGetter[T]); ok {
		return bg.MGet(ctx, keys...)
	}
	out := make(map[string]*T, len(keys))
	for _, k := range keys {
		v, err := c.remote.Get(ctx, k)
		if err != nil {
			return nil, err
		}
		if v != nil {
			out[k] = v
		}
	}
	return out, nil
}

// Refresh 刷新：清 L1 后走 L2 的删除重载（null marker 一并清除），新值回填 L1。
func (c *TwoLevelCache[T]) Refresh(ctx context.Context, key string) (*T, error) {
	ctx = contextx.OrBackground(ctx)
	if err := c.local.Del(ctx, key); err != nil {
		twoLevelLog.Warn("two-level cache refresh local del failed", "key", key, logx.ErrKey, err)
	}

	v, err := c.remote.Refresh(ctx, key)
	if err != nil || v == nil {
		return v, err
	}
	c.backfillLocal(ctx, key, v)
	return v, nil
}

// backfillLocal 回填 L1（best-effort，契约要求失败不阻断返回已取到的
// 数据）。TTL 使用 L1 自身配置的默认策略——L1 比 L2 短寿是两级缓存的
// 预期形态，由构造 LocalCache 时配置。
func (c *TwoLevelCache[T]) backfillLocal(ctx context.Context, key string, v *T) {
	if err := c.local.Set(ctx, key, v); err != nil {
		twoLevelLog.Warn("two-level cache local backfill failed", "key", key, logx.ErrKey, err)
	}
}
