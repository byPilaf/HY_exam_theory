# `exam-theory` 分步开发计划（Plan）

> 本文档规划 `exam-theory` 从基础框架到完整可用（独立模式 → 组件模式）的分阶段研发路线。
> 每个 Phase 均为独立可验收、可编译测试的里程碑；**独立服务模式（Phase 0–7）已全部完成并具备独立部署与前端联调交付条件**，Phase 8 作为组件集成扩展按需触发。

## 里程碑进度总览

| 阶段 | 主题 | 状态 | 核心交付物 |
| :--- | :--- | :---: | :--- |
| **Phase 0** | 基础框架与核心引擎 | ✅ 已完成 | 工程骨架、PG/OpenGauss 跨库 DDL 与注释、`TxManager`、`pkg/theory`、JWT 认证 |
| **Phase 1** | 人员管理与文件上传 | ✅ 已完成 | 自助注册审批、多级部门树、人员 CRUD/导入、SHA256 去重文件上传 |
| **Phase 2** | 题库、知识点与试题管理 | ✅ 已完成 | 4 种题型维护、引用保护、Excel 批量导入（含嵌入图片提取与整份回滚） |
| **Phase 3** | 试卷管理（固定/随机/预览） | ✅ 已完成 | `Cents` 精确计分校验、匈牙利算法随机抽题、试抽预览与同卷提示 |
| **Phase 4** | 考核场次、名单与二维码 | ✅ 已完成 | 直绑试卷冻结快照、到点自动开放、12 位短码二维码与刷新、双键考生名单 |
| **Phase 5** | 扫码直考、答题与成绩记录 | ✅ 已完成 | 扫码解析、幂等开考、单题保存、超时自动交卷、监考收卷、作废重考与导出 |
| **Phase 6** | 理论练习（刷题 + 模拟） | ✅ 已完成 | 题库刷题即时判分与解析、模拟考试统一判分评级、超时自动结算 |
| **Phase 7** | OpenAPI 文档与联调原型 | ✅ 已完成 | 80 路由 OpenAPI 3.0 文档、Apifox 同步脚本、3 套 Excel 模板、`/debug` 原型页 |
| **Phase 8** | 组件集成模式（`component`） | ⏳ 按需扩展 | 架构端口与表字段已预留，待确定具体宿主系统对接协议后启动，避免过早假设返工 |

---

## Phase 0：基础框架与核心引擎（已完成 ✅）

- [x] Go 1.20 工程初始化、`conf/dev.yaml`、Viper 配置与 Zap 日志
- [x] GORM v2 数据库层（PG 14 / OpenGauss 6.0.6 PG 兼容模式 `lib/pq` 适配）+ `TxManager` Context 透传事务
- [x] 16 张 `exam_theory_*` 表受控建表 DDL、幂等增量补列及数据库表/字段 `COMMENT ON` 自动同步
- [x] 全部 Model 结构体、双模式核心端口（`Authenticator` / `ResultSink` / `FileStore`）及中文字段/方法注释
- [x] 迁入 `pkg/theory`（题型规范化、判分、固定/随机抽题、Excel 行解析与单元测试）
- [x] 独立模式 JWT 认证中间件、默认超管初始化、`/health`、`/api/auth/login`、`/api/auth/me`

---

## Phase 1：人员管理与文件上传（独立模式底座，已完成 ✅）

**目标**：打通独立系统的基础账号运维与题图上传能力。

- [x] **个人密码修改与自助注册**：
  - `POST /api/auth/password`（校验原密码，更新 bcrypt 哈希）
  - `POST /api/auth/register`（公开自助注册，仅提交待审核申请，支持驳回后覆盖重提；登录时密码匹配则提示审核中/驳回原因）
- [x] **人员管理与注册审批（仅 `admin` / `manager`）**：
  - `POST /api/admin/user/add`（新增人员：账号/证件号唯一校验、角色校验、密码加密）
  - `POST /api/admin/user/edit`（显式 `Select` 白名单更新姓名、部门、证件号、角色、状态）
  - `POST /api/admin/user/del`（软删除，禁止删除当前登录人或最后一个管理员）
  - `POST /api/admin/user/list`（支持按关键字、部门、角色、状态筛选与分页）
  - `POST /api/admin/user/info`
  - `POST /api/admin/user/status`（启用/停用切换）
  - `POST /api/admin/user/reset_password`（管理员重置密码）
  - `POST /api/admin/user/import`（Excel 批量导入人员，全量校验通过再事务写入）
  - `POST /api/admin/user/register/list|approve|reject`（自助注册审批列表、加行锁审批通过创建正式账号、驳回必填原因）
- [x] **精简版部门树管理**：
  - `POST /api/auth/dept/tree`（公开部门树，供自助注册下拉选择）
  - `POST /api/admin/dept/{tree,add,edit,del}`（多级部门树管理、防成环校验、改名同步冗余 `dept_name`、子部门/人员删除保护）
- [x] **文件上传**：
  - `POST /api/upload_file`（支持 `file_tip` 子目录，SHA256 去重写入 `exam_theory_file`，返回 `file_id` 与 `file_path`）
- [x] **验收标准**：能用管理员登录、新增/导入考生账号、停用/启用账号、上传试题图片并通过静态路径访问。

---

## Phase 2：题库、知识点与试题管理（含 Excel 导入，已完成 ✅）

**目标**：完成理论考核的内容资产管理，接口风格贴近原项目。

- [x] **元数据**：`POST /api/admin/theory/meta`（题型、评定制、组卷模式、答卷状态等字典）
- [x] **题库管理**：`POST /api/admin/theory/bank/add|edit|del|list|info`
  - 同名校验（软删过滤）；被试卷引用时禁止删除；列表/详情返回题量与试卷数统计
- [x] **知识点管理**：`POST /api/admin/theory/knowledge/add|edit|del|list`
  - 同题库内名称唯一；被随机卷规则引用时禁止删除；删除时清理试题 `knowledge_id`
- [x] **试题管理**：`POST /api/admin/theory/question/add|edit|del|list|info`
  - 复用 `pkg/theory.NormalizeQuestion` 校验；关联题图 `image_path` 展示；被固定卷引用或导致随机卷题量不足时禁止删除
- [x] **题库 Excel 批量导入**：`POST /api/admin/theory/bank/import`（及模板下载 `GET /api/admin/theory/bank/import/template`）
  - 参考原项目 `logic/theory_import.go`：支持自动建题库或导入已有题库、自动建知识点、提取单元格嵌入图片并去重落盘、任意行报错整份回滚并返回逐行原因
- [x] **验收标准**：手工录入与 Excel 批量导入 4 种题型均正常，删除引用保护生效。

---

## Phase 3：试卷管理（固定卷 + 随机卷 + 预览，已完成 ✅）

**目标**：完成试卷模板组装、可行性校验与预览。

- [x] **试卷管理**：`POST /api/admin/theory/paper/add|edit|del|list|info`
  - 复用 `pkg/theory.ValidatePaper` 校验总分、分数线与题分和
  - 固定卷：校验试题均属于所选题库并保存 `exam_theory_paper_question`
  - 随机卷：基于题库题池调用 `pkg/theory.Draw(..., nil)` 校验规则可抽取性，保存 `exam_theory_paper_rule`
  - 删除校验：已被未删除考核引用时给出提示或限制
- [x] **试卷预览**：`POST /api/admin/theory/paper/preview`
  - 固定卷按序返回完整题目；随机卷按规则试抽一份完整预览卷（含同卷提示）
- [x] **验收标准**：固定卷、随机卷均可创建、编辑、预览，题量不足或总分不匹配时拦截清晰。

---

## Phase 4：简化版考核场次、考生名单与二维码（已完成 ✅）

**目标**：落地去科目化的极简考核模型，支持扫码入口生成与刷新。

- [x] **考核场次管理**：`POST /api/admin/theory/exam/add|edit|del|list|info`
  - 创建时直绑 `paper_id`，事务内冻结试卷与题池快照至 `paper_snapshot`，自动生成唯一 `entry_code`
  - 已有进行中或已交卷答卷时，禁止更换 `paper_id` 或删除考核
- [x] **开放开关**：`POST /api/admin/theory/exam/open`（切换 `is_open`）
- [x] **二维码管理**：
  - `POST /api/admin/theory/exam/qrcode`（返回扫码直达 Query 链接 `/exam/join?entry_code=<entry_code>` 及二维码 PNG Base64，另提供 `GET /api/admin/theory/exam/qrcode/image` 直接返回 PNG 图片）
  - `POST /api/admin/theory/exam/refresh_code`（重新生成 `entry_code`，旧二维码立即失效）
- [x] **考生名单快照**：`POST /api/admin/theory/exam/participant/add|del|list|import`（及模板下载 `GET /api/admin/theory/exam/participant/import/template`）
  - 支持从 `exam_theory_user` 勾选加入、支持手工录入与 Excel 导入名单（自动快照 `identity_no` / `user_name` / `user_code` / `dept_name` 并按证件号自动关联系统账号）
  - 移除考生时拦截已交卷考生，并联动清理未结束答卷
- [x] **验收标准**：3 步建完一场考核（基本信息 + 选试卷 + 配名单），可生成和刷新二维码。

---

## Phase 5：扫码直考、在线答题、自动交卷与成绩记录（已完成 ✅）

**目标**：跑通考生从扫码到交卷评分、以及考务监考与成绩导出的完整闭环。

- [x] **学员端扫码直考与考试列表**：
  - `POST /api/student/theory/meta`
  - `POST /api/student/theory/exam/resolve`（按 `entry_code` 校验场次状态/时间窗/名单归属；`whitelist` 模式拦截非名单人员，`open` 模式只读预览并延迟至开考时自动补录；返回“待开考 / 进行中 / 已交卷”状态）
  - `POST /api/student/theory/list`（返回当前登录人可参加的考核列表与当前答卷状态）
- [x] **开考、答题与交卷**：
  - `POST /api/student/theory/start`（行锁 `exam` → `participant` → `attempt`，幂等返回进行中答卷或从冻结快照抽题建卷，`CreateInBatches` 写入题目）
  - `POST /api/student/theory/info`（返回答卷信息、剩余秒数、题目与已作答内容；未交卷前不返回标准答案与解析）
  - `POST /api/student/theory/answer`（单题保存作答，复用 `pkg/theory.NormalizeUserAnswer`）
  - `POST /api/student/theory/submit`（事务内锁答卷 → `pkg/theory.Grade` 判分 → 批量更新题目对错与得分 → 写入总分与 `level_code` → 事务外调用 `ResultSink`）
- [x] **后台超时自动交卷**：
  - 启动后台定时协程扫描 `status = 1 AND deadline_at <= CURRENT_TIMESTAMP` 的答卷并自动交卷结算
- [x] **考务监考与记录导出**：
  - `POST /api/admin/theory/exam/collect`（一键强制收卷本场所有进行中答卷）
  - `POST /api/admin/theory/record/list|info|void|export`（答卷列表筛选分页、逐题详情查看、作废重考、Excel 成绩单导出，另兼容 `GET /api/admin/theory/record/export`）
- [x] **验收标准**：扫码 → 登录 → 开考 → 断网重连恢复答题 → 交卷/超时自动交卷/监考收卷 → 作废重考 → 导出成绩全链路跑通。

---

## Phase 6：理论练习（题库刷题 + 模拟练习，已完成 ✅）

**目标**：提供学员个人自主练习能力，与正式考核完全隔离。

- [x] `POST /api/student/theory/practice/options`（可选题库与模拟试卷列表）
- [x] `POST /api/student/theory/practice/knowledge`（题库知识点与题量）
- [x] `POST /api/student/theory/practice/bank/start`（按题型/知识点/题量发起题库练习）
- [x] `POST /api/student/theory/practice/mock/start`（按试卷模板发起模拟考试）
- [x] `POST /api/student/theory/practice/info|answer|finish|list`
  - 题库练习每题提交即时判分并返回标准答案与解析
  - 模拟练习交卷后统一判分、评级并展示解析；支持超时自动结算
- [x] **验收标准**：题库刷题与模拟考独立运行，不影响正式考核数据。

---

## Phase 7：OpenAPI 接口文档与轻量级联调测试页（已完成 ✅）

**目标**：面向专门的前端同学交付清晰、可直接导入（Apifox / Swagger / Postman）的接口契约文档，以及可选的轻量联调页（不做正式业务前端）。

- [x] 输出规范的 OpenAPI 3.0 文档（`docs/apifox/exam-theory.openapi.json`，附 `docs/apifox/sync_apifox.mjs` 一键同步脚本），覆盖全部 80 个接口与 62 个 Schema 的请求/响应示例、字段注释、状态码与错误说明
- [x] 提供 Excel 导入模板下载（人员导入模板 `/api/admin/user/import/template`、题库导入模板 `/api/admin/theory/bank/import/template`、考生名单导入模板 `/api/admin/theory/exam/participant/import/template`）
- [x] 提供零构建单文件接口调试/联调原型页（`static/debug/index.html`，访问 `/debug`），支持登录注册审批、人员部门、题库试卷、考核二维码、在线答题、成绩导出与理论练习全链路自测

---

## Phase 8（按需扩展 · 暂缓）：组件集成模式（`mode: component`）

**目标**：在不动核心业务代码的前提下，通过端口适配器接入外部宿主系统。

**触发条件**：待确定真实宿主系统及对方的认证（OAuth2 / CAS / SSO / 外部 JWT）与回调协议后再启动实施，避免无真实联调目标时过早假设协议导致返工。

**当前已预留的零改动扩展点**：
- 端口接口（`internal/port/ports.go`）：`Authenticator`、`ResultSink`、`FileStore`
- 表字段预留：`exam_theory_user`（`source`、`external_id`、`identity_no`）、`exam_theory_exam`（`external_exam_id`、`callback_url`）、`exam_theory_exam_participant`（`external_user_id`、`identity_no` 双键延迟绑定）
- 配置开关：`conf/*.yaml` 中的 `mode: standalone | component`

**待宿主确定后落地清单**：
- [ ] 实现 `SSOTicketAuth`（宿主后端换取一次性免登票据）及/或 `ExternalJWTAuth`（外部 Token 互信 + 角色映射）
- [ ] 实现 `exam_theory_user` 的 JIT 懒同步 + `/api/internal/users/sync` 批量同步接口
- [ ] 实现 `/api/internal/exams/*` 内部管理接口（宿主创建考核场次、推送考生名单、查询成绩）
- [ ] 实现 `WebhookResultSink`（事务内写 Outbox + 后台 HMAC 签名回调与失败重试）
- [ ] 补齐组件模式接入文档（SSO 票据交换、Webhook 验签、前端嵌入路由约定供前端同学参考）
