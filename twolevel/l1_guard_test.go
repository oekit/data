package twolevel_test

// L1 回填世代守卫回归（2026-12-02 第七轮审计·数据族 条目 1）：
//
// 缺陷形态：两级组合层的 L1 回填是裸 Set——L2 的回填守卫（redisx#303 Lua
// 代数比对）在「Source 执行期间 L2 侧失效」时正确放弃，但 twolevel 仍把
// 调用方拿到的旧值 Set 进 L1：L1 命中短路 L2，陈旧值存活整个 L1 TTL，且
// 本次失效的 bus 驱逐已经过去、不会再来。
//
// 修法：L2 读/回源之前捕获 L1 世代快照（pkg/cache InvalidationGuard 可选
// 能力，构造期类型断言探测），回填改 SetIfUnchanged 条件写入——L2 读/回源
// 期间 L1 该 key 被 Del（写后失效/广播驱逐）时放弃回填。
//
// 全部用 channel 同步时序（Source 进入/放行），不 sleep，-race 下稳定。

import (
	"context"
	"sync"
	"testing"
	"time"

	datacache "github.com/oekit/data/cache"
	"github.com/oekit/data/twolevel"
)

// newGuardedL1 构造带世代守卫能力的真 L1（LocalCache）。
// NoBackgroundSweep：守卫语义不依赖清扫协程（goroutine 计数无涉，纯卫生）。
func newGuardedL1(t *testing.T) *datacache.LocalCache[int] {
	t.Helper()
	local := datacache.NewLocalCache(datacache.LocalConfig[int]{
		TTL:               time.Minute,
		NoBackgroundSweep: true,
	})
	t.Cleanup(func() { _ = local.Close(context.Background()) })
	return local
}

// gatedResult 承载一次在途 GetOrLoad/Refresh 的结果。
type gatedResult struct {
	v   *int
	err error
}

// runGated 在独立 goroutine 里跑 fn，返回结果 channel（Source 放行后收取）。
func runGated(fn func() (*int, error)) <-chan gatedResult {
	ch := make(chan gatedResult, 1)
	go func() {
		v, err := fn()
		ch <- gatedResult{v: v, err: err}
	}()
	return ch
}

// TestTwoLevelGetOrLoad_DelDuringSourceDoesNotResurrectL1 审计要求的确定性
// 回归：Del 落在 Source 执行中 ⇒ 旧值不复活进 L1（修复前裸 Set 会把 Source
// 在失效前取到的旧值灌回 L1，存活整个 L1 TTL 且 bus 驱逐不会再来）。
func TestTwoLevelGetOrLoad_DelDuringSourceDoesNotResurrectL1(t *testing.T) {
	ctx := context.Background()
	local := newGuardedL1(t)

	entered := make(chan struct{})
	release := make(chan struct{})
	var events []string
	// Source 先取数（DB 查询发生在放行之前）再阻塞——放行前主测 goroutine
	// 完成 twolevel.Del（写后失效），制造「Source 拿的是失效前旧值、返回
	// 发生在失效之后」的竞态窗口。
	source := func(ctx context.Context, key string) (*int, error) {
		v := 1 // 失效前的旧值
		close(entered)
		<-release
		return &v, nil
	}
	remote := newFakeRemote(&events, source)

	c, err := twolevel.NewTwoLevelCache[int](local, remote)
	if err != nil {
		t.Fatalf("NewTwoLevelCache: %v", err)
	}

	res := runGated(func() (*int, error) { return c.GetOrLoad(ctx, "k") })
	<-entered // 快照已捕获、L2 已 miss、Source 执行中

	if err := c.Del(ctx, "k"); err != nil { // 写后失效：双删两级
		t.Fatalf("Del: %v", err)
	}
	close(release) // 放行 Source（返回失效前旧值）

	got := <-res
	if got.err != nil {
		t.Fatalf("GetOrLoad: %v", got.err)
	}
	// 本次读拿到的仍是 Source 产物（读已发生，pkg/cache 契约：取到的值仍
	// 返回给调用方）——被守卫约束的是缓存，不是调用方。
	if got.v == nil || *got.v != 1 {
		t.Fatalf("GetOrLoad 应返回 Source 产物，got (%v, %v)", got.v, got.err)
	}
	if v, err := local.Get(ctx, "k"); err != nil || v != nil {
		t.Fatalf("Del 在 Source 执行中 ⇒ L1 不得复活旧值（守卫回填必须放弃），got (%v, %v)", v, err)
	}
}

// TestTwoLevelRefresh_DelDuringSourceDoesNotResurrectL1 Refresh 路径同款回归：
// 快照在刷新自身的 local.Del 之后捕获，Source 执行期间再来的 Del 同样放弃
// 回填——L1 保持空，下次读重新走 L2。
func TestTwoLevelRefresh_DelDuringSourceDoesNotResurrectL1(t *testing.T) {
	ctx := context.Background()
	local := newGuardedL1(t)

	entered := make(chan struct{})
	release := make(chan struct{})
	var events []string
	source := func(ctx context.Context, key string) (*int, error) {
		v := 1 // 旧值（相对 Source 放行后的 Del 而言）
		close(entered)
		<-release
		return &v, nil
	}
	remote := newFakeRemote(&events, source)

	c, err := twolevel.NewTwoLevelCache[int](local, remote)
	if err != nil {
		t.Fatalf("NewTwoLevelCache: %v", err)
	}

	res := runGated(func() (*int, error) { return c.Refresh(ctx, "k") })
	<-entered // 刷新已清 L1、快照已捕获、remote.Refresh 的 Source 执行中

	if err := c.Del(ctx, "k"); err != nil { // Source 执行期间的写后失效
		t.Fatalf("Del: %v", err)
	}
	close(release)

	got := <-res
	if got.err != nil {
		t.Fatalf("Refresh: %v", got.err)
	}
	if got.v == nil || *got.v != 1 {
		t.Fatalf("Refresh 应返回 Source 产物，got (%v, %v)", got.v, got.err)
	}
	if v, err := local.Get(ctx, "k"); err != nil || v != nil {
		t.Fatalf("Source 执行期间 Del ⇒ Refresh 的 L1 回填必须放弃，got (%v, %v)", v, err)
	}
}

// TestTwoLevelGuardedBackfillLandsWhenNoInvalidation 守卫的非回归面：
// 无失效交错时守卫回填照常落地（SetIfUnchanged 世代未变放行），L1 命中
// 短路 L2 的既有语义不变。
func TestTwoLevelGuardedBackfillLandsWhenNoInvalidation(t *testing.T) {
	ctx := context.Background()
	local := newGuardedL1(t)

	sourceCalls := 0
	var mu sync.Mutex
	source := func(ctx context.Context, key string) (*int, error) {
		mu.Lock()
		sourceCalls++
		mu.Unlock()
		v := 42
		return &v, nil
	}
	var events []string
	remote := newFakeRemote(&events, source)

	c, err := twolevel.NewTwoLevelCache[int](local, remote)
	if err != nil {
		t.Fatalf("NewTwoLevelCache: %v", err)
	}

	v, err := c.GetOrLoad(ctx, "k")
	if err != nil || v == nil || *v != 42 {
		t.Fatalf("first GetOrLoad = %v, %v", v, err)
	}
	if got, gerr := local.Get(ctx, "k"); gerr != nil || got == nil || *got != 42 {
		t.Fatalf("守卫回填应照常落地（世代未变），L1 got (%v, %v)", got, gerr)
	}
	// 第二次 L1 命中，不回源
	if _, err = c.GetOrLoad(ctx, "k"); err != nil {
		t.Fatalf("second GetOrLoad: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if sourceCalls != 1 {
		t.Fatalf("source calls = %d, want 1（L1 命中必须短路 L2）", sourceCalls)
	}
}

// TestTwoLevelGetPathGuardedBackfillLands Get 纯读路径的守卫回填：L2 命中
// 后回填 L1，后续读 L1 命中不再打 L2。
func TestTwoLevelGetPathGuardedBackfillLands(t *testing.T) {
	ctx := context.Background()
	local := newGuardedL1(t)

	var events []string
	remote := newFakeRemote(&events, nil) // 不回源：Get 走 L2 store 命中
	remote.mu.Lock()
	remote.store["k"] = 3
	remote.mu.Unlock()

	c, err := twolevel.NewTwoLevelCache[int](local, remote)
	if err != nil {
		t.Fatalf("NewTwoLevelCache: %v", err)
	}

	v, err := c.Get(ctx, "k")
	if err != nil || v == nil || *v != 3 {
		t.Fatalf("Get = %v, %v", v, err)
	}
	if got, gerr := local.Get(ctx, "k"); gerr != nil || got == nil || *got != 3 {
		t.Fatalf("Get 路径守卫回填应落地，L1 got (%v, %g)", got, gerr)
	}
	if n := remote.count("Get"); n != 1 {
		t.Fatalf("remote.Get calls = %d, want 1（第二次必须 L1 命中）", n)
	}
	if _, err = c.Get(ctx, "k"); err != nil {
		t.Fatalf("second Get: %v", err)
	}
	if n := remote.count("Get"); n != 1 {
		t.Fatalf("第二次读应 L1 命中：remote.Get calls = %d, want 1", n)
	}
}

// TestTwoLevelMGetGuardedBackfillLands MGet 路径的守卫回填：miss key 的
// 世代快照在 L2 批量读之前捕获，命中键逐个守卫回填落地。
func TestTwoLevelMGetGuardedBackfillLands(t *testing.T) {
	ctx := context.Background()
	local := newGuardedL1(t)

	var events []string
	remote := newFakeRemote(&events, nil)
	remote.mu.Lock()
	remote.store["a"] = 1
	remote.store["b"] = 2
	remote.mu.Unlock()

	c, err := twolevel.NewTwoLevelCache[int](local, remote)
	if err != nil {
		t.Fatalf("NewTwoLevelCache: %v", err)
	}

	out, err := c.MGet(ctx, "a", "b")
	if err != nil {
		t.Fatalf("MGet: %v", err)
	}
	if len(out) != 2 || out["a"] == nil || out["b"] == nil {
		t.Fatalf("MGet 应取回两键，got %v", out)
	}
	for k, want := range map[string]int{"a": 1, "b": 2} {
		got, gerr := local.Get(ctx, k)
		if gerr != nil || got == nil || *got != want {
			t.Fatalf("MGet 守卫回填应落地 L1[%s]，got (%v, %v)", k, got, gerr)
		}
	}
}
