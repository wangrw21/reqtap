# ReqTap 开发计划

> 类似 Whistle / Reqable 等工具 的 HTTPS 代理拦截器 | 语言: Go | 目标路径: `X:\demo\reqtab`

---

## 一、项目目标

实现一个本地 HTTP/HTTPS 代理工具，支持：
- HTTP/HTTPS 请求拦截与转发
- 基于规则的请求/响应修改（Hook）
- Mock 接口返回
- Web UI 实时查看流量
- 规则持久化与热更新

---

## 二、技术架构

```
┌─────────────────────────────────────────────────────┐
│                    客户端浏览器                        │
└──────────────────────┬──────────────────────────────┘
                       │ 配置系统代理 localhost:9090
                       ▼
┌─────────────────────────────────────────────────────┐
│                  Proxy Server (Go)                    │
│  ┌───────────┐  ┌──────────┐  ┌──────────────────┐  │
│  │ HTTP处理  │  │HTTPS MITM│  │  WebSocket推送   │  │
│  └─────┬─────┘  └────┬─────┘  └────────┬─────────┘  │
│        │             │                  │            │
│        ▼             ▼                  ▼            │
│  ┌─────────────────────────────────────────────┐    │
│  │              Hook 规则引擎                    │    │
│  │  URL匹配 → 规则链 → 执行动作 → 转发/拦截     │    │
│  └─────────────────────────────────────────────┘    │
│        │                                             │
│        ▼                                             │
│  ┌──────────────┐    ┌────────────────────────┐     │
│  │ CA证书管理   │    │  规则持久化 (JSON文件) │     │
│  └──────────────┘    └────────────────────────┘     │
└─────────────────────────────────────────────────────┘
                       │
                       ▼
              目标服务器 (Internet)
```

---

## 三、项目结构

```
X:\demo\reqtab\
├── go.mod
├── go.sum
├── main.go                     # 入口
├── config/
│   └── config.go               # 全局配置
├── proxy/
│   ├── proxy.go                # 代理核心
│   ├── http.go                 # HTTP 请求处理
│   ├── https.go                # HTTPS MITM 处理
│   ├── forward.go              # 请求转发
│   └── websocket.go            # WebSocket 支持
├── cert/
│   ├── ca.go                   # CA 证书生成与管理
│   └── cache.go                # 证书缓存
├── hook/
│   ├── engine.go               # Hook 引擎
│   ├── rule.go                 # 规则定义
│   ├── match.go                # 匹配逻辑
│   └── action.go               # 执行动作
├── store/
│   ├── traffic.go              # 流量存储
│   └── persistence.go          # 规则持久化
├── api/
│   ├── server.go               # Web API 服务
│   ├── handler.go              # HTTP 处理器
│   └── websocket.go            # WebSocket 推送
├── ui/                         # 前端静态文件
│   ├── index.html
│   ├── app.js
│   └── style.css
├── data/                       # 运行时数据
│   ├── rules.json              # 规则文件
│   └── ca/                     # CA 证书存储
└── README.md
```

---

## 四、开发阶段

### 阶段 1: 基础骨架 + CA 证书 (Day 1 上午)

**目标**: 项目可启动，CA 证书可生成

- [ ] 初始化 Go module
- [ ] 实现 CA 证书生成（自签根证书）
- [ ] 实现证书缓存（按域名签发）
- [ ] 实现基础代理结构体

**验收**: 运行后能在 `data/ca/` 下生成根证书文件

---

### 阶段 2: HTTP + HTTPS 代理 (Day 1 下午 - Day 2 上午)

**目标**: 能拦截 HTTP 和 HTTPS 请求

- [ ] HTTP 请求读取、转发、响应
- [ ] HTTPS CONNECT 隧道劫持
- [ ] TLS 握手 + 伪证书签发
- [ ] 解密后 HTTP 请求读取与转发
- [ ] 响应写回客户端

**验收**: 配置系统代理后，浏览器能正常访问 HTTP 和 HTTPS 网站

**⚠️ 注意点**:
- HTTPS 必须先从 CONNECT 请求中提取 Host（SNI）
- 证书 CN 和 SAN 必须匹配目标域名，否则浏览器报证书错误
- 响应写回后不能立即关闭连接（Keep-Alive 复用）
- 必须处理 `io.Copy` 的方向问题（客户端→服务端，服务端→客户端）

---

### 阶段 3: Hook 引擎 (Day 2)

**目标**: 能按规则修改/拦截请求和响应

- [ ] 规则数据结构定义
- [ ] URL 匹配（包含 / 正则 / 精确）
- [ ] Header 匹配
- [ ] 请求修改（URL 重定向、Header 增删改、Body 替换）
- [ ] 响应修改（Status Code、Header 增删改、Body 替换）
- [ ] Mock 返回（构造完整响应）
- [ ] 阻断请求（不转发，直接返回错误码）

**验收**: 配置规则后，匹配的请求被正确修改/拦截

**⚠️ 注意点**:
- Body 替换前必须检查 Content-Encoding（gzip/br 需要先解压）
- 修改 Body 后必须更新 Content-Length Header
- chunked encoding 需要特殊处理（要么解码后重新 chunked，要么改为 Content-Length）
- 规则匹配是顺序的，第一个匹配的规则生效后应决定是否继续匹配
- 大文件（>10MB）不应读入全部内存，应流式处理或跳过 Hook

---

### 阶段 4: 流量记录 + WebSocket 推送 (Day 3 上午)

**目标**: 实时记录所有请求并可推送到前端

- [ ] 流量数据结构定义
- [ ] 环形缓冲区存储（限制内存）
- [ ] WebSocket 服务端
- [ ] 新流量实时推送
- [ ] 历史流量查询 API

**验收**: 打开 Web UI 能看到实时滚动的请求列表

**⚠️ 注意点**:
- 流量存储必须有上限（如最近 1000 条），防止内存溢出
- WebSocket 推送需要 goroutine 管理，客户端断开时清理
- 推送频率过高时需要节流（如 100ms 批量推送一次）
- 敏感信息（Authorization Header）需要脱敏选项

---

### 阶段 5: 规则持久化 (Day 3 下午)

**目标**: 规则可保存、加载、热更新

- [ ] JSON 文件读写
- [ ] 启动时自动加载
- [ ] 文件变更监听（fsnotify）
- [ ] CRUD API

**验收**: 修改规则文件后自动生效，重启后规则保留

**⚠️ 注意点**:
- 文件读写需要加锁（sync.RWMutex）
- 热更新时旧规则正在匹配需要安全切换（原子替换）
- JSON 格式需要版本字段，便于后续升级兼容
- 文件损坏时需要有 fallback（使用默认空规则）

---

### 阶段 6: Web UI (Day 4 - Day 5)

**目标**: 可用的 Web 界面

- [ ] 流量列表页（实时滚动、搜索过滤、高亮 Hook）
- [ ] 请求详情页（URL、Method、Header、Body）
- [ ] 响应详情页（Status、Header、Body）
- [ ] 规则管理页（增删改查、开关、拖拽排序）
- [ ] 设置页（代理端口、CA 证书下载）

**验收**: 通过 Web UI 完成全部操作，无需命令行

**⚠️ 注意点**:
- Body 展示需要格式化（JSON 自动 pretty print）
- 大 Body 需要截断展示（如超过 500KB 显示"Body too large"）
- 需要支持暗色/亮色主题
- 前端资源需要 embed 到 Go 二进制中（`//go:embed`）

---

## 五、关键技术难点与注意事项

### 5.1 HTTPS MITM 核心流程

```
Client                      Proxy                         Target
  │                          │                              │
  │──── CONNECT host:443 ───▶│                              │
  │                          │──── TCP Connect ────────────▶│
  │                          │◄──── Connected ─────────────│
  │◄── 200 Connection Est ──│                              │
  │                          │                              │
  │──── TLS ClientHello ───▶│                              │
  │    (SNI: host)          │                              │
  │                          │                              │
  │    [Proxy 读取 SNI]     │                              │
  │    [为 host 签发证书]    │                              │
  │                          │                              │
  │◄── TLS ServerHello ─────│                              │
  │    (伪证书)              │                              │
  │                          │                              │
  │════ TLS Handshake ═════▶│                              │
  │                          │                              │
  │──── HTTP Request ──────▶│──── HTTP Request ──────────▶│
  │    (已解密)              │                              │
  │                          │◄──── HTTP Response ─────────│
  │◄── HTTP Response ──────│                              │
  │    (重新加密)            │                              │
```

### 5.2 必须处理的边界情况

| 问题 | 影响 | 解决方案 |
|------|------|----------|
| Content-Encoding: gzip | 无法直接修改响应体 | 先解压修改再压缩，或删除编码头 |
| Transfer-Encoding: chunked | Body 长度未知 | 解码为完整 Body 后统一用 Content-Length |
| HTTP/2 强制站点 | MITM 后协议不协商 | 降级为 HTTP/1.1 转发 |
| 大文件上传/下载 | 内存溢出 | 设置 Body 大小阈值，超过则流式转发不 Hook |
| 连接复用 (Keep-Alive) | 多个请求共用连接 | 按请求逐个读取处理，不关闭连接 |
| WebSocket 升级 | 无法按请求拦截 | 升级为双向流式转发，不做内容解析 |
| 证书链验证失败 | 浏览器警告 | 必须正确设置证书链（伪证书 → CA 根证书） |

### 5.3 性能注意事项

- 证书缓存用 `sync.Map`，避免重复生成
- 流量存储用环形缓冲区，限制最大条数
- WebSocket 推送做节流，避免前端卡顿
- 大 Body 不进入 Hook 引擎，直接流式转发
- 使用 `sync.Pool` 复用 buffer

### 5.4 安全注意事项

- 代理仅监听 `127.0.0.1`，不暴露到外网
- CA 私钥存储设置文件权限（仅所有者可读写）
- 不记录敏感 Header（如 Authorization）的原始值（可选脱敏）
- 规则文件路径不做用户输入拼接（防路径穿越）

---

## 六、API 设计

### 流量相关
```
GET    /api/traffic              获取流量列表（支持 ?limit=50&offset=0）
GET    /api/traffic/{id}         获取单条流量详情
DELETE /api/traffic              清空流量记录
WS     /api/ws                    WebSocket 实时推送
```

### 规则相关
```
GET    /api/rules                获取所有规则
POST   /api/rules                创建规则
PUT    /api/rules/{id}           更新规则
DELETE /api/rules/{id}           删除规则
PUT    /api/rules/{id}/toggle    切换规则开关
```

### 系统相关
```
GET    /api/status               代理状态
GET    /api/ca/download          下载 CA 证书
POST   /api/ca/regenerate        重新生成 CA
```

---

## 七、规则 JSON 格式

```json
{
  "version": "1.0",
  "rules": [
    {
      "id": "rule_001",
      "name": "修改用户信息接口",
      "enabled": true,
      "priority": 1,
      "match": {
        "type": "url_contains",
        "value": "/api/user/info"
      },
      "action": "modify_response",
      "config": {
        "response": {
          "body_replaces": [
            {
              "match": "\"vip\":0",
              "replace": "\"vip\":1",
              "is_regex": false
            }
          ]
        }
      }
    },
    {
      "id": "rule_002",
      "name": "Mock 配置接口",
      "enabled": true,
      "priority": 2,
      "match": {
        "type": "url_regex",
        "value": "/api/config.*"
      },
      "action": "mock",
      "config": {
        "status_code": 200,
        "headers": {
          "Content-Type": "application/json"
        },
        "body": "{\"feature_flag\": true}"
      }
    },
    {
      "id": "rule_003",
      "name": "阻断广告请求",
      "enabled": false,
      "priority": 3,
      "match": {
        "type": "url_contains",
        "value": "ads.example.com"
      },
      "action": "block",
      "config": {
        "status_code": 403,
        "body": ""
      }
    }
  ]
}
```

---

## 八、验收标准

- [ ] 配置系统代理后，HTTP 网站正常访问
- [ ] 安装 CA 证书后， HTTPS 网站正常访问（无证书警告）
- [ ] 配置 URL 包含规则，匹配请求的响应体被正确修改
- [ ] 配置 Mock 规则，匹配请求返回自定义数据
- [ ] 配置阻断规则，匹配请求返回 403
- [ ] Web UI 实时显示请求列表
- [ ] Web UI 可查看请求/响应详情
- [ ] Web UI 可增删改查规则
- [ ] 规则文件修改后自动生效
- [ ] 重启后规则和 CA 证书保留

---

## 九、时间估算

| 阶段 | 内容 | AI 编码时间 | 调试时间 |
|------|------|-------------|----------|
| 1 | 基础骨架 + CA | 30 min | 30 min |
| 2 | HTTP/HTTPS 代理 | 1h | 2h |
| 3 | Hook 引擎 | 1h | 2h |
| 4 | 流量记录 + WS | 30 min | 1h |
| 5 | 规则持久化 | 20 min | 30 min |
| 6 | Web UI | 2h | 3h |
| **合计** | | **5-6h** | **9-10h** |

> AI 主导开发总耗时约 **2-3 个工作日**（含调试）
