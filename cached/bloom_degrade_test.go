package cached_test

// GetByID 缓存读失败降级路径的 bloom 校验回归（data#475）：
//
// 缺陷形态：GetByID 在 r.entity.GetOrLoad 出错后的降级分支硬编码
//   if r.bloomGate(ctx, id) { return nil, crud.ErrNotFound }
// 不消费 cfg.bloomVerifyOnMiss——布隆漏录（旁路写入 / 补录账本随重启丢失）
// 叠加缓存层故障时，已存在的行被直接误报 ErrNotFound，而缓存健康时同一
// 配置经 source() 会回源校验并返回行：同一选项两条路径行为劈叉。
//
// 修法：降级直查走 bloomGuardedRepoGetByID，与 source() 同口径遵守
// WithBloomVerifyOnMiss（回源确认一次 + 行存在则异步补录 bloom）；未开启
// 该选项时仍按原口径直接 ErrNotFound（防穿透不旁路）。

import (
	"context"
	"errors"
	"testing"
	"time"

	dcache "github.com/oekit/data/cache"
	"github.com/oekit/data/cached"
	"github.com/oekit/gormx/crud"
)

func TestBloomVerifyOnMissSurvivesCacheDegrade(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo[user](func(u *user) int64 { return u.ID }, nil)
	repo.byID[42] = &user{ID: 42, Name: "alive"} // 行确实存在；bloom 漏录
	bf := &fakeBloom{items: map[string]bool{}}
	cr := cached.NewRepository[user, int64](repo,
		func(src dcache.SourceFunc[user]) dcache.CacheAside[user] {
			return &failingCache[user]{err: errors.New("redis down")}
		},
		cached.WithID[user, int64](func(u *user) int64 { return u.ID }),
		cached.WithBloomFilter[user, int64](bf),
		cached.WithBloomVerifyOnMiss[user, int64](),
	)

	// 缓存读失败降级 + bloom 判「绝对不存在」+ WithBloomVerifyOnMiss：
	// 必须回源校验一次并返回已存在的行，而不是 ErrNotFound。
	got, err := cr.GetByID(ctx, 42)
	if err != nil || got == nil || got.ID != 42 || got.Name != "alive" {
		t.Fatalf("★ 降级路径应遵守 WithBloomVerifyOnMiss 回源校验返回行: got=%v err=%v", got, err)
	}
	if n := repo.count("GetByID"); n != 1 {
		t.Fatalf("校验期应回源一次, repo calls=%d", n)
	}

	// 校验命中后异步补录 bloom（轮询到超时视为失败）。
	deadline := time.Now().Add(2 * time.Second)
	for {
		bf.mu.Lock()
		added := bf.items["42"]
		bf.mu.Unlock()
		if added {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("★ 降级路径校验命中后应异步补录 bloom")
		}
		time.Sleep(time.Millisecond)
	}

	// 不存在的 ID：降级路径照常校验一次后返回 ErrNotFound。
	if _, err = cr.GetByID(ctx, 999); !errors.Is(err, crud.ErrNotFound) {
		t.Fatalf("不存在的 ID 应返回 ErrNotFound, got %v", err)
	}
	if n := repo.count("GetByID"); n != 2 {
		t.Fatalf("repo calls=%d, want 2（42 校验一次 + 999 校验一次）", n)
	}
}

// 降级路径未开启 WithBloomVerifyOnMiss 时保持防穿透口径：bloom 判
// 「绝对不存在」直接 ErrNotFound，仓储零调用（不因本次修复而放宽）。
func TestBloomGateSurvivesCacheDegradeWithoutVerify(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo[user](func(u *user) int64 { return u.ID }, nil)
	repo.byID[42] = &user{ID: 42, Name: "alive"}
	bf := &fakeBloom{items: map[string]bool{}}
	cr := cached.NewRepository[user, int64](repo,
		func(src dcache.SourceFunc[user]) dcache.CacheAside[user] {
			return &failingCache[user]{err: errors.New("redis down")}
		},
		cached.WithID[user, int64](func(u *user) int64 { return u.ID }),
		cached.WithBloomFilter[user, int64](bf),
	)

	if _, err := cr.GetByID(ctx, 42); !errors.Is(err, crud.ErrNotFound) {
		t.Fatalf("未开启校验时降级路径应被 bloom 门拦截: err=%v, want ErrNotFound", err)
	}
	if n := repo.count("GetByID"); n != 0 {
		t.Fatalf("repo calls=%d, want 0（降级路径不得绕过 bloom 门）", n)
	}
}
