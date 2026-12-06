# OPDS 与 OPDS-PSE

精确路径、查询参数、媒体类型和响应结构以 [`api/openapi.json`](../api/openapi.json) 为契约；本页说明客户端行为层面的组织方式。

## 目录族与首页

- OPDS 1.2 使用 Atom，入口为 `/opds/v1.2`，含图库采集、Toplist、归档 shelf、章节详情和 OpenSearch 描述文档。
- OPDS 2.0 使用 JSON，入口为 `/opds/v2.0`，含导航/采集文档、Toplist、归档 shelf、图库详情与 publication 文档。
- OPDS 2.0 作品条目通过 `self` 提供 Divina 清单（`application/divina+json`），客户端可按需读取完整元数据和 `readingOrder`。作品的其他两个链接是原图库 `alternate` 和阅读进度。客户端迁移见 [Breaking Changes](breaking-changes.md)。
- 作品条目和 publication 提供 OPDS Progression 1.0 链接（`rel=http://opds-spec.org/progression`，`application/opds-progression+json`），服务路径为 `/opds/progression/{gid}/{token}`。GET 返回当前进度或空响应；PUT 提交带 `modified`、`device`、`progression` 的 JSON，可选 `title` 和 URI `references`。新记录返回 201，更新或相同重试返回 200，过期或同时间冲突返回 409 Problem Details。进度保存在统一 SQLite 数据库中；旧 Bolt 文件仅在迁移时读取。可信旧归档/下载关联沿用 EH 进度身份，未证明身份的本地文件使用 document ID 进度路径。
- 已关联本地归档的画廊 manifest 仍以**上游元数据为主、本地 ZIP 页面为准**：评论、标签和收藏归属等详情字段照常输出，`readingOrder`/`numberOfPages` 取自归档文件；仅当上游不可用时 metadata 回退到本地快照，使归档仍可离线阅读。
- 本地退索引已知尺寸时，`readingOrder` 的每页项附带 `width`/`height`（原图像素），供客户端在加载前分配图像容器；未知时省略该字段。在线反代页与 OPDS 1.2（OPDS-PSE 无逐页尺寸字段）不提供尺寸。即使已归档页的图片响应也带 `X-Image-Width`/`X-Image-Height`，供读取当前页时即时使用。每页项还带 `properties.x:thumbnail`（`/image/{gid}/{token}/page/{n}/thumb`，由本地归档页渲染）；未关联画廊的本地文档无逐页缩略图路由，其 document manifest 省略该属性。
- `/stream/{gid}/{token}/page/{page}` 是两种目录共用的逐页图像代理。缩略图代理提供封面、内页预览及评论图片转发。
- WebUI 与管理 API 另属 `/` 和 `/api/*` 命名空间；完整接口列表见 OpenAPI。

## PSE 阅读

OPDS 1.2 的 OPDS-PSE 链接提供 PSE stream 关系、`image/jpeg` 类型、页数以及含 `{pageNumber}` 的模板地址。默认页码从 1 开始，`PSE_PAGE_BASE=0` 可切换为从 0 开始。OPDS 2.0 客户端直接读取清单中的逐页 URL。两版共用图片代理，服务端不进行双页拆分。

v1.2 根导航固定由服务端提供，不读取 `HOME_CONFIG`。v2.0 根目录与自定义页面由 `HOME_CONFIG` 指向的 TOML 编排布局（主页为 `/opds/v2.0`，自定义页面为 `/opds/v2.0/page/{id}`）。各页面均支持独立配置出版物流模式（publications）与分组栏目模式（sections/groups），并通过导航项（`type="page"`，目标指向页面 ID）相互跳转；出版物来源和导航目标也可设为 `type="subscription"`，`query` 填订阅 ID。订阅来源将「订阅」中定期抓取并缓存在 SQLite 的累计条目展示为分页 OPDS feed（`/opds/v2.0/subscription/{id}`）；读取首页预览或该 feed 只读本地缓存，不触发上游列表抓取。订阅条目按现有缓存保留规则累计展示，可能包含先前成功抓取的结果。文件缺失时用内置默认布局，配置解析失败时回退默认值。Watched/Favorites 入口依赖成对配置的登录 cookie。两版 Archives shelf 按页从本地 document 表生成，只列出实际可读的本地文件，可包含无法证明 EH 身份的本地文档；不请求上游。v2.0 条目携带 `subject`，v1.2 已关联画廊的 Atom entry 额外携带 `category`（`term` 为 EH 分类名，`label` 在启用翻译时使用译名），两者都与画廊 feed 使用同一翻译开关。

Favorites 列表在 OPDS 1.2 与 2.0 中提供 Favorite category facets：All 默认显示全部收藏，`favcat=0`–`9` 对应账户自定义收藏夹，显示名称取自上游收藏夹目录。范围搜索使用 `f_search`；全部收藏显式传 `favcat=all`，分类搜索保留对应数字 `favcat`。v2.0 也继续接受旧式 `query=favorites:N`，新 facet 链接使用 `query=favorites&favcat=N`。Watched 与 Favorites feed 均接受 OpenAPI 中列出的 EH 高级筛选参数（包括分类、评分和 `f_sh=on`），并在 `self`、分页链接及 Favorites 分类 facets 中保留这些条件。

## 搜索、分类与翻译

两版均提供搜索入口和分页；gallery 使用不透明的上游 `next` 游标，Toplist 使用 `page`。v2.0 的 category facets 由 `FACETS` 生成，搜索文本中的受支持分类表达式也会转换为分类过滤。高级搜索支持 `rating:1`–`rating:5`、`expunged`、`nohide:uploader|language|tags|all`，命中时自动开启 EH advanced search；双引号内的文本不解析为扩展词。非法扩展值静默移除，其他 EH 搜索语法照常透传。

v2.0 自定义搜索 facets 的每个链接代表一个完整筛选状态；切换选项会替换上一个 facet 条件并保留其余搜索词。当前选项使用 `rel="self"` 标记，WebUI 再次点击该选项会清除 facet 条件。

启用 `TAG_TRANSLATION_ENABLED` 后，v2.0 subject 可输出中文标签，搜索可将词典命中的中文标签还原为 EH 标签语法；关闭时保留原始行为。该开关对全部 subject 出口一致生效，包括归档书架、归档画廊 manifest 及其本地快照回退、本地文档 manifest；本地归档不会退化为原始 `ns:key`。`reclass:` 不作为分类别名。每个 subject 条目还带一个 `rel="search"` 链接，指向该主题的图库搜索：标签为 `/opds/v2.0/gallery?query=<原生 EH 语法>`（含空格的值加引号），分类为 `/opds/v2.0/gallery?category=<分类名>`，上传者为 `/opds/v2.0/gallery?query=uploader%3A<名字>`；查询词与翻译开关解耦，`上传者:` 前缀会被服务端归一化回 EH 原生的 `uploader:`。精确字段、链接结构、评论（`x:reviews`）和 Atom/JSON 示例见[客户端元数据格式](client-metadata.md)。

## 逆向兼容与实现依据

E-Hentai 页面结构没有稳定公开的机器接口契约；解析逻辑基于真实页面结构并由 fixture 测试保护。遇到上游变化时，以 Go 解析器、测试和 OpenAPI 当前契约为准；不要根据本概览推断未列出的 schema。
