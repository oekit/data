// Package gormx 是 data 门面子包：SQL/GORM 增强——Open/连接池/审计与 OTel 插件/日志/分页/单例仓储/事务。
//
// re-export 自 github.com/oekit/gormx：类型为泛型 type alias（与源包**完全同一类型**，
// 双向赋值互通）；非泛型函数/变量经 var 引用同一函数值。源包新增导出符号时
// 本壳需同步（门面跟版税，data 门面化决策已接受）。
//
// 生命周期: Stable
package gormx

import (
	"context"

	"gorm.io/gorm"

	src "github.com/oekit/gormx"
)

type AuditModel = src.AuditModel
type AuditPlugin = src.AuditPlugin
type BaseModel = src.BaseModel
type FilterBuilder = src.FilterBuilder
type Logger = src.Logger
type IntSoftDelete = src.IntSoftDelete
type Model = src.Model
type MySQLConfig = src.MySQLConfig
type OpenOption = src.OpenOption
type PageResponse[T any] = src.PageResponse[T]
type SingletonRepo[T Model] = src.SingletonRepo[T]
type SoftDeleteModel = src.SoftDeleteModel
type TXFunc = src.TXFunc

// IntSoftDelete 的取值常量（源包 intsoftdelete.go）：与类型 alias 配套，
// 缺了它们消费方无法在门面命名空间内表达「未删/已删」。
const (
	IntSoftDeleteAlive   = src.IntSoftDeleteAlive
	IntSoftDeleteRemoved = src.IntSoftDeleteRemoved
)

var ErrAdvisoryLockUnsupported = src.ErrAdvisoryLockUnsupported
var InTransactionContext = src.InTransactionContext
var IsBusyErr = src.IsBusyErr
var IsNotFound = src.IsNotFound
var IsUniqueViolation = src.IsUniqueViolation
var ErrSequenceRepairUnsupported = src.ErrSequenceRepairUnsupported
var MapQueryError = src.MapQueryError
var Open = src.Open
var OpenMySQL = src.OpenMySQL
var OpenMySQLDSN = src.OpenMySQLDSN
var HasSkipProbe = src.HasSkipProbe

// ---- 主从模式读分拆入口（gormx v0.19.0 #383）----

// MySQLClusterConfig 主从（读写分拆）配置：Master 必填、Replicas 至少一个。
type MySQLClusterConfig = src.MySQLClusterConfig

// OpenMySQLCluster 打开 MySQL 主从连接（校验/探活聚合 + dbresolver 读写分拆）。
var OpenMySQLCluster = src.OpenMySQLCluster

// OpenMySQLClusterDSN 以 DSN 形式打开 MySQL 主从连接。
var OpenMySQLClusterDSN = src.OpenMySQLClusterDSN
var WithSkipProbe = src.WithSkipProbe
var RunWithAdvisoryLock = src.RunWithAdvisoryLock
var TryRunWithAdvisoryLock = src.TryRunWithAdvisoryLock
var RepairSequences = src.RepairSequences
var PaginateScope = src.PaginateScope
var PrimaryKeyColumn = src.PrimaryKeyColumn
var PrimaryKeyField = src.PrimaryKeyField
var NewAuditPlugin = src.NewAuditPlugin
var NewFilterBuilder = src.NewFilterBuilder
var NewDefaultLogger = src.NewDefaultLogger
var NewLogger = src.NewLogger
var WithConnMaxIdleTime = src.WithConnMaxIdleTime
var WithConnectionPool = src.WithConnectionPool
var WithGormOptions = src.WithGormOptions

// ---- 部分更新/子查询/Page/日志脱敏（gormx v0.11.3 #80-#106）----

type Page = src.Page

type LoggerOption = src.LoggerOption

var NormalizePage = src.NormalizePage

// SavePatch 泛型函数薄包装（同 NewSingleValue 的说明）。
func SavePatch[M any](ctx context.Context, db *gorm.DB, pk any, patch any) error {
	return src.SavePatch[M](ctx, db, pk, patch)
}

var SubqueryIn = src.SubqueryIn

var DeleteBySubquery = src.DeleteBySubquery

var WithLogger = src.WithLogger

var WithRedactColumns = src.WithRedactColumns

// ---- 模糊查询参数原语（gormx v0.11.5 #114）----

// EscapeLike 转义 LIKE 通配符（先 \ 后 % 再 _，顺序即优先级）；SQLite 须显式
// ESCAPE 子句（见上游 gormx.EscapeLike godoc）。
func EscapeLike(s string) string { return src.EscapeLike(s) }

// LikeContains 转义后包裹为 %s%（包含匹配）。
func LikeContains(s string) string { return src.LikeContains(s) }

// LikePrefix 转义后包裹为 s%（前缀匹配）。
func LikePrefix(s string) string { return src.LikePrefix(s) }

// UniqueAliveIndexSQL 生成适用于 IntSoftDelete 的「仅约束未删除行」部分唯一索引 DDL（gormx v0.17.0，gormx#346）。
var UniqueAliveIndexSQL = src.UniqueAliveIndexSQL

// LikeSuffix 转义后包裹为 %s（后缀匹配）。
func LikeSuffix(s string) string { return src.LikeSuffix(s) }

// ---- 方言表达式助手（gormx dialect.go）----

var DateBucket = src.DateBucket
var NowMinusDays = src.NowMinusDays
var QuoteIdentifier = src.QuoteIdentifier
var TodayMinusDays = src.TodayMinusDays
