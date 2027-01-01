

## [v0.33.2] — 2027-01-01

- 矩阵依赖地板对齐：concurrency v0.55.3 → v0.55.8、gormx v0.22.5 → v0.23.3、logx v0.19.2 → v0.20.2、pkg v0.93.1 → v0.94.4、redisx v0.27.2 → v0.27.6；无 API 变更

## [v0.33.1] — 2026-12-28

- docs: 修正 cached/twolevel doc.go 示例过时签名（泛型类型实参与双返回值）（#487 #488）

关联问题单：data#487、data#488。

## [v0.33.0] — 2026-12-27

- redisx: 门面转发 RedisMode 常量，消除调用方对源包常量的直接依赖（#479）
- cache: 门面补转发无歧义租户键构造器 TenantKeyHash（#480）

关联问题单：data#479、data#480。

## [v0.32.1] — 2026-12-26

- 修复 twolevel 在 NoBackgroundSweep 下过期 L1 条目不回收（HitGetter.GetEx 优先）；修复 cached 的 GetByID 降级路径忽略 WithBloomVerifyOnMiss 误报 ErrNotFound（#474 #475）

关联问题单：data#474、data#475。

## [v0.32.0] — 2026-12-25

- feat(cache): 批量能力探测收编 cache.MGetExOrMGet 单源——twolevel/cached 三处手写探测退役（pkg v0.90.0，pkg#839）

## [v0.31.1] — 2026-12-23

- fix(cache): 门面转发 pkg ErrInvalidationGuardUnsupported 哨兵（audit 壳同步门禁收口）

## [v0.31.0] — 2026-12-23

- fix(twolevel): L1 显式 nil 真值按命中处理（Get/GetOrLoad 不再回源 L2/Source）；Close 缓存首次错误

## [v0.30.0] — 2026-12-22

- BREAKING(cached): 构造期强制要求可解析实体 ID 访问器（WithID / GetID() / ID 字段），缺失 panic，删除写路径仅 bump 版本、点读一致性退化为 TTL 兜底的静默降级
BREAKING(twolevel): 构造期强制要求 local 实现 cache.InvalidationGuard 世代守卫（缺失返回 error），删除 backfillLocal 的 nil-guard 裸 Set 退化路径
chore(crud): 删除 WithNotFoundErr 壳转发（随 gormx v0.20.0）

## [v0.29.0] — 2026-12-20

- feat(data/redisx): 壳补三模式导出——RedisMode/ReplicaPicker/NewMasterReplicaFromConfig/NewReplicaPicker（redisx#387）；fix(redisx): 壳同步 redisx v0.24.0 调优面 RedisTuning + 地板抬到 v0.24.0；fix(gormx): 壳同步 gormx v0.19.0 主从入口 OpenMySQLCluster/OpenMySQLClusterDSN + 地板抬到 v0.19.0；fix(twolevel): NewBus 构造期 fail-fast 拒 nil client/空 channel + WithHealthProbeInterval 调优入口（#446）；fix(cached): 开启 WithBloomFilter 但解析不出实体 ID 时构造期 fail-fast（#210）；chore(deps): 三方依赖全量升级到最新

## [v0.28.1] — 2026-12-10

- ci(governance): matrix_tools_ref 对齐最新判据并开启 --check-compat-doc + 启用 CodeQL（#412/#416）; docs: 门面壳转发符号/twolevel 关闭契约/bloom 单次往返与口径书引用补齐（#415）

## [v0.28.0] — 2026-12-08

- feat(shells): 同步 pkg v0.74.0/gormx v0.17.0/redisx v0.20.0 地板与门面导出符号 KeyedEntry/UniqueAliveIndexSQL/ErrCrossSlotKeys（#411）; fix(twolevel): 父 client 先关时的僵尸订阅补健康探测与关闭顺序硬契约（#409）; perf(cached): 批量点读的 bloom 判定收敛为一次往返（#408）; feat(api-lifecycle): 接入 13 包 API 生命周期清单并统一 since 口径（#404/#405/#407）

## [v0.27.0] — 2026-12-05

- fix: R6 深度审计修复——F1（P0）具名 string 主键缺省解码 panic（reflect 安全转换 + 具名/内建 float 补全）；F2 Bloom 补录先于写后失效，堵 null marker 毒化窗口；F3 twolevel L1 回填后复核 L2 在场（只失效 L2 时撤销 L1 写入）；F5 非 Tx 底层仓储返回哨兵 ErrTxUnsupported（非事务 CRUD 保持可用）；F10 Bloom typed-nil 装配期拒绝；F6 gormx 壳补 IntSoftDeleteAlive/Removed；F12 README/doc 事实清扫（九子包/Batch→Pipeline/cachetest 15 场景/失效窗口 24h/负缓存口径）。

## [v0.26.2] — 2026-12-04

- fix(twolevel): L1 回填接入世代守卫——写后失效不被在途回源在组合层击穿（#371，第七轮审计 Lane2 P1；InvalidationGuard 能力探测、缺失退裸 Set 注明残余窗口；L2 守卫放弃后 L1 不再灌旧值）；随车 remoteMGet 收编 cache.GetExOrGet 单源 + cache 壳补 DefaultNullTTL/InvalidationGuard 跟版 + cachetest 第 11 场景接入（#380）

关联问题单：data#371。

## [v0.26.1] — 2026-12-01

- fix(cache): 门面壳补 pkg/cache.GetExOrGet 转发——门面跟版税漏跟（pkg v0.67.0 新增导出）

## [v0.26.0] — 2026-12-01

- **BREAKING**（refactor）：cached.BloomChecker.Add 签名改 (bool, error)（2026-12-01 数据族审计条目 1，data#353）——对齐 redisx.BloomFilter.Add（BF.ADD）逐字同形：此前单 error 签名使「redisx.BloomFilter 天然满足」声明为假、README 装配示例编译不过；bool=是否新写入（编排不消费）。附编译期钉子 var _ BloomChecker = (*redisx.BloomFilter)(nil) 防签名再漂移。迁移：接口实现方的 Add 补 bool 返回值
- refactor: 查询缓存/twolevel 降级读收编 cache.GetExOrGet 单源（pkg v0.67.0；数据族审计条目 3，data#356）——cached.getQueryHit 与 twolevel 非批量路径的手写「能力探测→降级」双分支退役；misses→L2 编排与负结果不可缓存历史行为不变

## [v0.25.2] — 2026-11-30

- refactor：`twolevel.TwoLevelCache.Close` 幂等守卫补强（matrix-tools code_pattern_gate B1，2026-11-28 治理波存量燃尽，oekit#262 台账项；签名不变，零 breaking）。幂等分层：广播订阅段保持状态复位（release 内建 Once + busSub 归 nil，保 Close→Start 重建语义 #140，bus_test 钉住）；L1 关停段收编组件自身 localCloseOnce（终态，与 LocalCache.Close 内建 closeOnce 双层守卫，行为等价）。

## [v0.25.1] — 2026-11-29

- docs(data): 三处 timertask 拆除残留漂移修正（#336）——doc.go 能力面去掉「定时任务」（壳 v0.25.0 已拆）、「十个子包」→九（9 个 shell.go 实数）、AGENTS 本仓包含去掉已删的 timertask/ 目录。纯文档零代码。

关联问题单：data#336。

## [v0.25.0] — 2026-11-23

- refactor: 拆除 data/timertask 门面壳（零消费方的门面跟版税）
- build: 依赖地板对齐（矩阵地板波次）——新地板：github.com/oekit/pkg v0.60.0。零行为变化；已发布产物的 go.mod 地板此前滞后于矩阵登记版本，本版把新地板焊进已发布产物。——纯 type alias 转发壳全矩阵非测试 import 为 0，壳只留两笔持续支付的税：门面跟版义务（timertask 每新增导出符号都要同步 alias 表，agentkit 门面 48 alias 的历史教训）+ BOM 地板错配面（data→timertask 的 require 参与地板跑步机空转）。timertask 直用 github.com/oekit/timertask（矩阵定位：分片定时任务独立仓），data 门面叙事收窄到 cache/gormrepo/redisx/distlock 真实实现消费面。README 模块表同步

## [v0.24.1] — 2026-11-21

- - fix: distlock 壳跟版 redisx WithOnLockLost/WithSemaphoreOnLockLost——#257 丢锁回调导出面进门面（shell_sync 拦截）（#257）

关联问题单：data#257。

## [v0.24.0] — 2026-11-21

- 第三轮设计/缺陷审计（2026-11-21）data 修复：

- feat: 新增 data/gormrepo 与 data/datatypes 门面壳——「一个 import」可装配完整 CRUD 栈（NewGormRepository 泛型薄包装/PaginateList/WithQueryDecorator；JSONSlice/JSONMap 泛型别名），门面十壳（#298）
- fix: data/timertask 壳补 ErrKey/DefaultShutdownDrainGrace 转发 + 修正 ErrBackendStopped godoc 错位（#298）
- feat: cached 新增 WithBloomVerifyOnMiss——bloom 判不存在时回源校验一次并异步补录（默认关，防穿透语义不变），修正 bloom 账本进程内/重启丢失的 godoc（#299）

关联问题单：data#298、data#299。

## [v0.23.0] — 2026-11-20

- fix(cached): 层级键段边界校验——构造期 prefix/typ 含 : fail-fast、运行期 scope 含 : 降级直查、encodeID 产物逐键校验；pkg/cache.Key#188 与 etcdx keyseg 同族第三处治理，杜绝含 : 的租户/文本主键跨实体串缓存键（#285）
fix(twolevel): 全部 11 个公开入口补 nil-ctx 兜底——pkg v0.55.1 cachetest 契约第 9 场景在地板 bump CI 暴露组合体 nil ctx 直捅 L2（#290）
⚠ 行为面：此前含 : 的 scope/ID 若已在使用，升级后不再静默落歧义键（构造期 panic/运行期降级直查并上报），请检查既有键段合规性

## [v0.22.6] — 2026-11-20

- - fix: 门面壳跟版 gormx WithSkipProbe（OpenMySQL 跳过构造期连通性验证选项）+ 地板升 gormx v0.13.2（#285）

## [v0.22.5] — 2026-11-19

- - fix: 门面壳跟版 gormx PrimaryKeyField/PrimaryKeyColumn 与 timertask StartState/DrainWorkers 四个导出符号——源仓已发版而壳未跟（门面跟版税漏项，audit 漂移红卡解锁），补 var 转发/type alias（#282）

## [v0.22.4] — 2026-11-19

- - test: 门面泛型构造器补「构造+基本调用」冒烟测试——NewRedisCache/NewBaseService/Paginate 三处此前零行为覆盖（构造器本体在 generic.go 早已存在，#276 审计勘误留档）（#276）

关联问题单：data#276。

## [v0.22.3] — 2026-11-18

- cached 版本令牌迁 stringx.RandomTokenOrFallback(pkg v0.53.0 原语)

## [v0.22.2] — 2026-11-16

- refactor: fmt.Errorf → oekit/pkg/errors 三形态对位替换（#520 替换波）+ 依赖地板抬至最新已发布

## [v0.22.1] — 2026-11-15

- 版本键过期不再脏读（#250）：版本键缺失/过期/淘汰即签发新令牌，空版本键退出键空间；版本后端读失败降级直通并上报
- 指纹降级可观测（#251）：新增 ErrFingerprintDegraded 哨兵，空串降级从静默改为上报 op=fingerprint
- Del/DelBatch 广播不吃调用方取消（#252）：bus.publish 统一 context.WithoutCancel，取消 ctx 后失效广播仍送达
- 负结果防穿透（#253）：读面优先 HitGetter.GetEx 判负命中返回 ErrNotFound 并写负标记（TTL 兜底），写路径 bump 版本即失效——有意语义变更（#167 口径更新，文档已明示）

关联问题单：data#250、data#251、data#252、data#253。

## [v0.22.0] — 2026-11-13

- **BREAKING**：redisx 门面删除 Batch 类型别名（源包 redisx v0.16.0 已删 Batch/NewBatch，门面跟版税同步裁剪）。下游迁移：data/redisx.Batch → data/redisx.Pipeline（方法同构）。地板全量追平 redisx v0.16.0 / pkg v0.48.0 / concurrency v0.36.0 / logx v0.11.0 / gormx v0.12.0——下游升级后需 go mod tidy。

## [v0.21.3] — 2026-11-13

- fix(cached): bloom 补录失败降级门 + 漏录账本重放自愈（#224 P1）。写失败进 pending 账本并置降级快照（gate fail-open 直查库兜住正确性），下次成功补录合并一批重放、恢复前置门——Redis 恢复后首次写入即自愈；并发下账本只删本批覆盖元素。原「多打 DB 性能退化」注释定性错误一并修正为拒读正确性事故。

关联问题单：data#224。

## [v0.21.2] — 2026-11-13

- 10 单修复批：twolevel err 字面量清零（#200）、pkg/distlock 契约身份测试（#195）、busSub 僵尸订阅识别（#185）、BatchGetter 键存在性语义（#198）、argsDistinguishable fail-closed（#197）、BloomMAdder 可选批量（#187）、单遍序列化（#186）、三重构造期 panic（#184）、godoc bloom 例外（#199）、Delivery 符号转发（#196）；地板对齐 pkg v0.47.0。

## [v0.21.1] — 2026-11-12

- - fix(cached): 嵌套事务返回后恢复收集器绑定，inner/innerTx 纳入锁保护——外层后续写不再打到已提交的内层事务仓储，事务内并发读写无数据竞争（#180）
- perf(cached): 缺省 ID 访问器/键段解码器构造期单源化——写路径与缓存 miss 热路径去逐次反射（访问器 8→3 allocs，int64 解码 0 allocs，#181，随单收敛 #183）
- refactor(cached): repository.go 822 行按职责拆文件（options/keys/idaccessor/repository/invalidation/txcollector），写/读尾串收口 afterWrite/afterRead，行为等价（#179）
- build: 依赖地板抬升 logx v0.10.0、pkg v0.45.0（#188）

关联问题单：data#179、data#180、data#181。

## [v0.21.0] — 2026-11-11

- **BREAKING** refactor(cache): 壳类型改名跟随 pkg#355 禁裸 Option——`cache.Option` → `cache.CheckerOption`（= pkg `cache.CheckerOption`，随地板 pkg v0.43.0 一并落地）。显式命名该类型的调用方机械改名即可；改名动机是多包 co-import 冲突（仓规「函数选项模式 XxxOption」），全矩阵同批收口（httpx v0.10.0 / middleware 无波及）。

## [v0.20.12] — 2026-11-11

- fix(cached): List 空页不再写入查询缓存——负结果不缓存与 GetOne 口径对齐，带外写入（不 bump 表级版本号）时 List/GetOne 结论一致（#167）
- fix(twolevel): evictLocal 驱逐失败与 bus 订阅关闭失败补 Warn 信号——错误不再被 `_ =` 吞掉，跨实例失效静默失败可从日志排查（#168）
- fix(twolevel): bus.acquire 的 ctx 收尾改 async.GoSafe——pubsub.Close() panic 由 PanicHandler 兜住，不再炸整个进程（#169）

现代特性：回归用例以 `for range int` 表达定次循环；errors.Join / min / max 本批改动无贴合点未强用（仓内 errors.Join 既有用法不变）。

关联问题单：data#167、data#168、data#169。

## [v0.20.11] — 2026-11-10

- - build: 依赖地板对齐（第二轮发版后 floor sync，无代码变更）

## [v0.20.10] — 2026-11-10

- - build: 依赖地板对齐（floor sync，无代码变更）

## [v0.20.9] — 2026-11-09

- fix(twolevel): Close 后 Start 真正重建订阅——共享 Bus 引用计数收尾补全（#140）
- fix(cached): 非事务写路径失效 ctx 与请求解耦——提交后取消不再丢失效（#141）

关联问题单：data#140、data#141。

## [v0.20.8] — 2026-11-08

### fix(twolevel): 共享 Bus 每实例独立订阅——Close 不再殃及其他持有者（#140）

Bus 改装配件（client+channel）：Start acquire 独立订阅、Close 只 release 自己的；
附带修掉共享场景下第二实例 onEvict 从不注册的隐 bug；Close 后再 Start 建立全新订阅。

## [v0.20.7] — 2026-11-08

- build: 依赖地板对齐——本版把 oekit 依赖地板抬到各依赖当前最新已发布版本（matrix-tools/scripts/align_floors.py 维护轮）

## [v0.20.6] — 2026-11-08

### chore: v0.20.5 干净重发（tag 快照缺段，代码与 v0.20.5 完全一致）

v0.20.5 tag 打在了 CHANGELOG 段合入前（protect-release-tags 不可移动）；消费方请使用 v0.20.6。

## [v0.20.5] — 2026-11-08

### feat(shell): 门面壳同步新符号——cache 补 BatchEntry/BatchHitGetter（pkg#238），gormx 补 EscapeLike/LikeContains/LikePrefix/LikeSuffix（gormx#114）

纯别名转发，语义单源在上游（pkg v0.37.4 / gormx v0.11.5）。

## [v0.20.4] — 2026-11-08

- fix(twolevel): MGet 非批量路径 nil 真值条目误判 miss——与批量路径口径对齐（#123）
- feat(shell): 门面壳同步源仓新增导出符号——cache SingleValue 形态（pkg#213）、gormx Page/SavePatch/SubqueryIn/日志脱敏（gormx#80-#106）、timertask Clock 注入
- build: 终局地板/版本行对齐第二轮（concurrency v0.28.1 等最新已发布）
- docs: 版本引用对齐最新 tag（refresh_versions）

关联问题单：data#123。

## [v0.20.3] — 2026-11-07

- fix(twolevel): Bus stop 后 start 直接返回错误——done 通道已关闭的静默重启窗口封死，TwoLevelCache.Start 透传该错误（#113）
- fix(cached): GetByIDs 的 MGet 命中判定补 v==nil——契约外后端的 null marker 不再以 nil 实体塞进结果 map，按缺席回退点读路径（#114）

关联问题单：data#113、data#114。

## [v0.20.2] — 2026-11-06

- build: 矩阵依赖地板对齐（第二轮发版后置）

## [v0.20.1] — 2026-11-06

- build: 矩阵依赖地板对齐（维护轮 #233）

## [v0.20.0] — 2026-11-04

- ⚠️ breaking：`data/gormx` 壳移除 `OpenPureGoSQLite`——源 `gormx` v0.8.0 已把纯 Go sqlite 入口整体移出根包（拆 opt-in 子包 `gormx/sqlitedrv`，源仓 oekit/gormx#72：根包自动注册 `"sqlite"` 驱动名与 `modernc.org/sqlite` 同链即 init panic）。迁移：改 import `github.com/oekit/gormx/sqlitedrv`，调用 `sqlitedrv.OpenPureGoSQLite(dsn, opts...)`（签名不变）。
- build: 矩阵内依赖地板 `gormx` v0.7.1 → v0.8.0（壳与地板同步跟随源仓拆包；除上述符号移除外本版无其他 API 变更）

## [v0.19.9] — 2026-11-02

- build: 矩阵内依赖地板 `concurrency` v0.23.2 → v0.23.3、`gormx` v0.6.5 → v0.6.6、`redisx` v0.10.8 → v0.10.9、`timertask` v0.2.5 → v0.2.6（维护轮全量对齐；本版不含 API 变更）

## [v0.19.8] — 2026-11-02

- build: 矩阵内依赖地板 `pkg` v0.31.0 → v0.31.1（维护轮全量对齐；本版不含 API 变更）

## [v0.19.7] — 2026-11-01

- build: 矩阵内依赖地板 `gormx` v0.6.4 → v0.6.5（维护轮全量对齐；本版不含 API 变更）

## [v0.19.6] — 2026-10-29

- build: 依赖地板对齐——concurrency 抬到 v0.23.2

## [v0.19.5] — 2026-10-28

- chore(deps): 测试依赖的 sqlite 驱动换成纯 Go 实现，清掉 CGO 直接依赖（#64）

主模块 go.mod 把 `gorm.io/driver/sqlite` v1.6.0（CGO 驱动，包装 `mattn/go-sqlite3`）列为**直接依赖**，而本仓**生产代码一行都没用它**——它只出现在两个测试文件里（`cached/integration_gorm_test.go`、`cached/textpk_test.go` 的真实 sqlite 集成测试）⇒ CGO 依赖链随本仓流向所有消费方的模块图与 go.sum。

换成**纯 Go 驱动** `github.com/glebarez/sqlite`（modernc 系）⇒ ① 本仓测试可在 `CGO_ENABLED=0` 下运行（实测改前 `CGO_ENABLED=0 go test ./...` 报 "go-sqlite3 requires cgo to work. This is a stub"）；② 判据面按纯 Go 驱动的文案判定，验证面与承诺面一致；③ 主模块不再直接依赖任何 CGO 驱动。

配套：`modernc.org/sqlite` → v1.61.0（当前最新）、`github.com/glebarez/go-sqlite` → v1.23.0（均为 go 1.26 内可用的最高版），`go` 指令保持 1.26.0 不变。

另：门面壳同步 gormx v0.6.4——补 `OpenPureGoSQLite` 转发（源仓新增导出符号而壳没补 ⇒ 消费方经 data 拿不到该能力），并把 `github.com/oekit/gormx` 地板从 v0.6.2 抬到 v0.6.4（最早含全部缺失符号的 tag）⇒ 消除 shell_sync 的两项漂移（#64）

## [v0.19.4] — 2026-10-28

- feat(cached): 新增 `WithScopeKey`——缓存键原本**没有租户/作用域维度** ⇒ 底层仓储按租户隔离时（RLS / 每租户连接 / 每租户库）同一个 ID 在不同租户下是**不同的行**却共用一个键 ⇒ 跨租户读泄漏，且某租户「不存在」的 null marker 会让其他租户明明有这行却命中 marker 报 NotFound。启用后键形态为「前缀:类型:scope:<作用域>:id:N」，作用域按 ctx 解析 ⇒ 一个仓储实例可服务多个租户；作用域解析失败时读路径降级直查仓储、写路径跳过失效（TTL 兜底），绝不回落共享键。未启用时键形态与历史逐字节一致

## [v0.19.3] — 2026-10-28

- fix(timertask 壳): 同步源仓 timertask v0.2.3 新增的导出符号 `ErrEmptyTaskID`（空任务 ID 不被拒绝）——壳缺该符号时门禁报「壳缺导出符号」；同时把 go.mod 的 timertask 地板从 v0.2.0 抬到 v0.2.3

## [v0.19.2] — 2026-10-28

- feat(redisx): 门面壳补 NewClientFromClient（跟 redisx v0.10.5 新导出），并抬 redisx 地板 v0.9.0 → v0.10.5

## [v0.19.1] — 2026-10-28

- build(deps): 依赖地板对齐 gormx v0.6.0 → v0.6.2，消费方拿不到 gormx v0.6.2 的 IsUniqueViolation sqlite 分支

## [v0.19.0] — 2026-10-24

- feat(cache): 门面同步 pkg v0.24.0 的 Stats 观测面与按调用注入回源——cache 壳补 type alias Stats/StatsProvider/SourceInjector[T]，cachetest 壳补 RunStatsWithClock 与 RunSourceInjectionWithClock 两条契约入口；地板 pkg v0.23.1 → v0.24.0（门面跟版税，源仓 pkg#76/#77）

## [v0.18.0] — 2026-10-24

- feat(cache): 门面同步 pkg v0.23.x 的 PeekGetter 别名与 2 个 stale-if-error 契约入口（契约套件 13 → 15 场景）；地板 pkg v0.16.0 → v0.23.1（门面跟版税，源仓 pkg#72/#74）

## [v0.17.0] — 2026-10-22

- Go 最低版本地板 1.24.0 → 1.26.0：依赖地板随上游上移（go-redis v9.23.0 / x/sys v0.48.0 均要求 go>=1.26），CI 的 go-version 同步跟到 1.26 以满足「成对」判据（#35）

**BREAKING**: 最低 Go 版本地板 1.24.0 → 1.26.0——工具链被钉在 1.24/1.25 的下游（GOTOOLCHAIN=local）会直接报 "go: go.mod requires go >= 1.26.0"，需升到 Go 1.26+。对外发布的地板本就是 1.26+（oekit BOM 徽章与 go.mod 均为 1.26），故不改变对外契约，只影响直接依赖本仓的下游；业务层地板 1.24/1.25/1.26 均可（matrix-tools#33 裁决）。

## [v0.16.0] — 2026-10-20

- Go 最低版本地板 1.25.0 → 1.24.0（#33）：go.mod 的 go 指令是对外承诺的地板，工具链被钉住的下游环境（GOTOOLCHAIN=local）会直接报「go.mod requires go >= 1.25.0」；本仓的 1.25 是泛型化改造时过冲抬的，依赖图地板本就 ≤1.24.0。实测 tidy 保持 1.24.0，真实 go1.24.0 工具链下 build+vet+test 全绿

## [v0.15.0] — 2026-10-19

### BREAKING: timertask 壳跟随源仓 v0.2.0——Redis 形态迁出，移除 4 个转发符号

- `timertask` 壳移除 `RedisBackend` / `ShardManager` / `NewRedisBackend` / `NewShardManager`
  四个转发符号：源仓 timertask v0.2.0 起把 Redis 后端迁至嵌套模块
  `github.com/oekit/timertask/redis`（根包不再引 go-redis，纯 stdlib 嵌入式场景可用）。
  需要 Redis 形态请直接依赖 `github.com/oekit/timertask/redis`
- `timertask` 壳新增 `BackendConfig` / `ResolveOptions`（源仓 v0.2.0 新增——
  嵌套后端模块经该结构接收选项解析结果，下游选项写法 `timertask.WithWorkers(4)` 不变）

### feat(cache)：补 pkg v0.16.0 的 LocalCache 可选形状

- `cache` 壳新增 `EvictPolicy` / `Sweeper` / `HitGetter` 三个类型别名
  （源仓 pkg v0.16.0：NoBackgroundSweep 无后台清扫 goroutine + CloneOnRead
  读命中返回副本 + EvictPolicy 可选 LRU + GetEx 命中标志；新能力在源仓以可选接口
  `Sweeper`/`HitGetter` 外置，未加入 `Cache[T]`，其它后端实现不受影响）

### feat(cachetest)：补 pkg v0.16.0 的 5 个契约套件入口

- `cachetest` 壳新增 `RunSweepWithClock` / `RunHitWithClock` / `RunReadIsolation` /
  `RunReadPromotion` / `RunNoBackgroundGoroutine`（契约套件由 8 场景扩至 13 场景）

### build

- 矩阵内依赖地板：pkg v0.15.1 → v0.16.0、timertask v0.1.9 → v0.2.0

## [v0.14.1] — 2026-10-19

- build: 矩阵内依赖地板对齐（align_floors 不动点）：concurrency v0.5.4 → v0.17.0、logx v0.6.0 → v0.7.0、pkg v0.14.0 → v0.15.1

## [v0.14.0] — 2026-10-19

### BREAKING: crud 壳别名参数化 + cached 全链路主键类型泛型化（跟随 gormx v0.6.0，gormx#7 问题 1）

- go 地板 1.24.0 → **1.25.0**（`data/crud` 壳的类型别名从 `[T]` 参数化为 `[T, ID comparable]`
  需要泛型 type alias 语言特性；CI 工具链已为 1.26 无需改动）
- `data/crud`：`Reader`/`Writer`/`Repository`/`TxRepository`/`Service`/`BaseService` 别名
  → `[T, ID comparable]`，`NewBaseService[T, ID, CreateReq, UpdateReq]` 转发签名跟随
  （与源包保持同一类型，双向赋值互通不变）
- `data/cached`：`CachedRepository[T]` → `[T, ID comparable]`，全部 `CachedOption` 跟随；
  `WithID(fn func(*T) ID)`；`GetByIDs(ctx, ids []ID) (map[ID]*T, error)`；bloom 门与
  事务失效清单全链路 ID 泛型
  - **新增 `WithIDCodec`**：缓存键 ID 段编解码逃生口。缺省编解码支持 string 直通与全部
    整型（十进制，**与 v0.13 及之前 int64 时代的键格式完全兼容**，存量缓存键零迁移）；
    其余 comparable 类型（复合键等）必须显式注入，键解码失败 fail-fast 报错（绝不猜测性回源）
  - 缺省 ID 探测收紧：`GetID()` 方法 / `ID` 字段的类型须与 `ID` **精确一致**
    （int64 实体 + `ID=int64` 行为不变）
  - `QueryCache[T]` 不涉及主键，签名不变
- gormx 地板 v0.5.5 → **v0.6.0**（门面跟版税）
- 迁移：存量 int64 调用点机械补实参——`cached.NewRepository[User]` → `[User, int64]`、
  `cached.WithID[User]` → `[User, int64]` 等；string 文本主键 / UUID 实体现已原生可用
- 新增文本主键端到端测试（string PK：Create/GetByID/UpdateFields 失效/GetByIDs/Delete，
  走真实 sqlite + SingleFlightCache，钉缺省键编解码往返）

## [v0.13.0] — 2026-10-18

### feat(distlock)：壳同步 redisx v0.9.0 分布式防爆破锁 `Lockout`（[#6](https://github.com/oekit/data/issues/6)）
- 新增 `Lockout`/`LockoutConfig`（type alias，与源包同一类型）与 `NewLockout`（#6）
  （转发）——redisx#6 落地的 Redis 侧 fail2ban 形态防爆破锁（滑窗失败计数 →
  锁定 Penalty → Reset），与 concurrency/ratelimit.Lockout 进程内孪生
- redisx 地板 v0.8.0 → **v0.9.0**（门面跟版税）。根因不是壳漏加而是地板没跟上：
  `Lockout` 是 v0.9.0 才有的符号，钉 v0.8.0 时直接补转发会 `undefined: src.Lockout`；
  本地 go.work 把这掩盖了（data 与 redisx 同在 workspace，`go build` 绿），只有
  `GOWORK=off` 或 CI 才会炸——壳同步改动的验证必须带 `GOWORK=off`
- matrix-tools shell_sync 门禁同步补「版本地板」前置校验：壳缺符号时先核对
  go.mod 钉住的源版本是否含该符号，不含则直接给出最早含该符号的 tag 与
  `go get` 命令，不再把「要先升地板」留给人猜

## [v0.12.0] — 2026-10-18

### feat(cache)：壳同步 pkg v0.14.0 动态回填 TTL
- 新增 `SourceFuncWithTTL`（type alias，与源包同一类型）——动态回填 TTL 与
  stale-if-error 语义随 pkg v0.14.0（pkg#11，data#4 的本账）在 pkg/cache 落地，
  LocalCache 经 `LocalConfig{SourceWithTTL, StaleIfError, OnStale}` 使用
- pkg 地板 v0.13.0 → v0.14.0（门面跟版税）

## [v0.11.0] — 2026-10-18

### feat(cachetest)：壳同步 pkg v0.13.0 假时钟 TTL 套件
- 新增 `FakeClock`（type alias）/`NewFakeClock`/`ClockFactory[T]`（alias）/
  `RunWithClock`（转发）——与源包**完全同一类型**，双向赋值互通
- 跟随 pkg 地板 v0.11.0 → v0.13.0（门面跟版税；shell_sync 门禁抓漏，pkg#9
  cachetest RunWithClock 落地后源仓新增符号未同步）

## [v0.10.0] — 2026-10-18

- feat(distlock)!: 门面壳同步 redisx v0.8.0 新符号——`Semaphore` 分布式信号量
  （ZSET 槽位 + slotTTL 过期自愈 + 持有者续期，多实例共享并发上限）与
  `NewSemaphore` 构造器 re-export（redisx #4）；redisx 地板 v0.7.6 → v0.8.0。
  RedisLocker 手动续期 `Renew` 经 alias 随源包自动可用（方法随类型，非独立符号）
- docs: 矩阵总览表重生成（matrix.py concurrency v0.12.0 口径波次遗留）

## [v0.9.8] — 2026-10-18

- fix(deps): gormx v0.5.5、redisx v0.7.6、timertask v0.1.9 地板对齐（零代码改动；v0.9.7 因代理抖动未带上，本版补齐）

## [v0.9.7] — 2026-10-18

- 空版：依赖地板对齐因发布抖动未落地（go.mod 相对 v0.9.6 无变更），gormx/redisx/timertask 地板改动由 v0.9.8 补齐

## [v0.9.6] — 2026-10-17

- fix(deps): logx 地板 v0.5.0 → v0.6.0（零代码改动）

## [v0.9.5] — 2026-10-17

- timertask 地板 v0.1.7 → v0.1.8

## [v0.9.4] — 2026-10-17

- pkg 地板 v0.11.0；gormx v0.5.4、redisx v0.7.5、concurrency v0.5.4 地板跟随

## [v0.9.3] — 2026-10-17

- fix(deps): pkg 地板 v0.9.3 → v0.10.0（拆分版，零代码改动）；gormx v0.5.3、redisx v0.7.3、concurrency v0.5.3 地板跟随

## [v0.9.2] — 2026-10-17

- fix(deps): timertask 地板 v0.1.6 → v0.1.7（reliable 租约回扫接入生命周期修复）

## [v0.9.0] — 2026-10-17

- **BREAKING** fix(cache/cachetest): 删除壳残留的原生 AsideCache 族——`cache`
  侧 `AsideCache`/`NewAsideCache`/`AsideOption`/`SourceFuncWithTTL`/`SourceFrom`/
  `TTLCacheAside`/`OnStaleFunc`/`WithStaleIfError`/`WithOnStale`/`WithAsideNullTTL`，
  `cachetest` 侧 `RunTTL`/`RunStaleIfError`。data/cache 回归纯 re-export 门面：
  缓存域已由 pkg/cache 收编（CacheAside 接口族），壳不得保留源侧不存在的符号
  （audit 门禁拦截；data#4 的动态 TTL / stale-if-error 语义归宿在 pkg 侧实现）。
  迁移：改用 `pkg/cache` 的 `CacheAside` 接口族（NewLocalCache/NewSingleFlightCache）
- feat(timertask): 壳同步 timertask v0.1.5——`DeliveryMode` 投递语义类型 +
  `WithAtLeastOnce`（租约 + Ack + 可见性超时）/`WithDeliveryMode`/
  `WithVisibilityTimeout` 可靠投递选项（oekit/timertask#2）
- docs: README 删除 AsideCache 章节，timertask 行补 at-least-once 口径

## [v0.8.2] — 2026-10-17

- fix(deps): 依赖地板 gormx v0.3.0 → v0.5.1（gormx 结构重置新基线，旧版本
  tag 已清空，原地板会导致 `go mod tidy` 与直连拉取失败）；cached 集成测试
  import 对齐 `gormx/gormrepo` 顶层路径（原 `crud/gormrepo`，重置时提升）

## [v0.8.1] — 2026-10-16

独立 code review（v0.7.0/v0.8.0 缓存族全量，探针实证）后的修复批——
一致性核心判定无缺陷，修复均为契约/文档/接线级：

- fix(twolevel): Bus「ctx 取消停止循环」契约兑现——go-redis `Subscribe(ctx)`
  只用 ctx 约束订阅命令，`Channel()` 不会随 ctx 停止；补 watcher goroutine
  （async.GoSafe + ctx.Done → stop）。测试以「第三方实例发布 → 本实例 L1
  是否被驱逐」观测循环死活（正/负控制），修复前该测试为真红
- fix(twolevel): 未知版本广播消息跳过（防未来 v2 语义被旧实例误读）；
  doc 补「TTL 必须有限」前提——LocalCache TTL=0 表示永不过期，多实例
  丢一条广播即该键无界陈旧，两级缓存场景禁止 TTL=0；Start「不报错、
  Redis 不可达时静默重连」行为如实文档化；Bus 单生命周期文档化
- fix(cached): bloom 前置门补齐降级路径——缓存后端故障降级直查同样过门
  （后端故障窗口正是 ID 扫描高发期，不得变成防穿透旁路）
- fix(cache): 门面壳同步 pkg v0.6.0 的 `BatchGetter` alias（壳同步规则
  曾被漏；`testsame` 补接口同一性断言）
- docs: README GetByIDs 段落对齐 v0.8.0 的 MGet 快路径（此前仍描述逐 ID
  行为，与发布主题矛盾）；getbyids 文档实现清单补 SingleFlightCache
- test: bloom 降级门（bloom 判不存在 → 降级路径仓储零调用）、L2 MGet
  错误整批透传

## [v0.8.0] — 2026-10-16

- feat(cached): `GetByIDs` 启用 MGet 快路径——后端具备 pkg/cache
  `BatchGetter[T]` 批量能力（LocalCache/RedisCache/SingleFlightCache 组合/
  TwoLevelCache 组合体均已实现）时一次批量往返拿真值，缺席键逐个回退
  GetOrLoad（真 miss 回源回填、null marker 在后端短路），N 次往返收敛为
  1 次批量 + 有限次回源；批量读失败自动降级逐 ID；输入去重保序
- feat(twolevel): `TwoLevelCache` 新增 `MGet` 跨层批量——L1 批量命中直达，
  L1 缺席交 L2 单次批量，L2 命中逐键回填 L1；任一层无批量能力时退化
  逐键读（装饰器透传规则：内层有批量不得在外层退化）
- docs: README cached 扩展件小节补 MGet 快路径说明；矩阵 DESC 同步
- deps: github.com/oekit/pkg v0.6.0（BatchGetter）、redisx v0.7.0
  （RedisCache.MGet 管道化）

## [v0.7.0] — 2026-10-16

- **feat(twolevel)**: 新增两级缓存子包 `twolevel`（恢复 v0.5.0 门面化时随
  all/ 一并删除的 TwoLevelCache，适配现矩阵后重新立项）：
  - `TwoLevelCache[T]`：L1 本地 + L2 任意 CacheAside（典型 RedisCache）
    读穿写透——L1 只缓存真值、null 防穿透委托 L2 marker、Del 先远端后
    本地（反序则本地旧值活过整个 L1 TTL）、SetWithTTL 双层传导；组合体
    跑过 cachetest 完整契约（int/string 双类型）+ miniredis 特性单测
  - `Bus`：跨实例 L1 失效广播（Redis pubsub）——Del/DelBatch 时发布失效
    消息，各实例订阅循环驱逐自己的 L1 副本（含发布者自身，幂等）；只
    广播失效不广播回填；发布 best-effort（失败 TTL 兜底）；坏消息容忍
    不炸订阅循环；Start/Close 生命周期合规（async.GoSafe，禁裸 go func）
- **feat(cached)**: `GetByIDs` 批量点读——逐 ID 走点读缓存路径（SingleFlight
  去重回源），未找到的 ID 不进 map 且不算错误（null marker 防穿透），
  单个 ID 硬错误 errors.Join 聚合返回不阻断其余
- **feat(cached)**: `WithBloomFilter` 布隆防穿透可选件——回源前先问布隆，
  判定"绝对不存在"直接 null marker、仓储零调用；bloom 读失败 fail-open
  放行仓储（绝不 fail-closed）；Create/事务提交后自动 Add 新 ID；文档
  明确启用前提（全量写入走装饰器 + 存量预热，否则误判造成数据不可见窗口）
- docs: README 新增 twolevel 节与 cached 扩展件小节；规划销账（两级缓存/
  失效广播已落地，仅留 etcd/consul 后端待真实基建）；AGENTS/doc.go 同步
  「唯二原生子包」口径；矩阵 DESC 更新（21 仓矩阵表 regen）
- deps: 测试依赖 + github.com/alicebob/miniredis/v2（twolevel/bus 测试）

## [v0.6.0] — 2026-10-16

- **feat(cached)**: 新增缓存读写编排子包 `cached`——`CachedRepository[T]` 装饰器
  （实现 `crud.Repository[T]` + `TxRepository[T]`，可直接作为
  `crud.NewBaseService` 仓储，事务路径经类型断言自动启用）：
  - 点读 GetByID：未命中经后端 `GetOrLoad` 回源回填（null marker 防穿透、
    singleflight 防击穿由后端承担）；ErrNotFound ↔ (nil, nil) 双向翻译；
    缓存读失败降级直查仓储
  - 写后失效：Create/BatchCreate/Update/UpdateFields/Delete/BatchDelete
    写库成功后删实体键 + bump 表级版本；失效失败**不回滚写操作**（返回错误
    会诱发重试双写），经 `WithOnError` 上报，TTL 兜底
  - 事务安全：`RunInTx` 事务内的写操作只收集失效清单，**提交成功后统一
    失效**（事务内删缓存会放跑「回源读到未提交旧值 → 回填旧值」竞态）；
    回滚不失效；事务内读直通仓储
  - 查询缓存 opt-in（`QueryCache`）：GetOne/List 走「表级版本号 +
    QuerySpec 指纹（JSON SHA-256，带算法版本号）」键，任意写整体失效；
    ForUpdate 永不缓存、负结果不缓存、指纹失败降级直通；**ttl 必须为正**
    （构造即拒绝——失效失败时 TTL 是唯一安全网）
  - 缺省 ID 探测：`GetID() int64` 接口（gormx.BaseModel 系天然满足）→
    名为 ID 的可导出 int64 字段；`WithID` 可覆盖；完全取不到 ID 时写路径
    退化为版本 bump / TTL 兜底
  - 键空间：`{prefix}:{type}:id:N` / `…:q:one|list:{ver}:{fp}` / `…:ver`，
    点读键与查询键不重叠（entity 缓存实例可复用）
  - 测试 30 例（点读/写路径/查询缓存/事务时序/嵌套事务 + sqlite×gormrepo×
    BaseService 集成），`-race` 全绿；提交后失效、版本 bump 两项关键行为
    经变异检查；独立 code review（探针实证）后修复以下问题：
  - **fix(cached)**: 嵌套 `RunInTx` 透传 fn 导致内层写绕过失效收集——
    提交后不失效、点读读到 TTL 窗口内旧值；改为重新包装收集器，
    内层写继续记账（探针复现 → 修复 → 嵌套事务测试固化）
  - **fix(cached)**: 缺省 ID 探测在结构体类型上查 `GetID`，而指针接收者
    方法（gormx.BaseModel 的 GetID 即是）只在指针方法集——纯 GetID
    实体（无可导出 ID 字段）失效静默失效；改在指针类型上探测
  - **fix(cached)**: 指纹防碰撞加固——`driver.Valuer` 风格非导出字段参数
    恒编 `{}`/`null`，不同取值同指纹会串数据（查到错误数据而非旧数据），
    此类参数 fail-closed 拒绝指纹降级直通（`DefaultFingerprint` 逐参数
    区分度校验）；chan/func 序列化失败维持原有直通
  - refactor(cached): `Option[T]` → `CachedOption[T]`（仓内硬规则禁裸
    Option；`data/cache` 壳已存在 `cache.Option` 会 co-import 冲突）
  - docs(cached): 包文档拆至 doc.go 并补「别名警示」（LocalCache 零拷贝
    返回共享引用，调用方一律只读）；QueryCache 构造期拒绝 nil 后端实例；
    提交后失效改用 `context.WithoutCancel`（调用方取消不吞失效）；
    版本读失败空版本兜底文档如实化（持续降级窗口可命中上轮空版本条目，
    仍受 TTL 约束）；`QueryPage` 文档签名笔误修正
- docs: README/doc.go/AGENTS 同步 cached 子包；矩阵 DESC 更新（21 仓矩阵表 regen）；
  补录 v0.5.0 节（此前漏记）

## [v0.5.0] — 2026-10-16

- **breaking** feat!: data 门面化——八子包 re-export 复刻 ekit data/ 能力面
  （cache/rediscache/crud/distlock/gormx/redisx/timertask/cachetest，类型为
  泛型 type alias 与源包同一类型；实现住 pkg 与各子仓）
- **breaking** feat(all)!: `all/` 聚合模块全部版本 retract——一键全家桶由本
  门面取代（期间短暂引入的 all/ 聚合嵌套模块一并废弃）
- fix(ci): all 模块测试放开 GOTOOLCHAIN=auto（共享 workflow 固定 local 的冲突）
- fix(cachetest): 修 golangci-lint v2.14 存量违规（2 处 govet shadow + 2 处 unparam）

## [v0.4.1] — 2026-10-17

- **docs**：边界段 Redis 后端指针跟随模块改名（oekit/redis → oekit/redisx，import
  `github.com/oekit/redisx/cache`）；新增「规划」节（etcd/consul 后端接入模板、两级缓存单独立项）

## [v0.4.0] — 2026-10-16

- **breaking** refactor(cache): 目录正名 `data/cache` → `cache`——import 路径
  `github.com/oekit/data/data/cache` → `github.com/oekit/data/cache`（包名保持
  `cache` 不变）；零已知消费方，redis 模块（github.com/oekit/redis）的 import
  更新由并行任务同步
- **breaking** feat(cache): `LocalCache.Close()` → `Close(ctx context.Context) error`
  对齐仓库生命周期硬规则——sync.Once 幂等保留，stop 后台 cleanup goroutine，
  ctx 预留（当前实现同步返回 nil，ctx 不阻塞）；零已知消费方
- feat(cache): 接口契约上收——把散在实现注释里的语义统一收进 interface.go 接口
  godoc：值语义（共享引用/序列化副本两种别名语义，调用方一律只读）、(nil, nil)
  双关（miss 非 error）、回填 best-effort、TTL 来源、接口不含 Close 的生命周期
  立场、null marker 契约（Source (nil,nil) → 缓存 null 标记，Exists=true）
- feat(cachetest): 新增公开契约测试套件 `github.com/oekit/data/cachetest`——8 场景
  固化 CacheAside 实现必须一致的语义（miss/往返/显式 TTL/Del 幂等/回填计数/
  null marker 防穿透/Refresh/并发混合）；**新后端（etcd/consul/...）必须跑过
  Run 方可接入**；本仓 cache 自身测试改造接入（LocalCache 直连 +
  SingleFlightCache×LocalCache 组合，经外部测试包避免 import cycle），
  删除与套件重复的用例，LocalCache 特有场景保留
- docs: Checker 幽灵修正收尾——README/AGENTS 的 Checker 提法改纯指引
  （真身在 github.com/oekit/pkg 的 cache 子包）；LRU 措辞正名（实际行为为
  写序淘汰 FIFO + 重写提升，读命中不提升，行为早已由测试固化）；边界段更新
  （Redis 后端在独立模块 github.com/oekit/redis，新后端接入须过 cachetest）

## [v0.3.4] — 2026-10-16

- docs: 修正幽灵宣称（#3）——README/AGENTS 中的 `cache.NewChecker`（Checker 刷新检查器）
  自拆分起从未在本仓存在（实现在 [pkg](https://github.com/oekit/pkg) 的 `cache` 子包，
  签名与原示例一致），删除失真宣称与编译必挂的示例，改为指向 pkg/cache；
  快速使用换为 LocalCache 真实示例

## [v0.3.3] — 2026-10-16

- build: 最低 Go 版本降至 1.24；docs: README 深化 + matrix-tools 自动化补齐（补录）

## [v0.1.0] — 2026-10-15

自 ekit v0.34.0（git.enjoye.top/enjoydream/ekit，冻结维护）拆分而来的初始公开版本，完成拆分稳定化：模块路径统一为 `github.com/oekit/data`，多轮拆分/合并收敛至当前模块边界，组织基建（共享 CI workflow、golangci v2、Dependabot）就位。
