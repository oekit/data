// Package redisx 是 data 门面子包：Redis 客户端封装——String/Hash/List/Set/ZSet/Counter/BloomFilter/PubSub 操作。
//
// re-export 自 github.com/oekit/redisx：类型为泛型 type alias（与源包**完全同一类型**，
// 双向赋值互通）；非泛型函数/变量经 var 引用同一函数值。源包新增导出符号时
// 本壳需同步（门面跟版税，data 门面化决策已接受）。
//
// 生命周期: Experimental
package redisx

import src "github.com/oekit/redisx"

type BloomFilter = src.BloomFilter
type Client = src.Client
type Counter = src.Counter

// Pipeline 是 redis.Pipeliner 的键前缀代理（redisx v0.11.0，redisx#79）——
// Pipeline()/TxPipeline() 改返 *Pipeline，convertKey 全覆盖、未覆盖命令编译期拦截；
// 需要原生管道的场景走 Raw()。
type Pipeline = src.Pipeline
type RedisClientOption = src.RedisClientOption
type RedisClientOptionFunc = src.RedisClientOptionFunc
type RedisConfig = src.RedisConfig

// RedisMode 是 Redis 部署拓扑（redisx v0.23.0，redisx#387）——零值 "" 等价 ModeSingle，
// 哨兵（ModeSentinel）走 go-redis FailoverClient、主从（ModeMasterSlave）走 NewMasterReplicaFromConfig。
type RedisMode = src.RedisMode

// RedisMode 的取值常量（data#479）：壳同步类型 alias 时漏跟伴生常量（与 data#276
// 同类「可用类型、不可构造」）——只 import 门面即可构造哨兵/主从配置，无需
// 再 import 源包取常量。
const (
	ModeSingle      = src.ModeSingle
	ModeSentinel    = src.ModeSentinel
	ModeMasterSlave = src.ModeMasterSlave
)

// ReplicaPicker 是从库读选择原语（redisx v0.23.0，redisx#387）——Round-Robin 轮询从库组，
// 从库组为空时回落主库；并发安全。
type ReplicaPicker = src.ReplicaPicker

// RedisTuning 是连接池与超时调优面（redisx v0.24.0，redisx#387 跟进 #392）——三模式
// 统一应用；零值字段落 NewClient 生产缺省，显式值覆盖缺省。
type RedisTuning = src.RedisTuning

// ErrCrossSlotKeys 分片客户端上多键 Pipeline.Del/Exists 跨 slot/分片时的排队期哨兵错误（redisx v0.20.0，redisx#342）。
var ErrCrossSlotKeys = src.ErrCrossSlotKeys

// IsNil 报告 err 是否为 Redis key miss（redisx v0.21.0，redisx#375）——委托 errors.Is(err, redis.Nil)，穿透 %w 包装。
var IsNil = src.IsNil

var NewClient = src.NewClient
var NewClientFromAddr = src.NewClientFromAddr
var NewClientFromClient = src.NewClientFromClient
var NewClientFromConfig = src.NewClientFromConfig
var NewMasterReplicaFromConfig = src.NewMasterReplicaFromConfig
var NewReplicaPicker = src.NewReplicaPicker
var WithPrefix = src.WithPrefix
