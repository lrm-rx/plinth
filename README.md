# Plinth

[![CI](https://github.com/lrm-rx/plinth/actions/workflows/ci.yml/badge.svg)](https://github.com/lrm-rx/plinth/actions/workflows/ci.yml)

简体中文 | [English](README.en-US.md)

Plinth（柱础，建筑立柱的底座）是一个可以直接用于业务开发的 Go 模块化后台管理框架。后端基于 Gin、GORM、Casbin 和 JWT，管理端使用 Vue 3，前后端分离部署：后端只提供 API，管理端构建产物由独立的静态服务器（如 Nginx）托管，不嵌入 Go 二进制。

它已经准备好后台项目最常见、也最容易重复造轮子的部分：用户与角色、按钮级 RBAC、权限策略自动同步、运行时系统配置、操作审计、任务队列、文件上传和 Docker 部署。你可以保留这些基础能力，把精力放在自己的业务模块上。

> 管理端提供两套实现：`master` 使用 Element Plus；[`naive-ui`](https://github.com/lrm-rx/plinth/tree/naive-ui) 分支使用 Naive UI。

## 界面预览

### master · Element Plus

| 登录 | 控制台 |
| --- | --- |
| ![Element Plus 登录页](docs/images/login-element-plus.png) | ![Element Plus 控制台](docs/images/admin-element-plus.png) |

<details>
<summary>查看 Element Plus 核心功能页面</summary>

| 用户管理 | 角色管理 |
| --- | --- |
| ![Element Plus 用户管理](docs/images/users-element-plus.png) | ![Element Plus 角色管理](docs/images/roles-element-plus.png) |

| 菜单与按钮权限 | 系统配置 |
| --- | --- |
| ![Element Plus 菜单管理](docs/images/menus-element-plus.png) | ![Element Plus 系统配置](docs/images/settings-element-plus.png) |

![Element Plus 操作日志](docs/images/operation-logs-element-plus.png)

</details>

### naive-ui · Naive UI

Naive UI 重构版位于 [`naive-ui`](https://github.com/lrm-rx/plinth/tree/naive-ui) 分支：

```bash
git switch naive-ui
```

| 登录 | 控制台 |
| --- | --- |
| ![Naive UI 登录页](docs/images/login-naive-ui.png) | ![Naive UI 控制台](docs/images/admin-naive-ui.png) |

<details>
<summary>查看 Naive UI 核心功能页面</summary>

| 用户管理 | 角色管理 |
| --- | --- |
| ![Naive UI 用户管理](docs/images/users-naive-ui.png) | ![Naive UI 角色管理](docs/images/roles-naive-ui.png) |

| 菜单与按钮权限 | 系统配置 |
| --- | --- |
| ![Naive UI 菜单管理](docs/images/menus-naive-ui.png) | ![Naive UI 系统配置](docs/images/settings-naive-ui.png) |

![Naive UI 操作日志](docs/images/operation-logs-naive-ui.png)

</details>

## 核心功能

- **认证与安全**：JWT 双令牌（access + refresh，刷新即轮换、可撤销）、Token 黑名单、密码 bcrypt 加密；登录带图形验证码（Redis 存储，多实例共享）、账号级失败锁定、按 IP 限流，并对不存在的用户名做等时 bcrypt 校验（防时序枚举）。
- **API 文档**：集成 Swagger UI（swaggo），启动后访问 `/swagger/index.html` 查看并调试全部接口。
- **RBAC 权限**：Casbin 路由鉴权，支持目录、菜单、按钮三级权限和路径参数匹配。
- **权限自动同步**：角色分配菜单后，根据菜单关联的 API 自动维护 Casbin Policy。
- **系统管理**：用户、角色、菜单、API 和运行时配置统一管理。
- **多租户**：平台/租户两级数据隔离（sys_api 接口字典为平台全局共享），平台超管统一管理租户，租户超管只能配置本租户的系统与权限。
- **操作审计**：记录操作人、模块、请求与响应、执行结果、来源 IP 和耗时，支持检索与清理。
- **配置与缓存**：系统配置持久化到数据库，并通过 Redis 缓存实现多实例即时生效。
- **任务系统**：基于 Asynq 的即时、延迟、唯一任务与 Cron 定时任务。
- **文件上传**：本地文件存储、日期目录、随机文件名、大小与 MIME 双重校验。
- **交付与部署**：前后端分离，后端支持 MySQL / PostgreSQL 和 Docker Compose。

## 技术栈

| 后端 | 前端 | 基础设施 |
| --- | --- | --- |
| Go · Gin · GORM · fx · Casbin · JWT | Vue 3 · Element Plus · Vite · Pinia | MySQL / PostgreSQL · Redis · Asynq · Docker |

## 3 分钟运行

### Docker Compose

需要提前安装 Git 和 Docker：

```bash
git clone git@github.com:lrm-rx/plinth.git
cd plinth/deployments

cp .env.example .env
cp ../configs/config.yaml.example config.yaml
docker compose up -d --build
```

启动后后端 API 监听 [http://localhost:8080](http://localhost:8080)。管理端前端不包含在后端镜像中，需另行构建并托管：本地可用 `npm run dev`（[http://localhost:5173](http://localhost:5173)，`/admin`、`/api` 已代理到后端）；生产环境将 `web/admin` 的构建产物部署到任意静态服务器（如 Nginx），并把 `server.allow_origins` 配置为前端域名。

默认管理员账号：`admin` / `admin123`。首次启动会自动创建数据表和基础权限数据，生产环境部署前请修改默认密码、数据库密码和 `jwt.secret`。

### 本地开发

需要 Go 1.21+、Node.js 20+、MySQL 8+ 或 PostgreSQL 14+，以及 Redis 6+。

```bash
git clone git@github.com:lrm-rx/plinth.git
cd plinth

cp configs/config.yaml.example configs/config.yaml
# 修改 configs/config.yaml 中的数据库、Redis 和 JWT 配置

# 终端 1：启动后端 API（默认 http://localhost:8080）
go run ./cmd/server

# 终端 2：启动管理端（默认 http://localhost:5173，/admin 与 /api 已代理到后端）
cd web/admin
npm ci
npm run dev
```

任务消费者和定时调度器按需独立启动：

```bash
go run ./cmd/worker
go run ./cmd/scheduler
```

## 开始写业务

应用通过 [Uber fx](https://github.com/uber-go/fx) 依赖注入装配：每个业务模块是一个 fx 模块，把自己依赖的服务/处理器构造函数交给 fx 管理，路由载体注册到统一的路由值分组。建议参考 `internal/module/api`（最简模块）创建自己的业务模块，并保持 Handler、Service、Repository 的职责边界。

一个业务模块通常包含三个文件（仿照 `internal/module/api`）：

```text
internal/module/<name>/
├── module.go     # Module() fx.Option：fx.Provide 各构造函数
├── router.go     # Router：持有注入的处理器，实现 Name/RegisterRoutes
└── handler/      # HTTP 处理器（构造函数接收注入的 Service）
```

路由载体只需实现 `server.Module`：

```go
type Module interface {
	Name() string
	RegisterRoutes(rg *gin.RouterGroup)
}
```

然后在 `cmd/server/main.go` 中把模块加进 fx 装配列表：

```go
fx.New(
	app.Core(),            // 基础设施：数据库/Redis/Casbin/缓存/存储/任务管理器
	repository.Module(),   // 仓储层
	server.EngineModule(), // 基础引擎（挂载全局中间件）
	admin.Module(),        // 后台管理模块
	api.Module(),          // 对外 API 模块
	yourmodule.Module(),   // 你的业务模块（模块内部把路由注册到引擎）
	// …入口特有的 fx.Invoke（迁移种子、HTTP 生命周期等）
).Run()
```

推荐在模块内部依次完成：

1. 在 `internal/module/<name>/handler` 与 `service` 中编写 Handler 和 Service，构造函数由 fx 注入依赖。
2. 在 `internal/model` 与 `internal/repository` 中补充模型和数据访问逻辑，并把新仓储加进 `repository.Module()`。
3. 将新模型加入迁移，并在需要时补充初始化数据。
4. 在管理端添加页面、路由、菜单和权限标识。
5. 为菜单关联 API，角色授权时会自动同步对应的 Casbin Policy。

## 项目结构

```text
plinth/
├── cmd/                    # server、worker、scheduler 入口（fx.Run 装配）
├── configs/                # 配置模板与 Casbin 模型
├── internal/
│   ├── app/                # 基础设施 fx 装配：日志/数据库/Redis/Casbin/缓存/存储/任务
│   ├── middleware/         # JWT、RBAC、日志、审计、CORS
│   ├── model/              # 数据模型
│   ├── module/             # admin、api 与业务模块（各模块自带 fx 装配）
│   ├── pkg/                # cache、setting、task、storage 等公共能力
│   ├── repository/         # 数据访问层（fx 统一提供仓储）
│   └── server/             # 基础引擎与中间件，模块路由注册入口
├── web/admin/              # Vue 3 管理端（独立构建与托管）
└── deployments/            # Dockerfile 与 Docker Compose
```

## 多租户说明

- **平台与租户**：`sys_tenant` 记录所有租户；`tenant_id = 0` 是内置“平台”租户
  （编码 `platform`），承载平台超级管理员（默认账号 `admin/admin123`）与租户管理能力。
- **数据隔离**：用户 / 角色 / 菜单 / 系统配置 / 操作日志均带 `tenant_id` 并在仓储层
  按当前请求租户自动过滤；用户名、角色编码、配置键改为“租户内唯一”
  （数据库使用 `(tenant_id, xxx)` 组合唯一索引）。`sys_api` 接口字典为平台全局
  共享只读，供各租户菜单复用。
- **两级管理员**：平台超管（平台租户 + `admin` 角色）拥有全部配置权限并可进入
  “租户管理”创建/编辑租户；租户超管（各租户自己的 `admin` 角色，初始账号
  `admin/admin123`，创建租户时自动生成）只能管理本租户的用户、角色与授权，
  无法读取或修改平台及其它租户的数据——请求携带的 token 与仓储过滤共同保证这一点。
- **平台给租户分配功能（菜单/模块白名单）**：平台在“租户管理 → 功能分配”里按
  平台模板菜单（目录/菜单/按钮）勾选分配给某租户；保存后该租户菜单库会收敛到
  勾选集合（祖先目录自动补齐，范围外的模板菜单与租户自定义菜单被移除并清理关联），
  租户超管角色绑定全集，租户内所有角色按各自剩余菜单重建 Casbin 策略——租户侧
  无法使用集合外功能。新建租户默认继承当前可分配全集（保持可用），由平台再收敛。
- **登录**：登录页租户下拉与 `tenant_code` 均为可选项。留空时系统自动匹配：
  默认按平台登录；平台无此账号且用户名全局唯一时自动进入对应租户；
  只有当“多个租户存在同名账号（含与平台账号同名）”而无法确定时，登录页才
  自动弹出候选租户让用户点选一次并自动重试——普通用户无需预判自己是否重名。
  下拉中的租户列表来自公开接口 `/api/tenants`（含平台租户），也可在“用户名”里
  用 `账号@租户编码` 显式指定（如 `admin@acme`）。
  返回的 JWT 携带 `tenant_id/tenant_code`，之后所有请求都在该租户内生效。
  Casbin 授权主体为 `租户ID:角色编码`，不同租户的同名角色互不影响。
- **新建租户（平台超管操作）**：自动复制平台菜单模板（跳过平台专属的“租户管理”
  子树）、创建租户超管角色与初始账号、生成租户默认系统配置并同步授权策略。
- **公开接口**：`/api/configs/public`、`/api/upload` 等无需登录的接口通过
  `tenant_code` 参数（或 `X-Tenant-Code` 头）识别所属租户，缺省为平台租户。

## 登录安全

登录接口 `POST /admin/login` 有三道相互独立的防线，由 `configs/config.yaml` 的 `login.*` 配置：

| 防线 | 维度 | 存储 | 默认值 |
| --- | --- | --- | --- |
| 图形验证码 | 每次登录请求 | Redis（5 分钟 TTL、一次有效、答错 5 次作废） | 开启 |
| 账号锁定 | 账号（换 IP 不会清零） | 数据库 `sys_user.login_fail_count` / `locked_until` | 连续 5 次失败锁 30 分钟 |
| IP 限流 | 来源 IP | Redis 固定窗口 | 20 次 / 60 秒（登录与验证码接口） |

- 前端登录页先调 `GET /admin/captcha`，响应 `{enabled, captcha_id, image}`（`image` 是 `data:image/png;base64,...`）；登录时携带 `captcha_id` / `captcha_code`。`login.captcha_enabled: false` 时该接口返回 `{enabled:false}`，登录无需这两个字段。
- 验证码校验通过即消费（一次有效）；缺失、错误、过期或已使用返回业务码 `20005`，前端应换一张并让用户重输。
- 账号被锁定期间仍会校验密码：密码正确可直接登录并解除锁定（避免攻击者用错误密码把合法用户锁死）；密码错误则继续拒绝，返回业务码 `20006`，不增加失败计数、不延长锁定时长。
- 用户名不存在时同样执行一次 bcrypt 比较，使「用户名不存在」与「密码错误」的响应耗时接近，防止通过响应时间枚举用户名。
- **密码强度**：创建用户 / 修改密码时校验（与 gva 相同规则）——8~18 个字符、不能包含中文、数字/字母/符号至少两类；登录时不校验强度，避免历史弱密码账号被直接挡在门外。
- 部署在 Nginx / Traefik 等反向代理之后时，请在 `server.trusted_proxies` 中填写代理的 IP 或 CIDR；否则 `ClientIP` 会取代理地址（限流会误伤所有人），或（gin 默认行为）被 `X-Forwarded-For` 伪造。
- 多实例部署无需会话粘滞：验证码与 IP 限流在 Redis，账号锁在数据库，所有实例共享同一份状态。

## 双令牌与刷新

- `POST /admin/login` 返回 `token`（access token，`jwt.expire` 秒，默认 2 小时）、`refresh_token`（`jwt.refresh_expire` 秒，默认 7 天）、`expires_at`、`refresh_expires_at`。
- 业务接口只接受 `Authorization: Bearer <access token>`；`/admin/refresh` 只接受 refresh token，可用 JSON body `{"refresh_token":"..."}` 或 `Authorization: Bearer <refreshToken>`。
- `POST /admin/refresh` 换发新的一对令牌，**旧 refresh token 立即作废**：用 Redis `SET NX` 原子消费，并发重放只有一个请求能成功；已登出拉黑、已过期、用户被禁用或 `token_version` 不匹配的 refresh token 都会被拒绝。
- `POST /admin/logout` 同时拉黑 access 与 refresh；refresh token 由前端放在 `X-Refresh-Token` 头（或 body 的 `refresh_token` 字段）。
- 修改密码 / 禁用用户 / 改角色会使 `token_version` 变化，旧的 access 与 refresh 立即失效。
- 前端 `utils/request.ts` 在收到 401 时自动用 refresh token 换发并重放原请求（并发的多个 401 只刷新一次）；刷新失败才清空登录态并跳回登录页。
- 升级前签发的旧 access token 没有 `token_type` 字段，仍按 access 处理，不会在升级瞬间把所有在线会话踢下线。

## 多租户 / 单租户模式

默认开启多租户模式；可用环境变量 `TENANCY_ENABLED=false`（或配置文件 `tenancy.enabled: false`）切换为单租户模式，**环境变量优先于配置文件**：

```bash
TENANCY_ENABLED=false ./server
```

| 行为 | 多租户（默认） | 单租户（`TENANCY_ENABLED=false`） |
| --- | --- | --- |
| 登录 | 支持 `tenant_code` / 同名账号选择租户 | 忽略 `tenant_code` 与 `账号@租户` 写法，固定登录平台租户(0) |
| 数据归属 | 按 `tenant_id` 隔离 | 全部落在 `tenant_id = 0`（仓储过滤仍照常执行） |
| 租户管理接口 `/admin/tenants*` | 注册 | 不注册（404） |
| 公开接口 `/api/tenants` | 返回所有启用租户 | 只返回平台租户一项；登录页自动隐藏租户下拉 |
| 公开接口 `/api/configs/public`、`/api/upload` | 按 `tenant_code` / `X-Tenant-Code` 解析 | 固定读平台租户 |

说明：该开关只改变运行时是否启用多租户，**不会删除**已有的 `tenant_id > 0` 数据；从多租户切到单租户后这些数据对系统不可见（但仍保留在库中）。取值只接受 `true` / `false`，其它值启动即报错。

## API 文档（Swagger）

- 启动服务后访问 `http://localhost:8080/swagger/index.html`（规范 JSON：`/swagger/doc.json`）。
- 先 `POST /admin/login` 拿到 `token`，点右上角 **Authorize** 填 `Bearer {token}` 即可调试带权限的接口（对应注解里的 `BearerAuth`）。
- 注解写在 `internal/module/{admin,api}/handler/*.go` 的方法注释里，由 `swag` 生成到 `docs/`。改完接口注解后重新生成：

```bash
go run github.com/swaggo/swag/cmd/swag@v1.16.6 init -g cmd/server/main.go -o docs --parseInternal
```

- Swagger 路由 `/swagger/*any` 是公开的；生产环境如不想暴露，在反向代理层屏蔽 `/swagger` 即可。

## 质量检查

GitHub Actions 会执行以下检查：

```bash
go test ./...
go vet ./...
golangci-lint run
npm run build --prefix web/admin
```

## 致谢

感谢 [Gin](https://gin-gonic.com/)、[GORM](https://gorm.io/)、[Casbin](https://casbin.org/)、[Vue](https://vuejs.org/)、[Element Plus](https://element-plus.org/) 以及 [Naive UI](https://www.naiveui.com/) 等开源项目。`naive-ui` 分支的界面重构建立在 Naive UI 之上。

如果 Plinth 对你有帮助，欢迎在 [GitHub](https://github.com/lrm-rx/plinth) 点一个 Star，也欢迎提交 Issue 和 Pull Request。
