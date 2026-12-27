package cache_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/oekit/data/cache"
	"github.com/oekit/data/internal/testsame"
	pkgcache "github.com/oekit/pkg/cache"
	"github.com/oekit/pkg/errors"
)

// TestTypeIdentity 门面 alias 与源包类型完全同一（双向赋值，消费方视角）。
func TestTypeIdentity(t *testing.T) {
	fwd := pkgcache.NewLocalCache(pkgcache.LocalConfig[int]{})
	testsame.Assert[*cache.LocalCache[int]](fwd) // 源 → 门面

	bwd := cache.NewLocalCache(cache.LocalConfig[int]{})
	testsame.Assert[*pkgcache.LocalCache[int]](bwd) // 门面 → 源
	testsame.Assert[pkgcache.CacheAside[int]](bwd)  // 接口同一
	testsame.Assert[pkgcache.BatchGetter[int]](bwd) // 批量能力接口同一
}

// TestOptionalCapabilityIdentity pkg v0.16.0 新增的可选能力类型：门面 alias
// 与源包类型完全同一（双向赋值，LocalCache 同时实现 Sweeper 与 HitGetter）。
func TestOptionalCapabilityIdentity(t *testing.T) {
	fwd := pkgcache.NewLocalCache(pkgcache.LocalConfig[int]{})
	defer func() { _ = fwd.Close(context.Background()) }()

	// 源包接口 → 门面接口。
	var swSrc pkgcache.Sweeper = fwd
	testsame.Assert[cache.Sweeper](swSrc)
	// 门面接口 → 源包接口。
	var swShell cache.Sweeper = fwd
	testsame.Assert[pkgcache.Sweeper](swShell)

	var hgSrc pkgcache.HitGetter[int] = fwd
	testsame.Assert[cache.HitGetter[int]](hgSrc)
	var hgShell cache.HitGetter[int] = fwd
	testsame.Assert[pkgcache.HitGetter[int]](hgShell)

	// EvictPolicy 非泛型：两个方向的赋值都成立即同一类型。
	testsame.Assert[cache.EvictPolicy](pkgcache.EvictPolicy(0))
	testsame.Assert[pkgcache.EvictPolicy](cache.EvictPolicy(0))
}

// TestObservabilityCapabilityIdentity pkg v0.24.0 新增的可选能力类型
// （pkg#76 的 StatsProvider、pkg#77 的 SourceInjector）：门面 alias 与源包
// 类型完全同一（双向赋值）——门面只做 alias 与转发，类型同一性不能破。
func TestObservabilityCapabilityIdentity(t *testing.T) {
	fwd := pkgcache.NewLocalCache(pkgcache.LocalConfig[int]{})
	defer func() { _ = fwd.Close(context.Background()) }()

	// 源包接口 → 门面接口。
	var spSrc pkgcache.StatsProvider = fwd
	testsame.Assert[cache.StatsProvider](spSrc)
	// 门面接口 → 源包接口。
	var spShell cache.StatsProvider = fwd
	testsame.Assert[pkgcache.StatsProvider](spShell)

	var siSrc pkgcache.SourceInjector[int] = fwd
	testsame.Assert[cache.SourceInjector[int]](siSrc)
	var siShell cache.SourceInjector[int] = fwd
	testsame.Assert[pkgcache.SourceInjector[int]](siShell)

	// Stats 非泛型：两个方向的赋值都成立即同一类型。
	testsame.Assert[cache.Stats](pkgcache.Stats{})
	testsame.Assert[pkgcache.Stats](cache.Stats{})
}

// TestErrorSentinelIdentity pkg v0.33.0 的 stale 兜底取消哨兵（pkg#172）：
// var 转发与源包同一错误值——消费方 errors.Is(err, cache.ErrNoStale) 必须
// 与判源包哨兵等价，包一层新错误值就断了。
func TestErrorSentinelIdentity(t *testing.T) {
	if !errors.Is(cache.ErrNoStale, pkgcache.ErrNoStale) {
		t.Fatal("cache.ErrNoStale 与源包不是同一哨兵")
	}
	wrapped := errors.Wrapf(cache.ErrNoStale, "upstream denied")
	if !errors.Is(wrapped, pkgcache.ErrNoStale) {
		t.Fatal("wrap 后 errors.Is 不命中源包哨兵")
	}
}

// TestGetOrLoadSmoke 门面入口行为冒烟。
func TestGetOrLoadSmoke(t *testing.T) {
	c := cache.NewLocalCache(cache.LocalConfig[int]{
		TTL: time.Minute,
		Source: func(ctx context.Context, key string) (*int, error) {
			v := 42
			return &v, nil
		},
	})
	defer func() { _ = c.Close(context.Background()) }()

	got, err := c.GetOrLoad(context.Background(), "k")
	if err != nil || got == nil || *got != 42 {
		t.Fatalf("GetOrLoad: got (%v, %v)", got, err)
	}
}

// TestEvictPolicyConstIdentity 淘汰策略取值常量：壳此前漏跟（与 data#196
// 同族的门面跟版税违约，只转发类型未转发取值）——补齐后消费方在门面侧
// 才写得出合法取值。
func TestEvictPolicyConstIdentity(t *testing.T) {
	if cache.EvictFIFO != pkgcache.EvictFIFO || cache.EvictLRU != pkgcache.EvictLRU {
		t.Fatal("EvictFIFO/EvictLRU 必须与源包同一取值")
	}
	if cache.EvictFIFO != 0 || cache.EvictLRU != 1 {
		t.Fatal("取值须与源包 iota 序一致（FIFO 缺省 0 / LRU 1）")
	}
}

// TestInvalidationGuardIdentity pkg v0.68.x 新增的世代守卫能力（2026-12-02
// 第七轮审计·数据族 条目 1 的导出形态 + 条目 4b 的 DefaultNullTTL 转发）：
// 门面 alias 与源包类型完全同一（双向赋值）；DefaultNullTTL 与源包同一
// 常量值——空值缓存默认 TTL 双端单源（redisx 侧同值收编由 redisx 仓钉）。
func TestInvalidationGuardIdentity(t *testing.T) {
	fwd := pkgcache.NewLocalCache(pkgcache.LocalConfig[int]{})
	defer func() { _ = fwd.Close(context.Background()) }()

	// LocalCache 实现 InvalidationGuard：源包接口 ↔ 门面接口双向同一。
	var igSrc pkgcache.InvalidationGuard[int] = fwd
	testsame.Assert[cache.InvalidationGuard[int]](igSrc)
	var igShell cache.InvalidationGuard[int] = fwd
	testsame.Assert[pkgcache.InvalidationGuard[int]](igShell)

	// Generation 非泛型句柄类型：两个方向的赋值都成立即同一类型。
	testsame.Assert[cache.Generation](pkgcache.Generation(0))
	testsame.Assert[pkgcache.Generation](cache.Generation(0))

	// DefaultNullTTL：var 转发同一常量值。
	if cache.DefaultNullTTL != pkgcache.DefaultNullTTL {
		t.Fatal("cache.DefaultNullTTL 与源包不是同一常量值")
	}
	if cache.DefaultNullTTL != time.Minute {
		t.Fatalf("DefaultNullTTL 应为 1 分钟（双端单源基线），got %v", cache.DefaultNullTTL)
	}

	// 行为冒烟：世代快照 → 守卫写入走门面类型同样可用（条件写入门面
	// 侧可探测，twolevel 的 L1 回填消费面）。
	gen, err := fwd.GenerationSnapshot(context.Background(), "k")
	if err != nil {
		t.Fatalf("GenerationSnapshot: %v", err)
	}
	written, err := fwd.SetIfUnchanged(context.Background(), "k", ptr(7), gen)
	if err != nil || !written {
		t.Fatalf("SetIfUnchanged（世代未变应放行）: got (%v, %v)", written, err)
	}
	if written2, _ := fwd.SetIfUnchanged(context.Background(), "k", ptr(8), gen); written2 {
		t.Fatal("写入后同快照再写必须放弃（世代已推进）")
	}
}

// TestTenantKeyHashIdentity 门面补转发 pkg v0.91.0 的无歧义租户键构造器
// （data#480）：门面内可直接引用且与源包同一函数值/同一输出；长度前缀编码
// 消除 TenantKey 的冒号碰撞（契约「门面跟版税」——MVS 共存构建下门面与源包
// 符号面不得劈叉）。
func TestTenantKeyHashIdentity(t *testing.T) {
	if reflect.ValueOf(cache.TenantKeyHash).Pointer() !=
		reflect.ValueOf(pkgcache.TenantKeyHash).Pointer() {
		t.Fatal("cache.TenantKeyHash 与源包不是同一函数值")
	}
	cases := []struct {
		name             string
		tenantID, suffix string
		want             string
	}{
		{"colon-in-tenant", "t:1", "cfg", "tenant:3:t:1:3:cfg"},
		{"colon-in-suffix", "t", "1:cfg", "tenant:1:t:5:1:cfg"},
		{"plain", "t1", "users", "tenant:2:t1:5:users"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := cache.TenantKeyHash(tc.tenantID, tc.suffix)
			if want := pkgcache.TenantKeyHash(tc.tenantID, tc.suffix); got != want {
				t.Fatalf("TenantKeyHash(%q, %q) = %q, want 源包同值 %q", tc.tenantID, tc.suffix, got, want)
			}
			if got != tc.want {
				t.Fatalf("TenantKeyHash(%q, %q) = %q, want %q", tc.tenantID, tc.suffix, got, tc.want)
			}
		})
	}

	// 无歧义：TenantKey 在冒号输入下碰撞，TenantKeyHash 必须区分。
	if cache.TenantKey("t:1", "cfg") != cache.TenantKey("t", "1:cfg") {
		t.Fatal("前置条件失效：TenantKey 应因冒号碰撞产生同一 key")
	}
	if cache.TenantKeyHash("t:1", "cfg") == cache.TenantKeyHash("t", "1:cfg") {
		t.Fatal("TenantKeyHash 必须区分 (t:1, cfg) 与 (t, 1:cfg)")
	}
}

// ptr 泛型指针 helper（本文件多个身份测试共用）。
func ptr[T any](v T) *T { return &v }
