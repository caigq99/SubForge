# SubForge 设计说明

## 1. 目标与范围

SubForge 是对 Sub-Store 的重写，首要目标是降低订阅处理与拉取延迟。用户同时使用 Clash（Mihomo）和 V2rayN，希望维护一份节点池并生成两种客户端输出。原版参考代码位于 `/data/reference/backend`（AGPL-3.0）和 `/data/reference/frontend`（GPL-3.0），仅作只读行为与兼容性参考。

MVP 聚焦订阅导入、节点规范化、集合与非脚本算子处理、Clash/V2rayN 双输出、快照缓存和必要的管理界面。不以“尽可能多的协议/producer”为目标；未支持的协议必须给出明确错误，不得静默丢弃。

## 2. 定稿技术决策

- **技术栈与交付：** Go 后端；Vue 3、TypeScript、Vite 前端；构建产物通过 `go:embed` 内嵌，发布为单一二进制。
- **数据库：** `modernc.org/sqlite` 纯 Go 驱动。连接初始化明确启用 WAL、`foreign_keys` 和 `busy_timeout`；迁移需可重复执行并有版本记录。
- **许可证：** 整体采用 AGPL-3.0。若移植原版代码片段，必须保留原版权声明与出处；前端自行实现，不复制 GPL 前端代码。
- **YAML：** 使用 `gopkg.in/yaml.v3`，通过 `yaml.Node` 显式控制字段顺序，使输出尽量贴近原版格式。

## 3. 架构

处理链路为：

`Fetcher → Parser → 规范化 Node → Operator pipeline → Renderer → Snapshot/Storage → API → Frontend`

- **Fetcher：** 获取远程订阅文本，负责超时、响应限制、重定向校验及错误分类。
- **Parser：** 按输入格式解析为统一 Node；解析错误应带来源和上下文，不泄漏凭据。
- **Node：** 规范化协议模型，尽可能保留可表达的原始选项与来源追踪信息。
- **Operator pipeline：** 以结构化算子按顺序处理节点；MVP 不提供任意脚本执行。
- **Renderer：** 通过独立且明确的输出契约生成 Clash（Mihomo）YAML 和 V2rayN 标准分享链接的 Base64 输出。
- **Storage/API/Frontend：** 管理配置与读取输出；客户端输出路由只读取已生成快照，不在请求路径重新构建节点。
- **Cache/Snapshot：** 配置变更触发新快照构建；完成后原子切换当前版本。失败时保留上一个可用快照，避免读取半成品。

## 4. 数据模型

- **Node：** `id`、`name`、`protocol`、`server`、`port`、`auth`、`transport`、`tls`、`protocolOptions`、`source` 追踪信息、`extensions`。
- **Subscription：** 输入来源、解析选项、启用状态及更新时间等。
- **Collection：** 节点来源与有序处理配置。
- **Operator：** 结构化 `type/version/params`；MVP 禁止任意脚本。
- **File：** 文本内容托管，MVP 只处理文本。
- **ShareToken：** 分享凭据的哈希、权限范围、过期与撤销状态。
- **Snapshot：** 输出版本、目标 producer、生成状态及内容/元数据。
- **Setting：** 管理设置；秘密不得明文写入日志。

字段约束、迁移与序列化须有测试。认证材料仅在输出确有需要时使用，并遵循脱敏规则。

## 5. 协议与功能范围

### 输入协议与格式

MVP 支持 `ss`、`vmess`、`vless`、`trojan`、`hysteria2`、`tuic`、`socks5`、`http`；输入格式支持 Base64 链接列表、Clash YAML `proxies`、单节点 URI，以及有限 SIP008。超出支持范围时返回可识别的错误及位置/协议线索。

### 输出

- Clash（Mihomo）YAML。
- V2rayN 标准分享链接列表的 Base64 输出。
- Clash 与 V2rayN 都消费同一个节点池和对应版本快照，避免客户端间数据漂移。

### 原版功能映射

| 功能 | MVP 处理 | 说明 |
|---|---|---|
| sub、collection | 移植 | 保留核心订阅与集合工作流 |
| 非脚本算子 | 移植 | 结构化、可版本化的算子 |
| Clash、V2rayN 输出 | 移植 | 双 producer 兼容验收 |
| 分享令牌、preview、flow 透传 | 移植 | 按安全与输出契约实现 |
| file 文本托管 | 简化 | 仅托管文本 |
| Surge/Loon/QX/Shadowrocket/sing-box/Stash/Egern/Surfboard producers | 暂缓 | post-MVP |
| 脚本算子 | 暂缓 | 安全边界与沙箱不属于 MVP |
| gist 备份、age、复杂 archive | 暂缓 | post-MVP |

### 订阅输出 HTTP 契约

管理侧当前快照通过 `GET`/`HEAD /api/collections/{id}/output/{clash|v2rayn}` 读取；其他方法返回 405。该路由只查询已发布的当前快照，不展开来源或运行 pipeline。Clash 返回 `application/yaml; charset=utf-8`，V2rayN 返回 `text/plain; charset=utf-8`；响应使用 `Cache-Control: private, no-cache` 和基于 producer、快照版本及内容 SHA-256 的强 ETag。匹配 `If-None-Match` 时返回无 body 的 304，HEAD 返回与 GET 相同响应头且无 body。集合不存在返回 404，集合存在但该 producer 没有当前快照返回 409。此路由不含公开分享 token；公开分享使用 `GET`/`HEAD /share/{token}/{clash|v2rayn}`，只读取 token 绑定集合的当前快照。无效、撤销、过期 token、缺少快照和非法 format 统一返回不含管理信息的 404；公开链接使用 `Cache-Control: private, no-cache`、`Referrer-Policy: no-referrer` 和 `X-Content-Type-Options: nosniff`。

## 6. 安全要求

- 管理员密码使用 Argon2id 哈希存储。
- 管理员登录使用可撤销 session cookie，设置 `HttpOnly`、`SameSite=Lax`；所有管理侧 `POST`/`PUT`/`PATCH`/`DELETE`（包括注销）校验 `X-CSRF-Token`。CSRF 使用与 session cookie 绑定的同步器 token：session 表只存随机 nonce 的 SHA-256，状态接口返回由 session token 和 nonce 哈希派生的 HMAC token，校验使用恒定时间比较。未登录变更请求先返回 401，已登录但 token 缺失或错误返回 `403 csrf_failed`。登录接口本身豁免 CSRF，依靠 `SameSite=Lax` 阻止跨站表单携带现存 session cookie；`GET`/`HEAD` 及只读公开分享路由不要求 token。
- 分享令牌至少 128 bit 随机熵；数据库只存哈希，并支持撤销与过期。
- 随机 URL 路径前缀仅用于降低扫描噪声，不是认证机制。
- SSRF 防护至少禁止 loopback、链路本地和云元数据地址；解析后的目标和每次重定向均重新校验，限制跳转次数、超时和响应体大小。
- 日志不得记录密码、令牌、完整认证 URI、订阅凭据或未脱敏的敏感请求头。

## 7. 性能预算与验收基线

在 **2 vCPU / 2 GiB** 基线环境上：

| 指标 | 硬指标 |
|---|---:|
| 冷启动 P95 | ≤ 500 ms |
| 空闲 RSS | ≤ 80 MiB |
| 1000 节点构建 P95 | ≤ 1.0 s |
| 缓存命中拉取 P95 | ≤ 100 ms |
| 20 并发缓存命中 P95 | ≤ 250 ms，零错误 |

基准测试固定输入、机器规格和测量口径；CI 记录结果并对上述阈值做门禁，不用未注明环境的数字替代验收。

## 8. 输出兼容性硬验收

固定原版参考 backend commit：`db2bea4`。从脱敏样本通过原版 producers 生成 golden files，纳入 `testdata`，并随样本记录原版 commit、输入版本、producer 参数、脱敏规则和生成时间。参考仓库只读，生成过程不得修改参考代码。

四层对比测试：

1. **HTTP 响应契约：** 状态码、响应头、内容类型及响应体编码/结构。
2. **Clash YAML 语义：** 忽略字段顺序，但节点顺序必须保持；字段、类型和值不得缺失或变化。相对原版 Sub-Store 的 proxies-only 输出，SubForge 有意增加 `proxy-groups`（`PROXY`/`AUTO`）和 `rules`（`MATCH,PROXY`），使生成结果可以直接导入 FlClash；golden 兼容测试只对比原版兼容核心 `proxies` 段，新增段由 renderer 单元测试单独断言。
3. **V2rayN：** 解码 Base64 后逐条比较标准分享链接字段及顺序。
4. **算子流水线：** 对照原版处理结果检查每步和最终节点集合。

另加属性测试（例如编解码/规范化不变量）和差分测试；失败输出结构化 diff，指出路径、期望值与实际值，避免只报整段文本不一致。Golden 更新必须明确说明原版版本与样本元数据变更，不能通过无审查地重录来消除差异。

## 9. 讨论记录要点


### 第一轮：架构提案与质疑

- Codex 提案：Go 后端 + 内嵌前端 + SQLite；规范化节点模型与双输出契约分离；快照预渲染、客户端只读快照；并发抓取、条件请求、原子发布；管理 API 与订阅端点分离、分享令牌与随机路径职责分离；SSRF 防护；兼容夹具、往返测试、性能基准。
- 协调者质疑：许可证选择、原版功能取舍、兼容测试可信度、前端框架、SQLite 驱动、YAML 字段顺序、性能指标量化、安全组合易用性、任务粒度。

### 第二轮：逐条收敛决策

1. 许可证整体 AGPL-3.0，与原版后端一致；移植片段保留版权出处，前端自研不复制 GPL 代码。
2. MVP 移植 sub/collection/非脚本算子/Clash+V2rayN 输出/分享令牌/preview/flow 透传；file 简化为文本托管并提前到核心链路后；其他 producers、脚本算子、gist、age、复杂 archive 暂缓。
3. 兼容测试四层：HTTP 契约、Clash 语义对比、V2rayN 逐条字段对比、流水线对比；固定原版 commit 的 golden files + 属性测试 + 差分结构化 diff。
4. 前端选 Vue 3 + TypeScript + Vite，借鉴原版交互不复制代码，控制体积（不引入重型编辑器/状态层）。
5. SQLite 用 modernc.org/sqlite 纯 Go 驱动，保单二进制与交叉编译；压测证明瓶颈后再评估 CGO。
6. yaml.v3 足够，yaml.Node 显式字段顺序；golden 以语义对比为准，顺序为可读性兼容。
7. 性能硬指标见第 7 节，固定 2 vCPU / 2 GiB 环境验收。
8. 安全三层职责分离：管理员密码+session、分享令牌、随机路径仅降噪。
9. 任务拆为 51 项小功能（见 TASKS.md），每项独立测试+独立提交。

核心原则：内部模型可以演进，Clash/V2rayN 外部契约不能漂移；兼容行为以固定原版差分测试为准。
