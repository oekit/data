package twolevel_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	datacache "github.com/oekit/data/cache"
	"github.com/oekit/data/twolevel"
)

// fakeLocal 记录操作事件的本地缓存 fake（供双删顺序断言），并实现
// cache.InvalidationGuard 满足构造期能力契约。
type fakeLocal struct {
	mu     sync.Mutex
	store  map[string]int
	gens   map[string]datacache.Generation
	seq    datacache.Generation
	events *[]string
}

func newFakeLocal(events *[]string) *fakeLocal {
	return &fakeLocal{store: map[string]int{}, gens: map[string]datacache.Generation{}, events: events}
}

func (f *fakeLocal) bumpGenLocked(key string) {
	f.seq++
	f.gens[key] = f.seq
}

func (f *fakeLocal) GenerationSnapshot(ctx context.Context, key string) (datacache.Generation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.gens[key], nil
}

func (f *fakeLocal) SetIfUnchanged(ctx context.Context, key string, value *int, gen datacache.Generation) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.gens[key] != gen {
		return false, nil
	}
	f.store[key] = *value
	f.bumpGenLocked(key)
	return true, nil
}

func (f *fakeLocal) log(ev string) {
	f.mu.Lock()
	*f.events = append(*f.events, ev)
	f.mu.Unlock()
}

func (f *fakeLocal) Get(ctx context.Context, key string) (*int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if v, ok := f.store[key]; ok {
		v := v
		return &v, nil
	}
	return nil, nil
}
func (f *fakeLocal) Set(ctx context.Context, key string, value *int) error {
	f.mu.Lock()
	f.store[key] = *value
	f.bumpGenLocked(key)
	f.mu.Unlock()
	return nil
}
func (f *fakeLocal) SetWithTTL(ctx context.Context, key string, value *int, ttl time.Duration) error {
	return f.Set(ctx, key, value)
}
func (f *fakeLocal) Del(ctx context.Context, key string) error {
	f.log("local:del:" + key)
	f.mu.Lock()
	delete(f.store, key)
	f.bumpGenLocked(key)
	f.mu.Unlock()
	return nil
}
func (f *fakeLocal) DelBatch(ctx context.Context, keys ...string) error {
	for _, k := range keys {
		if err := f.Del(ctx, k); err != nil {
			return err
		}
	}
	return nil
}
func (f *fakeLocal) Exists(ctx context.Context, key string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.store[key]
	return ok, nil
}

// fakeRemote 记录操作事件的远端缓存 fake。
type fakeRemote struct {
	mu      sync.Mutex
	store   map[string]int
	events  *[]string
	source  datacache.SourceFunc[int]
	mgetErr error
}

func newFakeRemote(events *[]string, source datacache.SourceFunc[int]) *fakeRemote {
	return &fakeRemote{store: map[string]int{}, events: events, source: source}
}

func (f *fakeRemote) count(op string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, e := range *f.events {
		if e == "remote:"+op {
			n++
		}
	}
	return n
}

func (f *fakeRemote) Get(ctx context.Context, key string) (*int, error) {
	f.mu.Lock()
	*f.events = append(*f.events, "remote:Get")
	v, ok := f.store[key]
	f.mu.Unlock()
	if ok {
		v := v
		return &v, nil
	}
	return nil, nil
}
func (f *fakeRemote) Set(ctx context.Context, key string, value *int) error {
	f.mu.Lock()
	f.store[key] = *value
	f.mu.Unlock()
	return nil
}
func (f *fakeRemote) SetWithTTL(ctx context.Context, key string, value *int, ttl time.Duration) error {
	return f.Set(ctx, key, value)
}
func (f *fakeRemote) Del(ctx context.Context, key string) error {
	f.mu.Lock()
	*f.events = append(*f.events, "remote:Del")
	delete(f.store, key)
	f.mu.Unlock()
	return nil
}
func (f *fakeRemote) DelBatch(ctx context.Context, keys ...string) error {
	for _, k := range keys {
		if err := f.Del(ctx, k); err != nil {
			return err
		}
	}
	return nil
}
func (f *fakeRemote) Exists(ctx context.Context, key string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.store[key]
	return ok, nil
}
func (f *fakeRemote) GetOrLoad(ctx context.Context, key string) (*int, error) {
	f.mu.Lock()
	*f.events = append(*f.events, "remote:GetOrLoad")
	v, ok := f.store[key]
	f.mu.Unlock()
	if ok {
		v := v
		return &v, nil
	}
	if f.source == nil {
		return nil, nil
	}
	out, err := f.source(ctx, key)
	if err != nil || out == nil {
		return out, err
	}
	// CacheAside 契约：GetOrLoad 命中 Source 后回填远端（F3 的 L2 在场
	// 复核依赖该语义；此前的 fake 只返回不回填，不是合格实现）。
	f.mu.Lock()
	f.store[key] = *out
	f.mu.Unlock()
	return out, nil
}
func (f *fakeRemote) Refresh(ctx context.Context, key string) (*int, error) {
	if err := f.Del(ctx, key); err != nil {
		return nil, err
	}
	return f.GetOrLoad(ctx, key)
}

// L1 命中不打 L2；L2 命中回填 L1（第二次读 L1 命中，remote 不再被调）。
func TestTwoLevelReadThroughAndBackfill(t *testing.T) {
	var events []string
	ctx := context.Background()
	local := newFakeLocal(&events)
	source := func(ctx context.Context, key string) (*int, error) {
		v := 42
		return &v, nil
	}
	remote := newFakeRemote(&events, source)

	c, err := twolevel.NewTwoLevelCache[int](local, remote)
	if err != nil {
		t.Fatalf("NewTwoLevelCache: %v", err)
	}

	v, err := c.GetOrLoad(ctx, "k")
	if err != nil || v == nil || *v != 42 {
		t.Fatalf("first GetOrLoad = %v, %v", v, err)
	}
	// L2 命中后必须回填 L1：第二次走 L1，remote.GetOrLoad 只调一次
	v2, err := c.GetOrLoad(ctx, "k")
	if err != nil || v2 == nil || *v2 != 42 {
		t.Fatalf("second GetOrLoad = %v, %v", v2, err)
	}
	if n := remote.count("GetOrLoad"); n != 1 {
		t.Fatalf("remote.GetOrLoad calls = %d, want 1（第二次必须 L1 命中）", n)
	}
	if ok, _ := local.Exists(ctx, "k"); !ok {
		t.Fatal("L2 命中后未回填 L1")
	}
}

// SetWithTTL 的显式 TTL 同时作用于 L1 与 L2（否则 L1 长驻吞掉短 TTL）。
func TestSetWithTTLPropagatesToBothLevels(t *testing.T) {
	ctx := context.Background()
	c := newTwoLevelInt(t, time.Hour, nil) // L1/L2 默认 TTL 1h

	v := 7
	if err := c.SetWithTTL(ctx, "short", &v, 30*time.Millisecond); err != nil {
		t.Fatalf("SetWithTTL: %v", err)
	}
	time.Sleep(80 * time.Millisecond) // 超过显式 TTL

	got, err := c.Get(ctx, "short")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got != nil {
		t.Fatalf("显式短 TTL 后 L1 仍返回 %v——TTL 未传导到 L1", *got)
	}
	// L1 过期后读穿 L2：L2 的同 TTL 也应已过期（走 GetOrLoad 验证不复活旧值）
	v2, err := c.GetOrLoad(ctx, "short")
	if err != nil {
		t.Fatalf("GetOrLoad: %v", err)
	}
	if v2 != nil {
		t.Fatalf("显式短 TTL 后 L2 仍返回 %v——TTL 未传导到 L2", *v2)
	}
}

// Del 双删两级，顺序必须先远端后本地：
// 远端失败时本地已删，读路径回填的是远端旧值（窗口为 L2 剩余 TTL）；
// 反序则本地旧值会活过整个 L1 TTL。
func TestDelDeletesRemoteBeforeLocal(t *testing.T) {
	var events []string
	ctx := context.Background()
	local := newFakeLocal(&events)
	remote := newFakeRemote(&events, nil)

	c, err := twolevel.NewTwoLevelCache[int](local, remote)
	if err != nil {
		t.Fatalf("NewTwoLevelCache: %v", err)
	}
	if err := c.Del(ctx, "k"); err != nil {
		t.Fatalf("Del: %v", err)
	}

	remoteAt, localAt := -1, -1
	for i, e := range events {
		if e == "remote:Del" && remoteAt < 0 {
			remoteAt = i
		}
		if e == "local:del:k" && localAt < 0 {
			localAt = i
		}
	}
	if remoteAt < 0 || localAt < 0 {
		t.Fatalf("两级都必须被删: %v", events)
	}
	if remoteAt > localAt {
		t.Fatalf("必须先删远端后删本地: %v", events)
	}
}

// L2 null marker 防穿透：Source 只被调一次，后续被 L2 marker 挡住。
func TestNullMarkerDelegatedToRemote(t *testing.T) {
	ctx := context.Background()
	sourceCalls := 0
	source := func(ctx context.Context, key string) (*int, error) {
		sourceCalls++
		return nil, nil
	}
	c := newTwoLevelInt(t, time.Minute, source)

	for i := 0; i < 3; i++ {
		v, err := c.GetOrLoad(ctx, "ghost")
		if err != nil || v != nil {
			t.Fatalf("GetOrLoad #%d = %v, %v, want (nil, nil)", i+1, v, err)
		}
	}
	if sourceCalls != 1 {
		t.Fatalf("source calls = %d, want 1（防穿透委托 L2 marker）", sourceCalls)
	}
}

// 远端错误原样透传，不回填 L1。
func TestRemoteErrorPropagatesWithoutBackfill(t *testing.T) {
	var events []string
	ctx := context.Background()
	local := newFakeLocal(&events)
	remote := newFakeRemote(&events, nil)
	// 构造 GetOrLoad 报错的远端：GetOrLoad 先记事件再走 source——
	// 这里用返回错误的 source 模拟远端回源失败
	boom := errors.New("redis down")
	remote.source = func(ctx context.Context, key string) (*int, error) {
		return nil, boom
	}

	c, err := twolevel.NewTwoLevelCache[int](local, remote)
	if err != nil {
		t.Fatalf("NewTwoLevelCache: %v", err)
	}
	if _, err = c.GetOrLoad(ctx, "k"); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
	if ok, _ := local.Exists(ctx, "k"); ok {
		t.Fatal("远端错误时不得回填 L1")
	}
}

// 构造期校验：nil 后端必须被拒绝；local 不实现 InvalidationGuard 同样
// 返回 error 拒绝（不再静默退回裸 Set）。
func TestNewTwoLevelCacheRejectsNil(t *testing.T) {
	var events []string
	local := newFakeLocal(&events)
	remote := newFakeRemote(&events, nil)

	if _, err := twolevel.NewTwoLevelCache[int](nil, remote); err == nil {
		t.Fatal("nil local 必须被拒绝")
	}
	if _, err := twolevel.NewTwoLevelCache[int](local, nil); err == nil {
		t.Fatal("nil remote 必须被拒绝")
	}
}

// unguardedLocal 只暴露 Cache[int] 方法集、不暴露 InvalidationGuard。
type unguardedLocal struct{ datacache.Cache[int] }

func TestNewTwoLevelCacheRejectsLocalWithoutInvalidationGuard(t *testing.T) {
	inner := datacache.NewLocalCache(datacache.LocalConfig[int]{TTL: time.Minute})
	t.Cleanup(func() { _ = inner.Close(context.Background()) })
	local := unguardedLocal{Cache: inner}
	var events []string
	remote := newFakeRemote(&events, nil)

	if _, err := twolevel.NewTwoLevelCache[int](local, remote); err == nil {
		t.Fatal("local 缺少 cache.InvalidationGuard 必须在构造期返回 error 拒绝")
	}
}

// closeErrLocal 注入 L1 Close 错误并记录调用次数（验证首次错误缓存）。
type closeErrLocal struct {
	*fakeLocal
	closes   int
	closeErr error
}

func (l *closeErrLocal) Close(context.Context) error {
	l.closes++
	return l.closeErr
}

// TestCloseCachesFirstError 回归：Close 的 L1 错误此前只存在首次调用局部
// 变量里，sync.Once 的后续调用返回 nil——首次关闭失败被静默吞掉。修复后
// 每次 Close 都返回首次关闭的结果（与 redisx.Client.Close 同口径），底层
// local.Close 仍只调一次。
func TestCloseCachesFirstError(t *testing.T) {
	ctx := context.Background()
	var events []string
	boom := errors.New("local close boom")
	local := &closeErrLocal{fakeLocal: newFakeLocal(&events), closeErr: boom}
	c, err := twolevel.NewTwoLevelCache[int](local, newFakeRemote(&events, nil))
	if err != nil {
		t.Fatalf("NewTwoLevelCache: %v", err)
	}
	for i := 1; i <= 2; i++ {
		if err := c.Close(ctx); !errors.Is(err, boom) {
			t.Fatalf("Close #%d: want errors.Is(err, boom), got %v", i, err)
		}
	}
	if local.closes != 1 {
		t.Fatalf("local.Close 应只调一次（sync.Once），实际 %d 次", local.closes)
	}
}

// Close 幂等（无 bus 时只关 L1 清理 goroutine）。
func TestCloseIdempotent(t *testing.T) {
	ctx := context.Background()
	var events []string
	c, err := twolevel.NewTwoLevelCache[int](
		datacache.NewLocalCache(datacache.LocalConfig[int]{TTL: time.Minute}),
		newFakeRemote(&events, nil),
	)
	if err != nil {
		t.Fatalf("NewTwoLevelCache: %v", err)
	}
	if err := c.Close(ctx); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	if err := c.Close(ctx); err != nil {
		t.Fatalf("second Close（必须幂等）: %v", err)
	}
}
