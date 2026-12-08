package cached

import (
	"context"
	"fmt"
	"reflect"
)

// isNilInterface 判定接口值是否为 nil 或 typed nil（内部值属于可 nil 的
// Kind 且反射值为 nil）。typed nil 的接口 `iface != nil` 为 true，普通
// nil 检查放行后在调用方法时才解引用崩溃；构造期 fail-fast 必须用它。
func isNilInterface(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return rv.IsNil()
	}
	return false
}

// BloomChecker 是布隆过滤器的最小接口（redisx.BloomFilter 天然满足，
// 测试可注入 fake）。
//
// Add 的 (bool, error) 签名与 redisx.BloomFilter.Add（BF.ADD）逐字同形
// ——bool 表示「是否为新写入」，本编排不消费该值（只增不减的过滤器对
// 重复 Add 无害）。此前签名是单 error，导致 redisx.BloomFilter 实际
// **不满足**本接口（README 装配示例编译不过），每个消费方被迫自写适配
// 层——与「天然满足」的声明正好相反。
type BloomChecker interface {
	// Exists 判断元素"可能存在"（true 含误判）或"绝对不存在"（false 可信）。
	Exists(ctx context.Context, item string) (bool, error)
	// Add 写入元素（只增不减）。bool 返回「是否为新写入」，消费方可忽略。
	Add(ctx context.Context, item string) (bool, error)
}

// BloomMAdder 是布隆过滤器的可选批量能力（redisx.BloomFilter 的 MAdd
// 天然满足）：一次往返写入一批元素。BloomChecker 刻意不含它以保持最小
// 接口——bloomAdd 运行时经类型断言探测，具备则批量、否则退化为逐个
// Add（#187：批量创建路径 N 次 Redis 往返收敛为 1 次）。
type BloomMAdder interface {
	// MAdd 批量写入元素（只增不减）。
	MAdd(ctx context.Context, items ...string) ([]bool, error)
}

// BloomMExister 是布隆过滤器的可选批量探测能力（redisx.BloomFilter 的
// MExists 天然满足）：一次往返判断一批元素的「可能存在/绝对不存在」。
//
// 与 BloomMAdder 同模式：BloomChecker 刻意不含它以保持最小接口——运行时
// 经类型断言探测，具备则批量、否则退化为逐个 Exists（data#408：批量点读
// 路径的 BF.EXISTS 往返数从 N 收敛为 1）。
type BloomMExister interface {
	// MExists 批量判断元素：true = 可能存在（含误判），false = 一定不存在。
	MExists(ctx context.Context, items ...string) ([]bool, error)
}

// WithBloomFilter 开启布隆防穿透前置门（可选件）：GetByID 回源前先问
// bloom，判定"绝对不存在"的 ID 直接走 null marker，仓储零调用——
// 在 null marker 之前再挡掉一层恶意 ID 扫描。
//
// ⚠️ 启用前提（违反会造成"数据消失"级事故）：
//   - **所有写入必须走本装饰器**（Create 时自动 Add 新 ID）——旁路写入
//     的 ID 不在 bloom 里，点读会被误判为不存在；且 bloom 只增不减、旁路
//     写入不触发任何补录账本，**该行不是「窗口内不可见」而是永久
//     ErrNotFound**（null marker 到期后重新问 bloom，仍判不存在），只能
//     全量预热修复。确实无法约束旁路写入时请开启 WithBloomVerifyOnMiss
//     （未命中回源确认一次 + 异步补录，用防穿透换正确性）；
//   - **存量数据必须预热**（部署前把既有 ID 全量 MAdd）；
//   - **实体 ID 必须可解析**（WithID 注入，或 GetID() 方法 / 名为 "ID" 的
//     可导出字段缺省探测命中）——否则 Create 拿不到 ID、新实体永不进
//     bloom，点读恒判「不存在」且无自愈；该组合构造期 fail-fast（#210）；
//   - ID 空间应当单调递增（自增主键天然满足）——bloom 只增不减，删除
//     不摘除，误判只会放行仓储（正确，只是少省一次查询），绝不会反向。
//
// # 补录账本的进程内边界（data#299）
//
// bloomAdd 写失败时把元素记进 bloomPending 并在本进程内降级前置门（#224）
// ——**账本只在内存里**：若补录失败后进程重启，pending 丢失，漏录 ID 不在
// bloom 里且再也等不到「下一次成功补录合并重放」，旧行会被永久判
// ErrNotFound（数据消失级、无告警，只能全量预热修复）。同理，旁路写入
// （不经过本装饰器）从不产生账本信号。需要跨重启的正确性时二选一：
// 全量预热作为部署/恢复流程的一部分，或开启 WithBloomVerifyOnMiss。
//
// bloom 读失败 fail-open 放行仓储（fail-closed 会错杀真数据，绝不接受）；
// 读写异常均经 WithOnError 上报（op="bloom"）。
//
// bf 为 nil 或 **typed nil**（接口非 nil、内部指针为 nil，如
// `var f *redisx.BloomFilter; WithBloomFilter(f)`）时构造期 panic：
// typed nil 会让 cfg.bloom != nil 的构造期检查通过，首个点读在
// bloomGate/Exists 处 nil 解引用崩溃——距装配点远且无现场（F10）。
func WithBloomFilter[T any, ID comparable](bf BloomChecker) CachedOption[T, ID] {
	if isNilInterface(bf) {
		panic("cached: WithBloomFilter 的 bf 不得为 nil（含 typed-nil：接口非 nil、内部指针为 nil）——否则首个点读在 bloomGate 处 nil 解引用，装配期即拒绝")
	}
	return func(c *config[T, ID]) { c.bloom = bf }
}

// WithBloomVerifyOnMiss 开启「bloom 判不存在时的一次仓储校验」：不再直接
// 走 null marker，而是回源 GetByID 确认一次——行确实存在（补录失败后
// 进程重启、或旁路写入从未 Add）则读到并异步补录 bloom，避免旧行被永久
// 判 ErrNotFound；行不存在时照常返回 (nil, nil) 写 null marker。
//
// 代价：对**真正不存在**的 ID（恶意扫描）不再享受 bloom 的零仓储调用——
// 每次缓存/null marker 未命中都要多打一次库，即「牺牲部分防穿透换正确性」。
// 默认关闭（防穿透优先）；无法保证全量预热或不能接受漏录后永久误杀时
// 开启。异步补录与 bloomAdd 同语义（失败进进程内账本、下次成功补录重放），
// 且本选项保证即使账本随重启丢失，下一次点读仍会重新做仓储校验。
func WithBloomVerifyOnMiss[T any, ID comparable]() CachedOption[T, ID] {
	return func(c *config[T, ID]) { c.bloomVerifyOnMiss = true }
}

// bloomItem 实体 ID 的 bloom 元素形态（实体类型专享 bloom 实例，元素即
// ID 键段字符串，与缓存键同一编解码；跨类型复用同一 bloom 会导致键空间
// 互串）。
//
// **刻意不按作用域切分**：bloom 只回答"可能存在/绝对不存在"（提示器），
// **不缓存数据** ⇒ 跨租户共享元素不会造成数据泄漏（判"可能存在"只是多查
// 一次仓储，判"绝对不存在"也只是少查一次）。而按作用域切分会让**每个租户
// 各自承担存量预热义务**（见 WithBloomFilter 的预热要求）⇒ 放大"误判不
// 存在"的风险（某租户的存量行没进它自己的 bloom ⇒ 点读被 gate 成 NotFound）。
//
// 真正需要按作用域隔离的是**缓存键**（null marker 落在其中），那由
// WithScopeKey 保证。
//
// 元素含 ':' 无害（#285）：bloom 元素是单段等值比较、不参与键拼接，
// #285 的段校验只约束进缓存键的路径（见 encodeIDSegment）。
func (r *CachedRepository[T, ID]) bloomItem(id ID) string {
	return r.encodeID(id)
}

// bloomGate 点读回源前置门：返回 gated=true 表示 bloom 判定"绝对不存在"
// （调用方直接走 null marker）；"可能存在"或读失败（fail-open）均放行仓储。
//
// #224 降级：曾有补录写失败（bloomPending 非空）时整个前置门 fail-open
// 直查库——漏录的 ID 在 bloom 里是「绝对不存在」，继续按前置门拦截会把
// 已落库的行判成 ErrNotFound（数据消失级）。降级期只损失一层防穿透，
// 正确性无损；**同一进程内**下次成功补录（bloomAdd 合并重放 pending）自动
// 恢复。账本随进程重启丢失（data#299），跨重启的正确性见
// WithBloomVerifyOnMiss 与 WithBloomFilter 的边界说明。
func (r *CachedRepository[T, ID]) bloomGate(ctx context.Context, id ID) bool {
	if r.cfg.bloom == nil {
		return false
	}
	if r.bloomDown.Load() {
		return false // #224：补录账本非空，bloom 不可信，直查库
	}
	// 批量探测结果优先（data#408）：批量点读路径已用一次 MEXISTS 给出判定
	// ⇒ 不再逐 ID 付一次 BF.EXISTS 往返。语义与逐个 Exists **逐字一致**：
	// 「可能存在」放行仓储、「绝对不存在」进 null marker 前置门；本批没探测
	// 过的 ID（known=false）照旧走逐个 Exists。
	if v := bloomVerdictFrom(ctx); v != nil {
		if exists, known := v(r.bloomItem(id)); known {
			return !exists
		}
	}
	exists, err := r.cfg.bloom.Exists(ctx, r.bloomItem(id))
	if err != nil {
		r.report(ctx, "bloom", nil, err)
		return false
	}
	return !exists
}

// bloomVerdictKey 是「bloom 批量探测结果」的 ctx 载体键（data#408）。
//
// 为什么走 ctx：SourceFunc 的签名只有 (ctx, key)，批量判定要在 source
// 内部的 bloomGate 被看到，只能随 ctx 传递（缓存后端把 GetOrLoad 收到的
// ctx 原样传给 SourceFunc）。载体是**只读**判定函数，并发调用安全。
type bloomVerdictKey struct{}

// bloomVerdict 按 bloom 元素（bloomItem）取判定：exists=true 表示「可能
// 存在」，known=false 表示本批没探测过这个元素（调用方退回逐个 Exists）。
//
// 键用 bloom 元素字符串而非 ID：bloomVerdict 是**包级**类型（不带类型参数），
// 而 bloom 判定本就以元素为对象（bloomItem(id)）——两侧同源。
type bloomVerdict func(item string) (exists bool, known bool)

// withBloomVerdict 把批量判定挂到 ctx 上（ctx 为 nil 时用 Background 兜底）。
func withBloomVerdict(ctx context.Context, v bloomVerdict) context.Context {
	if v == nil {
		return ctx
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, bloomVerdictKey{}, v)
}

// bloomVerdictFrom 取 ctx 上的批量判定（无则 nil）。
func bloomVerdictFrom(ctx context.Context) bloomVerdict {
	if ctx == nil {
		return nil
	}
	v, _ := ctx.Value(bloomVerdictKey{}).(bloomVerdict)
	return v
}

// bloomBatchProbe 批量探测一批元素的 bloom 判定（data#408）。
//
// 返回 (verdict, ok)：ok=false 表示本批探测不可用（未开 bloom / 补录账本
// 非空致 bloom 不可信 / 后端无 MExists 能力 / 探测失败）⇒ 调用方逐个退化，
// 行为与本改动前逐字一致。
//
// 失败方向：**不短路**（fail-open）。bloom 误判「绝对不存在」会把真数据挡
// 在门外（数据消失级），宁可多付 N 次 BF.EXISTS 往返也不能错杀。
//
// 探测范围：pending 批（缓存未命中的 ID）。已命中的 ID 不进批——它们不回源、
// 根本不会问 bloom。
func (r *CachedRepository[T, ID]) bloomBatchProbe(ctx context.Context, ids []ID) (bloomVerdict, bool) {
	if r.cfg.bloom == nil || len(ids) == 0 {
		return nil, false
	}
	if r.bloomDown.Load() {
		return nil, false // #224：补录账本非空，bloom 不可信
	}
	me, ok := r.cfg.bloom.(BloomMExister)
	if !ok {
		return nil, false // 后端无批量探测能力 ⇒ 逐个 Exists
	}
	items := make([]string, 0, len(ids))
	for _, id := range ids {
		items = append(items, r.bloomItem(id))
	}
	exists, err := me.MExists(ctx, items...)
	if err != nil {
		r.report(ctx, "bloom", nil, err)
		return nil, false
	}
	if len(exists) != len(ids) {
		r.report(ctx, "bloom", nil, fmt.Errorf(
			"cached: bloom MExists 返回 %d 项，期望 %d 项", len(exists), len(ids)))
		return nil, false
	}
	verdict := make(map[string]bool, len(items))
	for i, item := range items {
		verdict[item] = exists[i]
	}
	return func(item string) (bool, bool) {
		e, known := verdict[item]
		return e, known
	}, true
}

// bloomAdd 把新 born 的实体 ID 写入 bloom（best-effort，失败上报不阻断）。
// 在 Create / BatchCreate 与事务提交路径调用（Update/Delete 不动 bloom——
// 只增不减的过滤器对已存在元素重复 Add 无害但对语义无益）。
//
// **调用顺序契约（F2）：必须在 invalidate 之前**。失效会先删缓存条目再
// 让查询版本脱离，若 bloom 尚未登记该 ID，两者之间的点读会被 bloomGate
// 判「绝对不存在」并写下 null marker；补录完成后 marker 仍活到 NullTTL，
// 已落库的新行持续 ErrNotFound。先补录再失效让窗口内的 miss 回源（存在
// 性已登记），且失效会清掉窗口内可能写下的 marker。bloomAdd 失败不阻止
// 后续 invalidate（失败方向安全：缓存失效优先）。
//
// 后端具备 BloomMAdder 批量能力时一次往返写入全部元素，否则退化为逐个
// Add（#187：BatchCreate N 个实体不该付 N 次 Redis 往返）。
//
// 与 invalidate 同理用 WithoutCancel 派生 ctx（#141）：写已提交后再补录
// bloom 不受请求取消殃及。
//
// #224 失败语义（此前注释把方向写反了——不是「多打 DB 的性能退化」）：
// 漏录会让后续点读把**已落库的行**误判为「绝对不存在」直接走 null marker
// 拒读（数据消失级正确性事故），且 bloom 只增不减、Create 是唯一补录点，
// 一次失败即永久缺失、无限期轮转不自愈。现在：
//   - 写失败 ⇒ 本批元素全部进 bloomPending 账本，置 bloomDown 降级快照
//     （bloomGate 随即 fail-open 直查库，正确性由读侧兜住）；
//   - 下一次 bloomAdd 成功 ⇒ 本批与账本合并为一批重放，成功后清账本、
//     恢复前置门——Redis 恢复后的首次写入即自愈，无需显式重试循环
//     （**仅同一进程**：账本不持久化，进程重启后 pending 丢失，只能靠
//     全量预热或 WithBloomVerifyOnMiss 兜底，见 data#299）；
//   - 并发安全：网络往返在 bloomMu 外（Create 的补录段不互相阻塞），
//     账本读改在锁内，且**只删自己本批覆盖的元素**——并发批次的失败项
//     不会被别人的成功误清。
func (r *CachedRepository[T, ID]) bloomAdd(ctx context.Context, ids []ID) {
	if r.cfg.bloom == nil || len(ids) == 0 {
		return
	}
	ctx = context.WithoutCancel(ctx)
	items := make([]string, 0, len(ids))
	for _, id := range ids {
		items = append(items, r.bloomItem(id))
	}

	// 合并上轮漏录账本（重复 Add 对只增不减的 bloom 无害）。
	r.bloomMu.Lock()
	if r.bloomPending == nil {
		r.bloomPending = make(map[string]struct{})
	}
	for p := range r.bloomPending {
		items = append(items, p)
	}
	r.bloomMu.Unlock()

	err := r.bloomMAdd(ctx, items)
	r.bloomMu.Lock()
	defer r.bloomMu.Unlock()
	if err != nil {
		r.report(ctx, "bloom", nil, err)
		for _, item := range items {
			r.bloomPending[item] = struct{}{}
		}
		r.bloomDown.Store(true)
		return
	}
	// 成功：只清本批覆盖的元素（并发批次的失败项保留），账本空则恢复前置门。
	for _, item := range items {
		delete(r.bloomPending, item)
	}
	r.bloomDown.Store(len(r.bloomPending) > 0)
}

// bloomMAdd 按后端能力批量或逐个写入。
func (r *CachedRepository[T, ID]) bloomMAdd(ctx context.Context, items []string) error {
	if ma, ok := r.cfg.bloom.(BloomMAdder); ok {
		_, err := ma.MAdd(ctx, items...)
		return err
	}
	for _, item := range items {
		if _, err := r.cfg.bloom.Add(ctx, item); err != nil {
			return err // #224：任一失败整批进账本（宁可多补不可漏补）
		}
	}
	return nil
}
