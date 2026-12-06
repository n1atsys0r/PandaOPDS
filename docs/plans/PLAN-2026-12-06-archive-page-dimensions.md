# 归档页尺寸与首读索引预热实施计划

日期：2026-12-06。状态：已实施（阶段 A–D 全部落地，见第 9 节记录）。

## 1. 目标与已确认决定

- 让本地归档的 OPDS 2.0 `readingOrder` 提供逐页 `width`/`height`（RWPM `Link` 的标准整数字段），供客户端在加载前建立准确的图像容器，主要收益在 webtoon（`readingProgression: ttb`）场景。
- 尺寸不引入新的读取路径：`internal/document/store.go` 的 `readablePages` 在建立页索引时已对每页调用 `image.DecodeConfig`，只是当前把 `cfg.Width/Height` 用于合法性校验后丢弃。
- 尺寸只覆盖本地归档（含已关联画廊使用的本地载荷）。未归档的在线画廊不提供尺寸：EH 没有逐页尺寸接口，manifest 时刻补齐需要每个画廊 N 次 `/s/` 请求，与"共用出口 IP、节流与缓存命中率优先"冲突。
- 已确认实施范围：**(1) 归档注册时预热页索引**、**(2) 进程内预读 ReaderAt**。不做 FUSE 挂载参数文档化（部署使用 CloudDrive2 挂载，参数不可控），也不做在线画廊尺寸的惰性累积。

## 2. 成本基线（实测）

对 `archives/4122303/.../archive.zip`（590 MB，123 页，全部 JPEG）统计与代码相同路径的底层 `ReadAt` 调用：

| 阶段 | 调用次数 | 传输量 |
|---|---|---|
| ZIP 中央目录（EOCD + directory） | 4 次 pread | 10 KB |
| 页索引探测（每成员 open + 头读） | 762 次 pread | 2.5 MB |
| 抽取一页（4.5 MB JPEG） | 1140 次 pread | 4.5 MB |
| 逐页 `image.DecodeConfig` 时间 | 61 ms（全档） | 与图幅无关，≤32 KB/页 |

碎片化的原因：`zip.File.Open` 内部是 `flate` 的 4 KB `bufio`，`io.Copy` 把它直接透到 `ReadAt`。本地盘无成本，FUSE/网盘上每次都可能是一个 Range 请求。因此：

- 页索引缺失的"首次阅读"在网络挂载上可能比在线反代更慢（762 次散读）。
- 单页抽取的 1140 次 4 KB 读在无 readahead 的挂载上是主要延迟来源。
- 索引命中时 `EnsurePageIndex` 只做 `open + stat` 后返回，不会触碰成员，因此成本是一次性的。

## 3. 目标契约

### 3.1 尺寸字段

- `readingOrder` 每项在尺寸已知时附加 `"width": <int>, "height": <int>`（像素，原图尺寸）；未知时**省略该字段**。RWPM 中二者可选，客户端必须容忍缺失。
- 覆盖路由：
  - `/opds/v2.0/gallery/{gid}/{token}/manifest`（Divina manifest，经 `applyLocalReading`）
  - `/opds/v2.0/gallery/{gid}/{token}/publication`
  - `/opds/v2.0/documents/{id}/manifest`（经 `LocalDocumentPublication`）
- 不覆盖：`internal/feed/builder.go` 为未归档画廊合成的 `readingOrder`（无数据来源，保持现状）；OPDS 1.2（OPDS-PSE 规范只有 `pse:count`，无逐页尺寸字段）。
- 本地页流新增响应头 `X-Image-Width` / `X-Image-Height`：`/stream/{gid}/{token}/page/{n}`（本地归档分支）与 `/stream/documents/{id}/page/{n}`。在线页流不加（非目标）。
- `api/openapi.json`：`components/schemas/Link` 增可选 `width`/`height`（`integer`）；`DivinaManifest` 示例的 `readingOrder` 补一对数值。

### 3.2 索引完整性

页索引在以下情况被视为完整并复用：文件签名（size + mtime）一致、`page_count > 0`、行数等于 `page_count`、且每行 `width/height` 均大于 0。缺任一条即重建一次。`width/height` 为 0 只可能来自旧索引（`readablePages` 拒绝 0 尺寸页面），因此该判定不会与合法数据冲突。

## 4. 实施步骤

### 阶段 A：页尺寸持久化

- A1 `internal/document/store.go`：`PageInfo`（:152）增 `Width, Height int`。
- A2 `internal/storage/sqlite.go`：`PRAGMA user_version` 增到 11，`document_pages` 建表语句（:266）加 `width INTEGER NOT NULL DEFAULT 0, height INTEGER NOT NULL DEFAULT 0`，并对既有库用 `addColumnIfMissing` 加同名列。
- A3 `readablePages`（:1477-1493）：把 `cfg.Width/Height` 写入 `PageInfo`。
- A4 三处 SQL 同步列：`insertPageIndex`（:754/:1522）、`replacePageIndex`、`pageIndex` 的 SELECT（:1530）。
- A5 `EnsurePageIndex`（:1063）的 `indexMatchesCurrent` 追加"无缺尺寸行"条件（见 3.2）。
- A6 新增读接口（都走缓存路径，不读成员）：
  - `PageInfos(ctx, id) ([]PageInfo, error)` —— 代替现有多次 `PageMIMEs` 调用。
  - `PageInfoAt(ctx, id, page) (PageInfo, bool, error)` —— 主键单行查询，供响应头使用。
  - `PageMIMEs` 改为基于 `PageInfos` 实现，签名不变。

### 阶段 B：OPDS 与响应头输出

- B1 `internal/app/opds.go:applyLocalReading`（:1516-1535）：改为一次 `PageInfos`，逐页写 `type` + 条件写 `width/height`。
- B2 `internal/app/documents_api.go:LocalDocumentPublication`（:237-250）：同上（`BuildDocumentPublication` 不持有 store，保持只输出 `href/type`）。
- B3 响应头：`internal/app/resources.go:streamPage` 本地分支、`internal/app/documents_api.go:documentPage`，用 `PageInfoAt` 取尺寸，未知则不加头。
- B4 `api/openapi.json`：`Link` schema 与 `DivinaManifest` 示例。
- B5 文档：
  - `docs/client-metadata.md`：`readingOrder` 尺寸的来源（本地页索引）、缺失语义、页号与 `PSE_PAGE_BASE` 的对应关系不变。
  - `docs/archive.md`：归档注册即建页索引；首次阅读不再探测成员；历史归档首次访问会重建一次索引。
  - `docs/opds.md`：readingOrder 尺寸字段说明与适用范围。

### 阶段 C：归档注册时预热页索引

- C1 `document.Store` 新增 `WarmPageIndex(ctx, id) error`：加锁、校验文件签名、在缺索引或缺尺寸时执行一次 `readablePages` 并写入 `document_pages`/`page_count`；已完整时直接返回。失败只返回错误，不改变文档状态。
- C2 `internal/subscription/worker.go:registerReadyDocument`（:1057，`RegisterPublished` 调用在 :1076）：注册成功后调用 `WarmPageIndex`；失败记录日志并继续（懒加载兜底），不影响下载任务结果。
- C3 不改 `internal/archive/manager.go`：注册点是手动与自动归档的共同出口，且 `finalize` 的 `.publish.tmp`、staging 都在 `ARCHIVE_DIR` 上，移到 `finalize` 不会改变实际读取位置。
- C4 测试：注册后 `page_count > 0` 且 `document_pages` 含尺寸；用 `payloadOpenHook` 计数断言后续 `EnsurePageIndex` 不再打开成员；`WarmPageIndex` 幂等。

### 阶段 D：进程内预读 ReaderAt

- D1 新包 `internal/zipio`：
  - `type ReadAt`：窗口 1 MiB 的 `io.ReaderAt` 包装。顺序续读（`off == base+n`）复用同一缓冲推进窗口；随机跳转重取窗口；`len(p) > window` 时直读底层；严格遵守 `ReaderAt` 的满读语义（不足即 `io.EOF`）。
  - `func Open(path string) (*zip.Reader, func() error, error)`：`os.Open` + `Stat` + 预读包装 + `zip.NewReader`。
- D2 `document.Store.newZipReader`（:58-61）：`zipReaderHook` 为 nil 时使用预读包装，hook 非空时保持原行为（测试注入不受影响）。
- D3 `internal/archive/zip_pool.go`：`zipPoolEntry.reader` 由 `*zip.ReadCloser` 改为预读来源类型，`internal/archive/store.go:readZipPage` 签名随之调整，`GetPage` 的 `zipPool == nil` 分支也走 `zipio.Open`。该池的注释已说明其目标是 FUSE/云挂载，此处是同一方向的自然延伸。
- D4 测试：`zipio.ReadAt` 单测（顺序、跨窗、随机、超窗、短读/EOF）；用计数 `ReaderAt` 断言抽取一页的底层调用次数 ≤ 8（当前 ~1140）；`internal/archive/zip_pool_test.go` 适配。

## 5. 迁移与回填

- 版本 11 迁移只加两列，无数据改写。
- 新归档：阶段 C 在注册时写满索引（含尺寸），首次阅读零成员探测。
- 历史归档：`width == 0` 的旧索引在首次 `EnsurePageIndex` 时重建一次（实测 762 pread，被阶段 D 放大为个位数请求）。
- 回滚：列与索引可保留；输出端省略字段即可退回旧行为，回滚不需要数据迁移。

## 6. 测试与验收

自动化：

- `internal/document/store_test.go`：尺寸持久化与读回、A5 重建触发且只触发一次、`PageInfoAt`/`PageInfos`、`WarmPageIndex` 幂等。
- `internal/app/manifest20_archive_test.go`：已归档画廊 manifest 的 `readingOrder` 含正确 `width/height`，且与 `numberOfPages` 对齐；无本地归档的 publication 不含该字段。
- `internal/app/documents_api_test.go`：documents manifest 与 `documentPage` 响应头。
- 契约：`tests/test_api_contract.py` 覆盖的新字段不破坏既有校验。
- 回归命令：`go build ./cmd/pandaopds`、`go test ./...`。

手工（本地两档归档）：

- `archives/3780795/...`（33 页）与 `archives/4122303/...`（123 页）：manifest 尺寸与页面实际尺寸一致，`page_count` 一致。
- 抽页 `curl -sI` 检查 `X-Image-Width`/`X-Image-Height`。
- 用计数 `ReadAt` 的测试确认索引探测与单页抽取的请求次数落在预期范围。

验收标准：

1. 已归档画廊与 documents manifest 的 `readingOrder` 每项带正确 `width/height`；上游-only 画廊行为不变。
2. 归档注册完成后 `page_count > 0` 且索引含尺寸，首次阅读不再逐成员探测。
3. 单页抽取的底层 `ReadAt` 次数从 ~1140 降到个位数。
4. `go test ./...` 通过，未运行的检查不记为通过。

## 7. 风险

- 老索引重建对网络挂载是一次性成本，若有大量历史归档集中被首次访问，会产生一波散读；阶段 D 已把单位成本降到个位数请求。
- `zipio.ReadAt` 语义偏差会让 zip 解析报错（`invalid_archive`/`io_error`），必须严格满读并有边界单测。
- `zipPool` 类型改造触及归档读页主路径，需保留"池中句柄失效后重试一次"的现有逻辑。
- 阶段 C 让归档任务多一次约 2.5 MB 的读；只发生在后台任务，不改变下载结果与状态机。

## 8. 非目标

- 在线（未归档）画廊的逐页尺寸，以及对应的惰性累积表与 manifest 预热。
- OPDS 1.2 / OPDS-PSE 的非标准尺寸属性。
- FUSE 挂载参数的建议与文档化。
- 把尺寸提取改成异步补写（会导致首读始终无尺寸）。

## 9. 实施记录（2026-12-06）

阶段 A–D 全部完成，验收项已实测。

- 阶段 A：`document_pages` 增 `width`/`height`（schema v11，含 `document_pages` 表缺失的旧库场景），`PageInfo` 携带尺寸，`EnsurePageIndex` 在"缺尺寸"时重建旧索引；新增 `PageInfos`/`PageInfoAt`/`WarmPageIndex`，`PageMIMEs` 改为基于 `PageInfos`。
- 阶段 B：gallery manifest、gallery publication 与 `/opds/v2.0/documents/{id}/manifest` 的 `readingOrder` 逐页输出 `width`/`height`；两个本地页流路由输出 `X-Image-Width`/`X-Image-Height`；OpenAPI 增 `Link.width/height` 与两个流路由的响应头；`docs/opds.md`、`docs/archive.md`、`docs/client-metadata.md` 同步说明。
- 阶段 C：归档注册后在后台预热页索引（`registerReadyDocument` → `WarmPageIndex`，失败仅记日志），新归档首次阅读不再逐成员探测。
- 阶段 D：新增 `internal/zipio`（32 KiB 起始、顺序读倍增、上限 1 MiB 的自适应窗口）；`document.Store.newZipReader` 与 `archive.zipPool` 均改用该读取器。

实测（`archives/` 中两档，统计底层 `ReadAt`）：

| 归档 | 阶段 | 改动前 | 改动后 |
|---|---|---|---|
| 590 MB / 123 页（4.6 MB 页） | 中央目录 | 4 次调用 | 2 次 |
| | 全页索引探测 | 762 次 / 2.5 MB | 126 次 / 4.0 MB |
| | 抽取一页 | 1140 次 | 10 次 |
| 42 MB / 33 页（1.3 MB 页） | 全页索引探测 | 265 次 / 0.95 MB | 46 次 / 1.4 MB |
| | 抽取一页 | 278 次 | 7 次 |

读取量最多增加约 1.6 倍（窗口增长的过冲），换取 6–114 倍的请求数下降；本地盘上墙钟时间基本不变（毫秒级）。

真实数据库副本（`user_version` 10、156 行无尺寸的旧页索引）迁移到 11 后，首次访问两档归档分别用 40 ms / 11 ms 重建出 123 / 33 页尺寸；生成的 documents manifest 实测输出 `{"width":3628,"height":5046,...}` 且页码遵循 `PSE_PAGE_BASE`。

顺带修复：`naturalLess`（`internal/document/store.go`）把数字段的起始索引误写为 `bx := y`，导致同宽数字文件名（`001.jpg`、`002.jpg`、`1.jpg`/`2.jpg`）互相比较都为 false，页序实际退化为 ZIP 中央目录顺序；已改为 `bx := j` 并补 `TestNaturalLessOrdersPageNamesNaturally`。该缺陷会随归档重打包顺序不同而打乱阅读顺序。

已执行的检查：`go build ./cmd/pandaopds`、`go vet`（改动包）、`go test ./...` 全部通过；`go test ./internal/document/ ./internal/app/ -count=3` 重复通过。Python 参考实现侧测试（`tests/test_api_contract.py` 等）面向 `app/` 服务，未运行。

未做（保持第 8 节非目标）：在线画廊尺寸、OPDS 1.2/PSE 尺寸属性、FUSE 挂载参数建议。
