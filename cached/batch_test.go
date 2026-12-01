package cached_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	dcache "github.com/oekit/data/cache"
	"github.com/oekit/data/cached"
	"github.com/oekit/gormx/crud"
)

// GetByIDs 批量点读：命中的进 map、未找到的不在 map 里（点读缓存已用
// null marker 防穿透）；单个 ID 的仓储硬错误不阻断其余 ID（errors.Join）。
func TestGetByIDs(t *testing.T) {
	repo := newFakeRepo[user](func(u *user) int64 { return u.ID }, nil)
	repo.byID[1] = &user{ID: 1, Name: "a"}
	repo.byID[2] = &user{ID: 2, Name: "b"}
	repo.byID[3] = &user{ID: 3, Name: "c"}
	ctx := context.Background()
	cr := newCachedRepo(repo)

	got, err := cr.GetByIDs(ctx, []int64{1, 2, 3, 99})
	if err != nil {
		t.Fatalf("GetByIDs err = %v（未找到不算错误）", err)
	}
	if len(got) != 3 {
		t.Fatalf("map size = %d, want 3（99 未找到不进 map）", len(got))
	}
	if got[1].Name != "a" || got[3].Name != "c" {
		t.Fatalf("map 内容不符: %v", got)
	}
	// 4 次 GetByID 各回源一次（99 由 null marker 记"不存在"）
	if n := repo.count("GetByID"); n != 4 {
		t.Fatalf("repo calls = %d, want 4", n)
	}

	// 第二轮全部命中缓存（含 99 的 null marker），仓储不再被调
	got2, err := cr.GetByIDs(ctx, []int64{1, 2, 3, 99})
	if err != nil {
		t.Fatalf("second GetByIDs: %v", err)
	}
	if len(got2) != 3 || got2[2].Name != "b" {
		t.Fatalf("second map = %v", got2)
	}
	if n := repo.count("GetByID"); n != 4 {
		t.Fatalf("repo calls after second round = %d, want 4（含 null marker 必须全命中）", n)
	}
}

// 单个 ID 的仓储硬错误不阻断其余 ID，错误聚合返回。
func TestGetByIDsJoinsPerIDErrors(t *testing.T) {
	repo := newFakeRepo[user](func(u *user) int64 { return u.ID }, nil)
	repo.byID[1] = &user{ID: 1, Name: "a"}
	repo.byID[2] = &user{ID: 2, Name: "b"}
	repo.failIDs = map[int64]error{2: errors.New("row lock timeout")}
	ctx := context.Background()
	cr := newCachedRepo(repo)

	got, err := cr.GetByIDs(ctx, []int64{1, 2})
	if err == nil {
		t.Fatal("硬错误必须聚合返回")
	}
	if got[1] == nil || got[1].Name != "a" {
		t.Fatalf("健康 ID 必须照常返回: %v", got)
	}
	if _, present := got[2]; present {
		t.Fatal("故障 ID 不得进 map")
	}
	if !errors.Is(err, repo.failIDs[2]) {
		t.Fatalf("err = %v, want 包含注入错误", err)
	}
}

// nilHitCache 模拟契约外后端（#114 的防御对象）：MGet 把缺席键（null
// marker）以 (key, nil)「命中」形式返回——BatchGetter 契约禁止，但
// 消费方必须防御（nil 实体入 map 轻则语义混乱，重则解引用 panic）。
type nilHitCache struct {
	dcache.CacheAside[user]
}

func (n *nilHitCache) MGet(ctx context.Context, keys ...string) (map[string]*user, error) {
	bg, ok := n.CacheAside.(dcache.BatchGetter[user])
	if !ok {
		panic("nilHitCache 的内层必须具备 MGet 能力")
	}
	hits, err := bg.MGet(ctx, keys...)
	if err != nil {
		return nil, err
	}
	for _, k := range keys {
		if _, ok := hits[k]; !ok {
			hits[k] = nil // 契约外：null marker 以命中形式返回
		}
	}
	return hits, nil
}

// 契约外后端把 null marker 以 (key, nil) 命中返回：GetByIDs 不得把 nil
// 实体塞进结果 map——按缺席回退点读路径，marker 在 GetOrLoad 短路，
// 仓储零新增调用。
func TestGetByIDsIgnoresNilMGetHits(t *testing.T) {
	repo := newFakeRepo[user](func(u *user) int64 { return u.ID }, nil)
	repo.byID[1] = &user{ID: 1, Name: "a"}
	ctx := context.Background()

	cr := cached.NewRepository[user, int64](repo,
		func(src dcache.SourceFunc[user]) dcache.CacheAside[user] {
			return &nilHitCache{CacheAside: userCacheFactory(src)}
		},
		cached.WithID[user, int64](func(u *user) int64 { return u.ID }),
	)

	// 预热：1 的真值与 99 的 null marker 均已进点读缓存
	if _, err := cr.GetByID(ctx, 1); err != nil {
		t.Fatalf("warm GetByID(1): %v", err)
	}
	if _, err := cr.GetByID(ctx, 99); !errors.Is(err, crud.ErrNotFound) {
		t.Fatalf("warm GetByID(99): %v, want ErrNotFound", err)
	}

	got, err := cr.GetByIDs(ctx, []int64{1, 99})
	if err != nil {
		t.Fatalf("GetByIDs: %v", err)
	}
	if len(got) != 1 || got[1] == nil || got[1].Name != "a" {
		t.Fatalf("map = %v, want 仅含 1 的真值（nil 命中不得入 map）", got)
	}
	if _, present := got[99]; present {
		t.Fatal("99 的 nil 命中不得出现在结果 map 里")
	}
	// 99 回退点读路径时命中 null marker 短路，仓储零新增
	if n := repo.count("GetByID"); n != 2 {
		t.Fatalf("repo calls = %d, want 2（预热各一次，marker 短路不再回源）", n)
	}
}

// --- bloom 防穿透可选件 ---

type fakeBloom struct {
	mu        sync.Mutex
	items     map[string]bool
	existsErr error
}

func (f *fakeBloom) Exists(ctx context.Context, item string) (bool, error) {
	if f.existsErr != nil {
		return false, f.existsErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.items[item], nil
}

func (f *fakeBloom) Add(ctx context.Context, item string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items[item] = true
	return true, nil
}

func newBloomCachedRepo(repo *fakeRepo[user], bf *fakeBloom) *cached.CachedRepository[user, int64] {
	return cached.NewRepository[user, int64](repo, userCacheFactory,
		cached.WithID[user, int64](func(u *user) int64 { return u.ID }),
		cached.WithBloomFilter[user, int64](bf),
	)
}

// bloom 判定"从未存在"：直接 null marker 挡穿，仓储零调用。
func TestBloomMissGatesSource(t *testing.T) {
	repo := newFakeRepo[user](func(u *user) int64 { return u.ID }, nil)
	bf := &fakeBloom{items: map[string]bool{}}
	ctx := context.Background()
	cr := newBloomCachedRepo(repo, bf)

	for i := 0; i < 2; i++ {
		if _, err := cr.GetByID(ctx, 42); !errors.Is(err, crud.ErrNotFound) {
			t.Fatalf("GetByID #%d err = %v, want ErrNotFound", i+1, err)
		}
	}
	if n := repo.count("GetByID"); n != 0 {
		t.Fatalf("repo calls = %d, want 0（bloom 挡穿，仓储零调用）", n)
	}
}

// bloom 判定"可能存在"：放行仓储正常回源。
func TestBloomHitPassesThrough(t *testing.T) {
	repo := newFakeRepo[user](func(u *user) int64 { return u.ID }, nil)
	repo.byID[7] = &user{ID: 7, Name: "alice"}
	bf := &fakeBloom{items: map[string]bool{"7": true}}
	ctx := context.Background()
	cr := newBloomCachedRepo(repo, bf)

	got, err := cr.GetByID(ctx, 7)
	if err != nil || got.Name != "alice" {
		t.Fatalf("GetByID = %v, %v", got, err)
	}
	if n := repo.count("GetByID"); n != 1 {
		t.Fatalf("repo calls = %d, want 1", n)
	}
}

// bloom 读失败 fail-open：放行仓储（漏判会错杀真数据，绝不 fail-closed）。
func TestBloomErrorFailsOpen(t *testing.T) {
	repo := newFakeRepo[user](func(u *user) int64 { return u.ID }, nil)
	repo.byID[7] = &user{ID: 7, Name: "alice"}
	bf := &fakeBloom{items: map[string]bool{}, existsErr: errors.New("bloom down")}
	ctx := context.Background()
	cr := newBloomCachedRepo(repo, bf)

	got, err := cr.GetByID(ctx, 7)
	if err != nil || got.Name != "alice" {
		t.Fatalf("GetByID = %v, %v（bloom 故障必须放行仓储）", got, err)
	}
	if n := repo.count("GetByID"); n != 1 {
		t.Fatalf("repo calls = %d, want 1", n)
	}
}

// Create 把新 ID 加入 bloom（此后点读能正常穿透到仓储）。
func TestCreateAddsBloom(t *testing.T) {
	repo := newFakeRepo[user](func(u *user) int64 { return u.ID }, nil)
	bf := &fakeBloom{items: map[string]bool{}}
	ctx := context.Background()
	cr := newBloomCachedRepo(repo, bf)

	if err := cr.Create(ctx, &user{ID: 9, Name: "late"}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	bf.mu.Lock()
	added := bf.items["9"]
	bf.mu.Unlock()
	if !added {
		t.Fatal("Create 必须把新 ID 加入 bloom")
	}

	// 此后 bloom 放行 + 缓存正常工作
	got, err := cr.GetByID(ctx, 9)
	if err != nil || got.Name != "late" {
		t.Fatalf("GetByID after create = %v, %v", got, err)
	}
}

// 事务内 Create 提交后同样要进 bloom。
func TestTxCreateAddsBloomAfterCommit(t *testing.T) {
	var events []string
	repo := newFakeRepo[user](func(u *user) int64 { return u.ID }, &events)
	bf := &fakeBloom{items: map[string]bool{}}
	ctx := context.Background()
	cr := newBloomCachedRepo(repo, bf)

	if err := cr.RunInTx(ctx, func(tx crud.Repository[user, int64]) error {
		return tx.Create(ctx, &user{ID: 12, Name: "tx"})
	}); err != nil {
		t.Fatalf("RunInTx: %v", err)
	}
	bf.mu.Lock()
	added := bf.items["12"]
	bf.mu.Unlock()
	if !added {
		t.Fatal("事务提交后必须把新 ID 加入 bloom")
	}
}

// mgetCountingCache 包装 SingleFlightCache，统计 MGet 调用（断言快路径启用）。
type mgetCountingCache struct {
	inner  *dcache.SingleFlightCache[user]
	called *int
}

func (m *mgetCountingCache) MGet(ctx context.Context, keys ...string) (map[string]*user, error) {
	*m.called++
	return m.inner.MGet(ctx, keys...)
}
func (m *mgetCountingCache) Get(ctx context.Context, key string) (*user, error) {
	return m.inner.Get(ctx, key)
}
func (m *mgetCountingCache) Set(ctx context.Context, key string, value *user) error {
	return m.inner.Set(ctx, key, value)
}
func (m *mgetCountingCache) SetWithTTL(ctx context.Context, key string, value *user, ttl time.Duration) error {
	return m.inner.SetWithTTL(ctx, key, value, ttl)
}
func (m *mgetCountingCache) Del(ctx context.Context, key string) error {
	return m.inner.Del(ctx, key)
}
func (m *mgetCountingCache) DelBatch(ctx context.Context, keys ...string) error {
	return m.inner.DelBatch(ctx, keys...)
}
func (m *mgetCountingCache) Exists(ctx context.Context, key string) (bool, error) {
	return m.inner.Exists(ctx, key)
}
func (m *mgetCountingCache) GetOrLoad(ctx context.Context, key string) (*user, error) {
	return m.inner.GetOrLoad(ctx, key)
}
func (m *mgetCountingCache) Refresh(ctx context.Context, key string) (*user, error) {
	return m.inner.Refresh(ctx, key)
}

// GetByIDs 必须走 MGet 快路径（一轮一次批量），缺席键回退 GetOrLoad。
func TestGetByIDsUsesMGetFastPath(t *testing.T) {
	repo := newFakeRepo[user](func(u *user) int64 { return u.ID }, nil)
	repo.byID[1] = &user{ID: 1, Name: "a"}
	repo.byID[2] = &user{ID: 2, Name: "b"}
	ctx := context.Background()

	mgetCalls := 0
	cr := cached.NewRepository[user, int64](repo,
		func(src dcache.SourceFunc[user]) dcache.CacheAside[user] {
			local := dcache.NewLocalCache(dcache.LocalConfig[user]{
				TTL: time.Minute, Source: src, NullTTL: time.Minute,
			})
			return &mgetCountingCache{
				inner:  dcache.NewSingleFlightCache(local),
				called: &mgetCalls,
			}
		},
		cached.WithID[user, int64](func(u *user) int64 { return u.ID }),
	)

	got, err := cr.GetByIDs(ctx, []int64{1, 2, 99})
	if err != nil {
		t.Fatalf("GetByIDs: %v", err)
	}
	if mgetCalls != 1 {
		t.Fatalf("MGet calls = %d, want 1（快路径必须启用）", mgetCalls)
	}
	if len(got) != 2 {
		t.Fatalf("map size = %d, want 2", len(got))
	}
	// 第二轮：命中走 MGet，99 的 marker 缺席 → GetOrLoad 短路，仓储零新增
	if _, err = cr.GetByIDs(ctx, []int64{1, 2, 99}); err != nil {
		t.Fatalf("second GetByIDs: %v", err)
	}
	if n := repo.count("GetByID"); n != 3 {
		t.Fatalf("repo calls = %d, want 3（2 真值 + 1 缺席证明；marker 短路不得回源）", n)
	}
}

// 缓存后端故障降级直查时，bloom 前置门不旁路（降级窗口正是扫描高发期）。
func TestBloomGateSurvivesCacheDegrade(t *testing.T) {
	repo := newFakeRepo[user](func(u *user) int64 { return u.ID }, nil)
	repo.byID[7] = &user{ID: 7, Name: "alice"}
	bf := &fakeBloom{items: map[string]bool{"7": true}}
	ctx := context.Background()

	cr := cached.NewRepository[user, int64](repo,
		func(src dcache.SourceFunc[user]) dcache.CacheAside[user] {
			return &failingCache[user]{err: errors.New("redis down")}
		},
		cached.WithID[user, int64](func(u *user) int64 { return u.ID }),
		cached.WithBloomFilter[user, int64](bf),
	)

	if _, err := cr.GetByID(ctx, 42); !errors.Is(err, crud.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound（bloom 判不存在）", err)
	}
	if n := repo.count("GetByID"); n != 0 {
		t.Fatalf("repo calls = %d, want 0（降级路径不得绕过 bloom 门）", n)
	}
	// bloom 判"可能存在"：降级路径放行回源
	if _, err := cr.GetByID(ctx, 7); err != nil {
		t.Fatalf("GetByID(7): %v", err)
	}
	if n := repo.count("GetByID"); n != 1 {
		t.Fatalf("repo calls = %d, want 1", n)
	}
}
