package twolevel

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/oekit/concurrency/async"
	"github.com/oekit/logx"
	"github.com/oekit/redisx"
	"github.com/redis/go-redis/v9"
)

// twoLevelLog 懒解析 logger：SDK 基础包禁止 WithService 硬编码 service name。
var twoLevelLog = logx.Delegating("cache-twolevel")

// busVersion 是广播消息格式版本：字段演进时递增，旧实例遇到未知版本
// 按 keys 语义尽力处理（当前仅 v1）。
const busVersion = 1

// busHealthProbeInterval 是订阅健康探测的缺省周期（data#409）。
//
// 为什么需要：go-redis 的 PubSub 持**独立连接**，不随父 client.Close()
// 关闭——关闭顺序倒置（宿主先关 client、twolevel 后关）时，订阅循环在后台
// 静默重连失败（只有 go-redis 内部日志），L1 失效广播**永久死亡**：各实例的
// 陈旧 L1 值存活整个 TTL，观测面零信号。探测把「静默死亡」变成可见信号。
const busHealthProbeInterval = 30 * time.Second

// busMessage 是失效广播的消息体：一批被失效的缓存键。
type busMessage struct {
	Version int      `json:"v"`
	Keys    []string `json:"keys"`
}

// Bus 是跨实例 L1 失效广播：Del/DelBatch 时向 Redis 频道发布失效消息，
// 订阅循环收到后驱逐本实例的 L1 副本（含发布者自身，幂等）。
//
// 只广播失效、不广播回填：Set/回填意味着 L2 有了新值，他实例旧 L1 由
// 下一次写路径广播驱逐或 TTL 兜底——与 cache-aside 的整体语义一致。
// 发布是 best-effort：失败记日志不阻断删除（远端实例靠 TTL 兜底）。
//
// 生命周期（#140）：Bus 只是「频道 + 连接」的装配件，可被多个
// TwoLevelCache 经 WithBus 共享——每个实例 Start 时 acquire 自己的订阅
// （独立 goroutine / 独立 ctx watcher），Close 只关闭自己的订阅，不影响
// 其他持有者（旧实现是单一订阅 + 全局 stop，任一实例 Close 把共享 Bus
// 整个杀掉，其余实例的 L1 失效广播无声死亡）。
type Bus struct {
	client  *redisx.Client
	channel string
	// healthProbeInterval 是订阅健康探测周期（data#409）；≤0 时取缺省
	// busHealthProbeInterval（零值 Bus 的兜底；NewBus 已回填缺省，公开调优
	// 入口见 WithHealthProbeInterval）。internal 测试可缩短它以免拖慢用例。
	healthProbeInterval time.Duration
}

// busSubscription 是一次 acquire 得到的独立订阅：生命周期只属于发起
// acquire 的那个 TwoLevelCache。
type busSubscription struct {
	pubsub *redis.PubSub
	cancel context.CancelFunc
	once   sync.Once
	// ctx 订阅自己的派生 ctx：父 ctx 取消（watcher release）后据此判
	// 「僵尸订阅」（#185）——busSub 字段不复位会让 Start 幂等检查永远
	// 读到死订阅，L1 失效广播永久死亡且无信号。
	ctx context.Context
	// channel 是本订阅的频道名（仅用于健康探测的日志定位）。
	channel string
	// ping 是底层连接的健康探测钩子（data#409）：nil 表示不探测
	// （测试装配与无 client 场景）。
	ping func(ctx context.Context) error
}

// dead 订阅是否已被自身 ctx 结束（父 ctx 取消或 release 已执行）。
func (s *busSubscription) dead() bool {
	select {
	case <-s.ctx.Done():
		return true
	default:
		return false
	}
}

// watchHealth 定期探测订阅的底层连接健康（data#409）。
//
// 探测失败只 WARN **不自愈**：父 client 已关闭时重订阅同样失败（连接池已
// 死，PubSub 重连必然被拒），真正的修复是**关闭顺序**——先 Close 缓存（停
// 订阅）再关 client。瞬时网络故障由 go-redis 的 Channel 自带重连兜住
// （本探测只留痕，不干预）。
//
// 两种失败分档留痕：
//   - redis.ErrClosed：父 client 已被关闭 ⇒ 订阅**永久死亡**，L1 失效
//     广播不再送达（陈旧 L1 值存活整个 TTL）——必须让值班看见；
//   - 其它错误：瞬时不可达，go-redis 会自行重连，但留痕便于事后判读。
func (s *busSubscription) watchHealth(ctx context.Context, interval time.Duration) {
	if s.ping == nil || interval <= 0 {
		return
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			// 关停路径上 ctx 已取消：不再探测（否则每次关停都刷一条
			// "context canceled" 噪音 Warn）。
			if ctx.Err() != nil {
				return
			}
			err := s.ping(ctx)
			if err == nil {
				continue
			}
			if errors.Is(err, redis.ErrClosed) {
				twoLevelLog.Warn(
					"two-level bus subscription dead: parent redis client is closed — "+
						"L1 invalidation broadcast stopped (close the cache BEFORE closing the client)",
					"channel", s.channel, logx.ErrKey, err)
				continue
			}
			twoLevelLog.Warn(
				"two-level bus subscription unhealthy: ping failed — "+
					"L1 invalidation broadcast may be degraded",
				"channel", s.channel, logx.ErrKey, err)
		}
	}
}

// BusOption 配置 Bus（命名对齐仓内硬规则，避免裸 Option）。
type BusOption func(*Bus)

// WithHealthProbeInterval 设置订阅健康探测周期（data#409）：周期到点 PING
// 底层 client，把「父 client 已关闭 ⇒ 订阅静默死亡」从零信号变成 WARN。
//
// d <= 0（含负值）归一缺省 busHealthProbeInterval（30s），**不 panic**——
// 对齐本文件既有口径（acquire 处 interval <= 0 取缺省；30s 属治理类 ≤60s
// 区间）。测试可缩短到毫秒级以加速观测（见 bus_health_internal_test.go）。
func WithHealthProbeInterval(d time.Duration) BusOption {
	return func(b *Bus) {
		if d <= 0 {
			d = busHealthProbeInterval
		}
		b.healthProbeInterval = d
	}
}

// NewBus 创建失效广播。client 用于 Publish 与 Subscribe（redisx.Client
// 的键转换规则对两端一致）；channel 建议按实体类型/键空间划分。
//
// 构造期 fail-fast（对齐 cached.NewRepository 装配期口径，点名参数）：
//   - client 为 nil ⇒ panic——直接持有的 Bus 在 publish 处 nil 解引用
//     panic（经 NewTwoLevelCache 装配虽有 twolevel.go 的装配期校验兜着，
//     直接持有时首个 Del 才炸、距装配点远且无现场）；
//   - channel 为空串 ⇒ panic——Subscribe 空频道后 pubsub.Channel() 静默
//     退出，失效广播零信号死亡而健康 PING 仍通过（探测绿、广播死的
//     观测面最坏形态）。
//
// twolevel.go 的装配期校验保留（双保险不删）。可选配置见
// WithHealthProbeInterval。
func NewBus(client *redisx.Client, channel string, opts ...BusOption) *Bus {
	if client == nil {
		panic("twolevel: NewBus 的 client 不得为 nil——装配期即拒绝，否则 publish 首个使用点才 nil 解引用 panic 且无装配现场")
	}
	if channel == "" {
		panic("twolevel: NewBus 的 channel 不得为空——装配期即拒绝，否则订阅空频道后 pubsub.Channel() 静默退出、失效广播零信号死亡而健康 PING 仍通过")
	}
	b := &Bus{client: client, channel: channel, healthProbeInterval: busHealthProbeInterval}
	for _, o := range opts {
		if o != nil {
			o(b)
		}
	}
	return b
}

// acquire 建立一条属于调用方的独立订阅（#140）：每个 TwoLevelCache 的
// Start 各自 acquire（各自的 onEvict、各自的 ctx watcher），Close 时
// release 自己的——共享同一 Bus 的实例互不影响。
func (b *Bus) acquire(parent context.Context, onEvict func(key string)) (*busSubscription, error) {
	if b.client == nil {
		// 无 client 的 Bus（零值/显式 nil client）在 TwoLevelCache 装配层
		// 已拒绝；这里兜底防直接调用。
		return nil, errors.New("twolevel: bus 未初始化（NewBus 的 client 不得为 nil）")
	}
	ctx, cancel := context.WithCancel(parent)
	pubsub := b.client.Subscribe(ctx, b.channel)

	s := &busSubscription{
		pubsub:  pubsub,
		cancel:  cancel,
		ctx:     ctx,
		channel: b.channel,
		ping: func(ctx context.Context) error {
			return b.client.Ping(ctx).Err()
		},
	}
	// ctx 取消（调用方 ctx 或 release 的 cancel）⇒ 订阅收尾；release 幂等。
	// 收尾走 async.GoSafe（#169，与下一段订阅循环同口径，AGENTS.md 并发
	// 硬规则：禁止裸 goroutine 起手）：release 里 pubsub.Close() 若 panic
	// 由 PanicHandler 兜住，不炸整个进程。
	async.GoSafe(func() {
		<-ctx.Done()
		s.release()
	})
	// 健康探测（data#409）：定期 PING 底层 client，把「父 client 已关闭 ⇒
	// 订阅静默死亡」从零信号变成 WARN。探测周期见 busHealthProbeInterval。
	interval := b.healthProbeInterval
	if interval <= 0 {
		interval = busHealthProbeInterval
	}
	async.GoSafe(func() {
		s.watchHealth(ctx, interval)
	})
	async.GoSafe(func() {
		msgs := pubsub.Channel()
		for msg := range msgs {
			var m busMessage
			if err := json.Unmarshal([]byte(msg.Payload), &m); err != nil {
				twoLevelLog.Warn("two-level bus malformed message",
					"channel", b.channel, logx.ErrKey, err)
				continue
			}
			if m.Version > busVersion {
				twoLevelLog.Warn("two-level bus unknown message version, skipped",
					"channel", b.channel, "version", m.Version)
				continue
			}
			for _, k := range m.Keys {
				onEvict(k)
			}
		}
	})
	return s, nil
}

// publish 发布失效消息（best-effort）。
//
// 广播是「删除已发生」的告示：调用方 ctx 在删除成功后取消（客户端断开 /
// deadline 到期 / defer cancel）不得吞掉跨实例失效（#252，口径同
// cached.invalidate 的 #141）。WithoutCancel 收进本函数一处，全部调用点
// （含未来新增）无需各自记得。
func (b *Bus) publish(ctx context.Context, keys []string) {
	if b == nil || len(keys) == 0 {
		return
	}
	blob, err := json.Marshal(busMessage{Version: busVersion, Keys: keys})
	if err != nil {
		twoLevelLog.Warn("two-level bus marshal failed", "keys", keys, logx.ErrKey, err)
		return
	}
	if err := b.client.Publish(context.WithoutCancel(ctx), b.channel, blob).Err(); err != nil {
		twoLevelLog.Warn("two-level bus publish failed",
			"channel", b.channel, "keys", keys, logx.ErrKey, err)
	}
}

// release 关闭本订阅（幂等）：cancel ctx（令订阅命令与 watcher 退出）并
// Close pubsub。只影响本订阅，不影响同一 Bus 的其他持有者（#140）。
func (s *busSubscription) release() {
	s.once.Do(func() {
		s.cancel()
		if err := s.pubsub.Close(); err != nil {
			// 订阅关闭失败必须留信号（#168，AGENTS.md「所有 error 禁止 `_`
			// 忽略」）：连接未释放不可见，静默丢弃后泄漏无从排查。
			twoLevelLog.Warn("two-level bus subscription close failed", logx.ErrKey, err)
		}
	})
}
