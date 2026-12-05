//go:build integration

package rediscache_test

// 真实 Redis 集成测试（build tag integration）：本包单测全部跑 miniredis，
// 本文件把 Set/Get/GetOrLoad/NullMarker 的序列化往返与空值标记 TTL 钉在
// 真实 redis-server 上（门面 NewRedisCache 直接对真客户端组装）。
//
// 运行：REDIS_ADDR=127.0.0.1:16381 GOWORK=off go test -tags=integration ./rediscache/
// REDIS_ADDR 缺省 127.0.0.1:6379、REDIS_DB 缺省 4；连接失败整组 Skip。
// 各用例用运行唯一前缀 + 清理（不 FlushDB）：`go test ./...` 并行执行多个包，
// FlushDB 会抹掉同 DB 上其他包的在途键。

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/oekit/data/rediscache"
)

const (
	itRedisDefaultAddr = "127.0.0.1:6379"
	itRedisDefaultDB   = 4
)

// itRecord 是序列化往返的结构体载荷（含 UTF-8，验证 JSON 编解码）。
type itRecord struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// newITRedis 解析 REDIS_ADDR / REDIS_DB（缺省 127.0.0.1:6379 / 4），Ping 探活；
// 不可达时整组 Skip。返回的客户端已注册 Close。
func newITRedis(t *testing.T) *goredis.Client {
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
	client := goredis.NewClient(&goredis.Options{
		Addr:         addr,
		DB:           db,
		DialTimeout:  time.Second,
		ReadTimeout:  2 * time.Second,
		WriteTimeout: 2 * time.Second,
		MaxRetries:   -1,
	})
	t.Cleanup(func() { _ = client.Close() })
	if err := client.Ping(context.Background()).Err(); err != nil {
		t.Skipf("integration: redis 不可用（REDIS_ADDR=%s）: %v", addr, err)
	}
	return client
}

// itPrefix 生成本次运行唯一的键前缀。
func itPrefix(t *testing.T, scope string) string {
	t.Helper()
	return fmt.Sprintf("it:rediscache:%s:%s:%d:", scope, t.Name(), time.Now().UnixNano())
}

// cleanupITPrefix 删除本次用例写下的条目键与世代键（best-effort）。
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

// TestRealRedis_SetGetRoundTrip 校验结构体的默认 JSON 序列化在真 Redis 上
// 的往返（Set → Get 值相等；原始字节可按 JSON 解回同一结构体），以及
// SetWithTTL 的 TTL 真的落在 Redis 上并按期过期。
func TestRealRedis_SetGetRoundTrip(t *testing.T) {
	client := newITRedis(t)
	prefix := itPrefix(t, "roundtrip")
	t.Cleanup(func() { cleanupITPrefix(t, client, prefix) })
	ctx := context.Background()

	c := rediscache.NewRedisCache[itRecord](client, rediscache.RedisConfig[itRecord]{
		Prefix: prefix,
		TTL:    time.Minute,
	})
	want := itRecord{ID: 7, Name: "张三/往返"}
	if err := c.Set(ctx, "k", &want); err != nil {
		t.Fatalf("Set: %v", err)
	}
	got, err := c.Get(ctx, "k")
	if err != nil || got == nil || *got != want {
		t.Fatalf("Get = (%+v, %v), want %+v", got, err, want)
	}
	if ok, eerr := c.Exists(ctx, "k"); eerr != nil || !ok {
		t.Fatalf("Exists = (%v, %v), want true", ok, eerr)
	}

	// 原始字节必须是 JSON 且能解回同一结构体（确认走的是序列化而非巧合）。
	raw, err := client.Get(ctx, prefix+"k").Bytes()
	if err != nil {
		t.Fatalf("读取原始条目: %v", err)
	}
	var decoded itRecord
	if jerr := json.Unmarshal(raw, &decoded); jerr != nil {
		t.Fatalf("原始条目不是合法 JSON: %v (%q)", jerr, raw)
	}
	if decoded != want {
		t.Fatalf("原始条目 JSON = %+v, want %+v", decoded, want)
	}

	// SetWithTTL 的 TTL 必须真实落到 Redis 并在到期后不可见。
	if serr := c.SetWithTTL(ctx, "ttl", &want, 200*time.Millisecond); serr != nil {
		t.Fatalf("SetWithTTL: %v", serr)
	}
	pttl, err := client.PTTL(ctx, prefix+"ttl").Result()
	if err != nil || pttl <= 0 || pttl > 200*time.Millisecond {
		t.Fatalf("SetWithTTL 后 PTTL = (%v, %v), 应在 (0, 200ms]", pttl, err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		v, gerr := c.Get(ctx, "ttl")
		if gerr == nil && v == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("5s 内 TTL 未生效：Get = (%v, %v)", v, gerr)
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Del 后读写都回到 miss。
	if err := c.Del(ctx, "k"); err != nil {
		t.Fatalf("Del: %v", err)
	}
	if ok, err := c.Exists(ctx, "k"); err != nil || ok {
		t.Fatalf("Del 后 Exists = (%v, %v), want false", ok, err)
	}
	if v, err := c.Get(ctx, "k"); err != nil || v != nil {
		t.Fatalf("Del 后 Get = (%v, %v), want (nil, nil)", v, err)
	}
}

// TestRealRedis_GetOrLoad 校验真 Redis 上的读穿：miss 调 Source 并回填，
// 第二次命中不再调 Source；回填值可被原生 GET 读回并反序列化。
func TestRealRedis_GetOrLoad(t *testing.T) {
	client := newITRedis(t)
	prefix := itPrefix(t, "getorload")
	t.Cleanup(func() { cleanupITPrefix(t, client, prefix) })
	ctx := context.Background()

	calls := 0
	c := rediscache.NewRedisCache[itRecord](client, rediscache.RedisConfig[itRecord]{
		Prefix: prefix,
		TTL:    time.Minute,
		Source: func(context.Context, string) (*itRecord, error) {
			calls++
			return &itRecord{ID: 42, Name: "from-source"}, nil
		},
	})

	got, err := c.GetOrLoad(ctx, "k")
	if err != nil || got == nil || got.ID != 42 || got.Name != "from-source" {
		t.Fatalf("first GetOrLoad = (%+v, %v)", got, err)
	}
	got2, err := c.GetOrLoad(ctx, "k")
	if err != nil || got2 == nil || *got2 != *got {
		t.Fatalf("second GetOrLoad = (%+v, %v)", got2, err)
	}
	if calls != 1 {
		t.Fatalf("Source calls = %d, want 1（第二次必须命中 L2）", calls)
	}

	raw, err := client.Get(ctx, prefix+"k").Bytes()
	if err != nil {
		t.Fatalf("读取回填条目: %v", err)
	}
	var decoded itRecord
	if err := json.Unmarshal(raw, &decoded); err != nil || decoded != *got {
		t.Fatalf("回填条目 JSON = (%+v, %v), want %+v", decoded, err, *got)
	}
}

// TestRealRedis_NullMarker 校验真 Redis 上的空值标记：Source 返回 (nil, nil)
// 时写入 marker，后续 GetOrLoad 被 marker 短路（不重复回源）、Exists 计存在；
// marker 按 NullTTL 在真实 Redis 上过期后重新回源。
func TestRealRedis_NullMarker(t *testing.T) {
	client := newITRedis(t)
	prefix := itPrefix(t, "null")
	t.Cleanup(func() { cleanupITPrefix(t, client, prefix) })
	ctx := context.Background()

	calls := 0
	c := rediscache.NewRedisCache[itRecord](client, rediscache.RedisConfig[itRecord]{
		Prefix:  prefix,
		TTL:     time.Minute,
		NullTTL: 200 * time.Millisecond,
		Source: func(context.Context, string) (*itRecord, error) {
			calls++
			return nil, nil
		},
	})

	if v, err := c.GetOrLoad(ctx, "absent"); err != nil || v != nil {
		t.Fatalf("first GetOrLoad = (%v, %v), want (nil, nil)", v, err)
	}
	if calls != 1 {
		t.Fatalf("Source calls = %d, want 1", calls)
	}
	// null marker 命中：短路 Source，且 Exists 计为存在（防穿透语义）。
	if v, err := c.GetOrLoad(ctx, "absent"); err != nil || v != nil {
		t.Fatalf("second GetOrLoad = (%v, %v), want (nil, nil)", v, err)
	}
	if calls != 1 {
		t.Fatalf("null marker 未短路 Source：calls = %d, want 1", calls)
	}
	if ok, err := c.Exists(ctx, "absent"); err != nil || !ok {
		t.Fatalf("null marker 应计为存在：Exists = (%v, %v)", ok, err)
	}
	if v, err := c.Get(ctx, "absent"); err != nil || v != nil {
		t.Fatalf("marker 命中时 Get = (%v, %v), want (nil, nil)", v, err)
	}

	// marker 在真实 Redis 上按 NullTTL 过期：过期后的 GetOrLoad 重新回源。
	deadline := time.Now().Add(5 * time.Second)
	for {
		_, err := c.GetOrLoad(ctx, "absent")
		if err != nil {
			t.Fatalf("等待 marker 过期期间 GetOrLoad: %v", err)
		}
		if calls >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("5s 内 NullTTL 未让 marker 过期（Source calls 停在 %d）", calls)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if calls != 2 {
		t.Fatalf("Source calls = %d, want 2（过期后恰好重新回源一次）", calls)
	}
}
