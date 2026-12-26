package twolevel_test

// L1 过期条目惰性回收回归（data#474）：
//
// 缺陷形态：Get/GetOrLoad 的 L1 命中判定改走 cache.GetExOrGet 后，探测顺序
// PeekGetter 优先 → LocalCache.Peek（非删除式读：过期条目不删除，留给
// stale-if-error 兜底）。twolevel 读路径不再调用 local.Get，LocalCache 的
// 惰性删除对两级缓存失效——NoBackgroundSweep 下过期 L1 条目只增不减。
//
// 修法：L1 单键读改走 l1Read（HitGetter/GetEx 优先），GetEx 与 Peek 命中
// 语义一致（nil 真值算命中、LRU/CloneOnRead 同口径），差异只在过期条目走
// getEntry 双检路径惰性删除。注入时钟驱动过期，无 sleep。

import (
	"context"
	"sync"
	"testing"
	"time"

	datacache "github.com/oekit/data/cache"
	"github.com/oekit/data/twolevel"
)

// l1TestClock 可手动推进的注入时钟（LocalConfig.Now）。
type l1TestClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *l1TestClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *l1TestClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// newExpiryTwoLevel 组装 TTL 10s + NoBackgroundSweep + 注入时钟的 twolevel。
func newExpiryTwoLevel(t *testing.T, source datacache.SourceFunc[int],
) (*twolevel.TwoLevelCache[int], *datacache.LocalCache[int], *fakeRemote, *l1TestClock) {
	t.Helper()
	clk := &l1TestClock{t: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	local := datacache.NewLocalCache(datacache.LocalConfig[int]{
		TTL:               10 * time.Second,
		Now:               clk.Now,
		NoBackgroundSweep: true,
	})
	t.Cleanup(func() { _ = local.Close(context.Background()) })
	var events []string
	remote := newFakeRemote(&events, source)
	c, err := twolevel.NewTwoLevelCache[int](local, remote)
	if err != nil {
		t.Fatalf("NewTwoLevelCache: %v", err)
	}
	return c, local, remote, clk
}

// TestTwoLevelGet_ExpiredL1EntryLazilyDeleted：Get 读过期 L1 条目须经读路径
// 惰性删除（修复前 Peek 保留过期条目，local.Size()==1）。
func TestTwoLevelGet_ExpiredL1EntryLazilyDeleted(t *testing.T) {
	ctx := context.Background()
	c, local, remote, clk := newExpiryTwoLevel(t, nil) // L2 无该键

	v := 1
	if err := local.Set(ctx, "k", &v); err != nil {
		t.Fatalf("local.Set: %v", err)
	}
	clk.Advance(20 * time.Second) // 超过 L1 TTL

	got, err := c.Get(ctx, "k")
	if err != nil || got != nil {
		t.Fatalf("Get(expired) = (%v, %v), want (nil, nil)", got, err)
	}
	if n := local.Size(); n != 0 {
		t.Fatalf("L1 过期条目未被惰性删除: local.Size()=%d, want 0", n)
	}
	if st := local.Stats(); st.Expirations == 0 {
		t.Fatalf("L1 Expirations=%d, want >0（读路径应计入过期回收）", st.Expirations)
	}
	if n := remote.count("Get"); n != 1 {
		t.Fatalf("L2 Get 调用 %d 次, want 1（过期 L1 应按 miss 读穿 L2）", n)
	}
}

// TestTwoLevelGetOrLoad_ExpiredL1EntryLazilyDeleted：GetOrLoad 同口径。
func TestTwoLevelGetOrLoad_ExpiredL1EntryLazilyDeleted(t *testing.T) {
	ctx := context.Background()
	source := func(ctx context.Context, key string) (*int, error) { return nil, nil }
	c, local, remote, clk := newExpiryTwoLevel(t, source)

	v := 2
	if err := local.Set(ctx, "k", &v); err != nil {
		t.Fatalf("local.Set: %v", err)
	}
	clk.Advance(20 * time.Second)

	got, err := c.GetOrLoad(ctx, "k")
	if err != nil || got != nil {
		t.Fatalf("GetOrLoad(expired) = (%v, %v), want (nil, nil)", got, err)
	}
	if n := local.Size(); n != 0 {
		t.Fatalf("L1 过期条目未被惰性删除: local.Size()=%d, want 0", n)
	}
	if n := remote.count("GetOrLoad"); n != 1 {
		t.Fatalf("L2 GetOrLoad 调用 %d 次, want 1", n)
	}
}

// TestTwoLevelGet_NilTruthStillHitsAfterL1ReadSwitch：切换到 GetEx（HitGetter）
// 后 nil 真值仍是命中，不得回源 L2（data#123 口径不回退）。
func TestTwoLevelGet_NilTruthStillHitsAfterL1ReadSwitch(t *testing.T) {
	ctx := context.Background()
	source := func(ctx context.Context, key string) (*int, error) {
		v := 42
		return &v, nil
	}
	c, local, remote, _ := newExpiryTwoLevel(t, source)

	if err := local.Set(ctx, "nilkey", nil); err != nil {
		t.Fatalf("local.Set(nil): %v", err)
	}
	if v, err := c.Get(ctx, "nilkey"); err != nil || v != nil {
		t.Fatalf("Get(nil hit) = (%v, %v), want (nil, nil)", v, err)
	}
	if v, err := c.GetOrLoad(ctx, "nilkey"); err != nil || v != nil {
		t.Fatalf("GetOrLoad(nil hit) = (%v, %v), want (nil, nil)", v, err)
	}
	if n := remote.count("Get"); n != 0 {
		t.Fatalf("L2 Get 调用 %d 次, want 0（L1 nil 真值是命中）", n)
	}
	if n := remote.count("GetOrLoad"); n != 0 {
		t.Fatalf("L2 GetOrLoad 调用 %d 次, want 0（L1 nil 真值是命中）", n)
	}
	if n := local.Size(); n != 1 {
		t.Fatalf("未过期 nil 真值条目不应被删除: local.Size()=%d, want 1", n)
	}
}

// TestTwoLevelGet_ExpiredL1ThenBackfillFromL2：过期 L1 miss 后仍照常读穿 L2
// 并把新值回填 L1（惰性删除修复不改变回填语义）。
func TestTwoLevelGet_ExpiredL1ThenBackfillFromL2(t *testing.T) {
	ctx := context.Background()
	c, local, remote, clk := newExpiryTwoLevel(t, nil)

	old := 1
	if err := local.Set(ctx, "k", &old); err != nil {
		t.Fatalf("local.Set: %v", err)
	}
	fresh := 7
	if err := remote.Set(ctx, "k", &fresh); err != nil {
		t.Fatalf("remote.Set: %v", err)
	}
	clk.Advance(20 * time.Second)

	got, err := c.Get(ctx, "k")
	if err != nil || got == nil || *got != 7 {
		t.Fatalf("Get = (%v, %v), want 7", got, err)
	}
	if st := local.Stats(); st.Size != 1 || st.Expirations == 0 {
		t.Fatalf("L1 Stats = %+v, want Size=1（新值回填）+ Expirations>0（旧条目已回收）", st)
	}
}
