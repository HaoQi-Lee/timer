# 待办记录（一句话录入 · LLM 解析 · 月历 / 热力图 / 周统计）设计

## 目标

在上班计时器里加一个待办功能：

1. **一句话录入**：输入「明天下午3点写周报」，由 LLM（或内置规则）解析出标题、日期、时间、标签，
   自动落到对应日期（"时间格"）。
2. **月历筛选**：按月查看每天的待办数量，按状态 / 标签筛选，点某天看当天清单并勾完成。
3. **18 周热力图**：GitHub 风格，复盘每天完成了多少。
4. **周统计**：每周计划 / 完成，连续完成天数，总完成率。

主窗口只加一行「今日待办」小条；完整功能在一个独立面板里。

## 关键决策

| 决策 | 选择 | 理由 |
| --- | --- | --- |
| LLM 接入 | OpenAI 兼容协议 `/chat/completions`，设置里填 Base URL / API Key / 模型名 | 一套协议通吃 DeepSeek / 智谱 / Kimi / 通义 / Ollama / OpenAI / Claude 兼容端点；不绑死供应商 |
| 未配置 LLM | 内置规则解析器（纯离线） | 桌面挂件不能因为没网 / 没填 key 就废掉核心功能 |
| LLM 失败 | 自动回退规则解析，待办照常落库，标记来源为 `rules` | 用户输入永远不丢 |
| 存储 | 独立 `todos.json`，与 `settings.json` 同目录 | `settings.json` 被主进程与宠物进程同时读写，且待办会越积越多，不该混在一起 |
| 界面 | 主窗口加一行小条 + 独立 760×700 面板 | 340 宽放不下月历 + 热力图；面板沿用它已有的 overlay 撑窗模式；700 高是为了 6 行月份下当天清单还能留出 200px |
| API Key | 明文存 `settings.json` | 本地单机应用，与其它配置同目录；不走系统钥匙串 |

## 数据模型

`internal/todo`

```go
// Todo 一条待办。
type Todo struct {
    ID        string     `json:"id"`                 // 8 位随机 hex
    Title     string      `json:"title"`              // 清洗后的标题
    Date      string      `json:"date"`               // YYYY-MM-DD（本地时区）
    Time      string      `json:"time"`               // HH:MM，没解析到为空
    Slot      string      `json:"slot"`               // morning / afternoon / evening / anytime
    Tag       string      `json:"tag"`                // 工作 / 学习 / 健康 / 生活
    Raw       string      `json:"raw"`                // 用户原句
    Done      bool        `json:"done"`
    CreatedAt time.Time   `json:"createdAt"`
    DoneAt    *time.Time  `json:"doneAt,omitempty"`
    ParsedBy  string      `json:"parsedBy"`           // llm / rules / manual
}

// Draft 解析器输出，Add 之前还不是一条待办。
type Draft struct {
    Title string
    Date  string // YYYY-MM-DD
    Time  string // HH:MM 或空
    Slot  string
    Tag   string
}
```

合法标签固定为 `工作`、`学习`、`健康`、`生活`；不认识的归 `生活`。
时段固定为 `morning`、`afternoon`、`evening`、`anytime`。

### Store

```go
type Store struct { /* mu, path, items, now func() time.Time */ }

func Open(path string) (*Store, error)        // 文件不存在 → 空库；解析失败 → 备份后空库
func (s *Store) Add(d Draft, raw, parsedBy string) (Todo, error)
func (s *Store) Toggle(id string) (Todo, error)
func (s *Store) Delete(id string) error
func (s *Store) Update(t Todo) error          // 只允许改 Title/Date/Time/Tag；Slot 由 Time 重算
func (s *Store) All() []Todo                  // 按 Date, Time, CreatedAt 排序
```

- 写入与 `settings` 一样：临时文件 + `os.Rename` 原子替换。
- 解析失败时把坏文件改名为 `todos.json.corrupt-<时间戳>` 再从空库启动，不静默吞掉用户数据。
- `now` 可注入，统计函数全部以它为"今天"。

## 解析

### 规则解析器 `internal/todoparse`

`Parse(now time.Time, text string) (Draft, error)`，纯函数、可表驱动测试。

**预处理**：去首尾空白；全角数字 / 冒号转半角；去句尾标点。空串 → 错误。

**日期**（按顺序取第一个命中，命中后从文本里移除）：

| 表达式 | 含义 |
| --- | --- |
| `今天` `今晚` | 今天 |
| `明天` `明晚` `次日` | 明天 |
| `后天` | +2 天 |
| `大后天` | +3 天 |
| `(周\|星期\|礼拜)[一二三四五六日天]` | 最近的一个该星期几（含今天） |
| `(这\|本)(周\|星期\|礼拜)X` | 本周（周一起算）的该天，哪怕已过去 |
| `下(周\|星期\|礼拜)X` | 下周的该天 |
| `下下(周\|星期\|礼拜)X` | 下下周的该天 |
| `[YYYY年]M月D[日\|号]` | 没写年份取今年；已过则取明年 |
| `M[-/.]D`（后面不跟 `:mm`） | 同上 |

**时间**（取第一个命中并移除）：

- 时段词：`凌晨` `早上` `早晨` `上午` `中午` `下午` `傍晚` `晚上` `夜里` `午夜`
- 时刻：`(数字|中文数字)(点|时)` 后可接 `半` / `一刻` / `三刻` / `N分` / `N`；或 `H:MM` / `H：MM`
- 中文数字支持 `零一二两三四五六七八九十` 及组合（十四、二十三）
- 时段词决定上/下午：`下午3点` → 15:00，`晚上8点` → 20:00，`中午12点` → 12:00，`凌晨2点` → 02:00；
  无时段词按 24 小时制；结果超出 0–23 视为无效（忽略该时间）
- `半` → 30 分，`一刻` → 15，`三刻` → 45

**推断**：

- 没写日期、写了时间且该时刻早于 now → 明天；否则今天
- 没写日期也没写时间 → 今天，时段 `anytime`
- 时段：有时刻按 <12 → morning、<18 → afternoon、其余 evening；只有时段词则按词；否则 `anytime`

**标签**：按 `工作 → 学习 → 健康 → 生活` 顺序匹配关键词表，首个命中即用；都不中为 `生活`。
关键词表（可扩）：工作 = 会议 周报 上线 需求 代码 评审 加班 汇报 排期 客户 邮件 面试 发版 复盘；
学习 = 学习 看书 课程 刷题 复习 考试 读书 笔记 公开课；健康 = 健身 跑步 体检 吃药 喝水 瑜伽 散步 医院 复诊 睡觉。

**标题**：移除日期 / 时间表达式 → 去掉开头的 `记得 / 要 / 帮我 / 提醒我 / 别忘了 / 去 / 把` → 合并空白 → 去首尾标点；
结果为空则用原句。

### LLM 解析 `internal/llm`

```go
type Client struct {
    BaseURL string
    APIKey  string
    Model   string
    HTTP    *http.Client // 超时 20s
}

func (c *Client) ParseTodo(ctx context.Context, now time.Time, text string) (Draft, error)
```

- `POST {BaseURL}/chat/completions`，`Authorization: Bearer <key>`（key 为空则不带）
- `temperature: 0`；system 提示词含当前时间（`2006-01-02 15:04 星期一`）、输出规则与 JSON 结构；user 为原句
- 期望输出 `{"title","date":"YYYY-MM-DD","time":"HH:MM"|""，"tag","slot"}`；不传 `response_format`（兼容性最好）
- 从 `choices[0].message.content` 取文本，剥掉 ``` 围栏，截取首个 `{` 到最后一个 `}` 再 `json.Unmarshal`
- 校验：date / time 格式不对 → 错误；title 为空 → 错误；tag 不在合法集合 → `生活`；slot 为空按时段推导
- 任何错误直接返回，由调用方回退规则

## 统计口径

全部以 `now` 为"今天"，周一起算。

```go
type DayCount struct { Date string; Count int }       // 热力图一格
type Week     struct { Start string; Planned, Done int; Completion float64 }
type Stats    struct {
    Days      []DayCount // 18 周 × 7 天 = 126 格，含未来空格
    Weeks     []Week     // 18 周
    TotalDone, TotalPending, Overdue int
    StreakDays  int       // 连续有完成的天数：从今天往回数；今天还没完成则从昨天起
    ThisWeekPlanned, ThisWeekDone int
    CompletionRate float64 // TotalDone / (TotalDone + TotalPending)
}
type Summary struct {           // 主窗口小条用
    TodayDue, TodayDone, Overdue int
    Next string                 // "15:00 写周报" / "逾期 · 12/20 写周报" / "明天 · 写周报" / "03/05 · 提交" / ""
}
```

- **热力图**：窗口 = 本周（含）往前共 18 周；`Count` = `Done && DoneAt` 落在该天的待办数。
  等级：0 → L0，1 → L1，2–3 → L2，≥4 → L3。固定单色阶梯，**不随状态色变**。
- **周统计**：`Planned` = `Date` 落在该周的待办数（含未来）；`Done` = 其中已完成的；
  `Completion = Done/Planned`，`Planned == 0` 时为 0。
- **Next**：未完成待办按 `Date, Time（空排最后）, CreatedAt` 升序取第一条；
  `Date < 今天` 前缀 `逾期 · MM/DD`，今天只显时间，明天前缀 `明天`，其余前缀 `MM/DD`。

## App 绑定（新文件 `todo.go`）

```go
func (a *App) AddTodo(text string) (todo.Todo, error)         // LLM 已配置走 LLM，失败回退规则
func (a *App) TodosForMonth(month string) []todo.Todo          // "YYYY-MM"，非法取当月
func (a *App) TodoStats() todo.Stats
func (a *App) ToggleTodo(id string) (todo.Todo, error)
func (a *App) DeleteTodo(id string) error
func (a *App) UpdateTodo(t todo.Todo) error
```

- `App` 新增字段 `todos *todo.Store`（`NewApp` 里 `Open`）、`now func() time.Time`（默认 `time.Now`，测试注入）。
- `Snapshot` 新增 `TodoTotal` `TodoDone` `TodoOverdue int` 与 `TodoNext string`（每 500ms 随 tick 一起推）。
- 宠物进程复用同一 `Snapshot`，多出来的字段无害。

### Settings 新增

```go
LLMBaseURL string `json:"llmBaseUrl"`
LLMApiKey  string `json:"llmApiKey"`
LLMModel   string `json:"llmModel"`
```

`Normalize` 去空格、去 URL 末尾 `/`。`LLMConfigured()` = BaseURL 与 Model 都非空（Ollama 本地不需要 key）。
`timerSignature` 不变（宠物不关心 LLM 配置）。

## 前端

### 主窗口

- 工具栏新增 ✅ 按钮（`#btnTodo`）；右键菜单新增「待办…」
- 底部新增 `.todo-strip`：左 `✅ 待办 2/5`，右 `下一项 15:00 写周报`；`逾期 N` 时标红；没有待办显示 `记一笔待办 →`
- 整条可点，打开待办面板
- 窗口尺寸：`WIDGET_SIZE` 340×500 → **340×540**（`main.go` 的 `Height` / `MinHeight` 同步）

### 待办面板（独立 overlay，`#todoOverlay`，**760×700**）

```
┌──────────────────────────────────────────────────────────────────┐
│ 待办                                                          ✕ │
├──────────────────────────────────────────────────────────────────┤
│ [ 一句话记待办，如：明天下午3点写周报                        ] [添加]│
│ 已放到 12月25日 周四 15:00 · AI                                  │
├───────────────────────────────────────┬──────────────────────────┤
│ ‹  2026年12月  ›  今天   ○全部 ●未完成  [全部][工作][生活]        │
│ 一  二  三  四  五  六  日             │ 近 18 周完成             │
│ ┌──┐┌──┐┌──┐┌──┐┌──┐┌──┐┌──┐        │    □■□□■□                │
│ │ 1││ 2││● ││●●││  ││  ││  │        │ 一 □■□□■□■□□■□□□■□□□□□      │
│ └──┘└──┘└──┘└──┘└──┘└──┘└──┘        │ 二 …                     │
│ …                                     │ 日 …                     │
│                                       │ 少 □■■■ 多               │
│ 12月24日 星期四 · 今天                 │──────────────────────────│
│ ○ 09:30 站会          工作      ✎ ✕   │ 本周 3/5 · 连续 4 天      │
│ ● 15:00 写周报        工作      ✎ ✕   │ 总完成率 62% · 逾期 1     │
│ ○ 逾期 12/20 交报销    生活      ✎ ✕   │ ▁▃▅▂▇▃▁▂▄▅▃▂▁▃▄▂▅▃▁      │
└───────────────────────────────────────┴──────────────────────────┘
```

- **录入**：回车或点「添加」→ `AddTodo`；期间输入框禁用并显示「解析中…」；
  成功后清空输入、跳到该待办所在月份、选中那一天、在下方状态行显示结果（`AI` / `规则` 来源标记）
- **月历**：7 列，周一起；格子显示日期 + 最多 3 个标签色点 + `+N`；
  今天描边、选中填充；非本月日期留空；‹ › 翻月，「今天」回到当月并选中今天
- **筛选**：状态 `全部 / 未完成 / 已完成`；标签 chips = `全部` + 当月出现过的标签；两者同时作用，影响格子色点与清单
- **当天清单**：按 `Time`（空排最后）排序；逾期未完成的日期标红；
  点圆圈 `ToggleTodo`；✎ 行内编辑（标题 / 日期 / 时间 / 标签 → `UpdateTodo`，来源改为 `manual`）；✕ `DeleteTodo`
- **热力图**：18 列 × 7 行，tooltip 显示日期与数量；今天描边
- **周统计**：18 根柱子，高度 = 该周完成数相对 18 周最大值（全为 0 时给一个最小高度）；
  hover 时 `title` 显示「本周计划 X · 完成 Y」；顶部一行汇总数字
- **关闭**：✕ 或 Esc；关闭后窗口缩回 `WIDGET_SIZE`；与设置面板互斥（开一个关另一个）

### 文件

- 新增 `frontend/dist/todo.js`（IIFE，暴露 `window.TodoPanel = { open, close, isOpen, onSnapshot }`）、
  `frontend/dist/todo.css`
- `app.js`：`WIDGET_SIZE` 改 540；按钮 / 右键菜单 / 小条 / Esc / `render()` 里的 strip 更新；
  `saveSettings` payload 带上三个 LLM 字段
- `index.html`：新元素 + 引入 `todo.css` / `todo.js`；设置面板新增「AI 解析（可选）」一组：Base URL / API Key / 模型名，
  提示「不填则使用内置规则解析」
- 所有新交互元素加 `--wails-draggable: no-drag`

## 错误处理

| 情况 | 行为 |
| --- | --- |
| 输入为空 | `AddTodo` 返回错误，前端状态行红字提示 |
| LLM 未配置 | 直接规则解析，`parsedBy = rules` |
| LLM 超时 / 网络 / 返回非 JSON / 字段非法 | `fmt.Println` 记录，回退规则，`parsedBy = rules` |
| `todos.json` 损坏 | 改名备份为 `todos.json.corrupt-<时间戳>`，空库启动，`fmt.Println` 记录 |
| 保存失败 | 绑定方法返回错误，前端状态行红字提示 |
| `ToggleTodo` / `DeleteTodo` / `UpdateTodo` 找不到 ID | 返回错误 |
| `UpdateTodo` 日期 / 时间格式非法 | 返回错误，不改库 |

## 测试

- `internal/todo/todo_test.go`：Open 空库 / 往返 / 损坏备份；Add 排序；Toggle 置 `DoneAt`、再 Toggle 清空；
  Update 校验；ForMonth；Summary（今日计数、Next 文案四种、逾期）；Stats（窗口 18 周周一起、热力按 DoneAt 计数、
  周计划/完成、Completion、Streak 三种情况：今天有完成、今天没有昨天有、断掉）
- `internal/todoparse/rules_test.go`：表驱动覆盖上表全部日期 / 时间表达式、中文数字、上下午换算、
  无日期→今天、时间已过→明天、时段推导、标签关键词、标题清洗、空串报错、全角字符
- `internal/llm/openai_test.go`：`httptest` 校验请求路径 / 头 / body；带围栏的 content 能解析；
  非法 date 返回错误；HTTP 500 返回错误；choices 为空返回错误
- `app_todo_test.go`（package main）：未配置 LLM → `rules`；LLM 指向失败的 httptest → 回退 `rules`；
  `Snapshot` 带小条字段；`AddTodo("")` 报错
- 前端无测试基建，保持不变；靠 `./build.sh` + 启动实际操作验证

## 不做

到点提醒通知、重复待办、桌宠气泡联动、拖拽改期（用行内编辑）、跨设备同步、按优先级排序。
