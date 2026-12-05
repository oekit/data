//go:build integration

package twolevel_test

// 真实 Redis 集成测试（build tag integration）：本包单测全部跑 miniredis，
// 以下路径只在真实 redis-server（7.x）上成立，必须单独钉住：
//
//   - 跨实例失效广播：Bus 走真实 pub/sub（订阅握手、连接级路由、消息投递）；
//     miniredis 的 pub/sub 是进程内直投，抓不住真实链路的时序与丢消息形态；
//   - L2 旁路失效（不经 Bus）下 v0.27.0 的 L1 回填复核（F3）：L2 的世代守卫
//     与 twolevel 的 Exists 复查都依赖真实 Lua 快照/世代键语义；
//   - DelBatch 一次广播多键的批处理路径。
//
// 运行：REDIS_ADDR=127.0.0.1:16381 GOWORK=off go test -tags=integration ./twolevel/
// REDIS_ADDR 缺省 127.0.0.1:6379、REDIS_DB 缺省 4；连接失败整组 Skip。
// 各用例用 run 唯一前缀 + 清理（不 FlushDB）：`go test ./...` 会并行执行多个
// 包，FlushDB 会抹掉同 DB 上其他包的在途键。

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	datacache "github.com/oekit/data/cache"
	"github.com/oekit/data/rediscache"
	"github.com/oekit/data/twolevel"
	"github.com/oekit/redisx"
)

const (
	itRedisDefaultAddr = "127.0.0.1:6379"
	itRedisDefaultDB   = 4
)

// itRedisEnv 是集成测试的连接参数（地址 + DB 序号）。
type itRedisEnv struct {
	addr string
	db   int
}

// newITRedisEnv 解析 REDIS_ADDR / REDIS_DB（缺省 127.0.0.1:6379 / 4）。
func newITRedisEnv(t *testing.T) *itRedisEnv {
	t.Helper()
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		addr = itRedisDefaultAddr
	}
	db := itRedisDefaultDB
	if raw := os.Getenv("REDIS_DB"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			t.Fatalf("REDIS_DB=%q 不是合法的 DB 序号", raw)
		}
		db = n
	}
	return &itRedisEnv{addr: addr, db: db}
}

// client 建一个 go-redis 客户端并 Ping 探活；不可达时整组 Skip（无 service
// 的环境保持绿）。Ping 用 MaxRetries=-1 快速失败，不在拨号上耗重试预算。
func (e *itRedisEnv) client(t *testing.T) *goredis.Client {
	t.Helper()
	c := goredis.NewClient(&goredis.Options{
		Addr:         e.addr,
		DB:           e.db,
		DialTimeout:  time.Second,
		ReadTimeout:  2 * time.Second,
		WriteTimeout: 2 * time.Second,
		MaxRetries:   -1,
	})
	t.Cleanup(func() { _ = c.Close() })
	if err := c.Ping(context.Background()).Err(); err != nil {
		t.Skipf("integration: redis 不可用（REDIS_ADDR=%s）: %v", e.addr, err)
	}
	return c
}

// busClient 建 Bus 专用的 redisx.Client（自己的连接池，与业务数据面隔离）。
func (e *itRedisEnv) busClient(t *testing.T) *redisx.Client {
	t.Helper()
	c, err := redisx.NewClientFromAddr(e.addr, "", e.db)
	if err != nil {
		t.Fatalf("redisx client: %v", err)
	}
	t.Cleanup(func() { _ = c.Close(context.Background()) })
	if err := c.Ping(context.Background()).Err(); err != nil {
		t.Skipf("integration: redis 不可用（REDIS_ADDR=%s）: %v", e.addr, err)
	}
	return c
}

// itPrefix 生成本次运行唯一的键前缀：并行包/重复运行互不干扰。
func itPrefix(t *testing.T, scope string) string {
	t.Helper()
	return fmt.Sprintf("it:twolevel:%s:%s:%d:", scope, t.Name(), time.Now().UnixNano())
}

// itChannel 生成本用例唯一的 pub/sub 频道（PUBSUB NUMSUB 不被其他用例污染）。
func itChannel(t *testing.T, scope string) string {
	t.Helper()
	return fmt.Sprintf("it:twolevel:%s:%s:%d:evict", scope, t.Name(), time.Now().UnixNano())
}

// cleanupITPrefix 删除本次用例写下的条目键与世代键（best-effort）。
// 世代键形如 gen:{<fullKey>}，不落在条目前缀下，需单独 SCAN。
func cleanupITPrefix(t *testing.T, client *goredis.Client, prefix string) {
	t.Helper()
	ctx := context.Background()
	for _, pattern := range []string{prefix + "*", "gen:{" + prefix + "*"} {
		var cursor uint64
		for {
			keys, next, err := client.Scan(ctx, cursor, pattern, 100).Result()
			if err != nil {
				t.Logf("integration: 清理扫描 %q 失败: %v", pattern, err)
				break
			}
			if len(keys) > 0 {
				if err := client.Del(ctx, keys...).Err(); err != nil {
					t.Logf("integration: 清理删除 %q 失败: %v", pattern, err)
				}
			}
			cursor = next
			if cursor == 0 {
				break
			}
		}
	}
}

// waitITSubscribers 用 PUBSUB NUMSUB 做订阅就绪握手：轮询到频道上的服务端
// 订阅数达到 want 才返回（不固定 sleep）。Client.Subscribe 只写订阅命令、
// 不等确认，直接发布可能落在订阅生效前而丢消息——这是跨实例广播在真实
// Redis 上唯一的时序前提。
func waitITSubscribers(t *testing.T, client *goredis.Client, channel string, want int64) {
	t.Helper()
	if want <= 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	var got int64
	for {
		counts, err := client.PubSubNumSub(ctx, channel).Result()
		if err != nil {
			t.Fatalf("PUBSUB NUMSUB %q: %v", channel, err)
		}
		got = counts[channel]
		if got >= want {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("等待广播订阅就绪超时：channel=%q NUMSub=%d want>=%d", channel, got, want)
		case <-ticker.C:
		}
	}
}

// itSource 是带可变值域与调用计数的数据源。
type itSource struct {
	mu     sync.Mutex
	values map[string]int
	calls  int
}

func newITSource(values map[string]int) *itSource {
	return &itSource{values: values}
}

func (s *itSource) load(_ context.Context, key string) (*int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	v, ok := s.values[key]
	if !ok {
		return nil, nil
	}
	return &v, nil
}

func (s *itSource) set(key string, v int) {
	s.mu.Lock()
	s.values[key] = v
	s.mu.Unlock()
}

func (s *itSource) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

// newITCache 组装一个挂在真实 Redis 上的两级缓存实例：
// L1=LocalCache、L2=rediscache.NewRedisCache（门面）、Bus 走真实 pub/sub。
func newITCache(t *testing.T, env *itRedisEnv, prefix, channel string, src datacache.SourceFunc[int]) (*twolevel.TwoLevelCache[int], *datacache.LocalCache[int]) {
	t.Helper()
	local := datacache.NewLocalCache(datacache.LocalConfig[int]{
		TTL:               time.Minute,
		NoBackgroundSweep: true,
	})
	remote := rediscache.NewRedisCache[int](env.client(t), rediscache.RedisConfig[int]{
		Prefix: prefix,
		TTL:    time.Minute,
		Source: src,
	})
	c, err := twolevel.NewTwoLevelCache[int](local, remote,
		twolevel.WithBus[int](twolevel.NewBus(env.busClient(t), channel)))
	if err != nil {
		t.Fatalf("NewTwoLevelCache: %v", err)
	}
	if err := c.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = c.Close(context.Background()) })
	return c, local
}

// TestRealRedis_BusCrossInstanceEviction 跨实例失效广播：A/B 共享同一 Redis
// 与同一键前缀；A 预热 L1/L2 后数据源换新值，B 的 Del 经真实 pub/sub 广播，
// A 的 L1 被驱逐、下一次 GetOrLoad 回源拿到新值。
//
// L1 TTL 为 1 分钟，轮询窗口 5 秒——驱逐只可能来自广播（TTL 不会先到）。
func TestRealRedis_BusCrossInstanceEviction(t *testing.T) {
	env := newITRedisEnv(t)
	client := env.client(t)
	prefix := itPrefix(t, "bus")
	t.Cleanup(func() { cleanupITPrefix(t, client, prefix) })
	channel := itChannel(t, "bus")

	src := newITSource(map[string]int{"shared": 1})
	cacheA, localA := newITCache(t, env, prefix, channel, src.load)
	cacheB, localB := newITCache(t, env, prefix, channel, src.load)

	// 订阅就绪握手：A/B 各一条服务端订阅后，一次发布即可送达。
	waitITSubscribers(t, client, channel, 2)

	ctx := context.Background()
	got, err := cacheA.GetOrLoad(ctx, "shared")
	if err != nil || got == nil || *got != 1 {
		t.Fatalf("预热 GetOrLoad = (%v, %v), want 1", got, err)
	}
	if v, gerr := localA.Get(ctx, "shared"); gerr != nil || v == nil || *v != 1 {
		t.Fatalf("预热后 A 的 L1 = (%v, %v), want 1", v, gerr)
	}

	src.set("shared", 2)
	if derr := cacheB.Del(ctx, "shared"); derr != nil {
		t.Fatalf("B.Del: %v", derr)
	}
	if ok, eerr := localB.Exists(ctx, "shared"); eerr != nil || ok {
		t.Fatalf("B.Del 后 B 自己的 L1 应已删除（exists=%v err=%v）", ok, eerr)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		got, err = cacheA.GetOrLoad(ctx, "shared")
		if err == nil && got != nil && *got == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("5s 内 A 未观察到跨实例失效后的新值（L1 可能未被广播驱逐）: got (%v, %v)", got, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if n := src.callCount(); n != 2 {
		t.Fatalf("Source calls = %d, want 2（预热 + 广播驱逐后回源）", n)
	}
	if v, gerr := localA.Get(ctx, "shared"); gerr != nil || v == nil || *v != 2 {
		t.Fatalf("失效后重新回填的 L1 = (%v, %v), want 2", v, gerr)
	}
}

// TestRealRedis_BusDelBatchEviction 批量失效广播：一次 DelBatch 的消息携带
// 多个键，A 的所有对应 L1 副本都必须被驱逐并各自回源新值。
func TestRealRedis_BusDelBatchEviction(t *testing.T) {
	env := newITRedisEnv(t)
	client := env.client(t)
	prefix := itPrefix(t, "busbatch")
	t.Cleanup(func() { cleanupITPrefix(t, client, prefix) })
	channel := itChannel(t, "busbatch")

	src := newITSource(map[string]int{"k1": 1, "k2": 2})
	cacheA, _ := newITCache(t, env, prefix, channel, src.load)
	cacheB, _ := newITCache(t, env, prefix, channel, src.load)

	waitITSubscribers(t, client, channel, 2)

	ctx := context.Background()
	for key, want := range map[string]int{"k1": 1, "k2": 2} {
		got, err := cacheA.GetOrLoad(ctx, key)
		if err != nil || got == nil || *got != want {
			t.Fatalf("预热 GetOrLoad(%s) = (%v, %v), want %d", key, got, err, want)
		}
	}

	src.set("k1", 10)
	src.set("k2", 20)
	if err := cacheB.DelBatch(ctx, "k1", "k2"); err != nil {
		t.Fatalf("B.DelBatch: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		v1, e1 := cacheA.GetOrLoad(ctx, "k1")
		v2, e2 := cacheA.GetOrLoad(ctx, "k2")
		if e1 == nil && e2 == nil && v1 != nil && *v1 == 10 && v2 != nil && *v2 == 20 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("5s 内批量广播未驱逐 A 的 L1：k1=(%v,%v) k2=(%v,%v)", v1, e1, v2, e2)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if n := src.callCount(); n != 4 {
		t.Fatalf("Source calls = %d, want 4（两个键各预热一次 + 驱逐后各回源一次）", n)
	}
}

// itGatedDB 是 F3 用的共享数据源：get 先取到旧值快照，再在 Source 内阻塞，
// 让测试能在「L2 守卫回填之前」从旁路删除 L2。
type itGatedDB struct {
	mu      sync.Mutex
	value   int
	calls   int
	gated   bool
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func newITGatedDB(v int) *itGatedDB {
	return &itGatedDB{value: v, entered: make(chan struct{}), release: make(chan struct{})}
}

func (d *itGatedDB) get(_ context.Context, _ string) (*int, error) {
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

func (d *itGatedDB) arm() {
	d.mu.Lock()
	d.gated = true
	d.mu.Unlock()
}

func (d *itGatedDB) set(v int) {
	d.mu.Lock()
	d.value = v
	d.mu.Unlock()
}

func (d *itGatedDB) callCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.calls
}

type itGetResult struct {
	v   *int
	err error
}

// newITF3Pair 组装：A=twolevel(LocalCache, RedisCache(prefix, Source))；
// remoteB=同前缀的 RedisCache（只用于旁路删 L2，不挂 Bus）。
func newITF3Pair(t *testing.T, env *itRedisEnv, prefix string, db *itGatedDB) (*twolevel.TwoLevelCache[int], *datacache.LocalCache[int], *rediscache.RedisCache[int]) {
	t.Helper()
	client := env.client(t)
	local := datacache.NewLocalCache(datacache.LocalConfig[int]{
		TTL:               time.Minute,
		NoBackgroundSweep: true,
	})
	remoteA := rediscache.NewRedisCache[int](client, rediscache.RedisConfig[int]{
		Prefix: prefix, TTL: time.Minute, Source: db.get,
	})
	remoteB := rediscache.NewRedisCache[int](client, rediscache.RedisConfig[int]{
		Prefix: prefix, TTL: time.Minute,
	})
	c, err := twolevel.NewTwoLevelCache[int](local, remoteA)
	if err != nil {
		t.Fatalf("NewTwoLevelCache: %v", err)
	}
	t.Cleanup(func() { _ = c.Close(context.Background()) })
	return c, local, remoteB
}

// TestRealRedis_L2OnlyInvalidationDropsL1Backfill 在真 Redis 上回归 v0.27.0
// 的 F3 修复：Source 执行期间 B 只删 L2（旁路 Del，不经过 Bus）时，L2 的
// 世代守卫放弃回填并返回 Source 旧值；组合层的 L2 在场复核必须撤销 L1
// 回填——否则旧值存活整个 L1 TTL，且本次失效的广播已经过去、不会再来。
func TestRealRedis_L2OnlyInvalidationDropsL1Backfill(t *testing.T) {
	env := newITRedisEnv(t)
	env.client(t) // 先探活：不可达时整组（含子测试）Skip，而不是父测试空跑
	ctx := context.Background()

	t.Run("GetOrLoad", func(t *testing.T) {
		client := env.client(t)
		prefix := itPrefix(t, "f3get")
		t.Cleanup(func() { cleanupITPrefix(t, client, prefix) })

		db := newITGatedDB(1)
		c, local, remoteB := newITF3Pair(t, env, prefix, db)

		db.arm()
		res := make(chan itGetResult, 1)
		go func() {
			v, err := c.GetOrLoad(ctx, "k")
			res <- itGetResult{v: v, err: err}
		}()

		<-db.entered // A 已取到旧值并阻塞在 Source 内
		db.set(2)    // 失效后的新值
		if err := remoteB.Del(ctx, "k"); err != nil {
			t.Fatalf("remoteB.Del（只失效 L2）: %v", err)
		}
		close(db.release)

		got := <-res
		if got.err != nil {
			t.Fatalf("GetOrLoad: %v", got.err)
		}
		if got.v == nil || *got.v != 1 {
			t.Fatalf("GetOrLoad 应返回本次 Source 取到的旧值 1, got (%v, %v)", got.v, got.err)
		}
		if v, err := local.Get(ctx, "k"); err != nil || v != nil {
			t.Fatalf("L2 已在 Source 期间被删 ⇒ L1 不得持有旧值, got (%v, %v)", v, err)
		}

		got2, err := c.GetOrLoad(ctx, "k")
		if err != nil || got2 == nil || *got2 != 2 {
			t.Fatalf("第二次 GetOrLoad = (%v, %v), want 2（L1 命中旧值则永远读不到新值）", got2, err)
		}
		if n := db.callCount(); n != 2 {
			t.Fatalf("Source calls = %d, want 2（第二次必须回源）", n)
		}
		if ok, err := remoteB.Exists(ctx, "k"); err != nil || !ok {
			t.Fatalf("第二次回源后 L2 应重新持有该键（exists=%v err=%v）", ok, err)
		}
	})

	t.Run("Refresh", func(t *testing.T) {
		client := env.client(t)
		prefix := itPrefix(t, "f3refresh")
		t.Cleanup(func() { cleanupITPrefix(t, client, prefix) })

		db := newITGatedDB(1)
		c, local, remoteB := newITF3Pair(t, env, prefix, db)

		// 预热：L1/L2 都有 1。
		warm, err := c.GetOrLoad(ctx, "k")
		if err != nil || warm == nil || *warm != 1 {
			t.Fatalf("预热 GetOrLoad = (%v, %v), want 1", warm, err)
		}

		db.arm()
		res := make(chan itGetResult, 1)
		go func() {
			v, rerr := c.Refresh(ctx, "k")
			res <- itGetResult{v: v, err: rerr}
		}()

		<-db.entered // Refresh 已清 L1、L2 删除重载中的 Source 阻塞
		db.set(2)
		if derr := remoteB.Del(ctx, "k"); derr != nil {
			t.Fatalf("remoteB.Del（只失效 L2）: %v", derr)
		}
		close(db.release)

		got := <-res
		if got.err != nil {
			t.Fatalf("Refresh: %v", got.err)
		}
		if got.v == nil || *got.v != 1 {
			t.Fatalf("Refresh 应返回本次 Source 产物（旧值 1）, got (%v, %v)", got.v, got.err)
		}
		if v, gerr := local.Get(ctx, "k"); gerr != nil || v != nil {
			t.Fatalf("L2 在 Source 期间被删 ⇒ Refresh 的 L1 回填必须撤销, got (%v, %v)", v, gerr)
		}

		got2, err := c.GetOrLoad(ctx, "k")
		if err != nil || got2 == nil || *got2 != 2 {
			t.Fatalf("Refresh 后 GetOrLoad = (%v, %v), want 2", got2, err)
		}
		if n := db.callCount(); n != 3 {
			t.Fatalf("Source calls = %d, want 3（预热 + Refresh 回源 + 复核撤销后重新回源）", n)
		}
	})
}
