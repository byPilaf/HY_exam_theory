# AGENTS.md — `exam-theory`（独立理论考核与练习系统）

> 本文档为 `exam-theory` 新项目的架构交接与开发约定，供后续会话与开发者直接上手使用。
> 源业务参考仓库：`C:\Users\by\Desktop\Object\HY\exam_platform`（`fly_v2` 分支，仅作逻辑与算法迁出参考，新项目完全独立演进）。

---

## 1. 项目定位与双模式目标

`exam-theory` 是一个**通用理论在线考核与刷题练习系统**，基于原平台的理论考核模块抽离并重构：

- **简化考核模型**：取消原平台的“考核课目 / 训练科目映射 / 综合实操评定规则快照”等复杂概念。新项目采用极简主链路：**创建考核基础信息 → 直接绑定一张试卷（冻结快照）→ 配置考生名单 → 生成二维码扫码直考**。
- **双运行模式（架构预留，分阶段落地）**：
  1. **阶段一（当前基础）：独立服务模式（`standalone`）** — 自带账号登录、人员管理、题库/试卷/考核管理、二维码扫码直考、理论练习与成绩导出，可开箱独立部署。
  2. **阶段二（后续扩展）：组件集成模式（`component`）** — 保持独立服务（或可按需以 Go Package 嵌入），通过可插拔的认证适配器（SSO Ticket / 外部 JWT 互信）、人员懒同步/推送 API、成绩 Webhook 回调、以及前端 `embed=1` 无壳嵌入（iframe + `postMessage`）接入宿主系统。

> **核心开发原则**：第一阶段虽只实现独立模式，但代码结构与表字段必须按“双模式预留”落地，避免阶段二推倒重写。

---

## 2. 技术栈与硬性约定

| 维度 | 约定 |
| :--- | :--- |
| **Go 版本** | `go 1.20`（与 `exam_platform` 保持一致） |
| **Go Module** | `exam-theory`（或按实际 Git 仓库路径调整） |
| **Web 框架** | Gin（`github.com/gin-gonic/gin`） |
| **配置与日志** | Viper + pflag（YAML），Zap 日志 |
| **前端定位** | **不做正式业务前端**（由专门前端同学开发）；本仓库聚焦 Go 后端 API、OpenAPI 3.0 文档（`docs/apifox/exam-theory.openapi.json`，配套 `sync_apifox.mjs` 同步 Apifox），提供零构建联调测试页（`/debug`，`release` 模式默认关闭） |
| **数据表前缀** | 所有表名**统一以 `exam_theory_` 开头** |
| **主键规范** | 所有表主键统一为 **UUID**（由 Go 应用层 `github.com/google/uuid` 生成，不依赖数据库自增或 `gen_random_uuid()`） |
| **目标数据库** | **PostgreSQL 14**、**OpenGauss 6.0.6**（PG 兼容模式）；预留小概率兼容 **MySQL 8** 的能力 |
| **代码与库表注释** | 中文注释；**所有结构体/接口、结构体字段、导出方法/函数必须带清晰中文注释**，新增表或字段时同步维护 `internal/db/schema_comments.go` 中的数据库表注释与字段注释（`COMMENT ON TABLE/COLUMN`） |

---

## 3. 数据库访问选型与跨库规范（重点）

新项目**不再沿用**原项目手写 `sqlx` + 拼接 `$1/$2` 占位符 + 全局单例 `db.DB` 的写法，推荐采用 **GORM v2（`gorm.io/gorm v1.25.x`）+ Repository 依赖注入**。

### 3.1 驱动与 OpenGauss 6.0.6 兼容策略
- **PostgreSQL 14 / OpenGauss 6.0.6**：使用 `gorm.io/driver/postgres`（v1.5.x），但底层连接建议显式传入 `lib/pq`（`sql.Open("postgres", dsn)`）并开启 `PreferSimpleProtocol: true`：
  - 原因：OpenGauss 6.0.6 对 `pgx/v5` 的认证协议（SHA256 变体）及扩展查询协议存在兼容风险，通过 `lib/pq` + `postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true})` 可同时稳稳连接 PG 14 与 OpenGauss 6.0.6。
- **MySQL（未来扩展）**：仅需根据配置切换 `gorm.io/driver/mysql`，Repository 层业务代码基本零改动。
- **禁止全局 `DB` 单例**：`*gorm.DB` 通过结构体依赖注入传递到 Repository / Service，便于单元测试和未来组件模式嵌入。

### 3.2 跨库铁律（同时兼容 PG 14 / OpenGauss 6.0.6 / MySQL）
1. **禁用 GORM `AutoMigrate` 执行生产 DDL**：OpenGauss 6.0.6 对 `AutoMigrate` 生成的部分探测 SQL 与 `ALTER COLUMN` 语法不兼容。建表与升级使用受控的初始化/版本化 DDL 脚本，列补齐通过查询 `information_schema.columns` 判断后执行，**禁止使用 `ALTER TABLE ... ADD COLUMN IF NOT EXISTS`**（OpenGauss 6 不支持）。后续为已有表新增字段时，须同步维护：`internal/model/*.go`、`internal/db/schema.go`（`CREATE TABLE` 与 `columnMigrations` 列表，通过 `AddColumnIfMissing` 幂等补列）以及 `internal/db/schema_comments.go`。
2. **UUID 列类型**：统一存为 `varchar(36)` 或 `char(36)`（三库完全一致，Go 侧用 `string` 或 `uuid.UUID` 封装均可；避免 MySQL 无原生 `uuid` 类型导致的差异）。
3. **JSON 列类型**：统一存为 `text`，在 Go 侧做 `json.Marshal/Unmarshal`，**不在 SQL 中使用 JSON 运算符**。
4. **时间与倒计时计算**：
   - 禁止在 SQL 中写 PG 专属函数：`TO_CHAR`、`EXTRACT(EPOCH FROM ...)`、`now() + interval '1 second'`、`::int`。
   - 时间列统一用 `timestamp` / `timestamptz`（Go `time.Time`），时间格式化全部在 Go 侧完成；倒计时以数据库 `CURRENT_TIMESTAMP` 为基准计算或统一由应用层写入 `deadline_at` 后对比数据库当前时间。
5. **并发控制与查询方言**：
   - 禁止使用 `pg_advisory_xact_lock`、`ON CONFLICT`、`LATERAL`、`FILTER (WHERE)`、`ILIKE`。
   - 并发互斥统一使用标准事务行锁 `clause.Locking{Strength: "UPDATE"}`（`SELECT ... FOR UPDATE`）；幂等写入统一“锁行 → 先查后插/改”；模糊搜索统一使用 `LOWER(col) LIKE ? ESCAPE '!'`（配合 `repo.LikePattern` 转义 `%`/`_`/`!`，三库行为完全一致）。
6. **软删除与唯一性**：软删除使用 `delete_at`（允许为空）；名称唯一性在事务内由应用层按 `delete_at IS NULL` 校验，不强依赖数据库部分唯一索引（兼容 MySQL）。

### 3.3 GORM v2 零值避坑铁律
为避免 Go 零值（`0` / `false` / `""`）在 GORM 中被静默忽略，所有 Repository 代码必须遵守：
1. **更新禁止裸调 `Updates(struct)`**：表单编辑统一用 `Select("col1", "col2", ...).Updates(struct)` 显式白名单；局部状态/清空操作用 `Update(col, val)` 或 `Updates(map[string]any{...})`（传 `map` 不会忽略零值和 `nil`）。
2. **查询禁止 `Where(struct)`**：一律写显式条件 `Where("is_open = ?", false)`。
3. **Model 禁止写 `gorm:"default:..."` 标签**：防止插入 `false`/`0` 时被默认值覆盖；默认值在 Go 侧显式赋值（DDL 可保留 `DEFAULT` 兜底）。
4. **指针克制使用**：DB Model 仅对真正允许 `NULL` 的列使用指针（如 `Score *float64`、`DeadlineAt *time.Time`、`UserAnswer *string`）；需要区分“未传”与“传零值”的指针仅放在 API 请求 DTO 中。

### 3.4 大事务与并发规范（`TxManager` + `context.Context` 透传）
- **统一事务管理（禁止层层透传 `tx *gorm.DB`）**：
  - 抽象 `TxManager.InTx(ctx, func(ctx context.Context) error)`，将事务句柄存入 `ctx`；若 `ctx` 已在事务中则直接复用外层事务（避免 OpenGauss 下无谓的 `SAVEPOINT` 嵌套）。
  - 所有 Repository 方法首参接收 `ctx context.Context`，内部统一通过 `r.db(ctx)` 获取当前事务或基础连接，杜绝在事务内误用非事务连接。
- **缩短持锁时间**：Excel 解析校验、图片落盘、随机抽题计算、Webhook 发送等耗时/IO 操作一律放在 `InTx` 之外，事务内只做纯 DB 读写。
- **批量操作**：批量插入统一用 `CreateInBatches(rows, 100)`；批量更新（如交卷判分）使用 `Where("... IN ?", ids).Updates(...)`，禁止在事务内循环逐条写库。
- **固定锁顺序**：涉及多表行锁（`clause.Locking{Strength: "UPDATE"}`）时保持固定顺序（如 `exam` → `participant` → `attempt`），防止死锁。

---

## 4. 架构设计：面向双模式的 4 个抽象接口

核心业务层（题库、试卷、考核、答题、练习）只依赖以下 4 个端口接口，具体实现按配置 `mode: standalone | component` 装配：

1. **`Authenticator`（认证与身份解析）**
   - 统一输出标准身份 `Principal`：
     ```go
     type Principal struct {
         UserID     string   // exam_theory_user.user_id (UUID)
         ExternalID string   // 宿主系统用户 ID（独立模式可空）
         IdentityNo string   // 跨系统唯一业务标识（如身份证号/工号，统一大写）
         Name       string   // 姓名
         DeptName   string   // 部门/单位名称
         Roles      []string // 标准角色：admin / manager / examinee
     }
     ```
   - 独立模式：`LocalJWTAuth`（内置账号密码登录 + JWT 签发）。
   - 组件模式（后续）：`SSOTicketAuth`（宿主后端换取一次性免登票据）或 `ExternalJWTAuth`（共享密钥/公钥并映射角色）。
2. **`UserDirectory`（人员来源）**
   - 独立模式：直接读写 `exam_theory_user`（支持 CRUD、Excel 批量导入、重置密码）。
   - 组件模式（后续）：支持 **JIT 懒同步**（首次登录自动 upsert 到 `exam_theory_user`）+ `/internal/users/sync` 批量推送接口。
3. **`ResultSink`（交卷/作废成绩通知）**
   - 独立模式：`NoopResultSink`（成绩仅落库与导出）。
   - 组件模式（后续）：`WebhookResultSink`（同事务写 Outbox，后台带签名重试推送）或进程内回调钩子。
4. **`FileStore`（题图与导出文件存储）**
   - 独立模式：本地磁盘 + `exam_theory_file` 表（支持按 Hash 去重）。
   - 组件模式（后续）：可替换对象存储或复用宿主文件服务。

---

## 5. 核心表结构规划（`exam_theory_*`）

所有表主键均为 UUID，时间字段统一 `create_at` / `update_at` / `delete_at`（不需要软删的明细/流水表可省 `delete_at`）。

| 表名 | 职责 | 关键字段说明 |
| :--- | :--- | :--- |
| `exam_theory_dept` | 精简版部门/单位树 | `dept_id(PK)`, `parent_id`, `dept_name`, `dept_sort` |
| `exam_theory_user` | 人员主表 / 组件镜像表 | `user_id(PK)`, `source('local'/'host')`, `external_id`, `identity_no`, `account`, `password_hash`, `name`, `dept_id`, `dept_name`, `role('admin'/'manager'/'examinee')`, `status`, `token_version` |
| `exam_theory_user_register` | 自助注册申请与审批表 | `register_id(PK)`, `account`, `identity_no`, `password_hash`, `name`, `dept_id`, `dept_name`, `role`, `audit_status(0待审/1通过/2驳回)`, `audit_remark`, `audit_user_id`, `audit_user_name`, `audit_at`, `created_user_id` |
| `exam_theory_file` | 题图等附件元数据 | `file_id(PK)`, `file_name`, `file_type`, `file_size`, `file_path`, `file_hash` |
| `exam_theory_bank` | 题库 | `bank_id(PK)`, `bank_name`, `bank_detail` |
| `exam_theory_knowledge` | 知识点 | `knowledge_id(PK)`, `bank_id`, `knowledge_name`, `knowledge_sort` |
| `exam_theory_question` | 试题 | `question_id(PK)`, `bank_id`, `question_type`, `knowledge_id`, `default_score`, `stem`, `image_file_id`, `question_options(text)`, `question_answer(text)`, `analysis` |
| `exam_theory_paper` | 试卷模板（固定/随机） | `paper_id(PK)`, `bank_id`, `paper_name`, `paper_detail`, `total_score`, `grade_scale`, `excellent_score`, `good_score`, `pass_score`, `duration_seconds`, `paper_mode` |
| `exam_theory_paper_question` | 固定卷题目明细 | `id(PK)`, `paper_id`, `question_id`, `score`, `question_sort` |
| `exam_theory_paper_rule` | 随机卷抽题规则 | `rule_id(PK)`, `paper_id`, `question_type`, `knowledge_ids(text)`, `default_scores(text)`, `pick_count`, `score_each`, `rule_sort` |
| `exam_theory_exam` | **独立考核场次（直绑试卷）** | `exam_id(PK)`, `title`, `description`, `paper_id`, `paper_snapshot(text)`, `entry_code(UK)`, `access_mode('whitelist'/'open')`, `start_at`, `end_at`, `is_open`, `auto_open_done`, `external_exam_id`, `callback_url` |
| `exam_theory_exam_participant` | **本场考生名单快照** | `participant_id(PK)`, `exam_id`, `user_id`, `identity_no`, `user_name`, `user_code`, `dept_name`, `external_user_id` |
| `exam_theory_attempt` | 正式考试答卷 | `attempt_id(PK)`, `exam_id`, `participant_id`, `user_id`, `status(1进行中/2已交卷/3已作废)`, `paper_snapshot(text，仅精简元数据)`, `total_score`, `question_count`, `start_at`, `deadline_at`, `submit_at`, `submit_type`, `score`, `level_code`, `void_reason`, `void_user`, `void_at` |
| `exam_theory_attempt_question` | 答卷题目与作答快照 | `id(PK)`, `attempt_id`, `question_id`, `question_sort`, `question_type`, `knowledge_name`, `stem`, `image_file_id`, `image_path`, `question_options(text)`, `question_answer(text)`, `analysis`, `score`, `user_answer(text)`, `answer_at`, `is_correct`, `got_score` |
| `exam_theory_practice` | 理论练习（刷题/模拟） | `practice_id(PK)`, `user_id`, `practice_type`, `status`, `bank_id`, `bank_name`, `paper_id`, `paper_name`, `grade_scale`, `pass_score`, `good_score`, `excellent_score`, `total_score`, `duration_seconds`, `question_count`, `answered_count`, `correct_count`, `requested_count`, `score`, `level_code`, `config(text)`, `start_at`, `deadline_at`, `finish_at` |
| `exam_theory_practice_question` | 理论练习题目明细 | `id(PK)`, `practice_id`, `question_id`, `question_sort`, `question_type`, `knowledge_name`, `stem`, `image_file_id`, `image_path`, `question_options(text)`, `question_answer(text)`, `analysis`, `score`, `user_answer(text)`, `answered`, `is_correct`, `got_score`, `answer_at` |

> **关键解耦点**：`exam_theory_exam_participant` 冗余保存考生姓名、考号、单位快照，历史答卷列表与导出全部只查 `exam_theory_*` 自有表，不依赖外部人员表；即使原人员改名/调动/删除，历史成绩单依然完整。

---

## 6. 新增核心流程：考核二维码扫码直考

1. **生成与管理**：
   - 创建 `exam_theory_exam` 时自动生成随机唯一 `entry_code`（12 位去易混字符短码）。
   - 考务端展示/下载二维码，内容默认指向前端 Query 路由：`https://<host>/exam/join?entry_code=<entry_code>`（支持自定义 `base_url` / `join_path`，不暴露内部 `exam_id`）。
   - 支持**刷新 `entry_code`**（旧二维码立即失效）。
2. **扫码进入与鉴权闭环**：
   - 用户扫码打开 `/exam/join?entry_code=<entry_code>`：
     - **未登录**：自动跳转登录页并携带回跳地址（组件模式则走 SSO/Ticket 静默登录），登录成功后自动回跳。
     - **已登录**：调用后端 `POST /api/student/theory/exam/resolve`（入参 `entry_code`）：
       1. 校验考核是否存在、`is_open` 状态以及 `start_at ~ end_at` 时间窗；
       2. 按 `Principal.UserID`（优先）或 `Principal.IdentityNo` 匹配 `exam_theory_exam_participant`；
       3. 若不在名单内：当 `access_mode == 'whitelist'`（默认）返回明确提示“您不在本场考核名单中”；当 `access_mode == 'open'` 时仅返回只读状态预览（不提前写库），待点击开考接口 `POST /api/student/theory/start` 且满足开考条件时再自动补录一条 participant 记录；
       4. 在名单内：
          - 未开考 → 返回考核基础信息（名称/时长/题量/总分），前端展示“开始考试”确认页；
          - 进行中（已有 `status=1` 答卷）→ 直接进入答题页并恢复已答题与剩余倒计时；
          - 已交卷（`status=2`）→ 展示交卷状态与成绩结果（**仅已交卷状态才下发标准答案与解析，进行中与已作废均严格隐藏**）。

---

## 7. 接口设计规范（贴近原项目 + 规范化精简）

接口风格与字段命名**尽量贴近原仓库** `exam_platform`（参考 `api/admin/theory/theory.go`、`api/admin/theory/practice.go` 与 `api-spec/theory.openapi.json`），便于现有前端页面平滑迁移；同时剔除原平台无用/强耦合字段，补充简化考核与二维码所需字段，并保持命名规范一致。

### 7.1 统一协议约定
- **响应信封**：沿用 `{code, message, error, data}`，`code = 1` 成功、`code = -1` 业务失败、`code = -2` 登录凭证无效/过期（见 `internal/api/response.go`；`error` 字段成功时省略，生产 `release` 模式隐藏底层错误详情并写入 Zap 日志）。
- **请求方式**：业务接口统一使用 `POST` + JSON Body（文件上传用 `multipart/form-data`，下载/健康检查/静态文件可用 `GET`），动作路径沿用 `add / edit / del / list / info / import / preview / start / answer / submit / finish / export`。
- **认证传递**：支持 `Authorization: Bearer <token>`、`Header: token`、以及 `Query: token`（兼容原前端与下载场景）。
- **字段命名**：全量 `snake_case`；时间字段统一输出 `YYYY-MM-DD HH:mm:ss`；分页入参统一 `{page, page_size}`，出参统一 `{list, total, page, page_size}`。

### 7.2 路由规划（对比原项目保留 / 精简 / 新增）
- **认证与文件**：
  - `POST /api/auth/login`、`POST /api/auth/register`、`POST /api/auth/dept/tree`、`GET /api/auth/me`、`POST /api/auth/password`
  - `POST /api/upload_file`（仅 `admin`/`manager`，题图上传，强制图片白名单与内容头校验，支持 `file_tip`）
- **人员管理（独立模式，仅 `admin` / `manager` 按需授权）**：
  - `POST /api/admin/user/add|edit|del|list|info|import|reset_password|status`
- **题库 / 知识点 / 试题 / 试卷（与原项目 `/admin/theory/*` 保持高度一致）**：
  - `POST /api/admin/theory/meta`
  - `POST /api/admin/theory/bank/add|edit|del|list|info|import`
  - `POST /api/admin/theory/knowledge/add|edit|del|list`
  - `POST /api/admin/theory/question/add|edit|del|list|info`
  - `POST /api/admin/theory/paper/add|edit|del|list|info|preview`
- **考核场次与二维码（取代原 `subject/*` 与 `exam/sync`，直绑试卷）**：
  - `POST /api/admin/theory/exam/add|edit|del|list|info`（基础信息 + `paper_id` + 时间窗 + `access_mode`）
  - `POST /api/admin/theory/exam/open`（开放/关闭开关）、`POST /api/admin/theory/exam/collect`（监考统一收卷）
  - `POST /api/admin/theory/exam/qrcode`（获取二维码链接/图片）、`POST /api/admin/theory/exam/refresh_code`（刷新 `entry_code` 作废旧码）
  - `POST /api/admin/theory/exam/participant/add|del|list|import`（配置本场考生名单）
- **答卷记录（沿用原项目，精简掉 `subject_id`/`subject_name`/`result_id`）**：
  - `POST /api/admin/theory/record/list|info|void|export`
- **学员端正式考试与扫码直考（沿用原 `/admin/student/theory/*`）**：
  - `POST /api/student/theory/meta`、`list`、`exam/resolve`（**新增：按 `entry_code` 校验并返回开考/恢复/成绩状态**）
  - `POST /api/student/theory/start`（入参由 `exam_paper_id` 精简为 `exam_id`）、`info`、`answer`、`submit`
- **学员端理论练习（与原项目保持一致）**：
  - `POST /api/student/theory/practice/options|knowledge|bank/start|mock/start|info|answer|finish|list`

> **明确裁剪项**：不再提供 `subject/list|bind|unbind`、`subject/train/bind|unbind`、`exam/sync` 接口；响应体中统一去掉 `subject_id`、`subject_name`、`exam_paper_id`、`result_id`、`exam_user_id`（统一为 `participant_id` / `user_id`）。

---

## 8. 原仓库可直接复用的资产清单

后续在新项目搭建骨架时，可直接从 `C:\Users\by\Desktop\Object\HY\exam_platform` 参考或迁移以下核心代码：

- **纯算法/无库依赖（近乎原样迁入）**：
  - `pkg/theory/question.go`（题型、选项、答案校验与判分）
  - `pkg/theory/paper.go`（固定卷/随机卷抽题、可行性检查、分数与等级评定）
  - `pkg/theory/importer.go`（Excel 题库导入解析）
  - `pkg/theory/theory_test.go`（单元测试）
- **业务逻辑参考（需去掉 `assess`/`common_subject`/`exam_user` 耦合，改接 GORM Repository）**：
  - `logic/theory_bank.go`、`logic/theory_paper.go`、`logic/theory_import.go`、`logic/theory_meta.go`
  - `logic/theory_practice.go`（改动极小）
  - `logic/theory_attempt.go`（保留开考抽题快照、单题保存、交卷判分、超时自动交卷协程、监考收卷、作废与导出；去掉 `theoryWriteBack` 改为调 `ResultSink`）
- **接口文档与契约参考**：
  - `api-spec/theory.openapi.json`（字段命名、请求/响应结构参考；本仓库输出独立精简后的 `api-spec/exam-theory.openapi.json` 交付前端同学）。

---

## 9. 建议的起步顺序（下个会话可直接执行）

1. 初始化 Go 1.20 项目目录结构（`cmd/server`、`internal/config`、`internal/db`、`internal/model`、`internal/repo`、`internal/service`、`internal/api`、`internal/auth`、`pkg/theory`）。
2. 搭建 GORM v2 数据库初始化（支持 PG 14 + OpenGauss 6.0.6 的 `lib/pq` 适配 + 受控 `exam_theory_*` 建表 DDL）。
3. 实现 `Authenticator`（先落 `LocalJWTAuth`）与 `exam_theory_user` 人员管理（含默认超管初始化、Excel 导入）。
4. 迁入 `pkg/theory` 及题库 / 知识点 / 试题（含 Excel 导入与题图上传）/ 试卷模块。
5. 实现简化版考核场次（直绑试卷 + 名单管理 + 二维码 `entry_code` 生成/刷新）与扫码直考、答题、超时自动交卷、监考收卷、作废与成绩导出。
6. 迁入理论练习模块（题库刷题 + 模拟练习），补齐单元测试与接口文档。
