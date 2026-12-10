# 部署与配置

Go 配置解析和默认值以 [`internal/config/settings.go`](../internal/config/settings.go) 为准；Compose/Docker 可能在容器环境中覆盖部分默认值。`.env.example` 提供可复制的配置模板。所有变量均可省略。

## Docker Compose

```bash
cp .env.example .env   # 可选
docker compose up -d
```

Compose 默认拉取发布镜像。升级运行 `docker compose pull && docker compose up -d`；本地构建使用：

```bash
docker compose -f docker-compose.yml -f docker-compose.build.yml up -d --build
```

Compose 用命名卷保存图片缓存和归档，并将宿主机的 `./config` 挂载到 `/config`。

## 环境变量

下面默认值是 Go 应用默认值；部署模板或镜像可覆盖它们。

| 变量 | 默认值 | 用途 |
|---|---:|---|
| `EH_SITE` | `e-hentai` | 上游站点：`e-hentai` 或 `exhentai`。 |
| `PORT` | `8000` | Go HTTP 服务监听端口（读取自进程环境变量）。 |
| `SETTINGS_CONFIG` | 本地 `./config/settings.toml`，Docker `/config/settings.toml` | 网页可编辑配置的 TOML 文件路径。 |
| `IPB_MEMBER_ID`, `IPB_PASS_HASH` | 空 | 可选登录 cookie；须成对提供以启用需登录功能。 |
| `IGNEOUS` | 空 | 可选会话 cookie 种子；ExHentai 可在建立會話時取得 session cookie。 |
| `NW`, `DATATAGS` | `1`, `1` | 上游 cookie 偏好：安全警告绕过与新版标签缩略图结构。 |
| `PUBLIC_BASE_URL` | 空 | feed 中使用的外部基址；反代部署时设为外部 HTTPS URL。 |
| `AUTH_USERNAME`, `AUTH_PASSWORD` | 空 | 两者均非空时启用 HTTP Basic Auth；网页登录会额外建立 180 天滑动续期的会话 Cookie。 |
| `AUTH_EXEMPT_PATHS`, `AUTH_EXEMPT_PREFIXES` | 空 | 认证豁免的精确路径列表与路径前缀列表；`/health` 恒豁免。 |
| `TIMEOUT_SECONDS`, `RETRIES` | `6`, `3` | 上游请求超时与重试次数。 |
| `HTML_INTERVAL_SECONDS` | `0.3` | HTML 请求最小间隔秒数。 |
| `THUMB_INTERVAL_SECONDS` | `0.2` | 缩略图上游请求最小间隔；所有客户端共用，设为 `0` 可关闭。 |
| `MAX_CONCURRENCY` | `5` | HTML/API 请求并发上限。 |
| `IMAGE_MAX_CONCURRENCY` | `5` | 原图请求并发上限。 |
| `THUMB_MAX_CONCURRENCY` | `25` | 缩略图请求并发上限。 |
| `BANNED_COOLDOWN_SECONDS`, `EXCEED_COOLDOWN_SECONDS` | `1800`, `300` | IP 封禁与图片限额熔断冷却秒数。 |
| `CACHE_DIR`, `CACHE_MAX_GB`, `IMAGE_CACHE_ENABLED` | `./cache`, `4`, `true` | 图片字节磁盘缓存位置、容量上限和开关；`CACHE_DIR/archive-staging` 保存归档续传与转换临时文件，不受图片缓存淘汰或清空影响。需要跨重启续传时，为该目录配置持久本地卷。 |
| `METADATA_TTL_SECONDS` | `600` | gdata 元数据内存缓存 TTL。 |
| `PAGE_URL_TTL_SECONDS` | `3600` | 详情页图片 URL 映射缓存 TTL。 |
| `LIST_CACHE_TTL_SECONDS` | `600` | 列表结果缓存 TTL。 |
| `IMAGE_SOURCE_RETRIES` | `2` | 图片源失效后的重新解析次数。 |
| `PSE_PAGE_BASE` | `1` | OPDS-PSE 页码基数，支持 1 或 0。 |
| `TAG_STATUS_FILTER` | `balanced` | 标签可信度过滤：`balanced`、`strict`、`off`。 |
| `COMMENTS_ENABLED` | `true` | 控制 v2.0 详情是否输出评论扩展。 |
| `IMAGE_PROXY_HOSTS` | `ehgt.org,s.exhentai.org` | `/image/fetch` 允许代理的 host。 |
| `EH_PROFILE` | `PandaOPDS` | 上游 uconfig profile 名；空值关闭。 |
| `HOME_CONFIG` | `./config/home.toml` | v2.0 编排布局文件（支持多页面）。 |
| `FACETS` | 内置 10 分类 | 分类筛选配置，`名称:掩码` 逗号分隔。 |
| `ARCHIVE_DIR` | `./archives` | 长期归档存储目录。 |
| `ARCHIVE_STATE_DIR` | `./config/archive`（容器内 `/config/archive`） | 旧归档 JSON/Bolt sidecar 的只读导入源。服务不创建、不写入该目录，归档发布与运行不依赖它；仅在 `DATABASE_PATH` 为空时用其父目录推导数据库位置。 |
| `DATABASE_PATH` | `./config/pandaopds.db`（容器内 `/config/pandaopds.db`） | SQLite 统一业务数据库。旧 `ARCHIVE_STATE_DIR` 仅作为迁移输入。 |
| `ARCHIVE_QUALITY` | `original` | 默认归档画质选择。 |
| `ARCHIVE_DOWNLOAD_CONCURRENCY` | `5` | 归档下载和转换并发上限。 |
| `MYTAGS_TTL_SECONDS`, `MYTAGS_STATE` | `21600`, `./mytags.json`* | My Tags 样式缓存有效期及状态文件路径。 |
| `TAG_TRANSLATION_ENABLED` | `false` | 启用中文标签翻译和搜索反查。 |

| `TAG_TRANSLATION_URL` | GitHub latest | 标签词典下载 URL。 |
| `TAG_TRANSLATION_INTERVAL_SECONDS` | `86400` | 词典刷新周期；`0` 表示仅启动时拉取。 |
| `TAG_TRANSLATION_STATE` | `./tag_translation.json`* | 词典磁盘快照路径。 |

`OPDS_ACQ_DETAIL` 和旧别名 `OPDS_ACQ_MODE` 已随 OPDS 2.0 Divina manifest 改版退役，环境变量会被忽略。旧 `settings.toml` 中的 `OPDS_ACQ_DETAIL` 会被忽略；管理页保存配置时会移除该项。旧收藏同步环境变量与设置项已退役并被忽略。

\* 若 `/config` 目录存在，两个状态文件的默认路径为 `/config/` 下同名文件。

`.env.example` 目前列有 `LOG_LEVEL`，但当前 Go 二进制没有读取该变量，因此设置它不会改变日志行为。

## 网页配置编辑器

服务设置保存在 `SETTINGS_CONFIG` 指定的 TOML 文件。环境变量优先于文件，文件优先于 Go 默认值。编辑器分别显示当前运行值和下次启动生效值，环境变量覆盖的项目显示为只读。若任一 IPB 登录变量来自环境，整对凭据由环境管理。保存后需重启服务，凭据在页面上仅显示设置状态。

服务不再提供归档版本检查周期与自动更新设置（`ARCHIVE_UPDATE_INTERVAL_DAYS`、`ARCHIVE_AUTO_UPDATE` 已移除）。旧 TOML 文件中的同名键会被忽略，不影响启动；编辑接口对这两个键返回未知键错误。版本关系改为在入库动作发生时按本地数据建立，见[归档](archive.md#血缘与过时标记)。

收藏夹追踪通过「订阅」页面创建普通的 favorites 或 favorites:N 预设订阅，并使用与其他订阅相同的抓取间隔、分类过滤和自动归档规则。收藏预设需要配置完整的 EH 登录凭据；相关行为见[订阅与下载任务](subscriptions.md)。

未配置 Basic Auth 时，任何能访问服务的用户都可匿名读取和保存配置及首页布局；配置 Basic Auth 后，编辑接口要求有效凭据，即使路径匹配认证豁免规则也不例外。编辑接口的写请求仅接受同源 JSON，并要求使用读取时返回的 `ETag` 作为 `If-Match`。编排布局写入 `HOME_CONFIG` 指定的文件，旧文件备份为 `.bak`，下一次 OPDS 2.0 页面请求读取新布局；网页「编排」页面支持直接导入与导出 `home.toml` 配置文件（对应接口 `/api/home/file`），便于备份或跨环境迁移。

## 反向代理

反代须转发原始请求路径和 `Host`/转发协议头，并将 `PUBLIC_BASE_URL` 配成用户访问的外部基址，确保 feed 中的链接指向外部地址。参考配置：[`nginx.conf.example`](../deploy/nginx.conf.example) 与 [`Caddyfile.example`](../deploy/Caddyfile.example)。

启用 Basic Auth 时必须经 HTTPS 提供服务。页面内登录成功后，服务端除逐请求校验 `Authorization` 外，还会为浏览器请求下发 `pandaopds_session` 会话 Cookie（`HttpOnly; SameSite=Lax; Path=/`，反向代理转发 `X-Forwarded-Proto: https` 时带 `Secure`）。该 Cookie 与 Basic 凭据等价，因此封面、直接打开的图片/下载链接、`/docs` 等浏览器原生请求在登录后同样通过认证，不会再弹出原生凭据对话框；30 天内使用过一次即自动续期，最长 180 天。Cookie 为无状态签名值：退出登录（`POST /api/logout`）只让浏览器丢弃它，需要全局吊销时修改 `AUTH_USERNAME`/`AUTH_PASSWORD`（签名密钥随凭据变化）。浏览器发起的请求不会收到 `WWW-Authenticate`，Basic 协商只留给 OPDS/OPDS-PSE 客户端，因此 `/image/fetch` 是否加入 `AUTH_EXEMPT_PATHS` 只影响这些客户端，与网页无关。Cookie 认证的非 GET 请求还会校验 `Origin` 与请求 host 一致，跨站写入被拒绝。

## 管理与契约

管理界面位于 `/`，Swagger UI 位于 `/docs`，运行时 OpenAPI 文档位于 `/openapi.json`。仓库契约文件是 [`api/openapi.json`](../api/openapi.json)。接口 schema 不在本指南重复维护。
