package twolevel

// data#409 的钉子：父 redis client 先关闭（关闭顺序倒置）时，订阅的静默
// 死亡必须变成**可见的 Warn 信号**——否则 L1 跨实例失效广播永久死亡、
// 观测面零信号（各实例陈旧 L1 值存活整个 L1 TTL）。
//
// 用内部包测试直接触达未导出的健康探测（见 bus.go 的 watchHealth）。

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"github.com/oekit/redisx"
)

// waitWarn 轮询等待某条 Warn 出现（健康探测是异步的，不能立刻断言）。
func waitWarn(t *testing.T, rec *warnRecorder, sub string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		rec.mu.Lock()
		var seen []string
		for _, w := range rec.warns {
			if strings.Contains(w.msg, sub) {
				rec.mu.Unlock()
				return
			}
			seen = append(seen, w.msg)
		}
		rec.mu.Unlock()
		if time.Now().After(deadline) {
			t.Fatalf("3s 内未捕获 %q 的 Warn（已捕获 %d 条：%v）", sub, len(seen), seen)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// countWarn 数当前已捕获的、含 sub 的 Warn 条数。
func countWarn(rec *warnRecorder, sub string) int {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	n := 0
	for _, w := range rec.warns {
		if strings.Contains(w.msg, sub) {
			n++
		}
	}
	return n
}

// TestBusHealthProbe_WarnsWhenParentClientClosed 钉 #409 核心形态：宿主先
// 关 redis client（twolevel.Close 还没执行）⇒ 订阅静默死亡 ⇒ 必须 Warn，
// 且措辞点明「父 client 已关闭 ⇒ 订阅永久死亡」与关闭顺序契约。
func TestBusHealthProbe_WarnsWhenParentClientClosed(t *testing.T) {
	rec := installWarnRecorder(t)
	mr := miniredis.RunT(t)
	rdb, err := redisx.NewClientFromAddr(mr.Addr(), "", 0)
	if err != nil {
		t.Fatalf("redisx client: %v", err)
	}
	b := NewBus(rdb, "test:health")
	b.healthProbeInterval = 10 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sub, err := b.acquire(ctx, func(string) {})
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	t.Cleanup(sub.release)

	// 关闭顺序倒置：宿主先关 client，twolevel 还没 Close。
	if err := rdb.Close(context.Background()); err != nil {
		t.Fatalf("close client: %v", err)
	}

	waitWarn(t, rec, "parent redis client is closed")
}

// TestBusHealthProbe_NormalCloseOrder_NoDeadWarn 回归锚：正常关闭序（先停
// 订阅、再关 client）不得出现「父 client 已关闭」告警——否则探测会变成
// 关停路径上的噪音。
func TestBusHealthProbe_NormalCloseOrder_NoDeadWarn(t *testing.T) {
	rec := installWarnRecorder(t)
	mr := miniredis.RunT(t)
	rdb, err := redisx.NewClientFromAddr(mr.Addr(), "", 0)
	if err != nil {
		t.Fatalf("redisx client: %v", err)
	}
	b := NewBus(rdb, "test:health:ok")
	b.healthProbeInterval = 10 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sub, err := b.acquire(ctx, func(string) {})
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}

	// 正常顺序：先停订阅（release 取消订阅 ctx，探测循环随之退出），再关 client。
	sub.release()
	if err := rdb.Close(context.Background()); err != nil {
		t.Fatalf("close client: %v", err)
	}
	time.Sleep(100 * time.Millisecond)

	if n := countWarn(rec, "parent redis client is closed"); n != 0 {
		t.Fatalf("正常关闭序出现 %d 条「父 client 已关闭」Warn（探测须在订阅停止后退出）", n)
	}
}

// TestBusHealthProbe_TransientFailureWarns 另一档失败：服务端不可达（父
// client 仍活着）⇒ 走「ping failed」档，不是「订阅永久死亡」档——两档
// 措辞必须可区分（值班要据此判断是「调顺序」还是「等重连」）。
func TestBusHealthProbe_TransientFailureWarns(t *testing.T) {
	rec := installWarnRecorder(t)
	mr := miniredis.RunT(t)
	rdb, err := redisx.NewClientFromAddr(mr.Addr(), "", 0)
	if err != nil {
		t.Fatalf("redisx client: %v", err)
	}
	b := NewBus(rdb, "test:health:down")
	b.healthProbeInterval = 10 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sub, err := b.acquire(ctx, func(string) {})
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	t.Cleanup(sub.release)

	// 服务端下线（父 client 未关闭）：Ping 失败但不是 ErrClosed。
	mr.Close()

	waitWarn(t, rec, "ping failed")
	if n := countWarn(rec, "parent redis client is closed"); n != 0 {
		t.Fatalf("服务端不可达被误报为「父 client 已关闭」%d 次（两档必须可区分）", n)
	}
}

// —— #446 WithHealthProbeInterval 公开调优入口 ——

// TestWithHealthProbeInterval_ShortPeriodObservable 钉 #446：公开选项生效——
// 短周期（10ms）下探测快速触发（父 client 关闭 ⇒ 3s 内 WARN；缺省 30s 周期
// 在本用例时间窗内不可能触达），不再需要 internal 测试直接改私有字段。
func TestWithHealthProbeInterval_ShortPeriodObservable(t *testing.T) {
	rec := installWarnRecorder(t)
	mr := miniredis.RunT(t)
	rdb, err := redisx.NewClientFromAddr(mr.Addr(), "", 0)
	if err != nil {
		t.Fatalf("redisx client: %v", err)
	}
	b := NewBus(rdb, "test:health:opt", WithHealthProbeInterval(10*time.Millisecond))
	if b.healthProbeInterval != 10*time.Millisecond {
		t.Fatalf("WithHealthProbeInterval(10ms) 未生效: %v", b.healthProbeInterval)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sub, err := b.acquire(ctx, func(string) {})
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	t.Cleanup(sub.release)

	// 关闭顺序倒置：宿主先关 client ⇒ 探测按缩短后的周期快速告警。
	if err := rdb.Close(context.Background()); err != nil {
		t.Fatalf("close client: %v", err)
	}

	waitWarn(t, rec, "parent redis client is closed")
}

// TestWithHealthProbeInterval_NonPositiveNormalizesDefault 钉 #446 的归一口径：
// d <= 0（含负值）归一缺省 30s、**不 panic**（对齐 bus.go 既有口径——acquire
// 处 interval <= 0 取缺省，无 panic 先例）；未传选项时 NewBus 也回填缺省。
func TestWithHealthProbeInterval_NonPositiveNormalizesDefault(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb, err := redisx.NewClientFromAddr(mr.Addr(), "", 0)
	if err != nil {
		t.Fatalf("redisx client: %v", err)
	}
	t.Cleanup(func() { _ = rdb.Close(context.Background()) })

	if b := NewBus(rdb, "test:health:def"); b.healthProbeInterval != busHealthProbeInterval {
		t.Fatalf("未传选项应回填缺省 %v, got %v", busHealthProbeInterval, b.healthProbeInterval)
	}
	for _, d := range []time.Duration{0, -1, -time.Hour} {
		b := NewBus(rdb, "test:health:norm", WithHealthProbeInterval(d))
		if b.healthProbeInterval != busHealthProbeInterval {
			t.Fatalf("WithHealthProbeInterval(%v) 应归一缺省 %v, got %v", d, busHealthProbeInterval, b.healthProbeInterval)
		}
	}
}
