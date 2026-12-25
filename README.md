<div align="center">

# ReqTap

**应用层 Network Packet Broker** —— HTTPS 调试代理 + 规则改写 + 流量镜像

*像硬件 TAP 分流器一样把流量复制一份出去，又像 NPB 一样在 HTTP 层做过滤、改写、解密、分发*

</div>

---

## 这是什么

ReqTap 是一个单文件 HTTPS 调试代理。把系统代理指向它后：

- 像 **Reqable / Charles / Whistle** 一样，能拦截 / 查看 / 改写 HTTPS（含明文证书 MITM）
- 像 **硬件 TAP 分流器** 一样，能把你点播中的请求/响应**复制一份**异步发往任意 webhook 地址，**不影响原流程**
- 像 **NPB（Network Packet Broker）** 一样，可按规则对这些副本**过滤 / 改写 header / 改写 body / 多目标镜像分发**
- 自带 Web UI，无需配置文件即可开箱即用

> 名字 **ReqTap** = "Request 龙头/TAP（Test Access Point）"，意为拧开水龙头接一杯请求出来看看；也是网络分流头的软件实现。

---

## 功能矩阵

| 能力 | 对应 NPB 概念 | 说明 |
|---|---|---|
| HTTP / HTTPS 透明代理 | Inline Proxy | 系统代理指过来即可，HTTPS 经受信 CA 透明解密 |
| 查看流量 | Visibility | 流量列表 + 详情面板 + 实时推送（可选） |
| 多规则过滤搜索 | Packet filter | URL / 方法 / 状态码 / 正则 / header / 标签多维组合（AND/OR/排除） |
| 改写请求 | Packet rewrite | modify_request：替换 header / body |
| 改写响应 | Packet rewrite | modify_response：替换响应 header / body |
| Mock 返回 | Synthetic packet | 不转发上游，直接构造一份响应回客户端 |
| 阻断请求 | Drop | block：拒绝并把客户端导到某个错误页 |
| 重定向请求 | Redirect | redirect：把请求 URL 改成别的（含跨域） |
| **转发副本 / 转发响应** | Mirror / Tap | **和主动作正交**的附加能力，所有动作都能勾选，把请求 / 响应复制一份发到自定义地址（webhook） |

### 已实现 NPB 类增量能力一览

| NPB 概念 | ReqTap 实现 |
|---|---|
| Decryption（SSL offload） | MITM CA，自动为每个域名签发证书，私密 HTTPS 透明解密为明文 |
| Packet filtering | 规则匹配 + UI 搜索栏 token 化（`method: GET foo -bar re:^api status:2xx`） |
| Header tagging | 副本自动带 `X-ReqTap-Forwarded-From` / `X-ReqTap-Response-Status`，可自定义 |
| 1-to-N replication | 多条 forward 规则命中同一请求时各自分发到自己的目标 |
| Packet mutation | modify_request / modify_response 改写后再继续主流程 |
| Drop | block 短路返回 |
| Deduplication | 暂未实现（多规则各发一份，不去重） |
| Sampling | 暂未实现 |

---

## 快速上手

### 1. 启动
```bash
# 直接跑预编译产物
./ReqTap.exe                       # 或 ./Reqable.exe（同名兼容产物）

# 或从源码构建
go build -o ReqTap.exe .
./ReqTap.exe
```

启动后默认监听：
- 代理端口 `0.0.0.0:9090`（系统 HTTP 代理指向它）
- API / Web UI 端口 `0.0.0.0:9091`（浏览器打开）
- 首次启动会在 `data/ca/` 自动生成自签 CA 证书
- CRL 默认通过 `http://127.0.0.1:9091/api/ca/crl` 提供

### 2. 配置系统代理

Windows 设置 → 网络和 Internet → 代理 → 手动代理：`127.0.0.1:9090`

> 监听 `0.0.0.0`（所有网卡），局域网内其他设备也可通过本机 IP 访问。

### 3. 安装 CA 证书（HTTPS 拦截前提）

Web UI 设置页 → 下载 CA 证书 → 双击 → 安装到「本地计算机」→「受信任的根证书颁发机构」。

或一键脚本（自动导入 + 卸旧 Reqtab CA + 装新 ReqTap CA）：
```powershell
pwsh -NoProfile -ExecutionPolicy Bypass -File .\verify.ps1
```

旧版生成的 CA 使用了不可用的 CRL 地址。升级后若启动提示 CA 需要轮换，先关闭 ReqTap，再运行：

```powershell
.\ReqTap.exe cert rotate
```

然后重新启动 ReqTap，并在另一个 PowerShell 窗口运行：

```powershell
pwsh -NoProfile -ExecutionPolicy Bypass -File .\verify.ps1
```

`verify.ps1` 会清理旧 ReqTap 根证书并安装新 CA。Windows Schannel 报 `0x80092012` 时，不要只重复导入旧 CA；请确认新 CA 的 CRL 地址可访问。
可用以下命令验证完整证书吊销检查（不要加 `--ssl-no-revoke`；成功时应收到 GitHub 的 HTTP 响应）：

```powershell
curl.exe -v --proxy http://127.0.0.1:9090 https://api.github.com/
```

### 证书吊销

ReqTap 会把签发证书的序列号写入 `data/ca/certificates.json`。证书管理命令应在关闭 ReqTap 后运行，以避免和运行中的证书台账并发修改：

```powershell
.\ReqTap.exe cert list
.\ReqTap.exe cert revoke <序列号十六进制>
.\ReqTap.exe
```

撤销后重启 ReqTap，CRL 会包含该序列号；Windows 客户端从证书中的 CRL 地址获取更新。更换 CA 后，旧 CA 签发的证书整体失效，因此须重新信任新 CA。

本机客户端默认使用 `127.0.0.1` CRL 地址。局域网客户端使用时，在轮换 CA 和每次启动 ReqTap 前，将 `REQTAP_CRL_URL` 设为客户端能访问的 ReqTap 主机地址，例如：

```powershell
$env:REQTAP_CRL_URL = "http://192.168.1.10:9091/api/ca/crl"
.\ReqTap.exe
```

该 URL 必须使用可达的 HTTP 地址（CRL 检查发生在 TLS 信任建立前），并确保防火墙允许客户端访问 API 端口。改变 CRL URL 后需轮换 CA 并重新信任。

### 4. 用浏览器正常上网

流量流入 ReqTap → 在 Web UI 的「流量」标签实时查看（默认不开启实时推送，请点击工具栏「实时推送」按需开启）。
WiFi 切换 / 进程重启后 9090 退出也不会让浏览器自动重连，需保证 ReqTap 在跑。

---

## 规则系统

### 规则对象（Rule）

```jsonc
{
  "id":     "rule_xxx",        // 唯一 id
  "name":   "我的规则",
  "enabled": true,
  "priority": 1,               // 整数优先级（保留字段，当前按数组顺序处理）
  "match": { ... },            // 匹配条件
  "action": "modify_response", // 主动作
  "modify_request":  { ... },   // action=modify_request 时的配置
  "modify_response": { ... },
  "mock":     { ... },
  "block":    { ... },
  "redirect": { ... },
  "forward":  { ... }          // 附加：副本转发（任意 action 都可勾选）
}
```

### 匹配条件（Match）

| type | 含义 |
|---|---|
| `url_contains` | URL 包含指定子串 |
| `url_regex`    | URL 匹配正则 |
| `url_exact`    | URL 与指定值完全相等 |
| `header_contains` | 请求头中 `key: value` 字符串包含指定子串 |

### 主动作（Action）

| action | 含义 | 配置块 |
|---|---|---|
| `modify_request`  | 改写请求后再转发 | `modify_request` |
| `modify_response` | 转发上游后改写响应再回客户端 | `modify_response` |
| `mock`            | 不转发上游，直接返回构造的响应 | `mock` |
| `block`           | 拒绝转发，返回错误码 | `block` |
| `redirect`        | 把请求 URL 改成新的，转发到新地址 | `redirect` |

### 附加能力：副本转发（Forward，与主动作正交）

**任意规则的任意主动作，都可附加勾选「转发副本」**。匹配到规则时，独立于主动作额外发生：

- 把请求（method/url/headers/body）复制一份 → POST 到「转发请求」目标 URL
- 若「转发响应」字段填了，请求处理完成后，把响应（status/headers/body，已自动解压 gzip）复制一份 → POST 到「转发响应」目标 URL
- 留空则不转发对应部分
- 上游请求 Accept-Encoding 自动改为 `gzip`，便于副本已是明文不被 br 之类编码污染
- 副本头部自动注入 `X-ReqTap-Forwarded-From <原 url>`、`X-ReqTap-Response-Status <state码>`，并携带用户配置的自定义头

**典型用法 —— 一个规则两种动作并存**：

```jsonc
{
  "name": "敏感接口审计",
  "enabled": true,
  "match": { "type": "url_contains", "value": "/api/login" },
  "action": "modify_response",
  "modify_response": { "body_replace": [ { "match": "\"debug\":true", "replace": "\"debug\":false" } ] },
  "forward": {
    "url": "http://audit.local/login-event",
    "method": "POST",
    "headers": { "X-Audit": "reqtap" },
    "include_response": true,
    "response_url": "http://audit.local/login-response"
  }
}
```

UI 上不需要在「执行动作」下拉里选「转发副本」—— 它在每条规则编辑页底部独立为一组开关：

- ☑ 附加：转发副本到自定义地址
  - 转发请求：`http://...`（必填；填了才会转发请求副本）
  - 转发响应：`http://...`（留空不转发响应；填了才把响应副本发出去）
  - 同时支持自定义 method、附加 headers

### forward 配置字段

| 字段 | 类型 | 说明 |
|---|---|---|
| `url` | string | 请求副本目标 URL（必填） |
| `method` | string | 副本 method，留空沿用原请求 |
| `headers` | `map<string,string>` | 副本请求头追加 / 覆盖 |
| `include_response` | bool | 旧兼容字段；新语义下响应是否转发由下方 `response_url` 是否为空决定 |
| `response_url` | string | 响应副本目标 URL，**留空不转发响应**；填了才把响应 POST 到此地址 |

---

## 各动作配置

### modify_request / modify_response

```jsonc
{
  "header_replace": { "Key": "Value" },        // 添加/覆盖请求（响应）头
  "header_remove":  ["Cookie"],                // 删除指定头
  "body_replace": [                           // 正则/字符串替换 body
    { "match": "\"vip\":0", "replace": "\"vip\":1", "is_regex": false }
  ]
}
```

> modify_response 会自动解压 gzip/deflate；入口处 Accept-Encoding 已强制为 gzip 以免除 br。

### mock

```jsonc
{
  "status_code": 200,
  "headers": { "Content-Type": "application/json" },
  "body": "{\"key\":\"value\"}"
}
```

### block

```jsonc
{ "status_code": 403, "body": "blocked by reqtap" }
```
（body 留空时默认 `{"blocked": true, "by": "reqtap"}`）

### redirect

```jsonc
{ "url": "https://new-host.com/path" }
```

---

## Web UI

| 区块 | 功能 |
|---|---|
| 顶部导航 | 流量 / 规则 / 设置 三个 Tab，附带运行状态指示灯 |
| 流量 Tab | 多规则搜索栏（OR + 排除语义，带 chip 反馈），列表粘性表头、方法 / 状态 / URL / 耗时、彩色标签（Mock/阻断/已拦截）；右侧详情面板含 General / Req headers / Req body / Resp headers / Resp body，右上方「复制 ▾」可复制 URL / 纯文本（带字段名）/ 原始 JSON |
| 规则 Tab | 规则列表（左侧色条按主动作区分、彩色徽章显示动作、转发标记），点击编辑、勾 toggle 启用、删除 |
| 设置 Tab | 代理 / API 地址、下载 CA 证书、安装说明 |
| 工具栏按钮 | 「实时推送」（WebSocket 推流，默认关闭节省开销）/ 刷新 / 清空 / 暂停 |

### 搜索语法（流量 Tab 上方搜索框）

多个 token 用空格 / 逗号 / 中文顿号分隔；**正向 token 之间为 OR**（任一命中即入选），`-` 开头为排除（命中则剔除）。

| 输入 | 含义 |
|---|---|
| `foo` | URL / 方法 / 状态中含 `foo` |
| `-foo` | 不含 `foo` |
| `method:GET` | 方法为 GET |
| `status:200` | 状态码 200 |
| `status:2xx` | 2xx 状态码 |
| `re:^/api` | URL/方法/状态/body 按正则匹配 |
| `-re:stats` | 不匹配正则 `stats` |
| `blocked` / `mocked` / `hooked` | 仅含对应标记条目 |
| `Cookie:token` | 请求/响应头中 key 含 Cookie 且 value 含 token |

例：`method:POST api -blocked` = POST 请求、含 api、且未被阻断。

---

## HTTP API

| Method | Path | 说明 |
|---|---|---|
| GET    | `/api/traffic`       | 获取流量列表 |
| DELETE | `/api/traffic`       | 清空流量 |
| GET    | `/api/traffic/{id}`  | 获取单条流量详情 |
| GET    | `/api/rules`         | 获取所有规则 |
| POST   | `/api/rules`         | 创建规则 |
| PUT    | `/api/rules/{id}`    | 更新规则 |
| DELETE | `/api/rules/{id}`    | 删除规则 |
| PUT    | `/api/rules/{id}/toggle` | 切换规则启用状态 |
| GET    | `/api/ca/download`   | 下载 CA 证书 (`reqtap-ca.crt`) |
| GET    | `/api/ca/crl`        | 获取 CA 签名的吊销列表 |
| GET    | `/api/status`        | 服务状态 |
| GET/PUT | `/api/settings`     | 查询 / 保存正文处理上限（MB） |
| WS     | `/api/ws`            | 流量实时推送 WebSocket |

### 副本请求头约定

forward 副本中由 ReqTap 自动注入的头：

| 头 | 含义 |
|---|---|
| `X-ReqTap-Forwarded-From` | 原始请求 URL（请求副本 / 响应副本都带） |
| `X-ReqTap-Response-Status` | 原始响应状态码（仅响应副本带） |
| `X-ReqTap: mocked` / `blocked` | mock / block 自身回客户端时携带 |

---

## 规则示例集

### 例 1：把客户端版本号改成 VIP

```json
{
  "name": "改 VIP",
  "enabled": true,
  "match": { "type": "url_contains", "value": "/api/user/info" },
  "action": "modify_response",
  "modify_response": {
    "body_replace": [ { "match": "\"vip\":0", "replace": "\"vip\":1" } ]
  }
}
```

### 例 2：临时阻断某域名

```json
{
  "name": "封禁 tracker",
  "enabled": true,
  "match": { "type": "url_contains", "value": "tracker.example.com" },
  "action": "block",
  "block": { "status_code": 403, "body": "" }
}
```

### 例 3：把请求转发到新接口

```json
{
  "name": "切环境",
  "enabled": true,
  "match": { "type": "url_exact", "value": "https://api.old.com/v1/users" },
  "action": "redirect",
  "redirect": { "url": "https://api.new.com/v1/users" }
}
```

### 例 4：自定义 Mock 一条假数据

```json
{
  "name": "假登录",
  "enabled": true,
  "match": { "type": "url_regex", "value": "/api/login$" },
  "action": "mock",
  "mock": { "status_code": 200, "headers": { "Content-Type": "application/json" }, "body": "{\"token\":\"fake-123\"}" }
}
```

### 例 5：审计登录流量，把请求与响应都发到日志服务

```json
{
  "name": "审计登录",
  "enabled": true,
  "match": { "type": "url_contains", "value": "/login" },
  "action": "modify_response",
  "forward": {
    "url": "http://audit.local/login-req",
    "method": "POST",
    "headers": { "X-Audit": "reqtap" },
    "response_url": "http://audit.local/login-resp"
  }
}
```

### 例 6：修改请求 header + 同时复制一份流量到监控

```json
{
  "name": "改 UA + 审计",
  "enabled": true,
  "match": { "type": "url_contains", "value": "/api/" },
  "action": "modify_request",
  "modify_request": {
    "header_replace": { "User-Agent": "ReqTap/1.0" }
  },
  "forward": { "url": "http://monitor.local/copy" }
}
```

---

## 配置与默认值

`config/config.go` 内固定默认值（暂未配置文件化，按需修改源码重新编译）：

| 项 | 默认值 | 含义 |
|---|---|---|
| `ProxyAddr` | `127.0.0.1:9090` | 系统代理端口 |
| `APIAddr`   | `127.0.0.1:9091` | Web UI + HTTP API 端口 |
| `CRLURL` | `http://127.0.0.1:9091/api/ca/crl` | CRL 地址，可用环境变量 `REQTAP_CRL_URL` 覆盖 |
| `MaxBodySize` | 10 MB | 单次 body 读取上限 |
| 正文处理上限 | 5 MB（可在 UI 设置为 1–256 MB） | 超过上限的请求/响应正文跳过 Hook 处理；响应仍完整流式转发 |
| `MaxTrafficEntries` | 1000 | 流量列表最多保留条数 |
| `TrafficPushInterval` | 100 ms | WebSocket 批量推送间隔 |

---

## 项目结构

```
reqtap/
├── main.go              # 入口
├── config/              # 配置
├── proxy/               # 代理核心（HTTP / HTTPS / MITM）
│   ├── proxy.go         #  HTTP 转发 + 共享 upstreamTransport
│   └── https.go         #  HTTPS CONNECT + TLS 拦截
├── cert/                # CA 自签 + 按域名签发 + 缓存
├── hook/                # 规则引擎
│   └── engine.go        #  ProcessRequest / ProcessResponse + forward 副本
├── store/               # 流量存储 / 规则持久化 / WebSocket 监听
├── api/                 # Web API + WebSocket
├── ui/                  # 前端（HTML / JS / CSS）
├── scripts/             # 辅助脚本
│   └── webhook.py       #  接收 forward 副本的临时接收端
├── verify.ps1           # 一键验证脚本（导/卸 CA + 端到端验证）
├── bench/               # 临时压测代码（build tag ignore，不影响产物）
└── data/                # 运行时数据
    ├── rules.json       # 规则持久化
    └── ca/              # CA 证书
        ├── ca.crt       # CA 证书
        ├── ca.key       # CA 私钥
        └── certificates.json # 签发证书序列号与撤销状态
```

---

## 性能

- 单个共享上游 `http.Transport`，连接池 / TLS session cache 复用
- 50 并发 × 200 请求持续压测（本地 TLS 上游、4KB body）：≈ **8000–10000 QPS、p50 ~5 ms、p99 ~25 ms**
- WebSocket 实时推送默认关闭；不连时 `Add` 零成本

---

## 安全提示

- ReqTap 安装的 CA 证书拥有为任意域名签发证书的能力，**请勿在不可控环境长期留信**
- `verify.ps1` 提供卸载旧 Reqtab CA + 安装新 ReqTap CA 的能力；停用工具时建议手动从受信根删除
- 代理只监听 127.0.0.1，不对外暴露
- Brotli (`Content-Encoding: br`) 上游响应：强制 `Accept-Encoding: gzip` 规避处理，保证监听/转发均为明文

---

## 已知限制

| 限制 | 说明 |
|---|---|
| HTTP/2 over TLS | 转发端支持（`ForceAttemptHTTP2: true`），但 MITM 与代理客户端协议仅 HTTP/1.1 |
| 嗅探式 upstream 流量（如 SOCKS5） | 仅支持 HTTP/HTTPS，不支持 SOCKS5/SS 等其它代理协议 |
| 超过正文处理上限的 body | 跳过 Hook 引擎；请求/响应仍完整转发，不可改写或完整记录 |
| HTTPS 上游使用客户端证书认证 | 暂未支持客户端证书配置 |

---

## 附：测试用的 webhook 接收端

`scripts/webhook.py` —— 一个临时 HTTP 接收器，打印每次收到的 method/url/headers/body，便于你调试 forward 配置：

```bash
python -u scripts/webhook.py          # 默认监听 127.0.0.1:9999
python -u scripts/webhook.py 8080     # 自定义端口
```

`-u` 强制无缓冲，避免等一会才看到输出。

---

## 文档路线（拟）

- [x] README（当前文档）
- [x] DEVELOPMENT_PLAN.md（最初设计草案，可参考历史思路）
- [ ] 卸载 CA GUI 工具
- [ ] 多目标 forward / 去重 / 采样（1-to-N 与 packet sampling）
- [ ] 规则导入导出 (UI)

---

<div align="center">

**ReqTap** —— 把网页调试的每个请求，像网络分流头一样「取一杯出来看看」。

</div>