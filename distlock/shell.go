// Package distlock 是 data 门面子包：分布式锁——RedisLocker + WithLock + 优雅降级
// + 手动续期 Renew + 分布式信号量 Semaphore + 分布式防爆破锁 Lockout。
//
// re-export 自 github.com/oekit/redisx/distlock：类型为泛型 type alias（与源包**完全同一类型**，
// 双向赋值互通）；非泛型函数/变量经 var 引用同一函数值。源包新增导出符号时
// 本壳需同步（门面跟版税，data 门面化决策已接受）。
//
// 哨兵与 Locker 跟随 redisx 的契约单源迁移（redisx distlock#159 批次，
// e082600 起）：redisx/distlock 的 Locker 即 pkg/distlock.Locker 的类型别名、
// 三枚哨兵即 pkg/distlock 的同值别名（同进程只此一套值）——本壳经转发
// 自动继承，errors.Is 跨包判定与 etcdx 后端一致（#195）。依赖地板必须钉在
// 迁移提交之后（v0.14.1 是迁移前最后一个 tag，勿回退）；契约由
// shell_test.go 的 TestPkgDistlockContractIdentity 机器钉住。
//
// 生命周期: Experimental
package distlock

import src "github.com/oekit/redisx/distlock"

type Locker = src.Locker
type RedisLocker = src.RedisLocker
type RedisLockerOption = src.RedisLockerOption
type Semaphore = src.Semaphore
type Lockout = src.Lockout
type LockoutConfig = src.LockoutConfig
type FailResult = src.FailResult

var ErrLockNotAcquired = src.ErrLockNotAcquired
var ErrLockTimeout = src.ErrLockTimeout

// ErrLockNotHeld 解锁时锁不存在或已易主——本次 Unlock 没有删除任何锁（redisx/distlock #115）。
var ErrLockNotHeld = src.ErrLockNotHeld

// ErrGuardClosed 防爆破锁已 Close（redisx/distlock guard.go）：关停后的实例不得复用。
var ErrGuardClosed = src.ErrGuardClosed

// ErrKeyNotClusterSafe 信号量键形态在 Cluster/Ring 下无法与 owner 键同 slot
// （redisx v0.18.0）：key 含 '}' 且无有效 {tag}（或空 key）——改用可镜像形态。
var ErrKeyNotClusterSafe = src.ErrKeyNotClusterSafe
var WithLock = src.WithLock
var NewRedisLocker = src.NewRedisLocker
var NewSemaphore = src.NewSemaphore
var NewLockout = src.NewLockout
var WithAutoRenew = src.WithAutoRenew
var WithOnLockLost = src.WithOnLockLost
var WithSemaphoreOnLockLost = src.WithSemaphoreOnLockLost
var WithGracefulDegradation = src.WithGracefulDegradation

// WithLogger 注入 per-instance 日志（redisx/distlock #120）；watchdog 告警只进该日志。
var WithLogger = src.WithLogger
var WithMaxAutoRenew = src.WithMaxAutoRenew
var WithOnLock = src.WithOnLock
var WithOnUnlock = src.WithOnUnlock
var WithPrefix = src.WithPrefix
var WithRenewInterval = src.WithRenewInterval
var WithRetryInterval = src.WithRetryInterval

// SemaphoreOption 信号量选项（redisx/distlock #126 自动续期家族）。
type SemaphoreOption = src.SemaphoreOption

// BruteForceGuard 分布式+进程内双实现防爆破锁对（redisx/distlock #128）。
type BruteForceGuard = src.BruteForceGuard

// GuardConfig 防爆破锁对配置（阈值同源、MemFallback 降级路由）。
type GuardConfig = src.GuardConfig

var NewBruteForceGuard = src.NewBruteForceGuard

// WithSemaphoreAutoRenew 开启信号量自动续期（watchdog 间隔缺省 slotTTL/2，#126）。
var WithSemaphoreAutoRenew = src.WithSemaphoreAutoRenew
var WithSemaphoreRenewInterval = src.WithSemaphoreRenewInterval
var WithSemaphoreMaxAutoRenew = src.WithSemaphoreMaxAutoRenew
var WithSemaphoreLogger = src.WithSemaphoreLogger

// WithSemaphorePrefix 给信号量全部 Redis 键加命名空间前缀（redisx v0.19.0）：
// 有效键 = prefix=="" ? key : prefix+":"+key（空串/未设置 = 不加前缀）。
var WithSemaphorePrefix = src.WithSemaphorePrefix

// WithRetryJitter 把 Lock 重试间隔打散到 interval×(1±ratio)（redisx v0.19.0）：
// ratio=0（默认）无抖动；ratio>0 时单次等待按剩余 timeout 截断。
var WithRetryJitter = src.WithRetryJitter
