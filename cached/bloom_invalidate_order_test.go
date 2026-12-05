package cached_test

// F2（P1）回归：bloom 补录必须先于失效（Create / BatchCreate / 事务提交）。
//
// 缺陷形态：Create 落库后先 invalidate（删实体键 + bump 版本）、后
// bloomAdd。两者之间的窗口里缓存已无条目而 bloom 尚无新 ID，点读被
// bloomGate 判「绝对不存在」→ 直接 (nil, nil) → 后端写 null marker；
// bloomAdd 完成后 marker 不会消失，已落库的新行持续 ErrNotFound，
// 直到 NullTTL 到期（防穿透部件自造「数据消失」窗口）。
//
// 修法：先 bloomAdd 登记存在性，再 invalidate。窗口内的 miss 因 bloom
// 已登记而回源；失效完成时窗口内可能写下的 marker/旧值一并清掉。
// 全部用 channel 同步时序，不 sleep，-race 下稳定。

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	dcache "github.com/oekit/data/cache"
	"github.com/oekit/data/cached"
	"github.com/oekit/gormx/crud"
)

// eventBloom 记录 bloom 写事件（供与外层缓存 Del 的事件顺序断言）。
type eventBloom struct {
	mu     sync.Mutex
	items  map[string]bool
	events *[]string
	err    error
}

func (b *eventBloom) Exists(ctx context.Context, item string) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.items[item], nil
}

func (b *eventBloom) log(ev string) {
	b.mu.Lock()
	if b.events != nil {
		*b.events = append(*b.events, ev)
	}
	b.mu.Unlock()
}

func (b *eventBloom) Add(ctx context.Context, item string) (bool, error) {
	b.log("bloom:add:" + item)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.err != nil {
		return false, b.err
	}
	b.items[item] = true
	return true, nil
}

func (b *eventBloom) MAdd(ctx context.Context, items ...string) ([]bool, error) {
	for _, item := range items {
		b.log("bloom:add:" + item)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.err != nil {
		return nil, b.err
	}
	out := make([]bool, len(items))
	for i, item := range items {
		out[i] = !b.items[item]
		b.items[item] = true
	}
	return out, nil
}

// newEventBloomRepo 组装「事件 bloom + 记录 Del 事件的缓存包装」。
func newEventBloomRepo(repo *fakeRepo[user], bf *eventBloom, events *[]string,
	onError func(context.Context, string, []string, error)) *cached.CachedRepository[user, int64] {
	return cached.NewRepository[user, int64](repo,
		func(src dcache.SourceFunc[user]) dcache.CacheAside[user] {
			return &recordingCache[user]{inner: userCacheFactory(src), events: events}
		},
		cached.WithID[user, int64](func(u *user) int64 { return u.ID }),
		cached.WithBloomFilter[user, int64](bf),
		cached.WithOnError[user, int64](onError),
	)
}

// eventIndex 返回第一个等于 ev 的事件下标（无则 -1）。
func eventIndex(events []string, ev string) int {
	for i, e := range events {
		if e == ev {
			return i
		}
	}
	return -1
}

// firstEventIndex 返回第一个匹配前缀的事件下标（无则 -1）。
func firstEventIndex(events []string, prefix string) int {
	for i, e := range events {
		if strings.HasPrefix(e, prefix) {
			return i
		}
	}
	return -1
}

// TestCreateBloomsBeforeInvalidate 顺序契约：Create 的 bloom 写必须发生在
// 实体键删除之前（修复前 cache:del 先出现）。
func TestCreateBloomsBeforeInvalidate(t *testing.T) {
	var events []string
	repo := newFakeRepo[user](func(u *user) int64 { return u.ID }, nil)
	bf := &eventBloom{items: map[string]bool{}, events: &events}
	ctx := context.Background()
	cr := newEventBloomRepo(repo, bf, &events, nil)

	if err := cr.Create(ctx, &user{ID: 9, Name: "new"}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	bloomAt := eventIndex(events, "bloom:add:9")
	delAt := firstEventIndex(events, "cache:del:")
	if bloomAt < 0 {
		t.Fatalf("Create 未补录 bloom: %v", events)
	}
	if delAt < 0 {
		t.Fatalf("Create 未失效实体键: %v", events)
	}
	if bloomAt > delAt {
		t.Fatalf("bloom 补录必须早于失效（F2）：events = %v", events)
	}
}

// TestTxCreateBloomsBeforeInvalidate 事务提交路径同款顺序契约。
func TestTxCreateBloomsBeforeInvalidate(t *testing.T) {
	var events []string
	repo := newFakeRepo[user](func(u *user) int64 { return u.ID }, &events)
	bf := &eventBloom{items: map[string]bool{}, events: &events}
	ctx := context.Background()
	cr := newEventBloomRepo(repo, bf, &events, nil)

	if err := cr.RunInTx(ctx, func(tx crud.Repository[user, int64]) error {
		return tx.Create(ctx, &user{ID: 12, Name: "tx"})
	}); err != nil {
		t.Fatalf("RunInTx: %v", err)
	}
	bloomAt := eventIndex(events, "bloom:add:12")
	delAt := firstEventIndex(events, "cache:del:")
	if bloomAt < 0 || delAt < 0 {
		t.Fatalf("事务提交后应补录 bloom 并失效实体键，events = %v", events)
	}
	if bloomAt > delAt {
		t.Fatalf("事务提交路径 bloom 补录必须早于失效（F2）：events = %v", events)
	}
}

// gatedBloom 在首次 Add/MAdd 时阻塞（进入信号 + 放行通道），供确定性交错。
// Exists 不经过阻塞门——模拟补录在途时点读的真实观测面。
type gatedBloom struct {
	mu      sync.Mutex
	items   map[string]bool
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func newGatedBloom() *gatedBloom {
	return &gatedBloom{
		items:   map[string]bool{},
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}
}

func (b *gatedBloom) gate() {
	b.once.Do(func() {
		close(b.entered)
		<-b.release
	})
}

func (b *gatedBloom) Exists(ctx context.Context, item string) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.items[item], nil
}

func (b *gatedBloom) Add(ctx context.Context, item string) (bool, error) {
	b.gate()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.items[item] = true
	return true, nil
}

func (b *gatedBloom) MAdd(ctx context.Context, items ...string) ([]bool, error) {
	b.gate()
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]bool, len(items))
	for i, item := range items {
		out[i] = !b.items[item]
		b.items[item] = true
	}
	return out, nil
}

func (b *gatedBloom) remove(item string) {
	b.mu.Lock()
	delete(b.items, item)
	b.mu.Unlock()
}

// TestCreateBloomAddInFlight_ConcurrentReadDoesNotPoisonCache 确定性交错：
// 阻塞 bloomAdd（补录在途、尚未登记），并发 GetByID 不得因「缓存已被
// 失效 + bloom 尚无 ID」而写下 null marker；放行后必须能读到落库新值。
//
// 时序：
//  1. 预热 ID 7 的旧值（bloom 暂标 7 存在，仅用于让预热穿过前置门；
//     随后移除，模拟「补录尚未覆盖该 ID」）。
//  2. Create(7, new) 提交 → afterWrite 在 bloomAdd 处阻塞。
//  3. 并发 GetByID(7)：修复后失效尚未执行，命中旧缓存（非 null marker /
//     非 ErrNotFound）；修复前失效已执行，bloom 无 7 → null marker。
//  4. 放行 bloomAdd → 失效清掉旧值与窗口内 marker。
//  5. 再读必须回源拿到 new（修复前 marker 仍在 → ErrNotFound）。
func TestCreateBloomAddInFlight_ConcurrentReadDoesNotPoisonCache(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo[user](func(u *user) int64 { return u.ID }, nil)
	repo.byID[7] = &user{ID: 7, Name: "old"}

	bf := newGatedBloom()
	bf.items["7"] = true // 仅让预热点读穿过前置门，随后移除

	cr := cached.NewRepository[user, int64](repo, userCacheFactory,
		cached.WithID[user, int64](func(u *user) int64 { return u.ID }),
		cached.WithBloomFilter[user, int64](bf),
	)

	warm, err := cr.GetByID(ctx, 7)
	if err != nil || warm.Name != "old" {
		t.Fatalf("预热 GetByID = %v, %v", warm, err)
	}
	if n := repo.count("GetByID"); n != 1 {
		t.Fatalf("预热回源次数 = %d, want 1", n)
	}
	bf.remove("7") // Create 是「新登记」：补录完成前 bloom 无 7

	createDone := make(chan error, 1)
	go func() {
		createDone <- cr.Create(ctx, &user{ID: 7, Name: "new"})
	}()

	<-bf.entered // Create 已提交并进入 bloomAdd（失效尚未执行）

	// 并发点读：修复后此刻 L1 仍有旧值（失效后置），修复前失效已发生
	// 且 bloom 无 7 → bloomGate 直接返回 (nil, nil) → 写 null marker。
	during, duringErr := cr.GetByID(ctx, 7)
	if duringErr != nil {
		t.Fatalf("bloomAdd 在途时并发 GetByID = %v（失效不得早于 bloom 补录）", duringErr)
	}
	if during == nil || during.Name != "old" {
		t.Fatalf("bloomAdd 在途时并发 GetByID = %v, want 旧缓存值（尚未失效）", during)
	}

	close(bf.release)
	if cerr := <-createDone; cerr != nil {
		t.Fatalf("Create: %v", cerr)
	}

	// 放行后失效已清掉旧值（以及并发读窗口可能写下的 marker）：
	// 必须回源读到新值，而不是命中残留 null marker。
	after, err := cr.GetByID(ctx, 7)
	if err != nil {
		t.Fatalf("Create 完成后 GetByID = %v（null marker 残留毒化）", err)
	}
	if after == nil || after.Name != "new" {
		t.Fatalf("Create 完成后 GetByID = %v, want new", after)
	}
}

// TestCreateBloomAddInFlight_FreshIDNotStuckNotFound 新 ID（无预热缓存）：
// bloomAdd 在途时并发点读可能被前置门挡一次，但放行后失效必须清掉该
// marker；Create 返回后的点读必须读到落库新值（修复前 marker 残留，
// 新行持续 ErrNotFound）。
func TestCreateBloomAddInFlight_FreshIDNotStuckNotFound(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo[user](func(u *user) int64 { return u.ID }, nil)

	bf := newGatedBloom()
	cr := cached.NewRepository[user, int64](repo, userCacheFactory,
		cached.WithID[user, int64](func(u *user) int64 { return u.ID }),
		cached.WithBloomFilter[user, int64](bf),
	)

	createDone := make(chan error, 1)
	go func() {
		createDone <- cr.Create(ctx, &user{ID: 9, Name: "fresh"})
	}()

	<-bf.entered // 已提交、bloomAdd 在途、失效未执行
	// 此窗口内的读允许被前置门挡（bloom 确实尚未登记），关键是它写下的
	// null marker 必须被紧随 bloomAdd 之后的失效清掉。
	_, _ = cr.GetByID(ctx, 9)

	close(bf.release)
	if cerr := <-createDone; cerr != nil {
		t.Fatalf("Create: %v", cerr)
	}

	before := repo.count("GetByID")
	got, err := cr.GetByID(ctx, 9)
	if err != nil {
		t.Fatalf("Create 完成后 GetByID = %v（窗口内 null marker 残留）", err)
	}
	if got == nil || got.Name != "fresh" {
		t.Fatalf("Create 完成后 GetByID = %v, want fresh", got)
	}
	if n := repo.count("GetByID") - before; n != 1 {
		t.Fatalf("Create 完成后 GetByID 回源次数 = %d, want 1（marker 必须已清）", n)
	}
}

// TestCreateBloomAddFailureStillInvalidates bloomAdd 失败时失效仍必须执行
// （失败方向安全：缓存失效优先于补录），错误经 onError op="bloom" 上报。
func TestCreateBloomAddFailureStillInvalidates(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo[user](func(u *user) int64 { return u.ID }, nil)
	repo.byID[7] = &user{ID: 7, Name: "old"}

	var events []string
	bf := &eventBloom{items: map[string]bool{"7": true}, events: &events, err: errors.New("bloom down")}
	var ops []string
	cr := newEventBloomRepo(repo, bf, &events, func(ctx context.Context, op string, keys []string, err error) {
		ops = append(ops, op)
	})

	warm, err := cr.GetByID(ctx, 7)
	if err != nil || warm.Name != "old" {
		t.Fatalf("预热 GetByID = %v, %v", warm, err)
	}

	if cerr := cr.Create(ctx, &user{ID: 7, Name: "new"}); cerr != nil {
		t.Fatalf("Create（bloom 故障不应阻断写）: %v", cerr)
	}
	if eventIndex(events, "bloom:add:7") < 0 {
		t.Fatalf("应尝试补录 bloom，events = %v", events)
	}
	delAt := firstEventIndex(events, "cache:del:")
	bloomAt := firstEventIndex(events, "bloom:")
	if delAt < 0 || bloomAt < 0 || bloomAt > delAt {
		t.Fatalf("bloomAdd 失败后仍必须先补录（失败）再失效：events = %v", events)
	}
	found := false
	for _, op := range ops {
		if op == "bloom" {
			found = true
		}
	}
	if !found {
		t.Fatalf("bloom 失败必须经 onError op=\"bloom\" 上报，got %v", ops)
	}

	got, err := cr.GetByID(ctx, 7)
	if err != nil || got.Name != "new" {
		t.Fatalf("bloom 补录失败不得阻止失效：GetByID = %v, %v", got, err)
	}
}

// TestBatchCreateBloomsBeforeInvalidate BatchCreate 同款顺序契约（多 ID
// 一批 bloom 写先于一次批量失效）。
func TestBatchCreateBloomsBeforeInvalidate(t *testing.T) {
	var events []string
	repo := newFakeRepo[user](func(u *user) int64 { return u.ID }, nil)
	bf := &eventBloom{items: map[string]bool{}, events: &events}
	ctx := context.Background()
	cr := newEventBloomRepo(repo, bf, &events, nil)

	if err := cr.BatchCreate(ctx, []*user{{ID: 21, Name: "a"}, {ID: 22, Name: "b"}}, 10); err != nil {
		t.Fatalf("BatchCreate: %v", err)
	}
	lastBloom := -1
	firstDel := -1
	for i, ev := range events {
		if strings.HasPrefix(ev, "bloom:add:") {
			lastBloom = i
		}
		if strings.HasPrefix(ev, "cache:del:") && firstDel < 0 {
			firstDel = i
		}
	}
	if lastBloom < 0 || firstDel < 0 {
		t.Fatalf("BatchCreate 应补录 bloom 并失效，events = %v", events)
	}
	if lastBloom > firstDel {
		t.Fatalf("BatchCreate 的 bloom 补录必须全部早于失效：events = %v", events)
	}
}
