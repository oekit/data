// Package cachetest 是 data 门面子包：CacheAside 实现契约测试套件（11 场景，含 -race；
// 2026-12-02 第七轮审计·数据族 条目 2 新增 refresh_source_not_configured，计数 8→10；
// 同轮 Lane-2 条目 6 新增 backfill_vs_write_invalidation，计数 10→11）。
//
// re-export 自 github.com/oekit/pkg/cache/cachetest：类型为泛型 type alias（与源包**完全同一类型**，
// 双向赋值互通）；非泛型函数/变量经 var 引用同一函数值。源包新增导出符号时
// 本壳需同步（门面跟版税，data 门面化决策已接受）。
//
// 生命周期: Experimental
package cachetest

import src "github.com/oekit/pkg/cache/cachetest"

type Contract[T any] = src.Contract[T]
