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

	// guard 是 L1 的世代守卫能力（2026-12-02 第七轮审计·数据族 条目 1；
	// pkg/cache InvalidationGuard 能力接口）：构造期强制要求并断言，保证
	// 非 nil——backfillLocal 用「回填前快照 → 条件写入」代替裸 Set，L2
	// 读/回源期间 L1 该 key 被 Del/覆盖写（写后失效、广播驱逐、其他实例的
	// 失效）时放弃回填，旧值不复活整个 L1 TTL 窗口。不实现该能力的 local
	// 在 NewTwoLevelCache 构造期返回 error 拒绝（不再退回裸 Set）。
	guard cache.InvalidationGuard[T]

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
	// localCloseErr 缓存首次 L1 Close 的结果（对齐 redisx.Client.Close 口径）：
	// sync.Once 只执行一次委托，错误必须保留给每次 Close 的调用方，不能只
	// 存在于首次调用的局部变量里（否则二次 Close 恒返回 nil 吞掉首次错误）。
	localCloseErr error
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
// fail-fast（而非首个操作时深层 panic）；local 必须实现
// cache.InvalidationGuard[T]（如 pkg/cache.LocalCache），否则构造期返回
// error——L1 回填世代守卫缺能力会退回裸 Set，存在旧值复活整个 L1 TTL
// 的竞态窗口，这里不再静默接受该退化。remote 必须自带 Source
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
	guard, ok := local.(cache.InvalidationGuard[T])
	if !ok {
		return nil, errors.New("twolevel: local 必须实现 cache.InvalidationGuard 世代守卫能力（如 pkg/cache.LocalCache）——缺失时 L1 回填无法防止在途旧值复活已失效键")
	}
	c := &TwoLevelCache[T]{local: local, remote: remote, bus: cfg.bus, guard: guard}
	return c, nil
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
//
// 僵尸订阅的判定口径（两条，别混）：Start 的幂等检查只认「父 ctx 已取消」
// （dead()），这是**订阅自身**结束的情形；「父 redis client 已关闭」是另一
// 种死亡——订阅循环还活着、但底层连接池已死，重连必然失败，Start 的检查
// 看不出来。该情形由 Bus 的健康探测兜底（data#409）：定期 PING，失败即
// Warn（父 client 已关闭时是「订阅永久死亡」档），**不自愈**——连接池已死
// 时重订阅同样失败，真正的修复是关闭顺序（见 Close 的硬契约）。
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
// ⚠️ **关闭顺序硬契约（data#409）**：本方法必须**先于**底层 redis client 的
// Close() 调用（或由父 ctx 取消驱动订阅收尾）。go-redis 的 PubSub 持独立
// 连接、**不随**父 client.Close() 关闭：关闭顺序倒置（宿主先关 client、
// twolevel 后关）时，订阅循环在后台静默重连失败——L1 跨实例失效广播
// **永久死亡**，各实例的陈旧 L1 值存活整个 L1 TTL，观测面只剩健康探测的
// 一条 Warn（不再有逐条驱逐信号）。这不是「降级」，是失效广播静默消失。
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
	c.localCloseOnce.Do(func() {
		if lc, ok := c.local.(interface{ Close(context.Context) error }); ok {
			c.localCloseErr = lc.Close(ctx)
		}
	})
	return c.localCloseErr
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

// l1Read 是两级的 L1 单键命中判定（Get / GetOrLoad 共用）：返回 (值, 是否
// 命中真值条目, err)，nil 真值条目算命中（hit=true、value=nil）。
//
// 探测顺序 HitGetter(GetEx) 优先于 cache.GetExOrGet（data#474）：
// GetExOrGet 先探 PeekGetter（LocalCache.Peek），而 Peek 是**非删除式**读
// ——读过期条目时不删除（留给 stale-if-error 兜底）。twolevel 的读路径不再
// 调 local.Get ⇒ 过期 L1 条目在 NoBackgroundSweep 下只剩 Sweep/容量淘汰可
// 回收，内存随历史 key 单调增长。GetEx 与 Peek 的命中语义逐字一致（nil 真值
// 命中、LRU 提升、CloneOnRead），差异只在过期条目走 getEntry 的双检路径
// 惰性删除。L1 不实现 HitGetter 时退回 cache.GetExOrGet 的既有探测顺序。
func l1Read[T any](ctx context.Context, local cache.Cache[T], key string) (*T, bool, error) {
	if hg, ok := local.(cache.HitGetter[T]); ok {
		return hg.GetEx(ctx, key)
	}
	return cache.GetExOrGet(ctx, local, key)
}

// Get 读穿获取：L1 命中直接返回；L2 命中后回填 L1 并返回。回填带世代守卫
// （见 backfillLocal）——快照在 L2 读之前捕获，L2 读期间 L1 被失效时放弃。
//
// L1 命中判定走 l1Read（HitGetter 的 hit 标志优先，过期条目读路径惰性删除
// ——data#474）：显式 Set(nil) 的 nil 真值条目是命中（返回 (nil, nil) 且不
// 回源 L2），不再像旧实现用 v != nil 把 nil 真值误判成 miss。与 MGet 的 nil
// 命中口径一致。
func (c *TwoLevelCache[T]) Get(ctx context.Context, key string) (*T, error) {
	ctx = contextx.OrBackground(ctx)
	v, hit, err := l1Read(ctx, c.local, key)
	if err != nil || hit {
		return v, err
	}

	snap := c.snapshotLocal(ctx, key)
	v, err = c.remote.Get(ctx, key)
	if err != nil || v == nil {
		return v, err
	}
	c.backfillLocal(ctx, snap, key, v)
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
//
// 回填带世代守卫（2026-12-02 第七轮审计·数据族 条目 1）：快照在 L2 回源
// **之前**捕获——L2 回源（Source 执行）期间 L1 该 key 被 Del（写后失效或
// 广播驱逐）时，回填经 InvalidationGuard.SetIfUnchanged 放弃，旧值不再
// 灌进 L1（此前裸 Set 会把「L2 回填已被守卫正确放弃」的旧值复活整个
// L1 TTL 窗口：L1 命中短路 L2，bus 驱逐也不会再来）。
//
// L2 在场复核（F3）：L2 侧回填守卫只保护 L2——Source 执行期间其他实例
// 只失效了 L2（旁路 Del / 本实例广播未覆盖），L2 正确放弃回填并**返回
// Source 旧值**，组合层若照常灌 L1，旧值同样存活整个 L1 TTL 且 L2 已无
// 该键（后续 bus 驱逐不会再来）。因此 L1 回填后再向 L2 探测一次存在性：
// 不存在则撤销本次 L1 回填（local.Del）并照常返回已取到的值——本次读的
// 返回值语义不变，被约束的是缓存。探测只发生在「L1 miss → L2 返回真值」
// 路径；L1 命中零额外开销。L2 null marker 也算存在（Exists 口径），
// 负缓存不受影响。探测失败按「存在」处理（无法确认缺失时不误删）。
func (c *TwoLevelCache[T]) GetOrLoad(ctx context.Context, key string) (*T, error) {
	ctx = contextx.OrBackground(ctx)
	// L1 命中判定与 Get/MGet 同口径（l1Read 的 hit 标志）：显式 nil 真值
	// 条目是命中，不得回源 L2 / 触发 Source；过期 L1 条目读路径惰性删除
	// （data#474）。
	v, hit, err := l1Read(ctx, c.local, key)
	if err != nil || hit {
		return v, err
	}

	snap := c.snapshotLocal(ctx, key)
	v, err = c.remote.GetOrLoad(ctx, key)
	if err != nil || v == nil {
		return v, err
	}
	c.backfillLocalChecked(ctx, snap, key, v)
	return v, nil
}

// MGet 跨层批量读：L1 具备批量能力则单次锁区间取回，缺席键交 L2 单次
// 批量（两层都不具备时退化为逐键读），L2 命中逐键回填 L1。缺席语义与
// (nil, nil) 双关一致：不存在与 null marker 一律缺席——L2 的 marker 短路
// 不参与 MGet（纯读），缺席键的消费方应回退 GetOrLoad。
//
// 两条路径对 nil 真值条目同算命中（键进结果 map、值为 nil、不回源 L2），
// 口径与 LocalCache.MGet 一致（data#123）：L1 批量读统一委托
// cache.MGetExOrMGet（探测顺序 BatchGetter → BatchHitGetter → 逐键
// GetExOrGet，pkg v0.90.0，pkg#839）——本仓手写的批量/非批量双分支退役；
// L1 连 HitGetter 也不具备时退化口径与 GetExOrGet 一致（值非空才算命中）。
func (c *TwoLevelCache[T]) MGet(ctx context.Context, keys ...string) (map[string]*T, error) {
	ctx = contextx.OrBackground(ctx)
	out := make(map[string]*T, len(keys))
	var misses []string

	l1, err := cache.MGetExOrMGet(ctx, c.local, keys...)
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

	if len(misses) == 0 {
		return out, nil
	}
	// L2 批量读之前逐 miss key 捕获 L1 世代快照（回填守卫的输入，
	// 与单键 Get/GetOrLoad 同一时序纪律）。
	snaps := make(map[string]l1Snapshot, len(misses))
	for _, k := range misses {
		snaps[k] = c.snapshotLocal(ctx, k)
	}
	l2, err := c.remoteMGet(ctx, misses)
	if err != nil {
		return nil, err
	}
	for k, v := range l2 {
		out[k] = v
		c.backfillLocal(ctx, snaps[k], k, v)
	}
	return out, nil
}

// 编译期能力契约：两级组合体透传批量能力。
var _ cache.BatchGetter[int] = (*TwoLevelCache[int])(nil)

// remoteMGet L2 批量读：委托 cache.MGetExOrMGet 批量能力探测单源（pkg
// v0.90.0，pkg#839：BatchGetter → BatchHitGetter → 逐键 GetExOrGet）——
// 远端具备批量能力则单次管道往返，否则逐键退化；nil 真值命中同算命中
// （2026-12-02 第七轮审计·数据族 条目 4d 的口径随单源保留）。
func (c *TwoLevelCache[T]) remoteMGet(ctx context.Context, keys []string) (map[string]*T, error) {
	return cache.MGetExOrMGet(ctx, c.remote, keys...)
}

// Refresh 刷新：清 L1 后走 L2 的删除重载（null marker 一并清除），新值回填 L1。
// 世代快照在 local.Del **之后**捕获——Del 是刷新自身的一部分（推进世代），
// 先捕后删会让本次刷新的回填永远被自己的 Del 放弃。快照之后 remote.Refresh
// 的回源期间 L1 该 key 再被 Del（写后失效/广播驱逐）时，回填照常放弃。
//
// L2 在场复核与 GetOrLoad 同口径（F3）：L2 回源期间其他实例只删了 L2
// （本实例广播未覆盖）时，L2 回填守卫放弃落盘却仍返回 Source 旧值——L1
// 不得因此持有该旧值，回填后复核 L2 不存在即撤销 L1 写入。
func (c *TwoLevelCache[T]) Refresh(ctx context.Context, key string) (*T, error) {
	ctx = contextx.OrBackground(ctx)
	if err := c.local.Del(ctx, key); err != nil {
		twoLevelLog.Warn("two-level cache refresh local del failed", "key", key, logx.ErrKey, err)
	}

	snap := c.snapshotLocal(ctx, key)
	v, err := c.remote.Refresh(ctx, key)
	if err != nil || v == nil {
		return v, err
	}
	c.backfillLocalChecked(ctx, snap, key, v)
	return v, nil
}

// l1Snapshot 是 backfillLocal 的世代守卫输入：快照捕获成功时，回填走
// 「世代未变才写」；快照捕获失败放弃本次回填（宁缺不错）。
type l1Snapshot struct {
	gen    cache.Generation // usable 时有意义
	usable bool             // GenerationSnapshot 捕获成功
}

// snapshotLocal 捕获 L1 世代快照（backfillLocal 的守卫输入）。调用时序：
// 必须在 L2 读/回源**之前**（Get/GetOrLoad/MGet），或刷新自身的 local.Del
// **之后**（Refresh）——见各自方法注释。
func (c *TwoLevelCache[T]) snapshotLocal(ctx context.Context, key string) l1Snapshot {
	gen, err := c.guard.GenerationSnapshot(ctx, key)
	if err != nil {
		// 快照失败（远端实现可能的 IO 错误；内存实现恒 nil）：无法判定
		// 世代 ⇒ 本次守卫回填放弃——不写比写旧值安全，下次读重新走 L2。
		twoLevelLog.Warn("two-level cache generation snapshot failed", "key", key, logx.ErrKey, err)
		return l1Snapshot{}
	}
	return l1Snapshot{gen: gen, usable: true}
}

// backfillLocal 回填 L1（best-effort，契约要求失败不阻断返回已取到的
// 数据）。TTL 使用 L1 自身配置的默认策略——L1 比 L2 短寿是两级缓存的
// 预期形态，由构造 LocalCache 时配置。
//
// 世代守卫（2026-12-02 第七轮审计·数据族 条目 1，pkg/cache InvalidationGuard）；
// 构造期已强制 local 实现该能力（无裸 Set 退化路径）。snap.usable 时经
// SetIfUnchanged 条件写入——L2 读/回源期间 L1 该 key 被 Del/覆盖写（写后
// 失效、广播驱逐、其他实例失效）时世代已推进，放弃回填。组合层的两级
// 竞态形态：L2 的回填守卫正确放弃后，旧值若仍被灌进 L1，L1 命中短路 L2，
// 陈旧值存活整个 L1 TTL 且 bus 驱逐不会再来——本守卫封死该形态（回归见
// l1_guard_test.go）。
//
// 快照捕获失败（!snap.usable）放弃本次回填：宁缺不错，下次读重新走 L2 自愈。
func (c *TwoLevelCache[T]) backfillLocal(ctx context.Context, snap l1Snapshot, key string, v *T) {
	if !snap.usable {
		return
	}
	written, err := c.guard.SetIfUnchanged(ctx, key, v, snap.gen)
	if err != nil {
		twoLevelLog.Warn("two-level cache guarded backfill failed", "key", key, logx.ErrKey, err)
		return
	}
	if !written {
		twoLevelLog.Debug("two-level cache backfill skipped: L1 invalidated during L2 read", "key", key)
	}
}

// backfillLocalChecked 在回填 L1 后复核 L2 是否仍有该 key（F3）；L2 已
// 无该键（其他实例在 Source 执行期间只失效了 L2、或 L2 回填守卫放弃落盘）
// 时撤销本次 L1 写入——否则 Source 旧值会存活整个 L1 TTL，而 L2 已空、
// 后续广播驱逐不会再来。本次读的返回值不受影响（调用方照常拿到 Source
// 产物），被约束的是缓存。
//
// 探测使用 Cache 接口既有的 Exists（null marker 计存在，负缓存不受影响）；
// 每个「L1 miss → L2 返回真值」路径一次额外往返。探测失败按「存在」处理：
// 无法确认缺失时不误删刚回填的值（L2 故障期的正确性由读降级承担）。
func (c *TwoLevelCache[T]) backfillLocalChecked(ctx context.Context, snap l1Snapshot, key string, v *T) {
	c.backfillLocal(ctx, snap, key, v)
	ok, err := c.remote.Exists(ctx, key)
	if err != nil {
		twoLevelLog.Warn("two-level cache remote presence probe failed", "key", key, logx.ErrKey, err)
		return
	}
	if ok {
		return
	}
	if err := c.local.Del(ctx, key); err != nil {
		twoLevelLog.Warn("two-level cache local drop after remote miss failed", "key", key, logx.ErrKey, err)
		return
	}
	twoLevelLog.Debug("two-level cache backfill dropped: L2 no longer holds key", "key", key)
}
