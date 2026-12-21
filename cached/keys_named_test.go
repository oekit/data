package cached

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/oekit/gormx/crud"
	pkgcache "github.com/oekit/pkg/cache"
)

// F1（P0）回归：缺省键解码对「具名标量类型」必须安全往返。
//
// 修复前 resolveIDDecoder 的 reflect.String 分支直接 `any(s).(ID)`：
// type UserID string + 未注入 WithIDCodec 时，首次缓存 miss 的 source
// 解码即 panic「interface conversion: interface {} is string, not main.UserID」。
// 具名整型走 reflect 装箱（安全），具名浮点落 default 报错——本文件钉住
// 命名 string/int/uint/float 的 encode→decode 往返与端到端 miss 不 panic，
// 以及不可解码类型仍走错误路径（不 panic）。

// namedEnt 是 F1 测试实体（ID 访问与解码无关）。
type namedEnt struct {
	Name string
}

// namedStubRepo 是泛型最小仓储桩：GetByID 按配置返回实体或 ErrNotFound，
// 其余方法只需满足接口。
type namedStubRepo[ID comparable] struct {
	mu    sync.Mutex
	ent   *namedEnt
	calls int
}

func (r *namedStubRepo[ID]) GetByID(ctx context.Context, id ID) (*namedEnt, error) {
	r.mu.Lock()
	r.calls++
	ent := r.ent
	r.mu.Unlock()
	if ent != nil {
		return ent, nil
	}
	return nil, crud.ErrNotFound
}

func (r *namedStubRepo[ID]) callCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls
}

func (r *namedStubRepo[ID]) GetOne(context.Context, *crud.Query) (*namedEnt, error) {
	return nil, crud.ErrNotFound
}

func (r *namedStubRepo[ID]) GetByCondition(context.Context, any, ...any) (*namedEnt, error) {
	return nil, crud.ErrNotFound
}

func (r *namedStubRepo[ID]) List(context.Context, *crud.Query) ([]namedEnt, int64, error) {
	return nil, 0, nil
}

func (r *namedStubRepo[ID]) Exists(context.Context, *crud.Query) (bool, error) {
	return false, nil
}

func (r *namedStubRepo[ID]) Count(context.Context, *crud.Query) (int64, error) { return 0, nil }

func (r *namedStubRepo[ID]) Create(context.Context, *namedEnt) error { return nil }

func (r *namedStubRepo[ID]) BatchCreate(context.Context, []*namedEnt, int) error {
	return nil
}

func (r *namedStubRepo[ID]) Update(context.Context, *namedEnt, ...crud.UpdateOption) (int64, error) {
	return 0, nil
}

func (r *namedStubRepo[ID]) UpdateFields(context.Context, ID, map[string]any) (int64, error) {
	return 0, nil
}

func (r *namedStubRepo[ID]) Delete(context.Context, ID) (int64, error) { return 0, nil }

func (r *namedStubRepo[ID]) BatchDelete(context.Context, []ID) (int64, error) { return 0, nil }

func namedIDCacheFactory(src pkgcache.SourceFunc[namedEnt]) pkgcache.CacheAside[namedEnt] {
	return pkgcache.NewSingleFlightCache(pkgcache.NewLocalCache(pkgcache.LocalConfig[namedEnt]{
		TTL:     time.Minute,
		Source:  src,
		NullTTL: time.Minute,
	}))
}

// newNamedIDRepo 构造「具名 ID 类型 + 缺省编解码」的装饰器。namedEnt 无
// ID 字段/GetID，本文件只测键段编解码，注入返回零值的 WithID 满足装配契约。
func newNamedIDRepo[ID comparable](repo *namedStubRepo[ID]) *CachedRepository[namedEnt, ID] {
	return NewRepository[namedEnt, ID](repo, namedIDCacheFactory,
		WithID[namedEnt, ID](func(*namedEnt) ID { var zero ID; return zero }))
}

type (
	f1String string
	f1Int    int
	f1Uint   uint
	f1Float  float64
)

// TestDecodeIDNamedScalarRoundTrip 表驱动：命名 string/int/uint/float
// 缺省编码（fmt %v）→ 缺省解码必须还原同一值。
func TestDecodeIDNamedScalarRoundTrip(t *testing.T) {
	t.Run("named_string", func(t *testing.T) {
		r := newNamedIDRepo[f1String](&namedStubRepo[f1String]{})
		id := f1String("usr-42")
		seg := r.encodeID(id)
		got, err := r.decodeID(seg)
		if err != nil {
			t.Fatalf("decodeID(%q): %v", seg, err)
		}
		if got != id {
			t.Fatalf("round trip = %v, want %v", got, id)
		}
	})
	t.Run("named_int", func(t *testing.T) {
		r := newNamedIDRepo[f1Int](&namedStubRepo[f1Int]{})
		id := f1Int(-42)
		seg := r.encodeID(id)
		got, err := r.decodeID(seg)
		if err != nil {
			t.Fatalf("decodeID(%q): %v", seg, err)
		}
		if got != id {
			t.Fatalf("round trip = %v, want %v", got, id)
		}
	})
	t.Run("named_uint", func(t *testing.T) {
		r := newNamedIDRepo[f1Uint](&namedStubRepo[f1Uint]{})
		id := f1Uint(42)
		seg := r.encodeID(id)
		got, err := r.decodeID(seg)
		if err != nil {
			t.Fatalf("decodeID(%q): %v", seg, err)
		}
		if got != id {
			t.Fatalf("round trip = %v, want %v", got, id)
		}
	})
	t.Run("named_float", func(t *testing.T) {
		r := newNamedIDRepo[f1Float](&namedStubRepo[f1Float]{})
		id := f1Float(1.5)
		seg := r.encodeID(id)
		got, err := r.decodeID(seg)
		if err != nil {
			t.Fatalf("decodeID(%q): %v", seg, err)
		}
		if got != id {
			t.Fatalf("round trip = %v, want %v", got, id)
		}
	})
}

// TestNamedStringIDCacheMissDoesNotPanic 端到端：type UserID string +
// 未注入 WithIDCodec 时，首次 miss（source 解码键段）不得 panic；
// 正常返回 ErrNotFound 并写 null marker（第二次零仓储调用）。
func TestNamedStringIDCacheMissDoesNotPanic(t *testing.T) {
	repo := &namedStubRepo[f1String]{}
	cr := newNamedIDRepo[f1String](repo)
	ctx := context.Background()

	defer func() {
		if p := recover(); p != nil {
			t.Fatalf("具名 string ID 首次缓存 miss 不得 panic，实际 panic: %v", p)
		}
	}()

	_, err := cr.GetByID(ctx, f1String("absent"))
	if !errors.Is(err, crud.ErrNotFound) {
		t.Fatalf("GetByID = %v, want ErrNotFound", err)
	}
	_, err = cr.GetByID(ctx, f1String("absent"))
	if !errors.Is(err, crud.ErrNotFound) {
		t.Fatalf("second GetByID = %v, want ErrNotFound（null marker）", err)
	}
	if n := repo.callCount(); n != 1 {
		t.Fatalf("repo calls = %d, want 1（第二次命中 null marker）", n)
	}
}

// TestNamedScalarIDCacheRoundTrip 端到端：命名的 int/uint/float ID 首读
// 回源、二读命中缓存（键解码必须还原同一 ID，否则缓存永远 miss）。
func TestNamedScalarIDCacheRoundTrip(t *testing.T) {
	t.Run("named_int", func(t *testing.T) {
		repo := &namedStubRepo[f1Int]{ent: &namedEnt{Name: "v"}}
		cr := newNamedIDRepo[f1Int](repo)
		ctx := context.Background()
		for i := 0; i < 2; i++ {
			got, err := cr.GetByID(ctx, f1Int(7))
			if err != nil || got == nil || got.Name != "v" {
				t.Fatalf("GetByID #%d = %v, %v", i+1, got, err)
			}
		}
		if n := repo.callCount(); n != 1 {
			t.Fatalf("repo calls = %d, want 1（第二读必须命中缓存）", n)
		}
	})
	t.Run("named_uint", func(t *testing.T) {
		repo := &namedStubRepo[f1Uint]{ent: &namedEnt{Name: "v"}}
		cr := newNamedIDRepo[f1Uint](repo)
		ctx := context.Background()
		for i := 0; i < 2; i++ {
			got, err := cr.GetByID(ctx, f1Uint(7))
			if err != nil || got == nil || got.Name != "v" {
				t.Fatalf("GetByID #%d = %v, %v", i+1, got, err)
			}
		}
		if n := repo.callCount(); n != 1 {
			t.Fatalf("repo calls = %d, want 1（第二读必须命中缓存）", n)
		}
	})
	t.Run("named_float", func(t *testing.T) {
		repo := &namedStubRepo[f1Float]{ent: &namedEnt{Name: "v"}}
		cr := newNamedIDRepo[f1Float](repo)
		ctx := context.Background()
		for i := 0; i < 2; i++ {
			got, err := cr.GetByID(ctx, f1Float(7.25))
			if err != nil || got == nil || got.Name != "v" {
				t.Fatalf("GetByID #%d = %v, %v", i+1, got, err)
			}
		}
		if n := repo.callCount(); n != 1 {
			t.Fatalf("repo calls = %d, want 1（第二读必须命中缓存）", n)
		}
	})
}

// nonScalarID 是不可从键段解码的 comparable 类型（结构体）——缺省解码
// 必须返回错误（指路 WithIDCodec），不得 panic。
type nonScalarID struct{ A, B int }

func TestDecodeIDUnsupportedTypeReturnsError(t *testing.T) {
	cr := newNamedIDRepo[nonScalarID](&namedStubRepo[nonScalarID]{})
	seg := cr.encodeID(nonScalarID{A: 1, B: 2})

	defer func() {
		if p := recover(); p != nil {
			t.Fatalf("不可解码类型必须报错而非 panic，实际 panic: %v", p)
		}
	}()
	_, err := cr.decodeID(seg)
	if err == nil {
		t.Fatalf("decodeID(%q) = nil error, want 指路 WithIDCodec 的错误", seg)
	}
	if !strings.Contains(err.Error(), "WithIDCodec") {
		t.Fatalf("错误文案 = %q，应指路 WithIDCodec", err)
	}
}

// TestDecodeIDNamedStringUsesReflectConversion 白盒钉住修复形态：命名
// string 解码结果的动态类型必须是 ID（而非裸 string）——否则上层类型
// 断言（map 键、仓储形参）仍会 panic。
func TestDecodeIDNamedStringUsesReflectConversion(t *testing.T) {
	r := newNamedIDRepo[f1String](&namedStubRepo[f1String]{})
	got, err := r.decodeID("x")
	if err != nil {
		t.Fatalf("decodeID: %v", err)
	}
	if k := reflect.TypeOf(got); k != reflect.TypeOf(f1String("")) {
		t.Fatalf("decoded type = %v, want %v", k, reflect.TypeOf(f1String("")))
	}
}
