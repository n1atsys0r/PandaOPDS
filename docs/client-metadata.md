# PandaOPDS 客户端元数据手册

面向阅读器开发者，说明 PandaOPDS 输出的 OPDS 1.2（Atom）与 OPDS 2.0（JSON）文档结构、字段、取值与渲染规则。通用客户端消费 RWPM 标准层即可；RWPM `metadata` schema 没有正式字段的 EH 专属值统一用 `x:*` 前缀（评分、日文标题、字节大小、版本提示、评论，以及高亮标签样式与逐页缩略图），不伪装成 schema.org 术语。示例和客户端消费建议不替代运行时契约；HTTP 路径及 OpenAPI schema 请以 [`api/openapi.json`](../api/openapi.json) 为准。

---

## 1. 概览

| 项 | 值 |
|---|---|
| 版本路径 | `/opds/v1.2`（Atom）、`/opds/v2.0`（JSON） |
| 媒体类型 | v1.2 导航 `application/atom+xml;profile=opds-catalog;kind=navigation`；采集 `…;kind=acquisition` |
| | v2.0 导航 `application/opds+json;profile=navigation`；采集 `application/opds+json;profile=acquisition` |
| href | 默认**相对路径**；设置 `PUBLIC_BASE_URL` 时输出绝对 URL。**Stump 必须设置**（它用自身服务器地址解析相对链接，相对路径会 404）；其他客户端不受影响 |
| 页码 | PSE stream 默认 **1-based**（第 1 页 = `page/1`）；`PSE_PAGE_BASE=0` 可切 0-based（带外约定，不在链路中传输） |
| v2.0 作品详情 | 列表中的 `self` 指向 `/opds/v2.0/gallery/{gid}/{token}/manifest`（Divina）；作品链接不暴露图片流模板或归档下载。 |
| 缓存 | 目录文档通常使用短期 HTTP 缓存；缓存头按文档类型与运行状态可能不同 |

**登录态**：`IPB_MEMBER_ID`/`IPB_PASS_HASH` 可选。未提供时 Watched/Favorites 导航项**不输出**；提供时输出（不做探测验证，cookie 失效时对应 feed 返回 503）。

---

## 2. 主页文档（`GET /opds/v2.0`）

`HOME_CONFIG` 指向首页布局文件，默认使用 `config/home.toml`。每个 `[[section]]` 通过 `kind` 和布尔值 `group` 决定输出位置。配置示例见 [home.toml.example](../config/home.toml.example)。

| `kind` | `group = false`（默认） | `group = true` |
|---|---|---|
| `publication` | 顶层 `publications[]`，最多一个来源 | 独立的 `groups[]` 项，内含一个 `publications[]` 集合 |
| `navigation` | 顶层 `navigation[]` 中的一个链接 | 独立的 `groups[]` 项，内含一个 `navigation[]` 集合（可在 items 中配置多个共享组标题的子导航） |
| `facets` | 顶层 `facets[]` 中的一套筛选 | 无效配置 |

### 2.1 栏目与分组

`type = "preset"` 使用内置来源，`type = "search"` 使用 `query` 指定的搜索表达式。顶层 `publications[]` 与 `groups[]` 互斥：配置任一 `group = false` 的 publication 后，不得再有任何 `group = true` 栏目；反之亦然。顶层 navigation 可与两者任一并存。相同输出集合内按配置顺序排列。旧配置中的命名分组在读取时拆成独立栏目，通过管理页保存时写成布尔格式并备份原文件。若旧文件完全没有分组字段，请为希望保留独立预览分组的出版物栏目显式设置 `group = true`。

分组的 `metadata.title` 来自栏目标题。出版物分组可通过 `links[]` 中的 `rel="self"` 打开完整列表。导航集合由带 `title` 和 `href` 的链接对象组成。出版物的 `count` 默认是 10，填 0 关闭预览。空预览和失败的预览会省略，首页没有可用内容集合时提供 Latest 导航入口。 [OPDS 2.0 §2.1、§2.5](https://specs.opds.io/opds-2.0.html#25-groups)

### 2.2 Facets

Facet 栏目的 `type` 和 `query` 必须与顶层出版物栏目一致。每个 facet 包含 `metadata.title` 和指向筛选或排序结果的 `links[]`，出版物预览可用时才输出。搜索与 `latest` 支持类别筛选，`toplist:*` 支持切换周期，`favorites` 和 `favorites:N` 支持切换收藏目录。分组中的出版物可在其完整列表页提供自己的顶层 facets。 [OPDS 2.0 §2.4](https://specs.opds.io/opds-2.0.html#24-facets)

### 2.3 内置来源

| title | type / query | href | 出现条件 |
|---|---|---|---|
| Latest | `preset` / `latest` | `/opds/v2.0/gallery` | 恒有 |
| Watched | `preset` / `watched` | `/opds/v2.0/gallery?query=watched` | 有 IPB cookie |
| Favorites | `preset` / `favorites` | `/opds/v2.0/gallery?query=favorites` | 有 IPB cookie |
| Popular | `preset` / `popular` | `/opds/v2.0/gallery?query=popular` | 恒有 |
| Toplist: Yesterday | `preset` / `toplist:yesterday` | `/opds/v2.0/toplist?period=yesterday` | 恒有 |
| Toplist: Past Month | `preset` / `toplist:month` | `/opds/v2.0/toplist?period=month` | 恒有 |
| Toplist: Past Year | `preset` / `toplist:year` | `/opds/v2.0/toplist?period=year` | 恒有 |
| Toplist: All Time | `preset` / `toplist:alltime` | `/opds/v2.0/toplist?period=alltime` | 恒有 |
| 自定义搜索 | `search` / 任意表达式 | `/opds/v2.0/gallery?query=…` | 恒有 |

---

## 3. publication（条目/Item）元数据

任意采集文档（首页 Latest、gallery feed、toplist feed、详情文档）中的单个条目。字段分两层：**RWPM 标准层**与**EH 扩展层**（`x:*` 成员）。规则只有一条：RWPM `metadata` schema 有正式字段就用标准名；schema 里没有的一律用 `x:` 前缀，不伪装成 schema.org 术语。文档顶层只声明标准 JSON-LD context：`"@context": "https://readium.org/webpub-manifest/context.jsonld"`；`x:*` 是不额外声明词汇表的普通成员名，通用客户端忽略未知成员，无需感知。**publication 自身不带 `context` 成员**——它不属于 OPDS 2.0 的 Publication 模型，严格校验的客户端（如 Stump）会因此拒绝整个 feed。

### 3.1 标准层

| 字段 | 类型 | 说明 | 条件 |
|---|---|---|---|
| `title` | string | 干净标题（已剥离 `[...]`/`(...)` 标记；作者见 `authors` 字段） | 恒有 |
| `identifier` | string | `urn:ehentai:gallery:{gid}:{token}`，归档条目沿用首次归档的 gid/token | 恒有 |
| `modified` | string | 上传时间 ISO8601（UTC） | 恒有 |
| `authors` | [ {`name`} ] | 作者（从标题 `[Author]` 括号解析，见 §3.6）；上传者本人见 §3.3 的 `uploader:` subject 条目 | 非空时 |
| `author` | [ {`name`} ] | RWPM 单数形式，与 `authors` 并存（Stump/Readium 解析器只认 `author`） | 非空时 |
| `language` | [string] | 语言（**BCP 47 / RFC 5646 码**，如 `zh`/`ja`/`zh-Hans`；由 EH `language:` 标签映射，未知与标记伪标签不输出） | 非空时 |
| `published` | string | = `modified`（上传时间） | 恒有 |
| `subject` | [ {`name`, `links[]`, `x:style`?} ] | RWPM collection：标签为 `ns:key`；分类是普通条目，`name` 为 `category:<分类名>`（翻译开启时 `分类:<译名>`，译名查 `reclass`）；上传者同为普通条目，`name` 为 `uploader:<name>` 或 `上传者:<name>`。分类**不带** `scheme`/`code`，需要原生分类名时读条目的搜索链接（§3.3）。详情文档分类排第一；列表文档分类位于所有带 `x:style` 的条目之后、未着色标签之前；标签原有顺序不变，上传者条目追加在标签之后。每个条目带一个 `rel="search"` 链接（§3.3）。归档书架、归档画廊 manifest（含本地快照回退）和本地文档 manifest 与上游 feed 使用同一翻译开关 | 有标签、分类或上传者时 |
| `belongsTo.collection` | {`name`, `links`} | Divina manifest 中已确认收藏时指向其 E-Hentai 收藏夹分区；`name` 为详情页分区名（缺失时为 `Favorites N`），`links[]` 指向 `/opds/v2.0/gallery?favcat=N&query=favorites`，类型为 `application/opds+json`。链接遵循 `PUBLIC_BASE_URL` 的相对/绝对 URL 规则 | 仅 Divina manifest；详情页能确认分区时 |
| `numberOfPages` | int | 页数（= `filecount`） | >0 时 |
| `readingProgression` | string | RWPM 阅读方向；检测到条漫标签（`other:webtoon` / `o:webtoon` / `其他:条漫`）时输出 `"ttb"` | 检测到条漫标签时 |

收藏归属只输出在 Divina manifest，不输出在 OPDS 目录、详情 acquisition 或独立 OPDS publication 文档中；这些文档改用 §3.2 的 `x:favorite`/`x:favcat` 回答收藏状态。状态来自当前详情 HTML 的 `#gdf`：`Add to Favorites` 表示未收藏（`x:favorite=false`）；其他文本作为分区名称，并须能从 `fav.png` sprite 位置解析出有效分区（0–9）才会输出 `belongsTo`/`x:favcat`。无法确认分区时省略 `belongsTo`；无法确认状态时（本地归档快照回退或纯本地文档）省略 `x:favorite`。读取详情页走 `PAGE_URL_TTL_SECONDS`（默认 1 小时）缓存，但本服务的收藏添加、移动、移除会立即失效对应作品的详情缓存；在上游网站改动收藏仍需等缓存过期或手动清空缓存。`collection` 使用 Readium collection 对象；其 `links` 是 OPDS 2.0 为 collection 元数据允许的链接扩展，指向 PandaOPDS 对应 favcat feed，不附加合成 identifier。

### 3.2 EH 扩展层（`x:*`）

判定规则：RWPM `metadata` schema（`metadata.schema.json`）有正式字段就用标准名；schema 里没有的一律用 `x:` 前缀，**不借用语义相近的 schema.org 术语**——近似术语会让严格客户端按错误语义渲染（例如把含 `<br>`/`<a>` 的提示当纯文本简介、把无投票数的评分当 `aggregateRating`、把已格式化的大小字符串当机器可读字节数）。通用客户端忽略未知成员；需要这些值的客户端按 `x:` 名读取。

| 字段 | 类型 | 说明 | 条件 |
|---|---|---|---|
| `x:rating` | number | 0–5 原精度评分 | >0 时 |
| `x:titleJpn` | string | 日文标题（详情页 `#gj`） | 仅详情文档，非空时 |
| `x:sizeBytes` | int | 文件大小，**字节整数**（详情页 `#filesize`，1024 进制解析）；客户端自行格式化显示 | ≠0 时 |
| `x:note` | string（HTML） | 提示存在较新版本，并附指向最新版本图库详情的链接；作品简介暂不输出 | 仅详情文档；解析到较新版本信息时 |
| `x:reviews` | array | 评论区（仅详情文档）：`id`（评论 ID）/`username`/`userId`（可选）/`time`（上游原始显示文本，如 `2026-08-12 13:11`）/`lastEditTime`（可选，同格式）/`content`（**原始 HTML**）；`COMMENTS_ENABLED=0` 关闭 | 有评论时 |
| `x:favorite` | bool | 收藏状态。`true` 表示上游详情页确认已收藏，`false` 表示详情页明确显示 `Add to Favorites`。**字段缺失表示未知**（详情来自本地归档快照、纯本地文档，或上游不可用时的回退），不要读成 `false` | 详情文档、Divina manifest、OPDS publication 文档；列表项仅在收藏页能证明收藏夹时输出 |
| `x:favcat` | int | 已收藏时的收藏夹编号 0–9（详情页 `#gdf` 分区名与 `fav.png` sprite 位置共同确认） | 仅当 `x:favorite` 为 `true` 且分区可证时 |

> **`x:note` 与 `x:reviews[].content` 的重写**（客户端无需感知，直接渲染即可）：① 图库链接 `(e-hentai|exhentai).org/(g|mpv)/{gid}/{token}/` → `/opds/v2.0/gallery/{gid}/{token}`（app 内跳转）；② eh/ex 封面/预览图（host ∈ `IMAGE_PROXY_HOSTS`，默认 `ehgt.org,s.exhentai.org`）在 `src`/`url()` 内 → 同源代理 `/image/fetch?url=<编码>`，**规避 WebView 跨域 CORS**（否则 `<img>` 原生跨域拉图被拦）。URL 不透明、不解析 gid/token。

> `x:gid`/`x:token`/`x:category`/`x:uploader`/`x:expunged` 不再输出：身份读 `identifier`；分类与上传者是 §3.3 的普通 `subject` 条目；`x:expunged` 无消费方。迁移映射见 [Breaking Changes](breaking-changes.md)。原 `metadata.extensions` 嵌套桶仍不存在。

### 3.3 subject 条目：搜索链接 `links`、分类/上传者与高亮样式（`x:style`）

```json
{ "name": "female:netorare",
  "links": [ { "rel": "search", "href": "/opds/v2.0/gallery?query=female%3Anetorare", "type": "application/opds+json;profile=acquisition" } ],
  "x:style": {
    "color": "#f1f1f1",
    "borderColor": "#048751",
    "background": "radial-gradient(#048751,#24A771)"
} }
```

| 成员 | 说明 | 条件 |
|---|---|---|
| `name` | 标签全名 `命名空间:标签`（下划线已还原为空格）；分类条目为 `category:<分类名>` 或 `分类:<译名>`；上传者为 `uploader:<name>` 或 `上传者:<name>` | 恒有 |
| `links` | 单元素数组：`rel="search"`，`href` 为目录级 OpenSearch 模板（`/opds/v2.0/gallery?query={searchTerms}`）按该主题实例化的搜索 feed，`type` 为 OPDS acquisition | 恒有 |
| `x:style` | 高亮标签样式（投票高的 featured 标签）：`color`/`borderColor`/`background`，取自上游 inline style，`!important` 已剥离 | 仅高亮标签 |

- **`links` 的查询词恒为原生 EH 搜索语法**：标签走 `query=namespace:key`，含空格的值按服务端搜索格式加引号（如 `query=female%3A%22big+breasts%24%22`，即 `female:"big breasts$"`）；分类走 `category=<分类名>`（空格编码为 `+`），与服务端 facet 链接同一形式；上传者走 `query=uploader:<name>`。`TAG_TRANSLATION_ENABLED` 只改 `name`（`category:`→`分类:`、`uploader:`→`上传者:`），不会把译名写进链接，因此链接在开启翻译后仍可解析；服务端也把 `上传者:<name>` 归一化回 `uploader:<name>`，手改或重放链接同样有效。
- **`uploader:` 不是标签命名空间**：EH 标签词典没有 uploader 这一 namespace，但 EH 原生支持 `uploader:<name>` 搜索词（`?f_search=uploader:<name>`），所以上传者作为普通 subject 输出，同时能获得链接跳转收益。
- **`links` 是标准字段**：Readium WebPub Manifest 的 subject schema 长期允许 `links`（Link Object 数组），Readium Swift/Kotlin 均解析它，语义为「检索与该主题相关的作品」；正文 Default Context 文档未描述该成员，但校验 schema 与参考实现支持。
- **WebUI 行为**：详情弹窗的标签点击直接跟随该 `links[].href`，不再本地拼接搜索词；只有不带链接的历史数据才回退到本地搜索。
- **分类识别**：分类条目是 `name` 以 `category:`/`分类:` 开头的普通 subject；原生分类名读其 `links[].href` 中的 `category=` 参数，`name` 仅用于显示。不要依赖已不存在的 `scheme`/`code`。
- **上传者识别**：`name` 以 `uploader:`/`上传者:` 开头的普通 subject，取前缀之后的部分。

- **无 `status` 字段**：标签可信度（`gt`/`gtl`/`gtw`）由服务端 `TAG_STATUS_FILTER` 全局消费后即丢弃，不传输给客户端；客户端无法感知被过滤标签的存在。
- **样式来源**：列表 feed 的 `x:style` 来自列表页解析的高亮标签（仅含带 inline style 的 featured 标签，经 status 过滤）；**详情文档的 subject 来自 My Tags 静态映射表回填**（详情页 `#taglist` 本无 inline style）——键按 name 匹配，已有内联 style 的条目不被覆盖。
- **合并规则**：客户端展开详情时**按 name 合并**——以详情 subject 为全集替换，回填列表条目带来的 `x:style`，勿整体丢弃样式。
- **全量标签**：进 `subject`（列表精简 / 详情完整，二者同经 `TAG_STATUS_FILTER`，保持子集关系）；详情文档的完整 `subject` 即为全量标签。

### 3.4 链接（`links[]`）

OPDS 2.0 每个作品 publication 恒有且仅有三个链接：

| rel | href | type | 说明 |
|---|---|---|---|
| `self` | `/opds/v2.0/gallery/{gid}/{token}/manifest` | `application/divina+json` | Divina 图片阅读清单；客户端进入详情或阅读时跟随此链接。 |
| `alternate` | 上游 E-Hentai 图库页 | `text/html` | 可分享的上游页面。 |
| `http://opds-spec.org/progression` | `/opds/progression/{activeGid}/{activeToken}` | `application/opds-progression+json` | 保留 OPDS progression 同步，包含归档版本映射后的 active identity。 |

作品 publication 不再提供 OPDS acquisition、OPDS-PSE stream 模板或 CBZ/归档下载链接。OPDS 1.2 的 Atom/PSE 行为不变。旧 `OPDS_ACQ_DETAIL` 与 `OPDS_ACQ_MODE` 配置不再控制 v2.0 行为；旧 TOML 中的 `OPDS_ACQ_DETAIL` 会被忽略，以便其余设置继续加载。

### 3.5 封面（`images[]`）

publication 保留 `/image/{activeGid}/{activeToken}/thumb` 的 `images[]` 封面。Divina manifest 也包含该封面和按页排列的 `readingOrder`。`readingOrder` 的页面项在本地页索引已知尺寸时包含 `width` / `height`（原图像素），否则省略。每页还带 `properties.x:thumbnail`（`{href, type}`，指向 `/image/{gid}/{token}/page/{n}/thumb`），这是保留的唯一逐页自定义属性，客户端可选用。该链接由本地归档页渲染（上游不可用时仍可用）；未关联画廊的纯本地文档只有封面路由，没有逐页缩略图路由，因此其 `/opds/v2.0/documents/{id}/manifest` 省略 `x:thumbnail`。

### 3.6 列表 publication 示例

```json
{
  "metadata": {
    "title": "Nejire",
    "identifier": "urn:ehentai:gallery:4113236:73634e0e9a",
    "numberOfPages": 42
  },
  "links": [
    { "rel": "self", "href": "/opds/v2.0/gallery/4113236/73634e0e9a/manifest", "type": "application/divina+json" },
    { "rel": "alternate", "href": "https://e-hentai.org/g/4113236/73634e0e9a/", "type": "text/html" },
    { "rel": "http://opds-spec.org/progression", "href": "/opds/progression/4113236/73634e0e9a", "type": "application/opds-progression+json" }
  ],
  "images": [{ "href": "/image/4113236/73634e0e9a/thumb", "type": "image/jpeg" }]
}
```

---

## 4. 各文档形态

### 4.1 采集文档（gallery feed / toplist feed）

| 端点 | `metadata.identifier` | 分页 |
|---|---|---|
| `/opds/v2.0/gallery?query=watched` | `urn:ehentai:gallery-list:watched` | `rel="next"` → `?next={lastGid}&query=…` |
| `/opds/v2.0/gallery`（Latest） | `urn:ehentai:gallery-list:latest` | `rel="next"` → `?next={lastGid}` |
| `/opds/v2.0/toplist?period=month` | `urn:ehentai:toplist:month` | `rel="next"` → `?period=month&page={n}`（**`page` 分页**，与 lastGid 不同轨） |

- 采集文档恒带 `self` / `start` / `search` 链接；`search` 为 JSON 模板（§5）。
- `query` 取值：空=Latest、`watched`、`favorites`、`popular`；其他任意值 = 全站搜索词。Watched 范围搜索使用 `query=watched&f_search={terms}`；Favorites 使用 `query=favorites&f_search={terms}`，并以 `favcat=all|N` 保留全部收藏或当前分类。v2.0 仍接受旧式 `query=watched {terms}`。

### 4.2 详情文档（`/opds/v2.0/gallery/{gid}/{token}`）

此历史 endpoint 仍返回 OPDS 采集文档，供已保存旧 URL 的客户端使用；新 publication 不再链接到它。文档中的作品保留完整元数据和逐页 `readingOrder`。图库不存在时返回 404。

### 4.3 Divina manifest（`/opds/v2.0/gallery/{gid}/{token}/manifest`）

新目录条目的 `rel="self"` 指向此 endpoint。成功响应的 `Content-Type` 为 `application/divina+json`，包含 `@context`、`metadata.conformsTo`、封面 `images` 和逐页 `readingOrder`。每页 href 使用当前图片流路由；页码仍遵循 `PSE_PAGE_BASE`。Ready archive/catalog 路径同样输出 manifest，图库标识保持稳定，图片资源使用归档的 active version。

归档画廊的 manifest 分两路取数：**元数据优先上游**详情页，因此评论（`x:reviews`）、`subject`（含分类与上传者）、`belongsTo` 等详情字段与未归档画廊一致；**页数、`readingOrder` 与封面走本地 ZIP 归档**，以实际选中文件的页索引为准。只有上游不可用时，metadata 才回退为该画廊的本地快照，保证归档仍可离线阅读（此时不含评论）。上游与本地都不可用时按上游错误响应；未关联本地归档的画廊不受影响。

本地页索引提供逐页 `width` / `height`（原图像素尺寸），归档画廊与 `/opds/v2.0/documents/{id}/manifest` 的 `readingOrder` 每项会带上这两个字段，webtoon 长图可据此预先分配容器、避免滚动抖动。页号与 `PSE_PAGE_BASE` 的对应关系不变。尺寸未知时（在线反代页、尚未重建的旧索引、上游快照）字段被省略，客户端必须容忍缺失并使用 `type` 描述的图片自身尺寸；服务端不会为补齐尺寸而触发图片下载。

`readingOrder` 每项同时保留 `properties.x:thumbnail`（指向 `/image/{gid}/{token}/page/{n}/thumb`），由本地归档页渲染，上游不可用时仍可用。未关联画廊的本地文档没有逐页缩略图路由，其 document manifest 省略该属性。

如果页数未知或为零，服务端返回 503，因为 Divina manifest 需要非空的 `readingOrder`。不会为此触发归档或图片下载。

旧 `/publication` endpoint 保留以兼容已保存 URL，响应仍使用 `application/opds+json`；新目录不会再广告它。它与 manifest 采用同一套取数规则（上游元数据 + 本地页数/`readingOrder`，仅上游不可用时回退本地快照），因此归档画廊在离线上游时仍可被详情视图读取。

### 4.4 搜索

- **v2.0**：顶层 `rel="search"` link 的 `href` 直接含搜索模板（标 `templated: true`）。普通目录使用 `query={searchTerms}`；Watched 使用 `query=watched&f_search={searchTerms}`；Favorites 使用 `query=favorites&favcat=all|N&f_search={searchTerms}`。客户端替换 `{searchTerms}` 即得搜索结果文档。
- **v1.2**：`rel="search"` 指向 OpenSearchDescription。Watched 与 Favorites feed 分别指向带 `query=watched`、`query=favorites&favcat=all|N` 的 `/opds/v1.2/search.xml`，生成的模板保留范围；Watched 模板用 `f_search` 提交词语，普通目录仍使用 `?query={searchTerms}`。
- Watched 搜索映射到 E-Hentai `/watched?f_search=…`；Favorites 搜索映射到 `/favorites.php?favcat=all|N&f_search=…`。Favorites 的分页与分类 facets 保留当前搜索词。
- Watched 与 Favorites 两种 feed 都可附带 `f_cats`、`f_sr`/`f_srdd`、`f_sh`、`f_sfl`/`f_sfu`/`f_sft` 和页数筛选参数；服务端会把它们传给上游，并在分页、`self` 及 Favorites 分类 facet 链接中继续携带。
- 自定义 facet 链接代表完整的 facet 筛选状态。切换 facet 时客户端应跟随目标链接；服务端会保留基础搜索词并替换原 facet 条件。当前选择通过 `rel="self"` 标识；WebUI 点击已选项会回到未应用 facet 的目录。

---

## 5. 链接语义（rel 表）

| rel | 用途 |
|---|---|
| `self` / `start` | 本文档 / 根导航 |
| `search` | 搜索（v2.0 JSON 模板；v1.2 OpenSearch 文档） |
| `next` | 下一页（gallery 用 lastGid；toplist 用 page） |
| `subsection` | 导航项 → 采集文档 |
| `self` | 本文档 / Divina manifest（客户端跟随其打开详情并阅读） |
| `http://opds-spec.org/acquisition` | OPDS 2.0 作品不再输出此链接 |
| `http://opds-spec.org/image/thumbnail` | 封面（**仅 v1.2 Atom**；v2.0 走 `images[]` 集合，§3.5） |
| `http://vaemendis.net/opds-pse/stream` | PSE 串流（仅 OPDS 1.2 Atom） |
| `alternate` | 上游 E-Hentai 原始网页（恒有，分享/跳浏览器用） |

---

## 6. 端点 href 模板

| 用途 | href |
|---|---|
| 图片流 | `/stream/{gid}/{token}/page/{pageNumber}` → `image/jpeg`；小于当前页码基数的页号返回 400，图片限额返回 429；无效图库/页号错误以 OpenAPI 响应为准 |
| 封面 | `/image/{gid}/{token}/thumb` → `image/jpeg` |
| 详情（v2.0 采集文档） | `/opds/v2.0/gallery/{gid}/{token}` |
| Divina manifest（v2.0，`self` 落点） | `/opds/v2.0/gallery/{gid}/{token}/manifest` |
| 章节（v1.2） | `/opds/v1.2/gallery/{gid}/{token}/chapters` |
| Toplist | `/opds/{v1.2,v2.0}/toplist?period=yesterday\|month\|year\|alltime&page={n}` |

---

## 7. v1.2（Atom）对照——仅标准，无扩展

**约束：v1.2 不输出任何 `x:*` 扩展字段，也不在根 feed 混入采集条目。** 客户端如需 v1.2 兼容，只消费标准字段即可。

### 7.1 根导航 entry

```xml
<entry>
  <id>urn:ehentai:subsection:popular</id>
  <title>Popular</title>
  <updated>2026-08-11T15:31:30Z</updated>
  <summary>Popular this week</summary>
  <link rel="subsection" href="/opds/v1.2/gallery?query=popular"
        type="application/atom+xml;profile=opds-catalog;kind=acquisition"/>
</entry>
```

### 7.2 图库 entry（列表/章节）

| 元素 | 说明 |
|---|---|
| `id` | `urn:ehentai:gallery:{gid}:{token}` |
| `title` | 列表 = 标题；章节 = `Chapter 1: {title}` |
| `updated` / `author/name` | 上传时间 / 上传者 |
| `category` | `term`/`label` = 分类，`scheme="http://e-hentai.org"` |
| `summary` | **当前不输出**（预留；v1.2 列表/章节条目 `summary` 恒为空，而 v2.0 的较新版本提示在 `x:note`） |
| link `http://opds-spec.org/image/thumbnail` | 封面 |
| link `http://opds-spec.org/acquisition` | `/opds/v1.2/gallery/{gid}/{token}/chapters` |
| link `http://vaemendis.net/opds-pse/stream` | `/stream/{gid}/{token}/page/{pageNumber}`，`type="image/jpeg"`，**`pse:count` 属性** = 页数（命名空间 `http://vaemendis.net/opds-pse/ns`） |
| link `alternate` | 上游 E-Hentai 图库页（`type="text/html"`），分享/跳浏览器用 |

---

## 8. 客户端渲染规则速查

1. 请求 `/opds/v2.0` 作为主页文档。
2. `groups[]` → 每个 group 直接渲染为一个网格区块：标题 = `metadata.title`，内容 = `publications[]`。点击区块条目 → 跟随 publication 的 `self` 获取 Divina manifest；点击区块标题 → 完整列表（`links[0].href`）。通用客户端同样原生支持 groups，无需任何自定义扩展解析。
3. 完整元数据（详情补全）走 `rel="self"`：每个 publication 的 `self` → `/opds/v2.0/gallery/{gid}/{token}/manifest`（顶层 Divina manifest，含完整 metadata/readingOrder）。**进入详情视图 = 明确信号 → 经 self 拉一次完整 manifest 回填**（每次进入拉一次；同一详情视图会话内去重）。**响应形状探测**：顶层含 `publications` 键 = 采集文档（取 `publications[0]`），否则整个对象即 publication。**Stump 类客户端**跟随 `self` 打开详情，并通过内嵌 `readingOrder` 流式阅读。
4. `navigation[]` → 渲染为普通导航列表（可点击进入完整列表）。
5. 搜索：用顶层 `search` link 的 JSON 模板替换 `{searchTerms}`。
6. 分页：`rel="next"`（gallery 传 `next`，toplist 传 `page`）。
7. 详情：`/opds/v2.0/gallery/{gid}/{token}` 的 `subject` 为完整标签（经 status 过滤，高亮样式由 My Tags 映射表内联）——展开详情时**按 name 合并**：以详情 subject 为全集替换，回填列表条目带来的 `x:style`，勿整体丢弃样式。分类与上传者也是普通 subject：原生分类名读分类条目 `links[].href` 的 `category=`，上传者读 `name` 的 `uploader:`/`上传者:` 前缀。EH 专属值读 `metadata` 的 `x:*`：`x:rating`、`x:titleJpn`、`x:sizeBytes`（字节整数）、`x:note`（HTML）、`x:reviews`；不再有嵌套 `extensions` 桶。
8. 失效兜底：单个出版物栏目上游故障时省略其预览；首页布局由 `home.toml` 配置驱动，客户端无需感知。
9. **分享**：取 publication / entry 的 `rel="alternate"` link（`type="text/html"`）作为分享 URL——即上游 E-Hentai 页面（e-hentai.org 或 exhentai.org，服务端已按 `EH_SITE` 拼好），客户端无需感知 `EH_SITE`。作品链接不再提供 acquisition/stream；用 `alternate` 分享上游页面。
10. **模板链接**：href 含 `{...}`（stream 的 `{pageNumber}`、search 的 `{searchTerms}`，标 `templated: true`）一律**替换占位符后使用，永不按字面请求**；作品详情入口由 `self` 指向 Divina manifest；不要把 acquisition MIME 当作详情入口。

## 本地文档与画廊身份

本地文档关联画廊时，对外 identifier 为 `urn:ehentai:gallery:{gid}:{token}`；内部 `document_id` 与文档 manifest URL 保持稳定。解除关联后 identifier 恢复为 `urn:pandaopds:document:{document_id}`。关联归档 feed 的 manifest 与图片流使用画廊路由；progression 路由仍遵循文档上已保存的进度目标，不因身份变更迁移进度。保留的文档 ID 路由继续可直接阅读本地文件。
