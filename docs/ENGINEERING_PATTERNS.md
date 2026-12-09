# `exam-theory` 核心工程设计与算法实战教程

> 本文档提炼自 `exam-theory` 项目中的真实生产代码，旨在用**通俗类比 + 反面踩坑 + 源码逐行拆解 + 可复用模板**的方式，系统讲解项目中 17 个最值得沉淀和复用的工程/算法模式。
>
> 无论是阅读本项目代码，还是在未来的 Go 后端项目中遇到「随机抽题/资源分配、小数精度、数据库事务、并发防死锁、超时补偿、定时任务防打架、批量回写、历史快照、延迟绑定、跨库升级、文件去重安全、树形防成环、跨库随机洗牌、防泄题视图裁剪、JWT 实时吊销、高并发锁降级与后台协程防毒丸、解耦架构」等问题，都可以直接对照本文落地。

---

## 目录

1. [第 1 章：二分图最大匹配（匈牙利算法）—— 多规则不重复随机抽题](#第-1-章二分图最大匹配匈牙利算法--多规则不重复随机抽题)
2. [第 2 章：整数分（`Cents`）计分法 —— 彻底消灭浮点精度坑](#第-2-章整数分cents计分法--彻底消灭浮点精度坑)
3. [第 3 章：`TxManager` + `Context` 事务透传 —— 告别层层传 `tx` 与全局单例](#第-3-章txmanager--context-事务透传--告别层层传-tx-与全局单例)
4. [第 4 章：事务瘦身与固定锁顺序 —— 高并发下的性能与防死锁](#第-4-章事务瘦身与固定锁顺序--高并发下的性能与防死锁)
5. [第 5 章：纯领域引擎 + 端口适配器 —— 零依赖单测与双模式演进](#第-5-章纯领域引擎--端口适配器--零依赖单测与双模式演进)
6. [第 6 章：哨兵错误 + 独立事务补偿 —— 消灭“超时自动交卷反被回滚”的经典坑](#第-6-章哨兵错误--独立事务补偿--消灭超时自动交卷反被回滚的经典坑)
7. [第 7 章：定时任务与人工干预防打架 —— 一次性状态锁 + 惰性触发](#第-7-章定时任务与人工干预防打架--一次性状态锁--惰性触发)
8. [第 8 章：按值分桶批量更新 —— 消灭事务内 N+1 逐条 UPDATE](#第-8-章按值分桶批量更新--消灭事务内-n1-逐条-update)
9. [第 9 章：三层不可变快照 —— 历史单据零失真与精简冻结](#第-9-章三层不可变快照--历史单据零失真与精简冻结)
10. [第 10 章：双键延迟绑定 —— 先导入名单、后注册登录自动对齐](#第-10-章双键延迟绑定--先导入名单后注册登录自动对齐)
11. [第 11 章：跨库幂等增量补列 —— 兼容 PG / OpenGauss / MySQL 的平滑升级](#第-11-章跨库幂等增量补列--兼容-pg--opengauss--mysql-的平滑升级)
12. [第 12 章：流式 SHA256 内容寻址去重 + 路径穿越防线](#第-12-章流式-sha256-内容寻址去重--路径穿越防线)
13. [第 13 章：跨库随机抽样与防撞种子随机源](#第-13-章跨库随机抽样与防撞种子随机源)
14. [第 14 章：无递归 SQL 的邻接表树形管理 —— 防成环与 BFS 子树收敛](#第-14-章无递归-sql-的邻接表树形管理--防成环与-bfs-子树收敛)
15. [第 15 章：按状态分级的防泄题视图裁剪 —— 单源 DTO 协议隔离](#第-15-章按状态分级的防泄题视图裁剪--单源-dto-协议隔离)
16. [第 16 章：JWT 令牌版本实时吊销与生产安全防线](#第-16-章jwt-令牌版本实时吊销与生产安全防线)
17. [第 17 章：高并发锁降级与后台协程游标防毒丸排空](#第-17-章高并发锁降级与后台协程游标防毒丸排空)
18. [第 18 章：新项目落地速查清单](#第-18-章新项目落地速查清单)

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

// 2. 校验分值合法性：拒绝 NaN/Inf、0 或极小正数（如 1e-9 四舍五入为 0 分）、超大值，以及超过 2 位小数（如 1.234）
func ValidScore(v float64) bool {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 || v > 9999.99 {
		return false
	}
	cents := Cents(v)
	if cents < 1 || cents > 999999 {
		return false
	}
	return math.Abs(v*100-float64(cents)) < 1e-6
}

// 3. 入库前规范化为精确两位小数
func Round2(v float64) float64 { return float64(Cents(v)) / 100 }

// 4. 对外展示时去掉多余的小数零（兼容负数）：8500 -> "85"，-150 -> "-1.5"
func formatCents(v int64) string {
	sign := ""
	if v < 0 {
		sign = "-"
		v = -v
	}
	text := fmt.Sprintf("%s%d.%02d", sign, v/100, v%100)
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

## 第 6 章：哨兵错误 + 独立事务补偿 —— 消灭“超时自动交卷反被回滚”的经典坑

> 核心源码：`internal/service/theory_attempt_service.go`（`errAttemptExpired`、`SaveAnswer`、`StartAttempt`）、`internal/service/theory_practice_service.go`（`errPracticeExpired`、`SavePracticeAnswer`）

### 6.1 隐蔽的事务回滚陷阱

假设考生正在答题，在截止时间过后的第 1 秒点了一下“保存本题作答”。最容易写出的**错误代码**是：

```go
err := s.tx.InTx(ctx, func(txCtx context.Context) error {
	attempt, _ := s.attempts.GetByIDForUpdate(txCtx, attemptID)
	if attempt.DeadlineAt != nil && !time.Now().Before(*attempt.DeadlineAt) {
		// ❌ 致命错误：在这里结算交卷，然后 return BizError！
		_, _, _ = s.settleAttempt(txCtx, attemptID, model.SubmitTypeTimeout)
		return NewBizError("已超过答题截止时间，系统已自动交卷")
	}
	// ... 正常保存作答
})
```

**为什么会翻车？**
因为 `s.tx.InTx` 只要收到回调函数返回了**非 `nil` 的 error**，就会自动执行 **`ROLLBACK`**！而 `settleAttempt` 复用了外层事务 `txCtx`，结果你辛辛苦苦判完分、写完总分，最后因为返回了 `NewBizError(...)`，**整个自动交卷被数据库一把回滚了**！前端弹出“已自动交卷”，刷新一看答卷还是“进行中”。

### 6.2 本项目正解：哨兵错误跳出 + 事务外独立提交

```go
// 定义包内私有哨兵错误
var errAttemptExpired = errors.New("attempt_expired")

err := s.tx.InTx(ctx, func(txCtx context.Context) error {
	attempt, err := s.attempts.GetByIDForUpdate(txCtx, attemptID)
	...
	if attempt.DeadlineAt != nil && !now.Before(*attempt.DeadlineAt) {
		// 1. 事务内不做写操作，直接用哨兵错误干净结束当前事务
		return errAttemptExpired
	}
	// ... 正常保存作答
	return nil
})

// 2. 跳出外层事务后，捕获哨兵错误，开启“独立事务”完成超时结算并真正 COMMIT
if errors.Is(err, errAttemptExpired) {
	_, _, _ = s.settleAttempt(ctx, attemptID, model.SubmitTypeTimeout)
	return nil, NewBizError("已超过答题截止时间，系统已自动交卷")
}
```

```mermaid
sequenceDiagram
    participant C as 考生请求 SaveAnswer
    participant T1 as 事务 1 (保存作答)
    participant T2 as 事务 2 (超时结算)

    C->>T1: BEGIN + 锁答卷
    T1-->>C: 发现超时 → return errAttemptExpired (安全退出)
    C->>T2: BEGIN + settleAttempt(SubmitTypeTimeout)
    T2->>T2: 判分 + 写总分 + COMMIT ✅
    C-->>C: 返回 BizError("已超时，系统已自动交卷")
```

### 6.3 还能用在哪些场景？
凡是**“写操作校验失败的同时，需要把某种状态变更真正持久化”**的场景，都必须用这种模式：
- 订单支付校验发现订单已过期 → 事务外独立关单释放库存，再返回“订单已超时关闭”；
- 优惠券核销发现已过有效期 → 事务外独立置为“已过期”，再提示用户；
- 登录连续输错密码达到上限 → 事务外独立递增失败计数/锁定账号，再返回“密码错误”。

---

## 第 7 章：定时任务与人工干预防打架 —— 一次性状态锁 + 惰性触发

> 核心源码：`internal/service/theory_exam_service.go`（`resolveExamOpenOnCreate`、`resolveExamOpenOnUpdate`、`StartAutoOpenLoop`）、`internal/repo/exam_repo.go`（`AutoOpenDueExams`、`UpdateOpen`）

### 7.1 定时任务最容易踩的“跟人打架”坑

需求：创建考核时如果填了未来开始时间 `start_at = 09:00`，默认暂不开放（`is_open = false`），到了 `09:00` 后台定时协程自动把它改成 `is_open = true`。

如果只靠一个字段 `is_open` 来扫：
```sql
-- ❌ 反面教材：只要没开放且到点就打开
UPDATE exam_theory_exam SET is_open = true
WHERE is_open = false AND start_at <= CURRENT_TIMESTAMP;
```
**灾难场景**：`09:00` 系统自动开放了考试；`09:05` 考场突发状况，考务老师手动点“关闭考试”（`is_open = false`）；结果 **10 秒后定时协程一觉醒来，又把它悄悄打开了**！

### 7.2 本项目正解：一次性状态锁 `auto_open_done` + 三重保障

引入一个极简布尔列 `auto_open_done`（是否已完成到点自动开放），规则只有 4 条：
1. **新建预约未来时间**：`is_open = false, auto_open_done = false`（进入自动开放队列）；
2. **定时任务到点触发**：只扫 `is_open = false AND auto_open_done = false AND start_at <= CURRENT_TIMESTAMP AND (end_at IS NULL OR end_at > CURRENT_TIMESTAMP)`，命中后同时置 `is_open = true, auto_open_done = true`；
3. **考务手动开关（`UpdateOpen`）**：无论手动开还是手动关，一律置 `auto_open_done = true` —— **人工操作具有最高优先级，定时任务绝不覆盖**；
4. **改期至未来（`UpdateExam`）**：如果编辑时把未开放考核的 `start_at` 改到了新的未来时间，自动重置 `auto_open_done = false`，重新纳入队列。

同时，所有后台定时任务（到点自动开放 + 超时自动交卷）统一采用**“三重保障”**：
- **启动补偿**：服务启动时立即执行一次 `runOnce()`，弥补重启停机期间错过的整点；
- **周期兜底**：每 10 秒 `time.NewTicker` 扫描一次，优雅退出时通过 `ctx.Done()` 立即停止；
- **请求入口惰性触发**：在 `ResolveExam` / `GetAttemptInfo` 等关键读入口，若发现答卷已过 `deadline_at`，不等后台 10 秒轮询，**当场触发幂等结算**，让前端 0 延迟看到正确状态。

---

## 第 8 章：按值分桶批量更新 —— 消灭事务内 N+1 逐条 UPDATE

> 核心源码：`internal/repo/attempt_repo.go`（`BatchUpdateQuestionGrades`）、`internal/repo/practice_repo.go`（`BatchUpdateQuestionGrades`）

### 8.1 为什么交卷判分不能循环 `UPDATE`？

一份试卷通常有 50–100 道题，交卷时要把每道题的 `is_correct`（对/错）和 `got_score`（实得分）写回 `exam_theory_attempt_question`：
- **反面做法 A（循环逐条 UPDATE）**：100 道题发 100 次 SQL 往返，在事务里把连接和行锁占住几十到上百毫秒，千人同时交卷直接拖垮数据库；
- **反面做法 B（手拼 `CASE WHEN ... END`）**：SQL 冗长易错，且参数过多时容易撞上 PG/OpenGauss 占位符上限或不同数据库的方言差异。

### 8.2 本项目正解：按结果分桶，100 题压缩成 2~4 条标准 SQL

观察考试判分的天然特征：
- 所有**答错的题**，结果完全一样：`is_correct = false, got_score = 0`；
- 所有**答对的题**，分值种类其实极少（通常只有 1 分、2 分、5 分这几种）。

因此在内存中按 `(is_correct, Cents(got_score))` 分桶：

```go
wrongIDs := make([]string, 0)
correctByCents := make(map[int64][]string)
scoreByCents := make(map[int64]float64)

for _, p := range patches {
	if !p.IsCorrect {
		wrongIDs = append(wrongIDs, p.ID)
		continue
	}
	c := theory.Cents(p.GotScore)
	correctByCents[c] = append(correctByCents[c], p.ID)
	scoreByCents[c] = theory.Round2(p.GotScore)
}
// 1 条 SQL 批量写全部错题
if len(wrongIDs) > 0 {
	r.DB(ctx).Model(&model.AttemptQuestion{}).Where("id IN ?", wrongIDs).
		Updates(map[string]any{"is_correct": false, "got_score": 0})
}
// 按分值分桶，每桶 1 条 SQL 批量写对题（通常仅 1~3 条）
for cents, ids := range correctByCents {
	r.DB(ctx).Model(&model.AttemptQuestion{}).Where("id IN ?", ids).
		Updates(map[string]any{"is_correct": true, "got_score": scoreByCents[cents]})
}
```

**效果**：100 道题从 **100 条 SQL 降至 2~4 条标准 SQL**，零方言依赖，PG 14 / OpenGauss 6.0.6 / MySQL 8 全兼容。

---

## 第 9 章：三层不可变快照 —— 历史单据零失真与精简冻结

> 核心源码：`internal/service/theory_exam_service.go`（`buildFrozenPaperSnapshot`）、`internal/model/exam.go`、`internal/repo/attempt_repo.go`（`buildRecordQuery`）

### 9.1 业务系统常见的“历史数据漂移”灾难

如果成绩表只存 `exam_id`、`user_id`、`question_id`，展示时实时 `JOIN` 人员表、试卷表、题库表，迟早会遇到：
- 考完试教员修订了题库里某道题的答案或删了题 → 历史答卷复盘对不上号；
- 员工改名、调动部门、离职软删 → 去年的成绩单部门变了、甚至姓名变成空；
- 未来接入组件模式时，外部宿主系统的人员库与本系统完全隔离。

### 9.2 本项目正解：三层渐进式快照 + 精简冻结

```mermaid
flowchart LR
    S1["第 1 层：建考核冻结试卷\nexam.paper_snapshot"] --> S2["第 2 层：配名单冻结考生\nparticipant(姓名/考号/证件号/部门)"]
    S2 --> S3["第 3 层：开考冻结答卷\nattempt_question(题干/选项/答案/配图/分值)"]
```

三个值得借鉴的工程细节：
1. **随机卷“精简冻结”而非全库复制**：题库可能有 5000 道题，但某场考试规则只抽“安全法规”知识点的 100 道候选题。`buildFrozenPaperSnapshot` 只把**至少命中一条规则的候选题目**写入 `exam.paper_snapshot`，既保证了考试完全脱离源题库独立运行，又避免了快照膨胀。
2. **答卷层“元数据瘦身”防存储放大与导出 OOM**：由于考生的实际题目已写入 `exam_theory_attempt_question`，`StartAttempt` 写入 `attempt.paper_snapshot` 时通过 `buildCompactPaperSnapshot` 剥离 `FrozenQuestions` / `Questions` / `Rules`，仅保留试卷名称、总分、分数线与时长等约 300 字节元数据——避免 1000 名考生重复复制 GB 级题池及万行成绩导出反序列化 OOM。
3. **历史记录查询完全脱钩主表**：`AttemptRepo.buildRecordQuery` 只联查 `exam_theory_attempt`、`exam_theory_exam`、`exam_theory_exam_participant` 三张自有快照表，**不 `JOIN` `exam_theory_user` 也不 `JOIN` `exam_theory_question`**，保证任意时刻导出历史成绩单 100% 还原当时现场。

---

## 第 10 章：双键延迟绑定 —— 先导入名单、后注册登录自动对齐

> 核心源码：`internal/repo/exam_participant_repo.go`（`findByExamAndPrincipal`、`BindUserID`）、`internal/service/theory_attempt_service.go`（`ensureParticipantForStudent`）

### 10.1 真实业务中的“鸡生蛋”顺序问题

在考务实际操作中，常见流程并不是“先建好全部账号再配考试名单”，而是：
- 考务先拿到一份 Excel 参训名单（只有姓名、身份证号、单位），直接导入本场考核；
- 此时很多考生**还没在系统里注册账号**（所以名单表里的 `user_id` 为空）；
- 考试当天，考生自助注册或通过外部 SSO 首次登录并扫码，系统怎么精准认出“你就是名单里的那个人”？

### 10.2 本项目正解：内部主键 + 规范化业务对齐键 + 首次命中回填

1. **双键并存**：名单表同时存 `user_id`（本系统内部 UUID）与 `identity_no`（跨系统业务对齐键，入库统一 `strings.ToUpper(strings.TrimSpace(...))`）；
2. **导入时尽量预绑定**：Excel 导入名单时，事务外先按 `identity_no` 批量查一次 `exam_theory_user`，已建号的直接填上 `user_id`，未建号的先留空；
3. **扫码/开考时延迟补绑**：查询时用 `WHERE exam_id = ? AND (user_id = ? OR identity_no = ?)`；一旦通过 `identity_no` 命中且 `participant.UserID == ""`，顺手调用 `BindUserID` 把 `principal.UserID` 补写回去。

这一模式不仅让独立模式的“先导入名单、后注册参考”丝滑顺畅，也为阶段二组件模式对接外部宿主用户体系（JIT 懒同步）提前铺平了道路。

---

## 第 11 章：跨库幂等增量补列 —— 兼容 PG / OpenGauss / MySQL 的平滑升级

> 核心源码：`internal/db/schema.go`（`columnMigrations`、`AddColumnIfMissing`、`postMigrationStatements`）

### 11.1 为什么不能直接用 `AutoMigrate` 或 `ADD COLUMN IF NOT EXISTS`？

- GORM 的 `AutoMigrate` 在 OpenGauss 6.0.6 上执行部分元数据探测和 `ALTER COLUMN` 时容易触发语法不兼容报错；
- PostgreSQL 专属的 `ALTER TABLE ... ADD COLUMN IF NOT EXISTS` 在 **OpenGauss 6.0.6 和 MySQL 8 中均不支持**；
- 如果为老库新增了一个带索引的字段（如 `exam_theory_user.dept_id` 或 `exam_theory_exam.auto_open_done`），直接把 `CREATE INDEX` 写在补列前面，老库启动就会直接报“列不存在”。

### 11.2 本项目正解：三段式受控启动迁移

```go
// 第 1 段：CREATE TABLE IF NOT EXISTS（新库一步到位）
// 第 2 段：通过标准 information_schema.columns 探测并幂等补列（老库平滑升级）
func AddColumnIfMissing(gormDB *gorm.DB, tableName, columnName, columnDef string) error {
	var count int64
	query := `SELECT count(*) FROM information_schema.columns WHERE table_schema = CURRENT_SCHEMA() AND table_name = ? AND column_name = ?`
	if gormDB.Dialector.Name() == "mysql" {
		query = `SELECT count(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = ? AND column_name = ?`
	}
	if err := gormDB.Raw(query, tableName, columnName).Scan(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	return gormDB.Exec(fmt.Sprintf(`ALTER TABLE %s ADD COLUMN %s %s`, tableName, columnName, columnDef)).Error
}
// 第 3 段：postMigrationStatements（依赖新增列的索引统一在补列之后创建）
```

只需在 `columnMigrations` 切片里追加一行 `{Table, Column, Definition}`，即可同时保证**全新部署**与**历史老库升级**在 PG 14、OpenGauss 6.0.6、MySQL 8 上全部零报错、幂等可重入。

---

## 第 12 章：流式 SHA256 内容寻址去重 + 路径穿越防线

> 核心源码：`internal/storage/local.go`（`Save`）、`internal/service/file_service.go`（`Upload`、`sanitizeFileTip`）

### 12.1 文件上传最容易踩的两个坑

1. **重复文件反复落盘**：Excel 题库批量导入时，几十道消防标志题可能嵌入同一张示意图，或者教员重复上传同一份题图。如果每次都无脑生成新 UUID 落盘，磁盘与元数据表会迅速膨胀；
2. **路径穿越漏洞（Path Traversal）**：接口允许前端传 `file_tip`（子目录名）和原始文件名，如果直接 `filepath.Join(baseDir, fileTip, originalName)`，恶意构造 `file_tip = "../../conf"` 就能把文件写到配置目录甚至覆盖系统文件。

### 12.2 本项目正解：内容寻址复用 + `io.MultiWriter` + 白名单清洗

1. **先算指纹再复用（内容寻址）**：`FileService.Upload` 先对内容计算 `SHA256`，查 `exam_theory_file` 的 `file_hash` 索引；命中则直接返回已有 `FileDTO`，**零磁盘写入、零冗余记录**。
2. **单次流式双写 + Windows 句柄安全清理（`local.go`）**：底层 `LocalFileStore.Save` 借助 Go 标准库 `io.MultiWriter`，一次流式拷贝同时完成落盘和哈希计算；**必须先 `dst.Close()` 再在出错时 `os.Remove(diskPath)`**（否则在 Windows 下文件句柄未释放会导致删文件静默失败），且写库失败时调用 `FileStore.Delete` 回收孤儿文件：
```go
hasher := sha256.New()
written, copyErr := io.Copy(io.MultiWriter(dst, hasher), content)
closeErr := dst.Close()
if copyErr != nil {
	_ = os.Remove(diskPath)
	return nil, fmt.Errorf("写入文件失败: %w", copyErr)
}
if closeErr != nil {
	_ = os.Remove(diskPath)
	return nil, fmt.Errorf("关闭目标文件失败: %w", closeErr)
}
```
3. **四道上传安全防线（防路径穿越 + 防同源 Stored XSS）**：
   - **角色 + 内容白名单**：`/api/upload_file` 仅开放 `admin`/`manager`，`FileService.Upload` 强制校验图片后缀白名单（`png/jpg/jpeg/gif/bmp/webp`）并用 `image.DecodeConfig`/魔数核验真实文件内容与扩展名一致，严禁 `.html`/`.svg`/`.js`；
   - **路径隔离**：`originalName = filepath.Base(originalName)` + `uuid.NewString() + sanitizeExt(ext)`，`LocalFileStore` 侧用 `filepath.Abs` + `filepath.Rel` 严格校验目标路径不得逃逸出 `baseDir`；
   - **静态响应沙箱头**：`/uploads` 静态托管统一附加 `X-Content-Type-Options: nosniff` 与 `Content-Security-Policy: default-src 'none'; sandbox`；
   - **请求体硬上限**：在 Handler 读取 `c.FormFile` 前前置 `http.MaxBytesReader`，阻止超大请求溢写临时磁盘。

---

## 第 13 章：跨库随机抽样与防撞种子随机源

> 核心源码：`internal/service/theory_paper_preview.go`（`newTheoryRand`）、`internal/service/theory_practice_service.go`（`selectPracticeBankQuestions`）

### 13.1 两个隐蔽的随机抽题坑

1. **数据库随机排序的方言分裂与性能坑**：PostgreSQL / OpenGauss 写 `ORDER BY RANDOM()`，MySQL 写 `ORDER BY RAND()` —— 不仅直接破坏跨库兼容，还会迫使数据库对全部候选行生成随机数后做全量排序；
2. **高并发下的 `UnixNano` 撞种子坑**：很多项目在并发开考时写 `rand.New(rand.NewSource(time.Now().UnixNano()))`。在 Windows（时钟粒度较粗）或整点百人同时点击“开始考试”的瞬间，多个请求极易拿到**相同的纳秒时间戳**，导致不同考生抽到完全相同的题目顺序！

### 13.2 本项目正解：确定性查询 + `crypto/rand` 播种 + 应用层洗牌

```go
// 使用操作系统加密随机源播种，彻底消灭并发撞种子
func newTheoryRand() *mrand.Rand {
	var b [8]byte
	if _, err := crand.Read(b[:]); err == nil {
		return mrand.New(mrand.NewSource(int64(binary.LittleEndian.Uint64(b[:]))))
	}
	return mrand.New(mrand.NewSource(time.Now().UnixNano()))
}
```
题库刷题抽题时，数据库只按确定性索引顺序 `ORDER BY create_at ASC, question_id ASC` 返回候选集，应用层按需用 `rng.Shuffle(...)` 原地做 Fisher-Yates 洗牌再截取前 `limit` 题：
- **100% 跨库零方言**：PG 14 / OpenGauss 6.0.6 / MySQL 8 SQL 完全一致；
- **并发绝对独立**：每个请求持有独立 `*mrand.Rand` 实例（无全局锁竞争、不撞种子）。

---

## 第 14 章：无递归 SQL 的邻接表树形管理 —— 防成环与 BFS 子树收敛

> 核心源码：`internal/service/dept_service.go`（`collectSubtreeIDsFromList`、`Update`）

### 14.1 为什么不用 `WITH RECURSIVE`？

组织部门树通常在几十到几千个节点之间（极轻量）。如果为了查某部门下的全部子孙部门去写数据库递归 CTE（`WITH RECURSIVE`），不仅在旧版国产库/MySQL 兼容性上容易踩坑，一旦存在脏数据成环还会把数据库 CPU 打满。

### 14.2 本项目正解：全量轻查 + 内存 BFS（带 `visited` 护栏）+ 祖先链防成环

1. **编辑父部门并发锁 + 防成环（`dept_service.go` `hasDeptCycle`）**：事务内先按 `dept_id ASC` 锁定部门树（`ListAllForUpdate`，杜绝并发把 `A→B` 与 `B→A` 同时改成环），再沿 `parentID` 向上追溯并维护 `visited` 集合（即使历史脏数据成环也能快速终止，绝不死循环）：
```go
func hasDeptCycle(byID map[string]model.Dept, deptID, parentID string) bool {
	visited := make(map[string]struct{}, len(byID))
	cur := parentID
	for cur != "" {
		if cur == deptID {
			return true
		}
		if _, seen := visited[cur]; seen {
			return true
		}
		visited[cur] = struct{}{}
		node, ok := byID[cur]
		if !ok {
			break
		}
		cur = node.ParentID
	}
	return false
}
```
2. **子树 ID 收集（BFS + `visited` 防脏数据死循环）**：筛选某部门及其全部下级人员时，在内存中用队列做 BFS，同时维护 `visited` 集合，即便历史数据异常出现环也能在 $O(N)$ 内安全结束；
3. **改名同事务同步冗余**：部门改名时在同一事务内同步刷新人员表的冗余 `dept_name`，兼顾列表查询零 `JOIN` 性能与名称一致性。

---

## 第 15 章：按状态分级的防泄题视图裁剪 —— 单源 DTO 协议隔离

> 核心源码：`internal/service/theory_attempt_service.go`（`buildAttemptQuestionDTO`）、`internal/service/theory_practice_service.go`（`buildPracticeQuestionDTO`、`buildPracticeDetailDTO`）

### 15.1 前端隐藏 ≠ 安全

考试/刷题系统最常见的安全事故是：**后端接口把 `answer` 和 `analysis` 全量返回给前端，只靠前端 `v-if="status === 2"` 隐藏** —— 考生打开浏览器 F12 看一眼 Network 响应就能直接抄满分。

### 15.2 本项目正解：服务端 `reveal` 开关 + JSON `omitempty` 协议层裁剪

无论是正式考试还是理论练习，都复用同一套题目 DTO，但对敏感字段统一标注 `omitempty` 且由服务端按业务状态决定是否填充：
```go
// 正式考试：仅已交卷（status=2）或管理端查看时 reveal = true！
// 注意反面踩坑：绝不能写成 status != Running，否则“已作废（status=3）”答卷会在重考前把整套标准答案泄给考生！
revealAnswer := attempt.Status == model.AttemptStatusSubmitted

// 理论练习：
revealAll := p.Status != model.PracticeStatusRunning
for _, q := range qRows {
	// 模拟练习进行中全程隐藏；题库刷题仅对已作答的单题即时揭晓；结束后全量揭晓
	reveal := revealAll || (p.PracticeType == model.PracticeTypeBank && q.Answered)
	questions = append(questions, buildPracticeQuestionDTO(q, reveal))
}
```
当 `reveal == false` 时，`Answer`、`AnswerText`、`Analysis`、`IsCorrect`、`GotScore` 保持零值/`nil`，经 `omitempty` 序列化后**根本不会出现在 HTTP 响应 JSON 中**。既避免了维护“答题中 DTO / 复盘 DTO”两套重复结构体的维护成本，又从协议层彻底封死了抓包泄题与作废重考泄题。

---

## 第 16 章：JWT 令牌版本实时吊销与生产安全防线

> 核心源码：`internal/auth/jwt.go`、`cmd/server/main.go`、`internal/repo/user_repo.go`、`internal/api/auth_handler.go`、`internal/api/router.go`、`internal/api/response.go`

### 16.1 纯无状态 JWT 的四大线上安全与体验坑

1. **停用/删号/降权/改密不生效**：纯无状态 JWT 只看签名和 `exp`，管理员把涉事账号停用或把 `admin` 降级为 `examinee` 后，对方手里的旧 Token 在 24 小时有效期内依然能正常调用所有管理接口；
2. **弱密钥与算法混淆**：空密钥或默认占位密钥在生产环境未阻断启动，或验签时未收紧至单一算法（如仅允许 `HS256`）；
3. **生产响应直出底层错误**：把 `dbErr.Error()` 直接塞进 JSON 响应的 `error` 字段，线上会把表名、列名、约束名暴露给攻击者，却没在服务端写结构化日志；
4. **考试中途掉登录 vs 无限制续命**：固定有效期容易让临近过期开考的考生在交卷时突然 `code = -2`；而如果草率做滑动续期，又会踩中「泄露 Token 无限续命」「跨域前端读不到自定义响应头」「改密请求反而回吐旧版本新 Token」三个经典坑。

### 16.2 本项目正解：`token_version` 递增 + 响应头有界静默续期 + 生产脱敏

1. **轻量令牌版本号（`exam_theory_user.token_version`）**：
   - 登录签发 JWT 时写入当前 `ver: user.TokenVersion`；
   - 凡涉及安全敏感变更（修改密码、重置密码、停用/启用、软删除、变更角色），在同一写库操作中将 `token_version = token_version + 1`；
   - 在 `LocalJWTAuth` 中提供解耦的 `SetValidator` 钩子：验签通过后实时核对用户未软删、`status == 1` 且 `user.TokenVersion == cl.TokenVersion`，同时用数据库最新 `Role / Name / DeptName / IdentityNo` 构造 `Principal`（保留无钩子模式供纯单元测试与外部适配器复用）。
2. **启动期密钥门禁与算法白名单**：
   - 任意模式下空 `jwt_secret` 直接拒绝启动，生产 `release` 模式下 `< 32` 字节或占位值直接 `Fatal`；
   - 验签显式指定 `jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()})`。
3. **日志与脱敏分离**：
   - API 中间件注入 Zap 日志器与 `hideErrorDetail`（`release` 模式为 `true`）：遇到底层 `err != nil` 先写 Zap 结构化日志，响应体中 `release` 模式将 `Envelope.Error` 置空，兼顾研发期排障与生产期防信息泄露。
4. **响应头有界静默续期（零 Redis 滑动过期）**：
   - **触发条件**：在 `LocalJWTAuth.Authenticate` 验签与 `PrincipalValidator` 全部通过后执行 `tryRenew`；当剩余有效期 `<= renewWindow`（默认 4h，配置超过 `ttl/2` 时自动收窄防每次请求都换发）时，用最新 `Principal` 与当前 `TokenVersion` 签发新 JWT，写入响应头 `X-New-Token` 与 `X-New-Token-Expires-At`；
   - **绝对上限防无限续命**：Claims 携带首次登录时间 `auth_time`，续期后的过期时间按 `min(now + ttl, auth_time + maxSession)`（默认 7 天）截断，一旦触达上限便不再续期，强制重新登录；
   - **CORS 暴露与改密清除**：CORS 的 `ExposeHeaders` 显式暴露 `X-New-Token` 和 `X-New-Token-Expires-At`，否则跨域场景下浏览器 JS 读不到；`ChangePassword` 在改密成功递增 `token_version` 后主动 `c.Writer.Header().Del(...)` 清除本次请求可能写入的旧版本续期头，避免前端拿失效新 Token 覆盖本地凭证。

---

## 第 17 章：高并发锁降级与后台协程游标防毒丸排空

> 核心源码：`internal/service/theory_attempt_service.go`（`StartAttempt`、`autoSubmitTimeoutAttempts`）、`internal/service/theory_practice_service.go`（`settleExpiredPractices`）、`cmd/server/main.go`

### 17.1 两个真实压测才会爆的坑

1. **整点开考全局单行锁雪崩**：如果 `StartAttempt` 一进来就 `SELECT ... FROM exam_theory_exam WHERE exam_id = ? FOR UPDATE`，并在锁内反序列化几十万字节的冻结快照、跑匈牙利抽题、批量插入 100 道题，那么 500 名考生整点同时点击“开始考试”就会全部排在同一把 `exam` 行锁上串行等待，直接雪崩超时；
2. **后台定时任务“毒丸卡死”与停机强杀**：
   - 若超时扫表只写 `ORDER BY deadline_at ASC LIMIT 100` 且忽略单条错误，一旦最老的 100 条里混入持续报错的坏数据，队列将永久卡死，后续正常过期答卷全部饿死；
   - 裸 `go` 协程无 `defer recover()`，单次意外 panic 直接击穿整个进程；进程收到 `SIGTERM` 时未等协程结束当前判分事务就退出，可能造成半截中断。

### 17.2 本项目正解：锁粒度降级 + 游标排空 + 优雅退场

1. **开考锁降级（从“锁整场”降到“锁个人”）**：
   - 事务外先读取 `exam`、解析快照、完成抽题与精简元数据构建；
   - 仅在 `open` 模式首次补录 `participant` 时走极短事务锁 `exam`；
   - 正式建卷事务只锁**当前考生自己的 `participant` 行与 `attempt` 行**，并复查 `exam` 开放状态与 `paper_id` 未变更。千人整点开考互不阻塞！
2. **后台协程防毒丸四件套**：
   - **Panic 兜底**：每次 `runOnce()` 头部加 `defer recover()`，异常转为 `onError` 日志而不崩进程；
   - **复合游标排空**：按 `(deadline_at, id)` 游标分批查询（`batchSize=100, maxBatches=10`），单条失败通过 `onError` 告警并继续推进游标，绝不卡死队列，同时单轮即可排空千人齐到期积压；
   - **单轮超时边界**：每轮 `runOnce()` 独立派生 `context.WithTimeout` 防止 DB 抖动永久挂死；
   - **优雅停机**：`main.go` 用 `sync.WaitGroup` 托管全部后台协程，收到退出信号后先 `srv.Shutdown`，再 `bgCancel()` + 带超时等待 `bgWG.Wait()`，最后关闭 `sqlDB`。

---

## 第 18 章：新项目落地速查清单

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
| **校验失败但需持久化状态变更** | 事务内返回哨兵错误，事务外独立事务补偿提交 | 事务内写库后返回 `BizError` 导致被回滚 |
| **定时自动任务与人工开关共存** | 引入一次性状态锁（`auto_open_done`）+ 启动补偿 + 惰性触发 | 无状态轮询覆盖人工手动关闭操作 |
| **事务内批量更新不同值** | 按值分桶（Group-by-Value）+ `WHERE id IN ?` 批量更新 | 事务内循环 N 次单条 `UPDATE` 或拼方言 SQL |
| **历史单据/成绩防漂移** | 三层不可变快照（精简题池/人员快照/答卷明细），查询不 JOIN 主表 | 实时 JOIN 可变主表导致历史记录失真 |
| **先导名单后建账号对齐** | `user_id` + 规范化业务对齐键（`identity_no`）双键匹配并延迟补绑 | 强依赖预先创建好内部 `user_id` |
| **跨库平滑加字段（含国产库）** | 查 `information_schema.columns` 幂等补列 + 补列后建索引 | 生产直接跑 `AutoMigrate` 或 `ADD COLUMN IF NOT EXISTS` |
| **文件上传去重与防路径穿越** | `SHA256` 内容寻址复用 + `io.MultiWriter` 流式双写 + 白名单清洗目录 | 重复落盘或直接拼接用户传入路径导致 `../` 穿越 |
| **跨库随机抽样与高并发随机源** | 确定性 SQL + `crypto/rand` 播种独立 `math/rand` 应用层洗牌 | `ORDER BY RANDOM()/RAND()` 方言分裂或 `UnixNano` 撞种子 |
| **中小规模树形结构管理** | 内存 BFS（带 `visited`）+ 祖先链防成环 + 改名同事务同步冗余 | 强依赖 `WITH RECURSIVE` 跨库踩坑或遗漏成环校验 |
| **答题中/作废防抓包泄题** | 服务端仅在 `Submitted` 传 `reveal=true` + JSON `omitempty` 裁剪 | 后端全量返回或写成 `status != Running` 导致作废重考泄题 |
| **JWT 吊销、续期与生产安全** | `token_version` 递增 + 实时校验钩子 + 响应头有界静默续期（`auth_time` 上限 + CORS 暴露 + 改密清头）+ 强密钥门禁 | 纯无状态 JWT 改密/停用仍有效，或滑动续期无上限/未暴露 CORS 头/改密回吐旧版本 Token |
| **高并发开考与后台扫表** | 事务外预抽题只锁个人行；后台协程 `recover()` + 游标分批排空 + `WaitGroup` 退场 | 整场共享单行锁串行超时，或固定 `LIMIT` 被单条毒丸永久卡死 |
| **跨库模糊查询与 DSN 连接** | 统一 `LIKE ? ESCAPE '!'` 转义 `%`/`_`/`!`；DSN 参数值逐项转义加引号 | 搜 `%`/`_` 匹配全表，或密码含空格/引号连库失败 |
| **Excel 导入导出健壮性** | 导入限制解压体积与行数 + 分片 `IN` 查重；导出消毒 `= + - @` 防公式注入 | Zip 炸弹/超大 `IN` 打垮服务，或单元格公式注入 |
| **架构解耦与可测性** | 核心算法抽纯包（零 DB/HTTP）+ 极简端口接口 | 业务逻辑全写在 Handler 或强绑具体三方库 |
