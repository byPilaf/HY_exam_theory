# `exam-theory` — 独立理论在线考核与练习系统

`exam-theory` 是一个基于 Go 1.20 + Gin + GORM v2 构建的**通用理论在线考核与刷题练习系统后端**，支持 **PostgreSQL 14**、**OpenGauss 6.0.6（PG 兼容模式）**

创建考核基础信息 → 绑定试卷并冻结题池快照 → 配置考生名单快照 → 生成二维码扫码直考 → 实时/自动/监考交卷判分 → 成绩导出与作废重考

---

## 目录

1. [系统架构与双模式定位](#1-系统架构与双模式定位)
2. [技术栈与目录结构](#2-技术栈与目录结构)
3. [快速启动](#3-快速启动)
4. [核心数据模型与三层快照关系](#4-核心数据模型与三层快照关系)
5. [全模块业务逻辑详解（含流程图）](#5-全模块业务逻辑详解含流程图)
   - [5.1 认证登录、自助注册审批与部门人员管理](#51-认证登录自助注册审批与部门人员管理)
   - [5.2 题库、知识点、试题与 Excel 批量导入](#52-题库知识点试题与-excel-批量导入)
   - [5.3 试卷模板（固定卷 / 随机卷）与试抽预览](#53-试卷模板固定卷--随机卷与试抽预览)
   - [5.4 考核场次、试卷冻结、到点自动开放与二维码](#54-考核场次试卷冻结到点自动开放与二维码)
   - [5.5 考生名单快照与双键延迟绑定](#55-考生名单快照与双键延迟绑定)
   - [5.6 扫码直考 → 鉴权 → 开考 → 答题 → 交卷全闭环](#56-扫码直考--鉴权--开考--答题--交卷全闭环)
   - [5.7 后台超时自动交卷、监考收卷、作废重考与成绩导出](#57-后台超时自动交卷监考收卷作废重考与成绩导出)
   - [5.8 理论练习（题库刷题 + 模拟练习）](#58-理论练习题库刷题--模拟练习)
6. [统一协议约定与接口总览](#6-统一协议约定与接口总览)

---

## 1. 系统架构与双模式定位

系统在架构层通过 **3 个极简端口接口**（`internal/port/ports.go`）将核心业务（题库、试卷、考核、答题、练习）与外围基础设施彻底解耦，实现**一套核心业务代码同时支撑双运行模式**：

```mermaid
flowchart LR
    subgraph Client["客户端入口"]
        AdminUI["管理端 / 考务端"]
        StudentUI["学员端 / 手机扫码"]
    end

    subgraph Core["核心业务层（零模式耦合）"]
        API["Gin HTTP Handler + 角色鉴权中间件"]
        SVC["Service 业务编排 + TxManager 事务透传"]
        PKG["pkg/theory 纯领域引擎（判分 / 匈牙利抽题 / 导入解析）"]
        REPO["Repository 仓储层（GORM v2 + 跨库规范）"]
    end

    subgraph Ports["可插拔端口（internal/port）"]
        P1["Authenticator 认证端口"]
        P2["ResultSink 成绩通知端口"]
        P3["FileStore 文件存储端口"]
    end

    subgraph Modes["模式适配器"]
        M1["阶段一 standalone：LocalJWT + NoopSink + 本地磁盘"]
        M2["阶段二 component：SSO Ticket / 外部JWT + Webhook Outbox + 对象存储"]
    end

    Client --> API --> SVC --> REPO
    SVC --> PKG
    SVC --> Ports
    Ports -. 独立部署 .-> M1
    Ports -. 嵌入宿主 .-> M2
```

- **阶段一（当前已实现）：独立服务模式（`mode: standalone`）**
  自带账号登录、自助注册审批、多级部门树、人员管理、题库/试卷/考核/二维码/在线答题/监考收卷/成绩导出，开箱独立部署。
- **阶段二（架构已预留）：组件集成模式（`mode: component`）**
  通过替换 `Authenticator`（SSO 票据 / 外部 JWT 互信）、`ResultSink`（事务 Outbox + HMAC 签名 Webhook 回调）、`FileStore`（OSS / 宿主文件服务），无缝嵌入已有业务平台。

---

## 2. 技术栈与目录结构

| 维度           | 选型与规范                                                                                           |
|:-------------- |:---------------------------------------------------------------------------------------------------- |
| **语言与框架** | Go 1.20、Gin（HTTP）、Viper + pflag（配置）、Zap（结构化日志）                                       |
| **数据访问**   | GORM v2 + `lib/pq`（`PreferSimpleProtocol: true`，稳定兼容 PG 14 与 OpenGauss 6.0.6）                |
| **建表与升级** | 禁用生产 `AutoMigrate`，采用受控 DDL + `information_schema.columns` 幂等补列 + 自动同步 `COMMENT ON` |
| **主键与跨库** | 全量表前缀 `exam_theory_`，主键由 Go 应用层生成 UUID（`varchar(36)`），JSON 统一存 `text`            |
| **核心依赖**   | `excelize/v2`（Excel 导入导出与嵌入图片提取）、`go-qrcode`（二维码 PNG 生成）、`golang-jwt/jwt/v5`   |

```text
exam-theory/
├── cmd/
│   ├── server/main.go          # 服务入口、依赖装配、后台定时协程（自动开放 / 超时交卷 / 模拟练习结算）
│   └── gentemplate/main.go     # 静态导入样例生成工具
├── conf/
│   └── config.example.yaml     # 通用配置模板（本机复制为 dev.yaml，生产可复制为 prod.yaml 等）
├── docs/
│   ├── PLAN.md                 # 分阶段研发计划与验收清单
│   ├── ENGINEERING_PATTERNS.md # 核心工程设计与算法实战教程
│   └── apifox/
│       ├── exam-theory.openapi.json # 完整 OpenAPI 3.0 接口契约文档（80 路由 / 62 Schema）
│       └── sync_apifox.mjs          # 一键同步至 Apifox 脚本
├── static/
│   └── debug/index.html        # 零构建单文件联调原型页（访问 /debug）
├── internal/
│   ├── api/                    # HTTP 处理器、统一响应信封、JWT/角色中间件与路由装配
│   ├── auth/                   # 独立模式 LocalJWTAuth 实现
│   ├── config/                 # Viper 配置加载与环境变量覆盖
│   ├── db/                     # PG/OpenGauss 连接、受控 DDL、幂等补列、表字段注释、TxManager
│   ├── logger/                 # Zap 日志初始化
│   ├── model/                  # 16 张 exam_theory_* 表的 GORM Model 定义
│   ├── port/                   # 双模式解耦端口（Authenticator / ResultSink / FileStore）
│   ├── repo/                   # Repository 仓储层（Context 透传事务、行锁、跨库查询）
│   ├── service/                # 核心业务服务层与单元测试
│   ├── sink/                   # ResultSink 默认实现（NoopResultSink）
│   └── storage/                # 本地磁盘文件存储（SHA256 自动去重）
└── pkg/theory/                 # 零 DB/Web 依赖纯领域引擎（题型规范化、判分、匈牙利抽题、Excel 解析）
```

---

## 3. 快速启动

### 3.1 准备配置

复制通用配置文件模板并按环境修改数据库连接信息（本机开发使用 `conf/dev.yaml`，测试/生产可按需复制为 `conf/prod.yaml` 等并通过 `--conf=prod` 启动）：

```bash
cp conf/config.example.yaml conf/dev.yaml
```

仅敏感密码与密钥支持通过环境变量覆盖：`EXAM_THEORY_DATABASE_PASSWORD`、`EXAM_THEORY_AUTH_JWT_SECRET`、`EXAM_THEORY_AUTH_INIT_ADMIN_PASSWORD`（其余配置项统一以 YAML 文件为准）。生产 `release` 模式将强制阻断空密钥或弱密钥（`< 32` 字节 / 默认占位值），并隐藏接口响应中的底层 `error` 详情；`/debug` 联调页仅在 `--conf=dev` 环境下开放。

### 3.2 启动服务与运行测试

```bash
# 运行全部单元测试
go test -count=1 ./...

# 编译并启动服务（不传 --conf 默认读取 conf/prod.yaml；本机开发指定 --conf=dev，监听 9100 端口）
go run ./cmd/server --conf=dev
```

启动时服务会自动完成：

1. 受控建表（`InitSchema`）与历史库幂等补列（`AddColumnIfMissing`）；
2. 自动同步数据库表与字段中文注释（`InitSchemaComments`）；
3. 独立模式下若系统尚无管理员，自动初始化默认超管账号（默认 `admin` / `Pms123456`）；
4. 启动三个后台定时协程（每 10 秒扫描一次，启动时先补偿扫描一次，退出时优雅停止）：
   - **到点自动开放协程**：自动开放已到达 `start_at` 的预约考核；
   - **超时自动交卷协程**：自动判分结算已到达 `deadline_at` 的进行中正式答卷；
   - **模拟练习超时结算协程**：自动判分结算已到达 `deadline_at` 的进行中模拟练习。

### 3.3 健康检查、联调原型页与接口文档

- **健康检查**：`GET http://127.0.0.1:9100/health`，返回服务在线状态与当前运行模式（`standalone` / `component`）。
- **轻量级联调原型页**：`http://127.0.0.1:9100/debug`（单文件 `static/debug/index.html`，无需前端构建），支持登录/注册审批、部门人员、题库导入、组卷预览、考核二维码、在线答题、成绩导出与理论练习全链路自测。
- **OpenAPI 3.0 接口文档**：`docs/apifox/exam-theory.openapi.json`（覆盖全部 80 个接口与 62 个 Schema，可直接导入 Apifox / Swagger / Postman）；配合 `node docs/apifox/sync_apifox.mjs` 可一键覆盖同步至 Apifox 项目。

---

## 4. 核心数据模型与三层快照关系

系统采用**三层不可变快照设计**（考核冻结试卷题池 → 场次冻结考生名单 → 开考冻结答卷题目），保证历史成绩单在题库修订、试题删除、人员改名/调岗/离职后依然 **100% 还原历史现场**。

```mermaid
erDiagram
    exam_theory_dept ||--o{ exam_theory_user : "归属部门"
    exam_theory_bank ||--o{ exam_theory_knowledge : "包含知识点"
    exam_theory_bank ||--o{ exam_theory_question : "包含试题"
    exam_theory_file ||--o{ exam_theory_question : "题图附件"
    exam_theory_bank ||--o{ exam_theory_paper : "生成试卷模板"
    exam_theory_paper ||--o{ exam_theory_paper_question : "固定卷明细"
    exam_theory_paper ||--o{ exam_theory_paper_rule : "随机卷规则"
    exam_theory_paper ||--o{ exam_theory_exam : "直绑并冻结 paper_snapshot"
    exam_theory_exam ||--o{ exam_theory_exam_participant : "本场考生名单快照"
    exam_theory_exam ||--o{ exam_theory_attempt : "正式答卷"
    exam_theory_exam_participant ||--o{ exam_theory_attempt : "考生答卷(支持作废重考)"
    exam_theory_attempt ||--o{ exam_theory_attempt_question : "答卷题目与作答快照"
    exam_theory_user ||--o{ exam_theory_practice : "自主理论练习(与正式考核隔离)"
    exam_theory_practice ||--o{ exam_theory_practice_question : "练习题目与作答快照"
```

---

## 5. 全模块业务逻辑详解（含流程图）

### 5.1 认证登录、自助注册审批与部门人员管理

#### 角色权限模型

系统统一收敛为 3 种标准角色：

- `admin`（系统管理员）：全部人员/部门/考务管理权限 + 学员考试权限；
- `manager`（考务教员）：题库、试卷、考核、二维码、名单、监考收卷、成绩导出与人员/注册管理（不能创建或修改 `admin` 账号）；
- `examinee`（考生）：仅可访问个人中心、扫码直考、在线答题与理论练习。

#### 登录与自助注册审批闭环

```mermaid
flowchart TD
    A["访客打开公开注册页"] --> B["拉取公开部门树 POST /api/auth/dept/tree"]
    B --> C["提交注册申请 POST /api/auth/register"]
    C --> D{"校验账号/证件号是否已在正式表存在"}
    D -- "已存在" --> E["提示账号或证件号已注册"]
    D -- "未存在" --> F{"是否存在历史注册申请?"}
    F -- "已有待审核(status=0)" --> G["提示审核中请勿重复提交"]
    F -- "曾被驳回(status=2)" --> H["覆盖更新为待审核并清空旧驳回原因"]
    F -- "首次申请" --> I["写入 exam_theory_user_register(status=0)"]

    I --> J["管理员/考务审批"]
    H --> J
    J -- "驳回(必填原因)" --> K["置 audit_status=2 并记录驳回原因"]
    J -- "通过(行锁防并发重复创建)" --> L["校验账号/证件号唯一 → 写入正式表 exam_theory_user → 置 audit_status=1"]

    M["用户登录 POST /api/auth/login"] --> N{"查正式表(优先账号, 其次大写证件号)"}
    N -- "找到记录" --> O1{"bcrypt 校验密码"}
    O1 -- "密码不符" --> T["提示: 账号或密码错误"]
    O1 -- "密码正确 & 已停用" --> P["拦截提示: 账号已停用"]
    O1 -- "密码正确 & 启用" --> O["签发含 token_version 的 HS256 JWT"]
    N -- "正式表未找到" --> Q{"查注册申请表且密码匹配?"}
    Q -- "审核中" --> R["提示: 注册申请正在审核中"]
    Q -- "已驳回" --> S["提示: 注册申请已被驳回及具体原因"]
    Q -- "无记录或密码不符" --> T
```

#### 部门树与人员管理关键规则

- **多级部门树**：编辑父部门时事务内按序锁定部门树并做**祖先链防成环校验（带 `visited` 防死循环保护）**；部门改名时事务内同步更新关联人员的冗余 `dept_name`；存在子部门或归属人员时禁止删除。
- **人员安全保护**：禁止删除/停用/修改当前登录人自身角色，事务内锁定管理员行防止并发破坏“至少保留一名启用 `admin`”保护；改密、重置密码、停用、删号或变更角色均自增 `token_version`，旧 JWT 立即失效。
- **人员 Excel 批量导入（事务瘦身）**：
  1. 事务外限制解压体积（防 Zip 炸弹）与单次最大 2000 行，全量解析 Excel 并收集全部行错误（一次返回所有错误行）；
  2. 事务外分片预检账号/证件号及跨字段冲突 + 按部门全路径或唯一部门名回填 `dept_id` + 完成全部 `bcrypt` 哈希计算（避免在事务内持锁做慢加密）；
  3. 事务内复检冲突 → `CreateInBatches(..., 100)` 毫秒级写入提交。

---

### 5.2 题库、知识点、试题与 Excel 批量导入

#### 4 种标准题型规范化与判分规则（`pkg/theory`）

| 题型代码 | 题型名称   | 选项与题干规范                                                                                        | 判分规则                                               |
|:--------:|:----------:|:----------------------------------------------------------------------------------------------------- |:------------------------------------------------------ |
| `1`      | **判断题** | 自动标准化为 `A. 正确`、`B. 错误`，答案支持 `对/错/T/F/√/×/A/B` 容错                                  | 选项完全一致得分                                       |
| `2`      | **单选题** | 2~4 个连续字母选项（`A..D`），有且仅有 1 个正确答案                                                   | 选项完全一致得分                                       |
| `3`      | **多选题** | 2~4 个连续字母选项，至少 2 个正确答案（自动去重并按字母排序）                                         | 全部选对且无漏选/错选得分                              |
| `4`      | **填空题** | 题干使用 `{1}`、`{2}` 标记空位（兼容全角 `｛１｝` 与空格，编号须从 1 连续）；每空支持多个同义参考答案 | 每空去除首尾空格后命中任一参考答案，全部空位均正确得分 |

#### 题库 Excel 批量导入流程（含嵌入图片提取与整份回滚）

```mermaid
flowchart TD
    A["上传 .xlsx 文件 POST /api/admin/theory/bank/import"] --> B["事务外：解析工作表与单元格嵌入图片"]
    B --> C["逐行调用 pkg/theory.NormalizeQuestion 校验题型/选项/答案/分值"]
    C --> D["文件内查重(题型+题干) + 题库内已有题查重"]
    D --> E{"任意一行存在错误?"}
    E -- "是" --> F["不写库，直接返回 code=-1 及 data.lines 逐行报错明细"]
    E -- "否" --> G["提取单元格图片 → FileStore 按 SHA256 去重落盘并写入 exam_theory_file"]
    G --> H["开启事务 TxManager.InTx"]
    H --> I["按需自动新建题库 / 自动新建缺失知识点"]
    I --> J["CreateInBatches 批量写入 exam_theory_question"]
    J --> K["COMMIT 返回导入统计报告"]
```

#### 删除引用保护规则

- **删题库**：存在未软删关联试卷时拒绝删除并列出引用试卷名；否则事务内加行锁同步软删题库、知识点与试题。
- **删知识点**：被未软删随机卷的抽题规则引用时拒绝删除；否则事务内删除知识点并将归属试题重置为未分类（`knowledge_id = NULL`）。
- **删试题**：按 `bank_id` 字典序升序加行锁（防跨题库批量删死锁）；被未软删固定卷明细引用，或删除后导致所属题库下已有随机卷无法抽满时，均拒绝删除并列出受影响的试卷名。

---

### 5.3 试卷模板（固定卷 / 随机卷）与试抽预览

试卷模板支持**固定试题（`paper_mode=1`）**与**随机试题（`paper_mode=2`）**，支持**四级制（优秀/良好/及格/不及格）**与**两级制（合格/不合格）**。

```mermaid
flowchart TD
    A["保存试卷 add / edit"] --> B["基础校验：名称、题库存在、总分与分数线合法性(Cents 整数分精确比较)"]
    B --> C{"组卷模式?"}
    C -- "1 固定试题" --> D["校验无重复试题、全部试题属于所选题库"]
    D --> E["校验 sum(Cents(每题分值)) == Cents(试卷总分)"]
    E --> F["事务内保存 paper + paper_question 明细"]

    C -- "2 随机试题" --> G["校验每条规则(题型/知识点/默认分/抽题数/每题分值)"]
    G --> H["校验 sum(pick_count * Cents(score_each)) == Cents(试卷总分)"]
    H --> I["加载题库轻量题池 → 匈牙利二分图最大匹配 Draw(rules, pool, nil)"]
    I -- "无法无重复抽满" --> J["精准定位第 N 条规则题量不足并拦截"]
    I -- "可行性通过" --> K["事务内保存 paper + paper_rule 规则"]
```

- **为什么用匈牙利算法（二分图最大匹配）？**
  当多条抽题规则条件存在重叠（如规则 1 抽任意单选、规则 2 抽安全知识点单选），简单贪心顺序抽题可能被前一条规则抢走稀缺题导致误报“题量不足”；二分图最大匹配会通过协商换座确保**只要数学上存在合法不重复抽法，就一定能抽出来**。
- **保存校验与开考抽题的一鱼两吃**：
  - 保存试卷时传 `rng = nil` 做确定性可行性验证；
  - 预览（`/paper/preview`）或考生开考时传独立加密随机源 `rng` 洗牌候选池，实现**千人千卷**；若所有规则均无题目余量，预览接口会返回 `has_surplus: false` 及同卷风险提示。

---

### 5.4 考核场次、试卷冻结、到点自动开放与二维码

#### 创建与编辑考核规则

1. **事务内冻结精简快照**：创建考核直绑 `paper_id`，事务内校验固定卷试题完整或随机卷可抽题，将试卷定义与**仅命中规则的候选试题**序列化冻结至 `exam.paper_snapshot`（之后修改/删除原试卷或题库不影响本场考核）。
2. **自动生成唯一短码**：使用 `crypto/rand` 生成 12 位去易混字符（排除 `0/O/1/I`）的 `entry_code`，全局唯一索引保障。
3. **答卷保护**：一旦本场考核已有进行中（`status=1`）或已交卷（`status=2`）答卷，**禁止更换 `paper_id`** 且**禁止删除考核**。

#### 按开始时间自动开放与防人工干预打架机制

```mermaid
stateDiagram-v2
    [*] --> 待自动开放: "新建考核填了未来 start_at 且未传 is_open\n(is_open=false, auto_open_done=false)"
    [*] --> 已开放: "未填 start_at 或已到 start_at(未截止)\n(is_open=true, auto_open_done=true)"
    [*] --> 已关闭: "已过 end_at 或考务显式关闭\n(is_open=false, auto_open_done=true)"

    待自动开放 --> 已开放: "后台每10秒扫描到 start_at <= NOW 且未截止\n置 is_open=true, auto_open_done=true"
    待自动开放 --> 已开放: "考务手动开启 /exam/open\n置 is_open=true, auto_open_done=true"
    待自动开放 --> 已关闭: "考务手动关闭 /exam/open\n置 is_open=false, auto_open_done=true"
    已开放 --> 已关闭: "考务手动关闭 /exam/open\n(auto_open_done=true，后台绝不会再自动打开)"
    已关闭 --> 待自动开放: "编辑考核将 start_at 改期至新未来时间\n重置 auto_open_done=false"
```

#### 二维码生成与刷新

- 默认扫码链接为 **Query 形式**：`https://<host>/exam/join?entry_code=<12位短码>`（同时支持入参 `base_url` 与 `join_path` 自定义前端入口路径，History 路由与 SSO 跳转均不丢失参数）。
- 考务可随时调用 `POST /api/admin/theory/exam/refresh_code` 刷新 `entry_code`，**旧二维码立即失效**。

---

### 5.5 考生名单快照与双键延迟绑定

```mermaid
flowchart LR
    M1["方式1：人员库勾选 user_ids"] --> SNAP["生成考生名单快照\n(user_id / identity_no / user_name / user_code / dept_name)"]
    M2["方式2：手工录入 items"] --> MATCH["按大写 identity_no 匹配系统人员"]
    M3["方式3：Excel 批量导入"] --> MATCH
    MATCH -- "已存在系统账号" --> SNAP
    MATCH -- "尚未注册账号(user_id 先留空)" --> SNAP
    SNAP --> DEDUP["事务锁 exam → 幂等跳过已在名单中的考生 → CreateInBatches 写入"]
```

- **双键延迟绑定**：先用 Excel 导入未注册考生名单（`user_id` 为空），待考生后续注册登录并扫码时，系统按 `user_id = ? OR identity_no = ?` 精准命中并**自动补绑 `user_id`**。
- **移除考生保护**：
  - 事务内严格按 `exam → participant → attempt` 固定顺序加行锁，杜绝与考生并发交卷的竞态；
  - 若待移除考生存在**已交卷答卷（`status=2`）**或**历史作废答卷（`status=3`）**则拦截移除，防止破坏历史成绩单与审计快照；
  - 若仅有**进行中答卷（`status=1`）**：联动清理其进行中答卷及题目明细后再移除名单记录。

---

### 5.6 扫码直考 → 鉴权 → 开考 → 答题 → 交卷全闭环

#### 扫码入口解析（`POST /api/student/theory/exam/resolve`）

```mermaid
flowchart TD
    A["考生扫码打开 /exam/join?entry_code=XXXX"] --> B{"是否已登录?"}
    B -- "否" --> C["跳转登录页并携带回跳地址"]
    C --> D["登录成功回跳"]
    B -- "是" --> D
    D --> E["POST /api/student/theory/exam/resolve"]
    E --> F{"按 entry_code 查考核"}
    F -- "不存在或已刷新失效" --> G["提示：考核不存在或二维码已失效"]
    F -- "存在" --> H{"按 user_id 或 identity_no 查名单"}
    H -- "不在名单 & whitelist 模式" --> I["拦截提示：您不在本场考核名单中"]
    H -- "不在名单 & open 模式" --> J["只读返回场次状态预览(不写库, 点击开考时再自动补录)"]
    H -- "在名单(若 user_id 为空则自动补绑)" --> K{"查有效答卷 status=1/2"}
    J --> O
    K -- "有进行中答卷(status=1)" --> L{"已过 deadline_at?"}
    L -- "是" --> M["当场触发超时自动结算 → 返回 submitted 与成绩"]
    L -- "否" --> N["返回 running + 剩余倒计时 → 恢复答题"]
    K -- "有已交卷答卷(status=2)" --> M
    K -- "无有效答卷(含已作废重考)" --> O{"校验 is_open 与 start_at ~ end_at"}
    O -- "未开放 / 未开始 / 已截止" --> P["返回 not_open / not_started / ended 及提示文案"]
    O -- "可开考" --> Q["返回 ready + 试卷摘要 → 展示开始考试确认页"]
```

#### 开考、单题保存与交卷判分时序图

```mermaid
sequenceDiagram
    participant U as 考生端
    participant S as TheoryAttemptService
    participant DB as 数据库(PG/OpenGauss)
    participant Sink as port.ResultSink

    Note over U,DB: 1. 幂等开考 POST /api/student/theory/start
    U->>S: StartAttempt(exam_id)
    S->>S: 事务外解析冻结快照并预抽题 + 构造精简元数据快照
    S->>DB: BEGIN → 仅锁个人 participant → attempt（消除整场 exam 全局锁瓶颈）
    alt 已有进行中答卷
        DB-->>S: 直接返回原 attempt_id（断网重连幂等恢复）
    else 首次开考或作废后重考
        S->>DB: 插入 attempt(status=1, 精简快照) + CreateInBatches 写入题目快照
    end
    DB-->>S: COMMIT
    S-->>U: 返回答卷与倒计时（进行中与已作废均严禁下发标准答案、解析与判分）

    Note over U,DB: 2. 单题保存作答 POST /api/student/theory/answer
    U->>S: SaveAnswer(attempt_id, attempt_question_id, user_answer)
    S->>DB: BEGIN → 锁 attempt
    alt 已过 deadline_at
        S-->>S: 事务内返回哨兵错误 errAttemptExpired（结束读事务）
        S->>DB: 独立事务执行 settleAttempt(SubmitTypeTimeout) 并 COMMIT
        S-->>U: 提示：已超时，系统已自动交卷
    else 正常作答
        S->>S: pkg/theory.NormalizeUserAnswer 校验与规范化
        S->>DB: 更新 user_answer + answer_at → COMMIT
        S-->>U: 返回保存成功
    end

    Note over U,Sink: 3. 主动交卷 POST /api/student/theory/submit
    U->>S: SubmitAttempt(attempt_id)
    S->>DB: BEGIN → 锁 attempt(status=1) → 读取全部题目
    S->>S: pkg/theory.Grade 逐题判分 + Cents 整数分累加 + theory.Level 评级
    S->>DB: 按值分桶批量写回 is_correct/got_score（2~4条SQL）→ 更新 attempt(status=2) → COMMIT
    S->>Sink: 事务外回调 PublishAttemptResult(event_type="submitted")
    S-->>U: 返回最终得分、评定等级及全部题目的标准答案与解析
```

---

### 5.7 后台超时自动交卷、监考收卷、作废重考与成绩导出

```mermaid
flowchart TD
    subgraph Settle["统一幂等结算引擎 settleAttempt"]
        T1["考生主动交卷\nsubmit_type = 1"] --> ENG["锁答卷(仅 status=1 生效)\n判分 + 分桶批量更新 + 写总分/等级 + 通知 ResultSink"]
        T2["后台协程超时自动交卷(每10秒)\nsubmit_type = 2"] --> ENG
        T3["监考一键强制收卷 /exam/collect\nsubmit_type = 3"] --> ENG
    end

    ENG --> REC["成绩记录表 exam_theory_attempt(status=2)"]
    REC --> VIEW["管理端逐题查看 /record/info"]
    REC --> EXP["管理端导出 Excel 成绩单 /record/export\n(仅联查快照表，历史零失真)"]
    REC --> VOID["考务作废答卷 /record/void(必填原因)\n置 status=3 + 发布 voided 事件"]
    VOID --> RETAKE["考生有效答卷占位释放 → 再次扫码即可重新抽题开考"]
```

---

### 5.8 理论练习（题库刷题 + 模拟练习）

理论练习按登录用户独立记录（`exam_theory_practice` / `exam_theory_practice_question`），与正式考核数据完全隔离：

- **题库刷题（`practice_type = 1`）**：
  - 按题库、题型、知识点（含“未分类”）与题量（`0` 表示全部，单场上限 2000 题）固定随机抽取试题快照，不限时；
  - 同人、同题库、同筛选条件（题型 + 知识点 + 抽题数量）下，若存在进行中的练习默认直接复用（返回 `reused: true`）；传 `restart: true` 可自动结束旧练习并重新抽题；
  - 每道题仅可提交一次，提交后即时判分并返回标准答案、解析与下一道未答题 ID；未作答题目严禁提前返回答案与解析。
- **模拟练习（`practice_type = 2`）**：
  - 按指定试卷模板当前定义（固定卷或随机卷规则）即时抽题，若试卷配置了限时则自动设定 `deadline_at`；
  - 进行中允许修改与清空作答且严格隐藏标准答案与解析；主动交卷（`/practice/finish`）、入口惰性检查或后台超时协程触发结算时，统一按整数分（`Cents`）判分、分桶批量写回并换算评定等级。

---

## 6. 统一协议约定与接口总览

### 6.1 协议规范

- **统一响应信封**（HTTP 状态码统一 `200`）：

  ```json
  { "code": 1, "message": "操作成功", "data": {} }
  ```
  - `code = 1`：业务成功；`code = -1`：业务/参数校验失败（非 `release` 模式附带 `error` 调试详情，生产 `release` 模式隐藏底层 `error` 并写入 Zap 日志）；`code = -2`：未登录或 Token 失效。
- **鉴权方式**：支持 `Authorization: Bearer <token>`、`Header: token`、以及 `Query: token`（推荐用于浏览器直接下载模板/成绩单/二维码图片）。
- **时间与分页**：时间字段统一 `YYYY-MM-DD HH:mm:ss`；分页入参 `{page, page_size}`，出参 `{list, total, page, page_size}`。

### 6.2 已实现接口清单

| 模块             | 接口路径                                                                     | 角色权限          | 说明                                                     |
|:---------------- |:---------------------------------------------------------------------------- |:-----------------:|:-------------------------------------------------------- |
| **系统状态**     | `GET /health`                                                                | 公开              | 服务健康检查与运行模式                                   |
| **认证与个人**   | `POST /api/auth/login`                                                       | 公开              | 账号/证件号登录（含待审/驳回状态提示）                   |
|                  | `POST /api/auth/register`                                                    | 公开              | 自助注册提交（支持驳回后覆盖重提）                       |
|                  | `POST /api/auth/dept/tree`                                                   | 公开              | 获取公开部门树（供注册页选择）                           |
|                  | `GET /api/auth/me`、`POST /api/auth/password`                                | 已登录            | 获取当前身份 / 修改本人密码                              |
| **通用文件**     | `POST /api/upload_file`                                                      | `admin`/`manager` | 题图图片上传（白名单 + 真实图片头校验 + SHA256 去重）    |
| **部门管理**     | `POST /api/admin/dept/{tree,add,edit,del}`                                   | `admin`/`manager` | 多级部门树查询与维护                                     |
| **人员管理**     | `POST /api/admin/user/{add,edit,del,list,info,status,reset_password,import}` | `admin`/`manager` | 人员 CRUD、启停、重置密码、Excel 导入                    |
|                  | `GET /api/admin/user/import/template`                                        | `admin`/`manager` | 动态下载人员导入模板（附带当前部门树）                   |
| **注册审批**     | `POST /api/admin/user/register/{list,approve,reject}`                        | `admin`/`manager` | 自助注册申请查询、通过创建账号与驳回                     |
| **理论字典**     | `POST /api/admin/theory/meta`                                                | `admin`/`manager` | 题型、评定制、组卷模式、答卷/练习状态、交卷方式、准入模式字典 |
| **题库管理**     | `POST /api/admin/theory/bank/{add,edit,del,list,info,import}`                | `admin`/`manager` | 题库维护、多维统计与 Excel 批量导入                      |
|                  | `GET /api/admin/theory/bank/import/template`                                 | `admin`/`manager` | 下载题库批量导入 Excel 模板                              |
| **知识点管理**   | `POST /api/admin/theory/knowledge/{add,edit,del,list}`                       | `admin`/`manager` | 题库下知识点增删改查                                     |
| **试题管理**     | `POST /api/admin/theory/question/{add,edit,del,list,info}`                   | `admin`/`manager` | 4 种题型维护与多维筛选                                   |
| **试卷管理**     | `POST /api/admin/theory/paper/{add,edit,del,list,info,preview}`              | `admin`/`manager` | 固定卷/随机卷组卷、可行性校验与试抽预览                  |
| **考核与二维码** | `POST /api/admin/theory/exam/{add,edit,del,list,info,open}`                  | `admin`/`manager` | 考核场次维护、冻结试卷快照与开放开关                     |
|                  | `POST /api/admin/theory/exam/{qrcode,refresh_code}`                          | `admin`/`manager` | 获取扫码链接/PNG Base64 二维码、刷新入口短码             |
|                  | `GET /api/admin/theory/exam/qrcode/image`                                    | `admin`/`manager` | 直接预览或下载考核二维码 PNG 图片                        |
| **考生名单**     | `POST /api/admin/theory/exam/participant/{list,add,del,import}`              | `admin`/`manager` | 勾选人员库/手工录入/Excel 导入与移除                     |
|                  | `GET /api/admin/theory/exam/participant/import/template`                     | `admin`/`manager` | 下载考核考生名单导入 Excel 模板                          |
| **监考与成绩**   | `POST /api/admin/theory/exam/collect`                                        | `admin`/`manager` | 监考一键强制收卷本场所有进行中答卷                       |
|                  | `POST /api/admin/theory/record/{list,info,void,export}`                      | `admin`/`manager` | 答卷分页查询、逐题详情、作废重考与导出                   |
|                  | `GET /api/admin/theory/record/export`                                        | `admin`/`manager` | Query 参数直链下载 Excel 成绩单                          |
| **学员端考试**   | `POST /api/student/theory/meta`                                              | 已登录            | 学员端固定字典                                           |
|                  | `POST /api/student/theory/exam/resolve`                                      | 已登录            | 扫码短码解析（鉴权/名单/时间窗/状态机）                  |
|                  | `POST /api/student/theory/list`                                              | 已登录            | 当前登录学员可参加的考核列表与成绩状态                   |
|                  | `POST /api/student/theory/{start,info,answer,submit}`                        | 已登录            | 幂等开考、答卷详情与倒计时、单题保存、主动交卷           |
| **学员端练习**   | `POST /api/student/theory/practice/{options,knowledge}`                      | 已登录            | 获取可选题库与模拟试卷、题库知识点与题量（含未分类）     |
|                  | `POST /api/student/theory/practice/{bank/start,mock/start}`                  | 已登录            | 按筛选条件发起题库刷题 / 按试卷模板发起模拟考试          |
|                  | `POST /api/student/theory/practice/{info,answer,finish,list}`                | 已登录            | 练习详情与解析揭晓、单题作答、结束交卷判分、历史分页     |
