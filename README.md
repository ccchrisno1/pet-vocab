# PetVocab · 桌宠单词抽查

> "别人让你去背单词，我是一只住在你桌面的宠物，时不时跑来考你一个，答对我冲你竖大拇指，答错我歪头把答案递给你。"

少量、长时间、融入生活的科学记忆桌宠。核心闭环：

```
定时到点 → 宠物跳出来 → 弹一个单词卡 → 你输中文释义
   → 答对：开心+竖大拇指+夸奖 / 答错：歪头+给答案+问要不要看详情
   → 后台 SM-2 更新这个词的记忆强度 → 宠物回去
```

## 技术栈

- **Wails v2**：Go 后端 + Web 前端，编译单文件 exe，无需运行时
- **Go**：调度 / 记忆算法 / 判分 / 存储
- **SQLite**（modernc.org/sqlite，纯 Go 无 CGO）：本地词库与记忆卡
- **原生 HTML/CSS/JS**：透明置顶窗口 + 桌宠动画（可后续换 Live2D）

## 目录结构（分层清晰，原生调用隔离）

```
pet-vocab/
├── main.go                 # Wails 入口 + Windows 透明置顶窗口配置
├── app.go                  # 后端主结构，暴露给前端的 API
├── wails.json / go.mod
├── internal/
│   ├── sm2/sm2.go          # ★ SM-2 间隔重复记忆算法（科学记忆核心）
│   ├── scoring/scoring.go  # ★ 判分：中文释义容错比对 + 质量分映射
│   ├── scheduler/scheduler.go  # ★ 定时调度：间隔/活跃时段/每日上限
│   ├── storage/storage.go  # SQLite 存储：词库 + 记忆卡 + 配置 + 统计
│   ├── logging/            # 分级日志（dev/prod 默认级别、环境变量覆盖）
│   └── platform/           # 透明置顶窗口的点击穿透/命中测试等原生调用
├── frontend/
│   ├── index.html          # 桌宠 + 测验卡 + 设置面板
│   └── src/
│       ├── style.css       # 透明背景 + 桌宠动画 + 情感反馈动画
│       └── main.js         # 前端逻辑 + 情感动画状态机
└── sample_words.csv        # 示例词库（可导入）
```

## 运行

```bash
# 1. 安装 Wails CLI（首次）
go install github.com/wailsapp/wails/v2/cmd/wails@latest

# 2. 拉依赖
go mod tidy

# 3. 开发热重载
wails dev

# 4. 打包成单文件 exe（Windows）
wails build
```

> 开发时前端在 `http://localhost:5173`，打包后前端构建到 `frontend/dist` 由 Go embed 进 exe。

## 使用

1. 启动后桌面出现一只透明置顶的猫（默认🐱，可换图/Live2D）
2. **右键宠物** → 打开设置：抽查间隔、活跃时段、每日上限；
   面板里还能查看当前单词库（含下次复习时间）、添加/删除单词、点"立即抽查"手动触发一次
3. 导入生词：在设置中手动添加，或将 CSV 导入（`App.ImportWords`）；CSV 格式见 `sample_words.csv`
4. 到点宠物跳出来考你一个词，输中文释义回车 → 看它给你的情感反馈
5. 答错可点"看详情"看例句用法

> 调度间隔只决定"多久检查一次是否有到期单词"；单词本身什么时候到期由 SM-2 决定
> （新词立即可考，答对后第一次间隔为 1 天）。调度配置会持久化到 SQLite。

## 日志级别

日志级别从低到高为 `trace < debug < info < warn < error`，低于当前级别的日志不会输出。
日志会同时写到 stderr 和 `%TEMP%\petvocab.log`。

- `wails dev` 本身已是开发模式（带 `dev` 构建标签，默认启用 DevTools），没有额外的 `-debug` 开关；
  可用 `wails dev -loglevel Debug` 调整运行中应用的 Wails 框架与项目日志级别（默认 Info）。
- 只调整项目自身日志：设置环境变量 `PETVOCAB_LOG_LEVEL`，例如 `PETVOCAB_LOG_LEVEL=debug`。
- 每 150ms 的宠物矩形上报等高频日志归为 `trace`，点击/拖动/穿透状态切换归为 `debug`，
  默认 `info` 下不会刷屏。
- 生产构建（`wails build`）默认 `info`；需要更细的调试信息时仍可用 `PETVOCAB_LOG_LEVEL` 覆盖。

## 商业化路线（建议）

**第一版（MVP）就死咬这个闭环，别铺开**：
- ✅ 定时抽查 + 单卡问答 + 答对/答错情感动画 + SM-2 排程（已实现骨架）
- ⬜ 换更精美的 Q 版形象 / Live2D（把 `pet__face` 换成 Canvas/Live2D）
- ⬜ 连击(combo)系统、宠物心情/亲密度（已有 streak/lapses 数据基础）
- ⬜ 云同步词库、AI 生成例句（Go 后端扩展顺手）

**护城河**：情感反馈层（竖大拇指/歪头/夸奖）是所有"答题卡"产品没有的，是"不累"的关键，也是付费点。

## 已知坑与处理

- **透明白边**：素材用真透明 PNG，预乘 Alpha 防锯齿；Windows 两个透明标志位都开（已配）
- **点击穿透**：第一版不做（测验卡本就要捕获点击）；闲置态要穿透时，Go 侧调 Win32 `WS_EX_TRANSPARENT`
- **首发只做 Windows**：Mac 透明+置顶坑多，验证商业模型后再评估
- **DPI 模糊**：前端 Canvas 按 `devicePixelRatio` 重绘

## 免责

本骨架为可运行起点，形象/动画/词库为占位，生产使用前请替换素材并完善测试。
