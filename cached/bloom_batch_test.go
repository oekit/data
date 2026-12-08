package cached_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/oekit/data/cached"
)

// countingMBloom 实现 cached.BloomChecker + cached.BloomMExister，记录
// Exists / MExists 的调用次数与批量项数——data#408 的钉子要能看见
// 「往返数从 N 收敛为 1」这件事。
type countingMBloom struct {
	mu           sync.Mutex
	items        map[string]bool
	existsCalls  int
	mexistsCalls int
	mexistsItems int
	mexistsErr   error
}

func (f *countingMBloom) Exists(ctx context.Context, item string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.existsCalls++
	return f.items[item], nil
}

func (f *countingMBloom) Add(ctx context.Context, item string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items[item] = true
	return true, nil
}

func (f *countingMBloom) MExists(ctx context.Context, items ...string) ([]bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mexistsCalls++
	f.mexistsItems += len(items)
	if f.mexistsErr != nil {
		return nil, f.mexistsErr
	}
	out := make([]bool, 0, len(items))
	for _, it := range items {
		out = append(out, f.items[it])
	}
	return out, nil
}

func (f *countingMBloom) stats() (exists, mexists, mexistsItems int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.existsCalls, f.mexistsCalls, f.mexistsItems
}

// plainMBloom 只实现 BloomChecker（无 MExists 能力）——退化路径的锚点：
// 无批量能力时行为必须与本改动前逐字一致（逐 ID 一次 Exists）。
//
// ⚠️ 不能用嵌入（embed *countingMBloom）：嵌入会把 MExists 一并提升上去，
// 于是它**也**满足 BloomMExister，退化路径根本走不到。这里显式只实现
// Exists / Add 两个方法。
type plainMBloom struct {
	inner *countingMBloom
}

func (f *plainMBloom) Exists(ctx context.Context, item string) (bool, error) {
	return f.inner.Exists(ctx, item)
}

func (f *plainMBloom) Add(ctx context.Context, item string) (bool, error) {
	return f.inner.Add(ctx, item)
}

func newMBloomCachedRepo(repo *fakeRepo[user], bf cached.BloomChecker) *cached.CachedRepository[user, int64] {
	return cached.NewRepository[user, int64](repo, userCacheFactory,
		cached.WithID[user, int64](func(u *user) int64 { return u.ID }),
		cached.WithBloomFilter[user, int64](bf),
	)
}

// data#408 主钉子：批量点读的 bloom 判定只付**一次**往返。
//
// 缺陷形态（修复前）：pending 批里每个缺席键逐个走 GetByID → source →
// bloomGate → 一次 BF.EXISTS ⇒ N 个未热 ID = N 次 Redis 往返（bloom 本意
// 省 DB，却在批量路径上把往返数放大 N 倍）。
//
// 断言：
//   - MExists 恰好 1 次、批量项数 = 缺席键个数；
//   - 逐个 Exists **零次**（批量判定已经覆盖整批，不重复问）；
//   - 语义不变：bloom 判「绝对不存在」的 ID 不进 map、仓储零调用。
func TestGetByIDs_BloomBatchProbe_OneRoundTrip(t *testing.T) {
	repo := newFakeRepo[user](func(u *user) int64 { return u.ID }, nil)
	repo.byID[7] = &user{ID: 7, Name: "alice"}
	bf := &countingMBloom{items: map[string]bool{"7": true}}
	ctx := context.Background()
	cr := newMBloomCachedRepo(repo, bf)

	// 1、2 在 bloom 里（可能存在）；3、4 不在（绝对不存在）。
	got, err := cr.GetByIDs(ctx, []int64{1, 2, 3, 4})
	if err != nil {
		t.Fatalf("GetByIDs err = %v（未找到不算错误）", err)
	}
	if len(got) != 0 {
		t.Fatalf("map = %v, want 空（bloom 里没有 1/2 ⇒ 判「绝对不存在」，不得回源）", got)
	}
	if n := repo.count("GetByID"); n != 0 {
		t.Fatalf("repo calls = %d, want 0（bloom 挡穿，仓储零调用）", n)
	}
	exists, mexists, items := bf.stats()
	if mexists != 1 {
		t.Fatalf("MExists calls = %d, want 1（批量判定一次往返）", mexists)
	}
	if items != 4 {
		t.Fatalf("MExists items = %d, want 4（整批一次问完）", items)
	}
	if exists != 0 {
		t.Fatalf("Exists calls = %d, want 0（批量判定已覆盖，不得逐 ID 再问）", exists)
	}
}

// 判定「可能存在」的 ID 必须照常回源（批量判定不得改变放行方向）。
func TestGetByIDs_BloomBatchProbe_HitStillHitsRepo(t *testing.T) {
	repo := newFakeRepo[user](func(u *user) int64 { return u.ID }, nil)
	repo.byID[7] = &user{ID: 7, Name: "alice"}
	bf := &countingMBloom{items: map[string]bool{"7": true}}
	ctx := context.Background()
	cr := newMBloomCachedRepo(repo, bf)

	got, err := cr.GetByIDs(ctx, []int64{7})
	if err != nil {
		t.Fatalf("GetByIDs err = %v", err)
	}
	if got[7] == nil || got[7].Name != "alice" {
		t.Fatalf("map = %v, want 7=alice", got)
	}
	if n := repo.count("GetByID"); n != 1 {
		t.Fatalf("repo calls = %d, want 1（bloom 判「可能存在」⇒ 放行仓储）", n)
	}
	exists, mexists, _ := bf.stats()
	if mexists != 1 || exists != 0 {
		t.Fatalf("mexists=%d exists=%d, want 1/0", mexists, exists)
	}
}

// 后端无 MExists 能力 ⇒ 逐 ID 退化（往返数回到 N，语义不变）。
func TestGetByIDs_BloomBatchProbe_DegradesWithoutMExists(t *testing.T) {
	repo := newFakeRepo[user](func(u *user) int64 { return u.ID }, nil)
	inner := &countingMBloom{items: map[string]bool{}}
	bf := &plainMBloom{inner: inner}
	ctx := context.Background()
	cr := newMBloomCachedRepo(repo, bf)

	if _, err := cr.GetByIDs(ctx, []int64{1, 2, 3}); err != nil {
		t.Fatalf("GetByIDs err = %v", err)
	}
	exists, mexists, _ := inner.stats()
	if mexists != 0 {
		t.Fatalf("mexists = %d, want 0（后端无批量能力，不得调用）", mexists)
	}
	if exists != 3 {
		t.Fatalf("exists = %d, want 3（无批量能力 ⇒ 逐 ID 退化）", exists)
	}
	if n := repo.count("GetByID"); n != 0 {
		t.Fatalf("repo calls = %d, want 0（bloom 挡穿）", n)
	}
}

// 批量探测失败 ⇒ fail-open：退回逐 ID Exists，且不误杀真数据。
func TestGetByIDs_BloomBatchProbe_FailsOpen(t *testing.T) {
	repo := newFakeRepo[user](func(u *user) int64 { return u.ID }, nil)
	repo.byID[7] = &user{ID: 7, Name: "alice"}
	bf := &countingMBloom{items: map[string]bool{"7": true}, mexistsErr: errors.New("bloom down")}
	ctx := context.Background()
	cr := newMBloomCachedRepo(repo, bf)

	got, err := cr.GetByIDs(ctx, []int64{7})
	if err != nil {
		t.Fatalf("GetByIDs err = %v", err)
	}
	if got[7] == nil || got[7].Name != "alice" {
		t.Fatalf("map = %v, want 7=alice（探测失败必须 fail-open，不得错杀真数据）", got)
	}
	exists, mexists, _ := bf.stats()
	if mexists != 1 {
		t.Fatalf("mexists = %d, want 1", mexists)
	}
	if exists != 1 {
		t.Fatalf("exists = %d, want 1（探测失败 ⇒ 退回逐 ID Exists）", exists)
	}
	if n := repo.count("GetByID"); n != 1 {
		t.Fatalf("repo calls = %d, want 1", n)
	}
}

// 单键点读路径不受批量探测影响（godoc 承诺「单键 GetByID 路径维持现状」）。
func TestGetByID_SinglePath_UnaffectedByBatchProbe(t *testing.T) {
	repo := newFakeRepo[user](func(u *user) int64 { return u.ID }, nil)
	repo.byID[7] = &user{ID: 7, Name: "alice"}
	bf := &countingMBloom{items: map[string]bool{"7": true}}
	ctx := context.Background()
	cr := newMBloomCachedRepo(repo, bf)

	got, err := cr.GetByID(ctx, 7)
	if err != nil || got.Name != "alice" {
		t.Fatalf("GetByID = %v, %v", got, err)
	}
	exists, mexists, _ := bf.stats()
	if mexists != 0 {
		t.Fatalf("mexists = %d, want 0（单键路径不批量探测）", mexists)
	}
	if exists != 1 {
		t.Fatalf("exists = %d, want 1（单键路径照旧逐 ID 一次 Exists）", exists)
	}
}
