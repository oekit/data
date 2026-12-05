package twolevel_test

// F3（P1）回归：L1 回填必须复核 L2 确有该 key。
//
// 缺陷形态：L2（RedisCache）的回填守卫在「Source 执行期间 L2 被失效」时
// 正确放弃落盘、但仍把 **Source 旧值** 返回给组合层；twolevel 照常把该
// 旧值灌进 L1。此时 L2 已无该键（其他实例只失效了 L2 / 本实例广播未
// 覆盖），L1 命中会短路 L2，旧值存活整个 L1 TTL，且本次失效的广播驱逐
// 已经过去、不会再来。
//
// 修法：L1 回填后向 L2 探测一次存在性（remote.Exists，null marker 计
// 存在）；不存在即 local.Del 撤销本次回填，本次读的返回值不变。
// 全部用 channel 同步时序，不 sleep，-race 下稳定。

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"

	datacache "github.com/oekit/data/cache"
	"github.com/oekit/data/twolevel"
	redisxcache "github.com/oekit/redisx/cache"
)

// sharedDB 是 A/B 两实例共享的数据源（DB），带一次性 Source 门。
type sharedDB struct {
	mu      sync.Mutex
	value   int
	calls   int
	gated   bool
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func newSharedDB(v int) *sharedDB {
	return &sharedDB{value: v, entered: make(chan struct{}), release: make(chan struct{})}
}

// get 先取数（失效前的旧值）再按需阻塞——放行后返回的快照就是竞态里的
// 「Source 旧值」。
func (d *sharedDB) get(ctx context.Context, key string) (*int, error) {
	d.mu.Lock()
	v := d.value
	d.calls++
	gated := d.gated
	d.gated = false
	d.mu.Unlock()
	if gated {
		d.once.Do(func() {
			close(d.entered)
			<-d.release
		})
	}
	return &v, nil
}

func (d *sharedDB) arm() {
	d.mu.Lock()
	d.gated = true
	d.mu.Unlock()
}

func (d *sharedDB) set(v int) {
	d.mu.Lock()
	d.value = v
	d.mu.Unlock()
}

func (d *sharedDB) callCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.calls
}

// newF3Pair 组装：A = twolevel(LocalCache, RedisCache(prefix, Source))；
// B = 同前缀的 RedisCache（仅用于「只失效 L2」的旁路 Del）。
func newF3Pair(t *testing.T, db *sharedDB, prefix string) (*twolevel.TwoLevelCache[int], *datacache.LocalCache[int], *redisxcache.RedisCache[int]) {
	t.Helper()
	mr := miniredis.RunT(t)
	mr.ClockTTL(true)
	client := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })

	local := datacache.NewLocalCache(datacache.LocalConfig[int]{
		TTL:               time.Minute,
		NoBackgroundSweep: true,
	})
	t.Cleanup(func() { _ = local.Close(context.Background()) })
	remoteA := redisxcache.NewRedisCache(client, redisxcache.RedisConfig[int]{
		Prefix: prefix, TTL: time.Minute, Source: db.get,
	})
	remoteB := redisxcache.NewRedisCache(client, redisxcache.RedisConfig[int]{
		Prefix: prefix, TTL: time.Minute,
	})
	c, err := twolevel.NewTwoLevelCache[int](local, remoteA)
	if err != nil {
		t.Fatalf("NewTwoLevelCache: %v", err)
	}
	t.Cleanup(func() { _ = c.Close(context.Background()) })
	return c, local, remoteB
}

type getResult struct {
	v   *int
	err error
}

// TestGetOrLoadDropsL1WhenL2DeletedDuringSource Source 执行期间 B 只删 L2：
// A 的本次读照常返回旧值，但 L1 不得持有它；下一次读必须回源拿新值。
func TestGetOrLoadDropsL1WhenL2DeletedDuringSource(t *testing.T) {
	ctx := context.Background()
	db := newSharedDB(1)
	c, local, remoteB := newF3Pair(t, db, "f3:getorload:")

	db.arm()
	res := make(chan getResult, 1)
	go func() {
		v, err := c.GetOrLoad(ctx, "k")
		res <- getResult{v: v, err: err}
	}()

	<-db.entered                                  // A 已取到旧值并进入 Source 阻塞
	db.set(2)                                     // 本次失效后的新值（下一次读应拿到）
	if err := remoteB.Del(ctx, "k"); err != nil { // B 只失效 L2（旁路 Del）
		t.Fatalf("remoteB.Del: %v", err)
	}
	close(db.release) // 放行：L2 守卫放弃回填，A 拿到 Source 旧值

	got := <-res
	if got.err != nil {
		t.Fatalf("GetOrLoad: %v", got.err)
	}
	if got.v == nil || *got.v != 1 {
		t.Fatalf("GetOrLoad 应返回 Source 取到的旧值，got (%v, %v)", got.v, got.err)
	}

	if v, err := local.Get(ctx, "k"); err != nil || v != nil {
		t.Fatalf("L2 已在 Source 期间被删 ⇒ L1 不得持有旧值，got (%v, %v)", v, err)
	}

	got2, err := c.GetOrLoad(ctx, "k")
	if err != nil {
		t.Fatalf("second GetOrLoad: %v", err)
	}
	if got2 == nil || *got2 != 2 {
		t.Fatalf("second GetOrLoad = %v, want 2（L1 命中旧值则永远读不到新值）", got2)
	}
	if n := db.callCount(); n != 2 {
		t.Fatalf("Source calls = %d, want 2（第二次必须回源）", n)
	}
}

// TestRefreshDropsL1WhenL2DeletedDuringSource Refresh 同型：刷新自身的
// L2 删除之后，Source 期间 B 再删一次 L2；回填守卫放弃落盘，L1 不得持有
// 返回的旧值。
func TestRefreshDropsL1WhenL2DeletedDuringSource(t *testing.T) {
	ctx := context.Background()
	db := newSharedDB(1)
	c, local, remoteB := newF3Pair(t, db, "f3:refresh:")

	// 预热：L1/L2 都有 1。
	warm, err := c.GetOrLoad(ctx, "k")
	if err != nil || warm == nil || *warm != 1 {
		t.Fatalf("warm GetOrLoad = %v, %v", warm, err)
	}
	if v, gerr := local.Get(ctx, "k"); gerr != nil || v == nil || *v != 1 {
		t.Fatalf("预热后 L1 = %v, %v", v, gerr)
	}

	db.arm()
	res := make(chan getResult, 1)
	go func() {
		v, rerr := c.Refresh(ctx, "k")
		res <- getResult{v: v, err: rerr}
	}()

	<-db.entered // Refresh 已清 L1、L2 删除重载中的 Source 阻塞
	db.set(2)
	if derr := remoteB.Del(ctx, "k"); derr != nil {
		t.Fatalf("remoteB.Del: %v", derr)
	}
	close(db.release)

	got := <-res
	if got.err != nil {
		t.Fatalf("Refresh: %v", got.err)
	}
	if got.v == nil || *got.v != 1 {
		t.Fatalf("Refresh 应返回本次 Source 产物（旧值），got (%v, %v)", got.v, got.err)
	}

	if v, gerr := local.Get(ctx, "k"); gerr != nil || v != nil {
		t.Fatalf("L2 在 Source 期间被删 ⇒ Refresh 的 L1 回填必须撤销，got (%v, %v)", v, gerr)
	}

	got2, err := c.GetOrLoad(ctx, "k")
	if err != nil || got2 == nil || *got2 != 2 {
		t.Fatalf("Refresh 后 GetOrLoad = %v, %v, want 2", got2, err)
	}
}

// TestGetOrLoadBackfillsL1WhenL2HoldsKey 正常路径回归：L2 落盘成功时
// 复核通过，L1 照常回填（第二次读 L1 命中，不再回源）。
func TestGetOrLoadBackfillsL1WhenL2HoldsKey(t *testing.T) {
	ctx := context.Background()
	db := newSharedDB(42)
	c, local, _ := newF3Pair(t, db, "f3:hit:")

	got, err := c.GetOrLoad(ctx, "k")
	if err != nil || got == nil || *got != 42 {
		t.Fatalf("GetOrLoad = %v, %v", got, err)
	}
	if v, gerr := local.Get(ctx, "k"); gerr != nil || v == nil || *v != 42 {
		t.Fatalf("L2 有该 key ⇒ L1 回填必须落地，got (%v, %v)", v, gerr)
	}
	got2, err := c.GetOrLoad(ctx, "k")
	if err != nil || got2 == nil || *got2 != 42 {
		t.Fatalf("second GetOrLoad = %v, %v", got2, err)
	}
	if n := db.callCount(); n != 1 {
		t.Fatalf("Source calls = %d, want 1（第二次必须 L1 命中）", n)
	}
}

// TestGetOrLoadBackfillsL1OnL2Hit L2 命中路径：复核同样通过，L1 回填。
func TestGetOrLoadBackfillsL1OnL2Hit(t *testing.T) {
	ctx := context.Background()
	db := newSharedDB(7)
	c, local, remoteB := newF3Pair(t, db, "f3:l2hit:")

	// 只预置 L2（走 B 的同前缀缓存 Set）。
	v := 7
	if err := remoteB.Set(ctx, "k", &v); err != nil {
		t.Fatalf("remoteB.Set: %v", err)
	}
	got, err := c.GetOrLoad(ctx, "k")
	if err != nil || got == nil || *got != 7 {
		t.Fatalf("GetOrLoad = %v, %v", got, err)
	}
	if lv, gerr := local.Get(ctx, "k"); gerr != nil || lv == nil || *lv != 7 {
		t.Fatalf("L2 命中 ⇒ L1 回填必须落地，got (%v, %v)", lv, gerr)
	}
	if n := db.callCount(); n != 0 {
		t.Fatalf("Source calls = %d, want 0（L2 命中不回源）", n)
	}
}
