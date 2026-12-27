package redisx_test

import (
	"reflect"
	"testing"

	"github.com/oekit/data/internal/testsame"
	"github.com/oekit/data/redisx"
	redisxsrc "github.com/oekit/redisx"
)

// TestTypeIdentity option 函数值同一性（var re-export 的函数值与源完全同一）。
func TestTypeIdentity(t *testing.T) {
	f1 := redisx.WithPrefix("shell:")
	testsame.Assert[redisx.RedisClientOptionFunc](f1) // 双向同一

	opt := &redisx.RedisClientOption{Prefix: "shell:"}
	testsame.Assert[*redisxsrc.RedisClientOption](opt) // 结构体类型同一

	// redisx v0.11.0 的键前缀代理 *Pipeline（redisx#79）：alias 与源同一。
	testsame.Assert[*redisxsrc.Pipeline](&redisx.Pipeline{})
	testsame.Assert[*redisx.Pipeline](&redisxsrc.Pipeline{})

	// redisx v0.23.0 的三模式拓扑（redisx#387）：RedisMode 与 ReplicaPicker alias 与源同一。
	mode := redisxsrc.ModeSingle
	testsame.Assert[redisx.RedisMode](mode)
	testsame.Assert[*redisxsrc.ReplicaPicker](&redisx.ReplicaPicker{})
	testsame.Assert[*redisx.ReplicaPicker](&redisxsrc.ReplicaPicker{})

	// redisx v0.24.0 调优面（redisx#387 跟进 #392）：RedisTuning alias 与源同一。
	var tuning redisx.RedisTuning
	testsame.Assert[redisxsrc.RedisTuning](tuning)
	var tuningSrc redisxsrc.RedisTuning
	testsame.Assert[redisx.RedisTuning](tuningSrc)
}

// TestModeConstIdentity 门面内可取 RedisMode 的三个取值常量（data#479）——
// 只 import 门面即可构造哨兵/主从配置（此前只转发类型 alias，取值常量只能在
// 源包取，「一个 import」门面契约被击穿）；取值与源包同一常量语义。
func TestModeConstIdentity(t *testing.T) {
	cases := []struct {
		name       string
		got, want  redisxsrc.RedisMode
		wantString string
	}{
		{"ModeSingle", redisx.ModeSingle, redisxsrc.ModeSingle, "single"},
		{"ModeSentinel", redisx.ModeSentinel, redisxsrc.ModeSentinel, "sentinel"},
		{"ModeMasterSlave", redisx.ModeMasterSlave, redisxsrc.ModeMasterSlave, "masterslave"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Fatalf("%s = %q, want %q（与源包同一取值）", tc.name, tc.got, tc.want)
			}
			if string(tc.got) != tc.wantString {
				t.Fatalf("%s = %q, want %q", tc.name, tc.got, tc.wantString)
			}
		})
	}

	// 门面内直接赋值构造（issue 复现代码）：仅 import 门面即可写出哨兵/主从模式。
	mode := redisx.ModeSentinel
	cfg := redisx.RedisConfig{Mode: mode}
	if cfg.Mode != redisxsrc.ModeSentinel {
		t.Fatalf("RedisConfig.Mode = %q, want sentinel", cfg.Mode)
	}
	cfg.Mode = redisx.ModeMasterSlave
	if cfg.Mode != redisxsrc.ModeMasterSlave {
		t.Fatalf("RedisConfig.Mode = %q, want masterslave", cfg.Mode)
	}
}

// TestFuncIdentity 门面 re-export 的**函数值**与源包同一（指针相等）。
//
// 为什么单独测：type alias 的同一性由编译期保证，而 var 形式的函数 re-export
// 同一性靠的是「引的是同一个函数」——写错了（例如包了一层闭包）编译期照样过，
// 只有比指针才抓得到。源包新增导出符号时，门面壳必须原样转出（门面跟版税）。
func TestFuncIdentity(t *testing.T) {
	if reflect.ValueOf(redisx.NewClientFromClient).Pointer() !=
		reflect.ValueOf(redisxsrc.NewClientFromClient).Pointer() {
		t.Fatal("redisx.NewClientFromClient 与源包不是同一函数值")
	}
	if reflect.ValueOf(redisx.NewMasterReplicaFromConfig).Pointer() !=
		reflect.ValueOf(redisxsrc.NewMasterReplicaFromConfig).Pointer() {
		t.Fatal("redisx.NewMasterReplicaFromConfig 与源包不是同一函数值")
	}
	if reflect.ValueOf(redisx.NewReplicaPicker).Pointer() !=
		reflect.ValueOf(redisxsrc.NewReplicaPicker).Pointer() {
		t.Fatal("redisx.NewReplicaPicker 与源包不是同一函数值")
	}
}
