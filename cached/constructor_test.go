package cached_test

import (
	"context"
	"testing"
	"time"

	dcache "github.com/oekit/data/cache"
	"github.com/oekit/data/cached"
)

// NewRepository 构造期 fail-fast（#184）：repo / newCache 为 nil、工厂
// 产物为 nil 都在装配点 panic（配置错误启动即暴露的对齐纪律），不留
// 「nil 在使用期才 panic、距装配点远且无现场」的坑。
func TestNewRepositoryFailFast(t *testing.T) {
	mustPanic := func(name string, fn func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Fatalf("%s: 必须在装配期 fail-fast panic（而非使用期 nil panic）", name)
			}
		}()
		fn()
	}

	repo := newFakeRepo[user](func(u *user) int64 { return u.ID }, nil)

	mustPanic("repo 为 nil", func() {
		cached.NewRepository[user, int64](nil, userCacheFactory)
	})
	mustPanic("newCache 工厂为 nil", func() {
		cached.NewRepository[user, int64](repo, nil)
	})
	mustPanic("工厂返回 nil 缓存", func() {
		cached.NewRepository[user, int64](repo,
			func(src dcache.SourceFunc[user]) dcache.CacheAside[user] { return nil })
	})

	// 合法装配不受 fail-fast 影响。
	_ = cached.NewRepository[user, int64](repo, userCacheFactory)
}

// noIDEntity 主键字段名不叫 ID、无 GetID() 方法——缺省探测解析不出 ID
// 访问器的典型模型形态（#210 的触发面）。
type noIDEntity struct {
	UserID int64
	Name   string
}

func noIDCacheFactory(src dcache.SourceFunc[noIDEntity]) dcache.CacheAside[noIDEntity] {
	return dcache.NewSingleFlightCache(dcache.NewLocalCache(dcache.LocalConfig[noIDEntity]{
		TTL:     time.Minute,
		Source:  src,
		NullTTL: time.Minute,
	}))
}

// #210：实体 ID 访问器解析不出（无 WithID、无 GetID() 方法、无名为 ID
// 的字段）时，写路径取不到实体键——此前只 bump 查询版本、点读一致性
// 退化为 TTL 兜底（开启 bloom 时更是新实体点读永久 NotFound 且无自愈
// 路径）。现在无论是否开启 bloom，构造期都 fail-fast 拒绝。
func TestNewRepositoryWithoutIDAccessorPanics(t *testing.T) {
	repo := newFakeRepo[noIDEntity](func(e *noIDEntity) int64 { return e.UserID }, nil)
	bf := &fakeBloom{items: map[string]bool{}}

	mustPanic := func(name string, fn func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Fatalf("%s: 无 ID 访问器必须在装配期 fail-fast panic（不得静默退化为 TTL 兜底）", name)
			}
		}()
		fn()
	}

	mustPanic("未开 bloom", func() {
		cached.NewRepository[noIDEntity, int64](repo, noIDCacheFactory)
	})
	mustPanic("开启 bloom", func() {
		cached.NewRepository[noIDEntity, int64](repo, noIDCacheFactory,
			cached.WithBloomFilter[noIDEntity, int64](bf))
	})
}

// 正面锚点（#210）：实体有名为 ID 的可导出字段（缺省探测命中）时，不注
// 入 WithID 也可与 bloom 组装；Create 落库 → bloom 补录 → 点读可达。
func TestNewRepositoryBloomWithDefaultProbedID(t *testing.T) {
	repo := newFakeRepo[user](func(u *user) int64 { return u.ID }, nil)
	bf := &fakeBloom{items: map[string]bool{}}
	cr := cached.NewRepository[user, int64](repo, userCacheFactory,
		cached.WithBloomFilter[user, int64](bf))

	ctx := context.Background()
	if err := cr.Create(ctx, &user{ID: 7, Name: "n"}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	got, err := cr.GetByID(ctx, 7)
	if err != nil {
		t.Fatalf("Create 后 GetByID(7) 必须可达（bloom 已补录）: %v", err)
	}
	if got == nil || got.Name != "n" {
		t.Fatalf("GetByID(7) = %v, want Name=n", got)
	}
	if !bf.items["7"] {
		t.Fatal("新实体 ID 必须已补录进 bloom")
	}
}

// 正面路径：缺省探测不出 ID 的实体注入 WithID 后可正常装配与读写。
func TestNewRepositoryWithIDForMissingIDEntity(t *testing.T) {
	repo := newFakeRepo[noIDEntity](func(e *noIDEntity) int64 { return e.UserID }, nil)
	repo.byID[7] = &noIDEntity{UserID: 7, Name: "legacy"}

	cr := cached.NewRepository[noIDEntity, int64](repo, noIDCacheFactory,
		cached.WithID[noIDEntity, int64](func(e *noIDEntity) int64 { return e.UserID }))

	ctx := context.Background()
	if _, err := cr.GetByID(ctx, 7); err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if err := cr.Create(ctx, &noIDEntity{UserID: 9, Name: "n"}); err != nil {
		t.Fatalf("Create（显式 WithID 必须可正常装配）: %v", err)
	}
}

// nilBloom 是可为 nil 的 BloomChecker 实现（模拟 redisx.BloomFilter 指针）。
type nilBloom struct{ items map[string]bool }

func (b *nilBloom) Exists(ctx context.Context, item string) (bool, error) {
	return b.items[item], nil
}
func (b *nilBloom) Add(ctx context.Context, item string) (bool, error) {
	b.items[item] = true
	return true, nil
}

// TestWithBloomFilterTypedNilPanics（F10）：接口非 nil、内部指针为 nil 的
// typed-nil 必须在构造期拒绝——普通 `bf != nil` 检查放行后，首个点读在
// bloomGate/Exists 处 nil 解引用。
func TestWithBloomFilterTypedNilPanics(t *testing.T) {
	repo := newFakeRepo[user](func(u *user) int64 { return u.ID }, nil)

	mustPanic := func(name string, fn func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Fatalf("%s: typed-nil bloom 必须在装配期 fail-fast panic", name)
			}
		}()
		fn()
	}

	var typedNil *nilBloom // 非 nil 接口值，内部指针 nil
	mustPanic("WithBloomFilter typed-nil", func() {
		cached.NewRepository[user, int64](repo, userCacheFactory,
			cached.WithID[user, int64](func(u *user) int64 { return u.ID }),
			cached.WithBloomFilter[user, int64](typedNil))
	})
	mustPanic("WithBloomFilter 未注入 nil", func() {
		cached.NewRepository[user, int64](repo, userCacheFactory,
			cached.WithID[user, int64](func(u *user) int64 { return u.ID }),
			cached.WithBloomFilter[user, int64](nil))
	})

	// 正常指针不受影响。
	bf := &nilBloom{items: map[string]bool{}}
	if cr := cached.NewRepository[user, int64](repo, userCacheFactory,
		cached.WithID[user, int64](func(u *user) int64 { return u.ID }),
		cached.WithBloomFilter[user, int64](bf)); cr == nil {
		t.Fatal("合法 bloom 装配不得被误伤")
	}
}
