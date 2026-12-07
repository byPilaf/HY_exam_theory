# `exam-theory` 核心工程设计与算法实战教程

> 本文档提炼自 `exam-theory` 项目中的真实生产代码，旨在用**通俗类比 + 反面踩坑 + 源码逐行拆解 + 可复用模板**的方式，系统讲解项目中 5 个最值得沉淀和复用的工程/算法模式。
>
> 无论是阅读本项目代码，还是在未来的 Go 后端项目中遇到「随机抽题/资源分配、小数精度、数据库事务、并发防死锁、解耦架构」等问题，都可以直接对照本文落地。

---

## 目录

1. [第 1 章：二分图最大匹配（匈牙利算法）—— 多规则不重复随机抽题](#第-1-章二分图最大匹配匈牙利算法--多规则不重复随机抽题)
2. [第 2 章：整数分（`Cents`）计分法 —— 彻底消灭浮点精度坑](#第-2-章整数分cents计分法--彻底消灭浮点精度坑)
3. [第 3 章：`TxManager` + `Context` 事务透传 —— 告别层层传 `tx` 与全局单例](#第-3-章txmanager--context-事务透传--告别层层传-tx-与全局单例)
4. [第 4 章：事务瘦身与固定锁顺序 —— 高并发下的性能与防死锁](#第-4-章事务瘦身与固定锁顺序--高并发下的性能与防死锁)
5. [第 5 章：纯领域引擎 + 端口适配器 —— 零依赖单测与双模式演进](#第-5-章纯领域引擎--端口适配器--零依赖单测与双模式演进)
6. [第 6 章：新项目落地速查清单](#第-6-章新项目落地速查清单)

---

## 第 1 章：二分图最大匹配（匈牙利算法）—— 多规则不重复随机抽题

> 核心源码：`pkg/theory/paper.go`（`Draw` 函数，L278-L350）

### 1.1 为什么“简单按顺序随机抽”会出 Bug？

假设题库里只有 **2 道题**：
- **题 A**：单选题 · 知识点「安全」
- **题 B**：单选题 · 知识点「应急」

管理员配置了两条抽题规则（要求**同一道题不能被抽两次**）：
- **规则 1**：抽 1 道「单选题」（候选集合：`{A, B}`）
- **规则 2**：抽 1 道「安全」题（候选集合：`{A}`）

如果我们写最直观的贪心逻辑：
1. 先执行规则 1，从 `{A, B}` 里随机抽 1 题 —— 不巧抽到了 **题 A**；
2. 再执行规则 2，从 `{A}` 里排除已抽过的题 —— 剩下 **空集**，直接报错「题量不足」！

**问题在于**：明明只要把规则 1 换成 **题 B**，把 **题 A** 让给规则 2，就完全能抽出来！简单贪心会因为“前面的规则误抢了后面的稀缺题”而误报失败。

---

### 1.2 通俗理解：客人找座位 & 协商换座

把抽题问题抽象成一场**「客人抢座位」**：

| 业务概念 | 生活类比 | 代码里的变量 |
| :--- | :--- | :--- |
| 每条规则要抽的每个名额（如抽 3 题 = 3 个名额） | **一位客人** | `slots` |
| 题库里的每一道题 | **一个座位** | `pool` |
| 某条规则筛选出的所有符合条件的题 | **这位客人愿意坐的座位清单** | `candidates[i]` |
| 每道题当前分配给了哪个名额 | **座位现在被哪位客人占着** | `owner[q]`（`-1` 表示空座） |

**核心协商规则只有一句话**：
> 新客人看中一个自己喜欢的座位：
> - 如果座位是**空的**（`owner[q] == -1`）→ 直接坐下；
> - 如果座位被**老客人占着** → 礼貌地问老客人：**“你能不能换到另一个你也喜欢的空座上？”** 如果老客人能换走（哪怕要连锁让座给第三个人），这个座位就腾出来给新客人！

```mermaid
flowchart TD
    A["新客人 s 遍历候选座位 q"] --> B{"本轮协商是否已问过 q?"}
    B -- "是 (visited[q] == round)" --> A
    B -- "否" --> C["标记 visited[q] = round"]
    C --> D{"座位 q 是否为空? (owner[q] == -1)"}
    D -- "是" --> E["直接坐下: owner[q] = s，返回 true"]
    D -- "否" --> F["递归询问原座主 owner[q] 能否换座"]
    F -- "原座主换座成功" --> E
    F -- "原座主无处可换" --> A
    A -- "所有候选座位都试完" --> G["返回 false（数学上确实题量不足）"]
```

---

### 1.3 逐段拆解 `Draw` 源码

#### 步骤 1：规则排序（`paper.go` L279-L283）
```go
order := make([]int, len(rules))
for i := range order {
	order[i] = i
}
sort.SliceStable(order, func(a, b int) bool { return rules[order[a]].Sort < rules[order[b]].Sort })
```
不直接改动调用方传入的 `rules` 切片顺序，而是对下标 `order` 做稳定排序，既保证按页面顺序抽题与报错，又能把结果精准还原回原 `rules` 下标。

#### 步骤 2：筛选候选池 + 可选洗牌（`paper.go` L285-L296）
```go
candidates := make([][]int, len(rules))
for i, rule := range rules {
	for index, q := range pool {
		if rule.Match(q) {
			candidates[i] = append(candidates[i], index)
		}
	}
	if rng != nil {
		list := candidates[i]
		rng.Shuffle(len(list), func(a, b int) { list[a], list[b] = list[b], list[a] })
	}
}
```
这里有一个极巧妙的一鱼两吃设计：
- **保存试卷校验时传 `rng = nil`**：不洗牌，确定性执行一次，用来验证“是否存在至少一种合法抽法”。
- **预览/考生开考时传独立随机源 `rng`**：洗牌打乱每条规则的候选顺序，让不同考生优先匹配到不同题目，实现**千人千卷**。

#### 步骤 3：把规则拆成单个坑位 `slots`（`paper.go` L298-L304）
```go
type slot struct{ rule int }
slots := []slot{}
for _, i := range order {
	for n := 0; n < rules[i].PickCount; n++ {
		slots = append(slots, slot{rule: i})
	}
}
```
例如规则 1 抽 2 题、规则 2 抽 1 题，展开成 3 个独立坑位：`[rule=0, rule=0, rule=1]`，这样每个坑位都只需要匹配 1 道题，完美转化为标准二分图 1 对 1 匹配。

#### 步骤 4：两个状态数组 + 时间戳去重技巧（`paper.go` L305-L312）
```go
owner := make([]int, len(pool))
for i := range owner {
	owner[i] = -1
}
visited := make([]int, len(pool))
for i := range visited {
	visited[i] = -1
}
```
**亮点技巧：`visited[q] == round` 替代 `[]bool`**：
- 普通写法：每轮给一个新坑位找题前，都要 `visited := make([]bool, len(pool))` 重新分配或清零数组；
- 优化写法：`visited` 存整型，第 `s` 轮找题就传 `round = s`。只要 `visited[q] == round` 就代表“本轮问过了”，下一轮 `round` 自动加 1，旧标记天然失效。**整个函数只分配一次切片，零清零开销、零额外 GC 压力。**

#### 步骤 5：核心递归 `assign` 与精准报错（`paper.go` L313-L338）
```go
var assign func(s, round int) bool
assign = func(s, round int) bool {
	for _, q := range candidates[slots[s].rule] {
		if visited[q] == round {
			continue
		}
		visited[q] = round
		if owner[q] == -1 || assign(owner[q], round) {
			owner[q] = s
			return true
		}
	}
	return false
}
for s := range slots {
	if !assign(s, s) {
		// 定位是第几条规则卡住了，给出清晰中文提示
		return nil, fmt.Errorf("第 %d 条抽题规则题量不足：需抽 %d 题，符合条件的题目 %d 道，扣除其他规则占用后不够", ...)
	}
}
```

#### 步骤 6：手推演示例子（2 道题的冲突化解）
- 初始：`owner = [-1, -1]`（下标 0=题A，1=题B），`slots = [规则1, 规则2]`
- **`s = 0`（规则 1，候选 `[0, 1]`）**：
  - 看 `q = 0`（题A），`owner[0] == -1` → 坐下，`owner = [0, -1]`。
- **`s = 1`（规则 2，候选 `[0]`）**：
  - 看 `q = 0`（题A），`visited[0] = 1`，发现 `owner[0] == 0`（被坑位 0 占了）；
  - 递归调用 `assign(0, round=1)` 询问坑位 0：
    - 坑位 0 看 `q = 0`，发现 `visited[0] == 1`（本轮问过了），跳过；
    - 坑位 0 看 `q = 1`（题B），`owner[1] == -1` → 挪到题B：`owner[1] = 0`，返回 `true`！
  - 回到坑位 1：顺利接管题A，`owner[0] = 1`。
- 最终 `owner = [1, 0]` → 规则 1 得题 B，规则 2 得题 A，零冲突！

### 1.4 还能用在哪些业务场景？
只要遇到**「多组带重叠条件的需求，要从公共资源池中互不重复地分配」**，都可以直接套用这 70 行代码：
- 排班系统（每个班次有技能要求，每人只能排一个班）
- 考场/监考老师分配（每人有回避考场，每场需配 N 名监考）
- 促销券/奖品池多规则组合发放

---

## 第 2 章：整数分（`Cents`）计分法 —— 彻底消灭浮点精度坑

> 核心源码：`pkg/theory/question.go`（L326-L338）、`pkg/theory/paper.go`（L105-L198）

### 2.1 浮点数的经典陷阱

在 Go（以及所有遵循 IEEE 754 的语言）中：
```go
fmt.Println(0.1 + 0.2 == 0.3)          // false! 实际是 0.30000000000000004
fmt.Println(1.1 + 2.2 == 3.3)          // false! 实际是 3.3000000000000003
```
在考试系统里，如果试卷允许 0.5 分、1.5 分、2.25 分（最多两位小数），直接拿 `float64` 做累加校验 `sum == totalScore` 或者判及格 `score >= passScore`，就会偶发误判。

### 2.2 本项目的 4 件套解法

```go
// 1. 转为最小整数单位“百分之一分”（扩大 100 倍并四舍五入）
func Cents(v float64) int64 { return int64(math.Round(v * 100)) }

// 2. 校验分值合法性：拒绝 NaN/Inf、负数、超大值，以及超过 2 位小数（如 1.234）
func ValidScore(v float64) bool {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 || v > 9999.99 {
		return false
	}
	return math.Abs(v*100-math.Round(v*100)) < 1e-6
}

// 3. 入库前规范化为精确两位小数
func Round2(v float64) float64 { return float64(Cents(v)) / 100 }

// 4. 对外展示时去掉多余的小数零：8500 -> "85"，9250 -> "92.5"
func formatCents(v int64) string {
	text := fmt.Sprintf("%d.%02d", v/100, v%100)
	text = strings.TrimRight(text, "0")
	return strings.TrimSuffix(text, ".")
}
```

### 2.3 实战应用效果
- **总分校验**：把每道题分值转 `Cents(q.Score)` 后用 `int64` 累加，与 `Cents(p.TotalScore)` 做严格 `==` 比较；
- **分数线校验**：`Cents(pass) <= Cents(good) && Cents(good) <= Cents(excellent) && Cents(excellent) <= total`；
- **等级评定**：`got := Cents(score)`，再和各分数线的 `Cents` 比大小，永远不会出现“考了 60.0 分却因为 `59.99999999999999` 判不及格”的事故。

> **通用原则**：金额、积分、考分、重量等定点数业务，**计算和比较一律用最小整数单位（`int64`），仅在边界 I/O（JSON/展示）时做小数转换**。

---

## 第 3 章：`TxManager` + `Context` 事务透传 —— 告别层层传 `tx` 与全局单例

> 核心源码：`internal/db/tx.go`（L1-L43）、`internal/repo/base.go`

### 3.1 传统写法的两种痛点

1. **写法 A（层层传 `tx *gorm.DB`）**：
   `repo.CreateBank(ctx, tx, bank)`、`repo.CreateKnowledge(ctx, tx, k)`……
   - Service 层强耦合 `*gorm.DB`；
   - 一旦某个子方法漏传 `tx` 传了 `nil`，会在事务外悄悄写库，回滚时数据不一致！
2. **写法 B（全局 `db.DB` 单例）**：
   - 无法并行跑单元测试，也无法以后以 Go Package 形式嵌入到宿主系统（宿主可能有自己的 DB 实例）。

### 3.2 本项目的 Context 透传方案

核心代码只有 43 行（`internal/db/tx.go`）：

```go
type txContextKey struct{}

type TxManager interface {
	InTx(ctx context.Context, fn func(ctx context.Context) error) error
}

func (m *GormTxManager) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	// 关键点：若外层已在事务中，直接复用，不额外开启 SAVEPOINT
	if _, ok := ctx.Value(txContextKey{}).(*gorm.DB); ok {
		return fn(ctx)
	}
	return m.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(context.WithValue(ctx, txContextKey{}, tx))
	})
}

func FromContext(ctx context.Context, baseDB *gorm.DB) *gorm.DB {
	if tx, ok := ctx.Value(txContextKey{}).(*gorm.DB); ok && tx != nil {
		return tx.WithContext(ctx)
	}
	return baseDB.WithContext(ctx)
}
```

而在 Repository 基类（`internal/repo/base.go`）中：
```go
func (r BaseRepo) DB(ctx context.Context) *gorm.DB {
	return db.FromContext(ctx, r.base)
}
```

### 3.3 调用链路时序图

```mermaid
sequenceDiagram
    participant S as Service 层
    participant T as TxManager
    participant R1 as BankRepo
    participant R2 as QuestionRepo
    participant DB as PostgreSQL / OpenGauss

    S->>T: InTx(ctx, func(txCtx) {...})
    T->>DB: BEGIN
    T->>S: 回调传入携带 tx 的 txCtx
    S->>R1: GetByIDForUpdate(txCtx, bankID)
    R1->>DB: SELECT ... FOR UPDATE (复用 tx)
    S->>R2: SoftDeleteByBank(txCtx, bankID)
    R2->>DB: UPDATE ... (复用同一个 tx)
    alt 任一步返回 err
        T->>DB: ROLLBACK
    else 全部返回 nil
        T->>DB: COMMIT
    end
```

### 3.4 三个隐藏细节
1. **私有 key 类型 `type txContextKey struct{}`**：避免与其它包的 `context.WithValue` 键名冲突，且空结构体零内存开销。
2. **复用外层事务**：当 Service A 的 `InTx` 调用 Service B 的 `InTx` 时，直接复用外层事务；这不仅语义自然，还避开了 OpenGauss 对嵌套 `SAVEPOINT` 的兼容坑。
3. **强制规范**：在 `InTx` 回调里，**必须使用回调参数里的 `ctx`**（不要误用外层变量），且所有 Repo 查询必须通过 `r.DB(ctx)` 发起。

---

## 第 4 章：事务瘦身与固定锁顺序 —— 高并发下的性能与防死锁

> 核心源码：`internal/service/user_import_service.go`（L41-L152）、`internal/service/theory_question_service.go`（L344-L370）

### 4.1 事务瘦身（缩短持锁时间）

**反面教材**：在 `InTx` 里面一边读 Excel、一边做 `bcrypt` 加密、一边循环逐条 `INSERT`。
- 一次 `bcrypt.GenerateFromPassword`（默认 cost=10）耗时约 **60–100ms**；
- 导入 200 个用户，光加密就要 **12–20 秒**！如果全放在数据库事务里，数据库连接会被白白占住十几秒，还极易触发锁超时和连接池耗尽。

**本项目正解（`user_import_service.go`）**：
1. **事务外**：读取并全量解析 Excel → 收集全部行错误（一次返回所有错误行，不用用户改一行传一次）；
2. **事务外**：预检数据库账号/证件号冲突（有冲突直接返回，不浪费 CPU 算密码）；
3. **事务外**：匹配部门树 + 完成全部用户的 `bcrypt` 密码哈希计算；
4. **事务内（仅毫秒级）**：再次复检冲突（防止并发写入窗口期被抢注）→ `CreateInBatches(txCtx, usersToCreate, 100)` 批量插入 → 提交！

> **口诀**：**计算/IO/网络放事务外，事务内只做纯 DB 读写；先预检省算力，进事务再复检保一致。**

---

### 4.2 固定加锁顺序 —— 根除数据库死锁

**场景**（`theory_question_service.go` `DeleteQuestions`）：
允许批量删除多道试题，这些试题可能分布在不同题库（比如题库 A 和题库 B）。
- 如果请求 1 的试题顺序是 `[A, B]`，请求 2 的顺序是 `[B, A]`；
- 请求 1 锁住了 A 等 B，请求 2 锁住了 B 等 A → **经典死锁（Deadlock）**！

**本项目正解（只多写了 1 行 `sort.Strings`）**：
```go
// 收集所有涉及到的 bank_id 并去重
bankIDs := make([]string, 0)
...
// 按字典序升序排序后再逐个加行锁，所有并发事务加锁顺序完全一致！
sort.Strings(bankIDs)
for _, bID := range bankIDs {
	if _, err := s.banks.GetByIDForUpdate(ctx, bID); err != nil && !repo.IsNotFound(err) {
		return WrapBizError("锁定所属题库失败", err)
	}
}
```
在操作系统和数据库理论中，死锁必须同时满足 4 个条件，其中之一是**「循环等待」**。只要所有事务都按**全局一致的顺序**（如 `bank_id` 升序，或多表固定顺序 `exam -> participant -> attempt`）加行锁，就从数学上彻底消灭了死锁。

---

## 第 5 章：纯领域引擎 + 端口适配器 —— 零依赖单测与双模式演进

> 核心源码：`pkg/theory/`、`internal/port/ports.go`

### 5.1 纯领域引擎（`pkg/theory`）

项目中把所有「题型校验、全角符号兼容、判分、固定/随机抽题、分数等级评定、Excel 行解析」全部收拢到 `pkg/theory`：
- **零数据库依赖**（不 import `gorm` / `sql`）；
- **零 Web 框架依赖**（不 import `gin`）。

**带来的直接好处**：
1. **单元测试飞快**：`go test ./pkg/theory` 跑完 25+ 个用例只需 **0.00s**，不需要起数据库或 Mock 一堆接口；
2. **输入容错集中在领域层**：比如 `question.go` 中的填空题正则（L76-L91）：
   ```go
   var blankPattern = regexp.MustCompile(`[{｛]\s*([0-9０-９]+)\s*[}｝]`)
   ```
   不管教员在 Excel 或网页里敲的是英文 `{1}`、中文全角 `｛１｝`、还是带空格 `{ 1 }`，领域层统一归一化为 `{1}` 并校验编号必须从 `1` 连续不重复。

---

### 5.2 端口适配器（六边形架构思想，`internal/port/ports.go`）

`exam-theory` 要求「阶段一独立运行，阶段二可作为组件嵌入宿主系统」。为了避免阶段二推倒重写，核心业务层不直接依赖具体技术实现，只依赖 **3 个单方法极简端口**：

```mermaid
flowchart LR
    Core["核心业务层 (题库 / 试卷 / 考核 / 答题 / 练习)"]
    P1["port.Authenticator"]
    P2["port.ResultSink"]
    P3["port.FileStore"]

    Core --> P1
    Core --> P2
    Core --> P3

    P1 -. 阶段一 .-> A1["LocalJWTAuth (本地登录)"]
    P1 -. 阶段二 .-> A2["SSOTicketAuth / ExternalJWT"]

    P2 -. 阶段一 .-> B1["NoopResultSink (仅落库)"]
    P2 -. 阶段二 .-> B2["WebhookResultSink (Outbox重试)"]

    P3 -. 阶段一 .-> C1["LocalFileStore (本地磁盘+SHA256去重)"]
    P3 -. 阶段二 .-> C2["OSS / MinIO / 宿主文件服务"]
```

**为什么每个接口都只设计 1 个方法？**
遵循 Go 语言的接口隔离原则（*The bigger the interface, the weaker the abstraction*）：
- `Authenticator` 只有 `Authenticate(c *gin.Context) (*Principal, error)`；
- `ResultSink` 只有 `PublishAttemptResult(ctx context.Context, event AttemptResultEvent) error`；
- `FileStore` 只有 `Save(ctx context.Context, subDir, originalName string, content io.Reader) (*StoredFile, error)`。

接口越小，未来写新适配器（或写 Mock 测试）的成本就越低。

---

## 第 6 章：新项目落地速查清单

以后开新 Go 后端项目，可以直接对照这份清单避坑：

| 场景 | 推荐做法 | 反面踩坑 |
| :--- | :--- | :--- |
| **多规则重叠抽题 / 资源分配** | 二分图最大匹配（匈牙利算法）+ `rng.Shuffle` | 按顺序简单贪心抽，易误报资源不足 |
| **图遍历 / 多次递归去重** | `visited[i] == round` 整型时间戳 | 每轮 `make([]bool, n)` 反复分配与清零 |
| **小数金额 / 分数校验** | 乘 100 转 `int64`（`Cents`）计算与比较 | 直接用 `float64` 做 `==` 或累加 |
| **数据库事务管理** | `TxManager.InTx` + `Context` 透传，嵌套自动复用 | 全局 DB 单例 / 层层传 `*gorm.DB` |
| **大批量导入 / 耗时操作** | 解析、预检、加密放事务外；事务内复检 + `CreateInBatches` | 事务内循环 `bcrypt` 和逐条 `INSERT` |
| **跨多记录并发修改/删除** | 对主键 `sort.Strings` 排序后再 `FOR UPDATE` | 按请求原始乱序加锁导致死锁 |
| **GORM 更新零值（`0`/`false`/`""`）** | `Updates(map[string]any{...})` 或 `Select(...).Updates(s)` | 裸调 `Updates(struct)` 静默忽略零值 |
| **架构解耦与可测性** | 核心算法抽纯包（零 DB/HTTP）+ 单方法端口接口 | 业务逻辑全写在 Handler 或强绑具体三方库 |
