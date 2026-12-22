# API 兼容口径

> 口径单源见 [oekit/matrix-tools/docs/api-lifecycle-guide.md](https://github.com/oekit/matrix-tools/blob/main/docs/api-lifecycle-guide.md)
> （三档分级、breaking 定义、since 复算公式、嵌套模块边界与 symbols remove 纪律）；
> 本页不再重述字段语义，与该页冲突时以口径书为准。

本仓按 oekit 的 api-lifecycle 治理清单管理导出面稳定性：`api-lifecycle.yaml`
是声明面，各包 package doc 的 `// 生命周期: <级别>` 标记是可执行面，
`matrix-tools/scripts/api_lifecycle_gate.py` 在 CI 双向核对「清单 ↔ 包注释
标记 ↔ 生产包集合」三处一致（新增包未登记 / level 与标记不一致 / 标记缺失或
重复 ⇒ 红）。

## 三档定义

- **Experimental**：可随时改、删、拆，不承诺任何兼容；升级风险自负。适用于
  `internal/` 内部件、契约测试套件，以及消费方为零或接口仍在演进的包。
- **Stable**：同一 minor 线内只允许 additive（新增导出符号、新增方法且给零值
  默认实现、新增错误值）；跨 minor 需要破坏性变更时，先走降级流程（降为
  Experimental + 公告）再改。breaking = 改已有导出符号的签名 / 改可观测语义 /
  改默认值 / 删导出符号。
- **Deprecated**：本身仍按 Stable 兼容，但必须给替代符号与迁移路径；删除只
  发生在 minor 版本边界，且 CHANGELOG 必须带 BREAKING 段。本波无 Deprecated。

## 本仓承诺

| 包 | 级别 | since | 说明 |
|---|---|---|---|
| `cache` | Stable | v0.22.0 | 门面壳，re-export 自 `github.com/oekit/pkg/cache`（承诺起点＝最后 breaking v0.21.0 的下一发布版） |
| `gormx` | Stable | v0.21.0 | 门面壳，re-export 自 `github.com/oekit/gormx`（承诺起点＝最后 breaking v0.20.0 的下一发布版） |
| `.`（根包） | Experimental | v0.5.0 | 仅 doc.go 门面叙事，无导出符号 |
| `cached` | Experimental | v0.30.0 | 本仓原生缓存读写编排（非壳）；v0.30.0 起构造期强制 ID 访问器（BREAKING） |
| `cachetest` | Experimental | v0.4.0 | 门面壳，re-export 自 `github.com/oekit/pkg/cache/cachetest` |
| `crud` | Experimental | v0.30.0 | 门面壳，re-export 自 `github.com/oekit/gormx/crud` |
| `datatypes` | Experimental | v0.24.0 | 门面壳，re-export 自 `github.com/oekit/gormx/datatypes` |
| `distlock` | Experimental | v0.5.0 | 门面壳，re-export 自 `github.com/oekit/redisx/distlock` |
| `gormrepo` | Experimental | v0.24.0 | 门面壳，re-export 自 `github.com/oekit/gormx/gormrepo` |
| `internal/testsame` | Experimental | v0.5.0 | internal 内部件（类型同一性编译期断言） |
| `rediscache` | Experimental | v0.5.0 | 门面壳，re-export 自 `github.com/oekit/redisx/cache` |
| `redisx` | Experimental | v0.5.0 | 门面壳，re-export 自 `github.com/oekit/redisx` |
| `twolevel` | Experimental | v0.30.0 | 本仓原生两级缓存组合件（非壳）；v0.30.0 起构造期强制 local 实现 InvalidationGuard（BREAKING） |

Stable 承诺覆盖：导出符号的存在性、签名、文档化的可观测语义。不覆盖：未导出
符号、内部实现、日志文案的逐字措辞。0.x 阶段仓级 SemVer 允许 minor 带
breaking；**Stable 包在生命周期清单下按更严的包级承诺执行**：同一 minor 内
additive，跨 minor breaking 先降级公告。机制落地（v0.27.0）之前的历史变更不
追溯判定。

`since` 的口径分两档（**两个概念不能混**）：

- **Stable ⇒ 承诺起点**＝该包当前级别承诺自哪一版起生效＝**最后一次 breaking
  的下一发布版**（**不是**首发布版本）。本仓 `cache` 的 since 是 **v0.22.0**
  （最后 breaking v0.21.0 的下一发布版），不是首现版 v0.4.0；`gormx` 是
  **v0.21.0**（最后 breaking v0.20.0 的下一发布版），不是首现版 v0.5.0。
- **Experimental ⇒ 首现 tag**＝包/壳首次出现的已发布顶层 tag。Experimental
  不作兼容承诺（随时可改可删可拆），`since` 记的只是「从哪一版起存在」，
  没有「承诺窗口」可谈；本仓 `cachetest` v0.4.0、`crud`/`distlock`/
  `rediscache`/`redisx`/`internal/testsame` v0.5.0、`gormrepo`/`datatypes`
  v0.24.0 等均属此档。本波 `cached`/`twolevel` 已公告 breaking（v0.30.0），
  `since` 按「最后一次 breaking 的下一发布版 / 本轮目标发布版」推进到
  **v0.30.0**。

为什么 Stable 必须用「承诺起点」：把「已被 breaking 打断过的版本」划进当前
级别的自宣承诺窗口，消费方据此以为 v0.21.0 那次壳改名仍受 Stable 承诺保护，
实际早已不保护——而 CHANGELOG 的 `## [v0.21.0]` 是实证。复算方法（找出该包
**最后一次 breaking** 的发布版，取其下一发布版）：

```sh
# 1) 该壳历史 breaking 的发布版（查 CHANGELOG 的 Breaking 段 / 版本节）
grep -n -i 'breaking' CHANGELOG.md
# 2) 取该 breaking 版本的下一发布版 —— 即承诺起点
git tag --sort=v:refname | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | tail -1
```

首现 tag（历史锚点，**不是**承诺起点）另算，供对照：

```sh
sha=$(git log --diff-filter=A --format='%H' -- cache/ | tail -1)
git tag --contains "$sha" | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | sort -V | head -1
```

**清单与本文档必须同 PR**：改 `api-lifecycle.yaml` 的任一 `since`/level ⇒
同一个 PR 里同步改本文档的表格（matrix-tools 的 api-lifecycle 门禁会校验两处
一致性，漂移即红）。

## 分级依据（可复算）

消费方口径两套，两个数都写进 `reason`：

1. **oekit 工作区口径**：除 `data` 自身与 `.git` 外逐仓扫 HEAD 源码里
   `"github.com/oekit/data/<pkg>"` 的 import（根包为
   `"github.com/oekit/data"`）；计数单位是「消费方仓数 + import 文件数」，
   测试文件单列。实测全部 13 包均为 0 个仓 / 0 处 import。注意：
   oekit BOM 的 `go.mod` 只 `require` 本模块，`matrix.go` 只登记版本表，
   两者都不是 import，不计入消费方。
2. **跨 org 实测口径**（matrix-tools 的 `cross_org_consumers.json`）：本地可见的
   `yi-nology/argus-service` 使用 `data/cache`（12 处 import、0 处测试）与
   `data/gormx`（2 处 import、0 处测试）；matrix-tools 的接入台账
   `data = 1 个跨 org 消费方` 与此一致。其余 11 包跨 org 实测均为 0 个仓。

结合历史 breaking（CHANGELOG 全史）：

- **cache**：v0.4.0（目录正名 + `LocalCache.Close` 签名）、v0.9.0（删原生
  AsideCache 族）、v0.21.0（`Option` → `CheckerOption`）；近三个 minor
  （v0.25–v0.27）零 breaking，v0.26.1 仅 additive。有真实下游且判据面已定型
  ⇒ Stable。
- **gormx**：v0.20.0（移除 `OpenPureGoSQLite`，已公告并给出
  `gormx/sqlitedrv` 迁移路径）；近三个 minor 零 breaking，v0.27.0 仅补
  `IntSoftDeleteAlive/Removed` 常量。有真实下游且判据面已定型 ⇒ Stable。
- **cached**：v0.14.0（主键泛型化）、v0.26.0（`BloomChecker.Add` 签名）、
  v0.30.0（构造期强制可解析实体 ID 访问器，解析不出 panic，删除写路径静默
  退化为仅版本 bump / TTL 兜底的路径）；零消费且仍在演进 ⇒ Experimental。
- **redisx**：v0.22.0（删 `Batch`，迁移 `Pipeline`）；零消费且随源仓演进
  ⇒ Experimental。
- **crud**：v0.14.0（别名参数化）；零消费 ⇒ Experimental。
- **cachetest**：v0.9.0（删残留原生 AsideCache 族）；契约套件场景持续增加
  （v0.26.2 从 10 到 11），按测试件口径固定 Experimental。
- **distlock / rediscache / datatypes / gormrepo / twolevel / internal/testsame**：
  零消费；`datatypes` / `gormrepo` 于 v0.24.0 才立壳，`twolevel` v0.30.0 起
  构造期强制 local 实现 `cache.InvalidationGuard`（缺失返回 error 拒绝，删除
  裸 Set 退化路径），`internal/testsame` 为 internal 件 ⇒ Experimental。
- **根包**：仅 doc.go，无导出符号；零 import 消费方 ⇒ Experimental。

## 门面壳口径

- **类型/函数同一**：门面壳的泛型类型用 `type X = src.X`（Go 1.25+ 泛型
  type alias），非泛型函数/变量用 `var F = src.F` 引用同一函数值，泛型函数用
  薄包装转发。因此门面类型与源包**完全同一类型**（双向赋值互通），门面函数
  与源包函数是同一函数值。
- **定级独立**：门面壳的级别按本仓实测消费方与自身壳的 breaking 历独立判定，
  不自动等于源仓级别。源仓的 breaking 会经 alias/转发透传，门面跟版时必须在
  本仓 CHANGELOG 记为 breaking 并同步清理别名。
- **跟版税**：源仓新增导出符号时，门面壳必须同步补 alias/转发；漏跟是门面
  壳的维护缺陷，不是消费方兼容性问题。
- **since**：按上面的两档口径取——**Stable 壳取承诺起点**（最后 breaking 的下一
  发布版）：`cache` **v0.22.0**、`gormx` **v0.21.0**；**Experimental 壳取首现
  tag**：`cachetest` v0.4.0；`crud` / `distlock` / `rediscache` / `redisx` /
  `internal/testsame` v0.5.0；`gormrepo` / `datatypes` v0.24.0。

## 维护纪律

- 新增生产包 ⇒ 同步登记 `api-lifecycle.yaml` + 在 package doc 加标记，否则
  CI 的 API Lifecycle job 判红；
- 包定级变更（升/降级）⇒ 同步改清单、包注释标记与本文档；
- 退役导出符号 ⇒ 源码标 `// Deprecated:` 并在清单 `symbols:` 段登记
  since/remove/reason/replacement，到期未删即门禁红。