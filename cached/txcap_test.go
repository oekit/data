package cached_test

// F5 回归：NewRepository 对底层仓储不具备 crud.TxRepository 的裁决。
//
// 装饰器为满足接口契约始终实现 TxRepository，但事务能力来自底层仓储。
// 构造期不拒绝非 Tx 仓储（非事务 CRUD 用法合法，仓内 bench/colon 假仓储
// 即依赖该兼容面）；事务入口必须返回可分类的 ErrTxUnsupported，而非
// 运行期一段不可 errors.Is 的文案，更不是「静默无事务执行」。

import (
	"context"
	"errors"
	"testing"

	"github.com/oekit/data/cached"
	"github.com/oekit/gormx/crud"
)

// nonTxRepo 只实现 crud.Repository（不实现 RunInTx/GetByIDForUpdate），
// 所有方法委托给 Tx 版 fakeRepo。
type nonTxRepo struct{ inner *fakeRepo[user] }

func (r *nonTxRepo) GetByID(ctx context.Context, id int64) (*user, error) {
	return r.inner.GetByID(ctx, id)
}
func (r *nonTxRepo) GetOne(ctx context.Context, q *crud.Query) (*user, error) {
	return r.inner.GetOne(ctx, q)
}
func (r *nonTxRepo) GetByCondition(ctx context.Context, query any, args ...any) (*user, error) {
	return r.inner.GetByCondition(ctx, query, args...)
}
func (r *nonTxRepo) List(ctx context.Context, q *crud.Query) ([]user, int64, error) {
	return r.inner.List(ctx, q)
}
func (r *nonTxRepo) Exists(ctx context.Context, q *crud.Query) (bool, error) {
	return r.inner.Exists(ctx, q)
}
func (r *nonTxRepo) Count(ctx context.Context, q *crud.Query) (int64, error) {
	return r.inner.Count(ctx, q)
}
func (r *nonTxRepo) Create(ctx context.Context, entity *user) error {
	return r.inner.Create(ctx, entity)
}
func (r *nonTxRepo) BatchCreate(ctx context.Context, entities []*user, batchSize int) error {
	return r.inner.BatchCreate(ctx, entities, batchSize)
}
func (r *nonTxRepo) Update(ctx context.Context, entity *user, opts ...crud.UpdateOption) (int64, error) {
	return r.inner.Update(ctx, entity, opts...)
}
func (r *nonTxRepo) UpdateFields(ctx context.Context, id int64, fields map[string]any) (int64, error) {
	return r.inner.UpdateFields(ctx, id, fields)
}
func (r *nonTxRepo) Delete(ctx context.Context, id int64) (int64, error) {
	return r.inner.Delete(ctx, id)
}
func (r *nonTxRepo) BatchDelete(ctx context.Context, ids []int64) (int64, error) {
	return r.inner.BatchDelete(ctx, ids)
}

// 编译期确认：nonTxRepo 恰好只有 Repository 能力。
var _ crud.Repository[user, int64] = (*nonTxRepo)(nil)

func TestNonTxRepository_NonTxCRUDWorks(t *testing.T) {
	base := newFakeRepo[user](func(u *user) int64 { return u.ID }, nil)
	base.byID[7] = &user{ID: 7, Name: "alice"}
	cr := cached.NewRepository[user, int64](&nonTxRepo{inner: base}, userCacheFactory,
		cached.WithID[user, int64](func(u *user) int64 { return u.ID }),
	)
	ctx := context.Background()

	got, err := cr.GetByID(ctx, 7)
	if err != nil || got == nil || got.Name != "alice" {
		t.Fatalf("GetByID = %v, %v", got, err)
	}
	if err := cr.Create(ctx, &user{ID: 8, Name: "b"}); err != nil {
		t.Fatalf("Create（非事务用法必须保持可用）: %v", err)
	}
}

func TestNonTxRepository_RunInTxReturnsErrTxUnsupported(t *testing.T) {
	base := newFakeRepo[user](func(u *user) int64 { return u.ID }, nil)
	cr := cached.NewRepository[user, int64](&nonTxRepo{inner: base}, userCacheFactory,
		cached.WithID[user, int64](func(u *user) int64 { return u.ID }),
	)
	ctx := context.Background()

	called := false
	err := cr.RunInTx(ctx, func(tx crud.Repository[user, int64]) error {
		called = true
		return nil
	})
	if called {
		t.Fatal("底层非 Tx 仓储时 RunInTx 不得执行 fn（静默无事务执行不可接受）")
	}
	if !errors.Is(err, cached.ErrTxUnsupported) {
		t.Fatalf("RunInTx err = %v, want errors.Is(err, cached.ErrTxUnsupported)", err)
	}

	_, err = cr.GetByIDForUpdate(ctx, 7)
	if !errors.Is(err, cached.ErrTxUnsupported) {
		t.Fatalf("GetByIDForUpdate err = %v, want errors.Is(err, cached.ErrTxUnsupported)", err)
	}
}

// 对照面：底层实现 TxRepository 时事务入口照常工作（fakeRepo 同步执行 fn）。
func TestTxRepository_RunInTxStillWorks(t *testing.T) {
	base := newFakeRepo[user](func(u *user) int64 { return u.ID }, nil)
	base.byID[7] = &user{ID: 7, Name: "alice"}
	cr := cached.NewRepository[user, int64](base, userCacheFactory,
		cached.WithID[user, int64](func(u *user) int64 { return u.ID }),
	)
	ctx := context.Background()
	if err := cr.RunInTx(ctx, func(tx crud.Repository[user, int64]) error {
		_, err := tx.Update(ctx, &user{ID: 7, Name: "bob"})
		return err
	}); err != nil {
		t.Fatalf("RunInTx（Tx 仓储）: %v", err)
	}
	if got, err := cr.GetByIDForUpdate(ctx, 7); err != nil || got == nil || got.Name != "bob" {
		t.Fatalf("GetByIDForUpdate = %v, %v", got, err)
	}
}
