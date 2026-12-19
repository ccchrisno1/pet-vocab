package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"pet-vocab/internal/logging"
	"pet-vocab/internal/platform"
	"pet-vocab/internal/scheduler"
	"pet-vocab/internal/scoring"
	"pet-vocab/internal/sm2"
	"pet-vocab/internal/storage"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	dbPath             = "pet-vocab.db"
	schedulerConfigKey = "scheduler_config"
	manualTriggerKey   = "manual_trigger_request"
	skipPostpone       = 10 * time.Minute // 点"稍后"后推迟多久再考

	// 桌宠窗口（透明、置顶、可点击穿透）只包围宠物和气泡。
	idleWindowWidth  = 320
	idleWindowHeight = 400

	// 设置窗口是独立的普通桌面窗口（标准标题栏、可缩放、可最小化/关闭）。
	settingsWindowTitle     = "PetVocab 设置"
	settingsWindowWidth     = 660
	settingsWindowHeight    = 700
	settingsWindowMinWidth  = 560
	settingsWindowMinHeight = 480
)

// App 是 Wails 后端主结构，所有方法都会暴露给前端调用。
type App struct {
	ctx       context.Context
	store     *storeWrap
	scheduler *scheduler.Scheduler
	cfg       scheduler.Config
	mu        sync.Mutex
	pending   *sm2.Card // 当前正在抽查的卡

	// 设置窗口是一个独立进程（同一个 exe 以设置模式启动），避免和桌宠共用
	// 透明置顶窗口。以下字段只用于桌宠进程里管理设置子进程。
	settingsOnly bool
	parentPID    int
	settingsMu   sync.Mutex
	settingsProc *os.Process
}

// storeWrap 包装存储，便于延迟初始化（Wails 启动时 ctx 才可用）。
type storeWrap struct {
	*storage.Store
}

// NewApp 构造 App。
func NewApp() *App {
	return &App{}
}

// startup 在 Wails 就绪后调用：初始化数据库、调度器。
// 设置窗口模式下只打开数据库和配置，不启动调度器，避免同一份计划被触发两次。
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx

	st, err := storage.Open(dbPath)
	if err != nil {
		logging.Fatalf("打开数据库失败: %v", err)
	}
	a.store = &storeWrap{st}

	// 读取已保存的配置，首次运行时使用默认配置
	a.cfg = a.loadConfig()

	// 首次运行/升级：创建两个默认词库和默认的“艾宾浩斯复习计划”（幂等）。
	if err := a.store.SeedDefaultLibraries(); err != nil {
		logging.Warnf("初始化默认词库失败: %v", err)
	}
	if err := a.store.EnsureDefaultReviewPlan(a.cfg); err != nil {
		logging.Warnf("初始化默认复习计划失败: %v", err)
	}

	if a.settingsOnly {
		logging.Infof("PetVocab 设置窗口后端已启动，pid=%d，数据库=%s", os.Getpid(), dbPath)
		if a.parentPID > 0 {
			go func() {
				// 主程序退出（或被 wails dev 重启）后，设置窗口也随之关闭，避免留下孤儿窗口。
				platform.WaitForProcessExit(a.parentPID)
				logging.Infof("主程序已退出，设置窗口自动关闭")
				runtime.Quit(ctx)
			}()
		}
		return
	}

	// 建调度器：到点触发抽查 -> 通知前端
	a.scheduler = scheduler.New(a.cfg, a.triggerQuiz)
	if a.cfg.Enabled {
		a.scheduler.Start()
	}

	logging.Infof("PetVocab 后端已启动，数据库=%s，配置: enabled=%v interval=%d分钟 活跃=%d-%d 每日上限=%d",
		dbPath, a.cfg.Enabled, a.cfg.IntervalMin, a.cfg.ActiveStart, a.cfg.ActiveEnd, a.cfg.DailyMax)

	// 默认藏到屏幕最右侧边缘，只露出宠物的一小条；到抽查时间再探出来。
	// 这里先用兜底比例停靠，前端上报真实宠物矩形后会再精确停靠一次。
	if hwnd := platform.MainWindowHandle(); hwnd != 0 {
		platform.DockPetToRightEdge(hwnd)
	}

	// 监听设置窗口对配置/词库的修改，以及手动抽查请求。
	go a.watchExternalChanges(ctx)
}

func (a *App) shutdown(ctx context.Context) {
	if !a.settingsOnly {
		// 退出桌宠（包括右键菜单“退出”）时，一并结束设置窗口进程。
		a.stopSettingsChild()
	}
	if a.scheduler != nil {
		a.scheduler.Stop()
	}
	if a.store != nil {
		a.store.Close()
	}
	logging.Infof("PetVocab 后端已关闭")
}

// stopSettingsChild 结束由本进程启动的设置窗口进程（如果还在运行）。
func (a *App) stopSettingsChild() {
	a.settingsMu.Lock()
	proc := a.settingsProc
	a.settingsProc = nil
	a.settingsMu.Unlock()
	if proc != nil {
		_ = proc.Kill()
		logging.Infof("已结束设置窗口进程")
	}
}

// watchExternalChanges 在桌宠进程中轮询数据库，接收设置窗口（独立进程）的改动：
//   - 调度配置变化 -> 热更新本进程的调度器；
//   - 手动抽查请求 -> 立即触发一次抽查；
//   - 待抽查的单词被删除 -> 取消当前测验卡。
//
// 使用轮询而不是跨进程 IPC，简单可靠；500ms 的延迟对设置修改来说不可感知。
func (a *App) watchExternalChanges(ctx context.Context) {
	lastTrigger, _ := a.store.GetSetting(manualTriggerKey)
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.syncConfigFromStore()
			a.syncPendingWithStore()
			if cur, err := a.store.GetSetting(manualTriggerKey); err == nil && cur != "" && cur != lastTrigger {
				lastTrigger = cur
				logging.Infof("收到设置窗口的手动抽查请求")
				a.StartReview()
			}
		}
	}
}

// syncConfigFromStore 检查设置窗口是否保存了新的调度配置，有变化则热更新。
func (a *App) syncConfigFromStore() {
	raw, err := a.store.GetSetting(schedulerConfigKey)
	if err != nil || strings.TrimSpace(raw) == "" {
		return
	}
	var cfg scheduler.Config
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil || validateConfig(cfg) != nil {
		return
	}

	a.mu.Lock()
	if a.cfg == cfg {
		a.mu.Unlock()
		return
	}
	a.cfg = cfg
	a.mu.Unlock()

	logging.Infof("检测到设置窗口修改配置，热更新调度: enabled=%v interval=%d分钟 活跃=%d-%d 每日上限=%d",
		cfg.Enabled, cfg.IntervalMin, cfg.ActiveStart, cfg.ActiveEnd, cfg.DailyMax)
	if a.scheduler != nil {
		a.scheduler.UpdateConfig(cfg)
	}
}

// syncPendingWithStore 如果正在抽查的单词已在设置窗口里被删除，取消本次测验。
func (a *App) syncPendingWithStore() {
	a.mu.Lock()
	card := a.pending
	a.mu.Unlock()
	if card == nil {
		return
	}
	entry, err := a.store.GetWord(card.Word)
	if err != nil || entry != nil {
		return
	}

	a.mu.Lock()
	cleared := false
	if a.pending != nil && a.pending.Word == card.Word {
		a.pending = nil
		cleared = true
	}
	a.mu.Unlock()
	if cleared {
		logging.Infof("单词 %s 已在设置窗口中被删除，取消当前测验", card.Word)
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "quiz:cancel")
		}
	}
}

// loadConfig 从数据库读取调度配置；读取失败或配置非法时回退默认配置。
func (a *App) loadConfig() scheduler.Config {
	cfg := scheduler.DefaultConfig()
	raw, err := a.store.GetSetting(schedulerConfigKey)
	if err != nil {
		logging.Warnf("读取调度配置失败，使用默认配置: %v", err)
		return cfg
	}
	if strings.TrimSpace(raw) == "" {
		return cfg
	}
	var saved scheduler.Config
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		logging.Warnf("解析调度配置失败，使用默认配置: %v", err)
		return cfg
	}
	if err := validateConfig(saved); err != nil {
		logging.Warnf("已保存的调度配置无效（%v），使用默认配置", err)
		return cfg
	}
	logging.Infof("已加载持久化调度配置: enabled=%v interval=%d分钟 活跃=%d-%d 每日上限=%d",
		saved.Enabled, saved.IntervalMin, saved.ActiveStart, saved.ActiveEnd, saved.DailyMax)
	return saved
}

// validateConfig 校验调度配置。
func validateConfig(cfg scheduler.Config) error {
	if cfg.IntervalMin < 1 {
		return fmt.Errorf("抽查间隔至少为 1 分钟")
	}
	if cfg.ActiveStart < 0 || cfg.ActiveStart > 23 {
		return fmt.Errorf("活跃起始小时必须在 0-23 之间")
	}
	if cfg.ActiveEnd < 0 || cfg.ActiveEnd > 24 {
		return fmt.Errorf("活跃结束小时必须在 0-24 之间")
	}
	if cfg.ActiveStart == cfg.ActiveEnd {
		return fmt.Errorf("活跃起始和结束时间不能相同")
	}
	if cfg.DailyMax < 0 {
		return fmt.Errorf("每日上限不能为负数")
	}
	return nil
}

// --- 前端可见 API ---

// QuizPayload 推送给前端的一轮测验数据。
type QuizPayload struct {
	Word   string `json:"word"`
	Pos    string `json:"pos"`
	Detail string `json:"detail"` // 答错时"看详情"用
}

// showQuizCard 把一张记忆卡设为当前待答题，并通知前端弹卡。
// 返回 true 表示确实弹出了测验卡；已有卡片未完成时返回 false。
func (a *App) showQuizCard(card *sm2.Card, dueCount int, source string) bool {
	if a.store == nil || card == nil {
		return false
	}
	a.mu.Lock()
	if a.pending != nil {
		pendingWord := a.pending.Word
		a.mu.Unlock()
		logging.Debugf("上一张测验卡尚未完成（%s），本次跳过", pendingWord)
		return false
	}
	a.pending = card
	a.mu.Unlock()

	entry, err := a.store.GetWord(card.Word)
	if err != nil {
		logging.Warnf("读取单词 %s 失败: %v", card.Word, err)
	}
	pos, detail := "", ""
	if entry != nil {
		pos = entry.Pos
		detail = entry.Detail
	}
	// 如果桌宠吸附在屏幕边缘，先完整显示再弹测验卡。
	if hwnd := platform.MainWindowHandle(); hwnd != 0 {
		platform.ShowPetForQuiz(hwnd)
	}
	// 让前端：宠物跑出来 + 弹测验卡
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "quiz:show", QuizPayload{
			Word: card.Word, Pos: pos, Detail: detail,
		})
	}
	logging.Infof("%s: 弹出单词 %s（当前到期 %d 个）", source, card.Word, dueCount)
	return true
}

// activeReviewPlan 返回当前使用中的复习计划；没有时返回 nil。
func (a *App) activeReviewPlan() (*storage.ReviewPlan, error) {
	plans, err := a.store.ListReviewPlans()
	if err != nil {
		return nil, err
	}
	for i := range plans {
		if plans[i].IsActive {
			p := plans[i]
			return &p, nil
		}
	}
	return nil, nil
}

// triggerQuiz 是定时调度器的回调：只抽取当前使用中计划所绑定词库里的到期卡。
// 返回 true 表示确实弹出了测验卡；没有到期词、已有卡片未完成或出错时返回 false。
func (a *App) triggerQuiz() bool {
	if a.store == nil {
		return false
	}
	plan, err := a.activeReviewPlan()
	if err != nil {
		logging.Warnf("读取当前复习计划失败: %v", err)
		return false
	}
	if plan == nil {
		logging.Debugf("没有使用中的复习计划，本次跳过")
		return false
	}
	if len(plan.LibraryIDs) == 0 {
		logging.Debugf("复习计划 %q 没有绑定词库，本次跳过", plan.Name)
		return false
	}
	cards, err := a.store.DueCardsForPlan(plan.ID)
	if err != nil {
		logging.Warnf("查询到期单词失败: %v", err)
		return false
	}
	if len(cards) == 0 {
		logging.Debugf("暂无到期单词，本次跳过")
		return false
	}
	return a.showQuizCard(cards[0], len(cards), "到点抽查")
}

// StartReview 手动开始复习（右键菜单“开始复习” / 设置页“立即抽查”）。
// 优先抽取到期单词；如果没有到期词但词库里有单词，则提前复习最近将要到期的那一个，
// 保证用户点击后就能马上开始答题。返回 true 表示已弹出测验卡。
func (a *App) StartReview() bool {
	if a.settingsOnly || a.store == nil {
		return false
	}
	a.mu.Lock()
	pending := a.pending
	a.mu.Unlock()
	if pending != nil {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "pet:notice", "还有一道题没完成哦")
		}
		return false
	}

	plan, err := a.activeReviewPlan()
	if err != nil {
		logging.Warnf("读取当前复习计划失败: %v", err)
		return false
	}
	if plan == nil || len(plan.LibraryIDs) == 0 {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "pet:notice", "当前复习计划还没有绑定词库，请到设置里选择词库")
		}
		return false
	}

	cards, err := a.store.DueCardsForPlan(plan.ID)
	if err != nil {
		logging.Warnf("查询待复习单词失败: %v", err)
		return false
	}
	if len(cards) > 0 {
		return a.showQuizCard(cards[0], len(cards), "开始复习")
	}

	// 没有到期词：提前复习当前计划绑定的词库里最近将要到期的那一个。
	card, err := a.store.NextCardForPlan(plan.ID)
	if err != nil {
		logging.Warnf("查询待复习单词失败: %v", err)
		return false
	}
	if card == nil {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "pet:notice", "当前计划绑定的词库还是空的，先去添加单词吧")
		}
		return false
	}
	logging.Infof("开始复习: 暂无到期单词，提前复习 %s", card.Word)
	return a.showQuizCard(card, 0, "开始复习（提前）")
}

// RequestQuiz 由设置窗口调用：写入一个请求序号，桌宠进程轮询到后会立即触发一次抽查。
func (a *App) RequestQuiz() error {
	if a.store == nil {
		return fmt.Errorf("数据库尚未就绪")
	}
	seq := strconv.FormatInt(time.Now().UnixNano(), 10)
	if err := a.store.SetSetting(manualTriggerKey, seq); err != nil {
		return fmt.Errorf("发送抽查请求失败: %w", err)
	}
	logging.Infof("设置窗口已发送手动抽查请求")
	return nil
}

// QuitApp 退出桌宠进程；shutdown 里会同时结束设置窗口子进程。
func (a *App) QuitApp() {
	if a.settingsOnly {
		return
	}
	logging.Infof("用户选择退出 PetVocab")
	if a.ctx != nil {
		runtime.Quit(a.ctx)
	}
}

// OpenPetContextMenu 在桌宠窗口弹出原生右键菜单：开始复习 / 设置 / 退出。
// 菜单命令由 Win32 TrackPopupMenu 返回，用户点击后阻塞结束。
func (a *App) OpenPetContextMenu() {
	if a.settingsOnly {
		return
	}
	hwnd := platform.MainWindowHandle()
	if hwnd == 0 {
		return
	}
	logging.Infof("打开桌宠右键菜单")
	cmd := platform.ShowPetContextMenu(hwnd)
	logging.Infof("桌宠右键菜单选择: %d", cmd)
	switch cmd {
	case platform.PetMenuStartReview:
		a.StartReview()
	case platform.PetMenuSettings:
		if err := a.OpenSettings(); err != nil {
			logging.Errorf("打开设置窗口失败: %v", err)
		}
	case platform.PetMenuExit:
		a.QuitApp()
	}
}

// OpenSettings 打开（或激活）设置窗口。
// Wails v2 单个进程只有一个窗口，所以这里启动同一个 exe 的第二个进程（设置模式），
// 得到真正的独立窗口：标准标题栏、可缩放、可最小化/关闭，也不受桌宠透明穿透影响。
func (a *App) OpenSettings() error {
	if a.settingsOnly {
		return nil
	}

	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()

	if a.settingsProc != nil {
		// 子进程仍在运行：把已有设置窗口带到前台。
		platform.ActivateWindowByTitle(settingsWindowTitle)
		return nil
	}

	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("获取程序路径失败: %w", err)
	}
	cmd := exec.Command(exe)
	cmd.Env = settingsChildEnv()
	if err := cmd.Start(); err != nil {
		logging.Errorf("启动设置窗口失败: %v", err)
		return fmt.Errorf("启动设置窗口失败: %w", err)
	}
	proc := cmd.Process
	a.settingsProc = proc
	logging.Infof("已打开设置窗口，pid=%d", proc.Pid)

	go func() {
		_ = cmd.Wait()
		a.settingsMu.Lock()
		if a.settingsProc == proc {
			a.settingsProc = nil
		}
		a.settingsMu.Unlock()
		logging.Infof("设置窗口已关闭")
	}()
	return nil
}

// settingsChildEnv 构造设置子进程的环境变量：
// 继承 assetdir / loglevel 等 Wails dev 环境，但去掉 devserver，避免和主进程争抢端口。
func settingsChildEnv() []string {
	env := os.Environ()
	out := make([]string, 0, len(env)+2)
	for _, kv := range env {
		key := kv
		if i := strings.IndexByte(kv, '='); i >= 0 {
			key = kv[:i]
		}
		switch strings.ToUpper(key) {
		case "DEVSERVER", "PETVOCAB_MODE", "PETVOCAB_PARENT_PID":
			continue
		}
		out = append(out, kv)
	}
	out = append(out, "PETVOCAB_MODE=settings", "PETVOCAB_PARENT_PID="+strconv.Itoa(os.Getpid()))
	return out
}

// QuizDismissed 前端在考核完成/关闭测验卡后调用：解除测验保持；
// 如果桌宠吸附在屏幕边缘且鼠标不在附近，就重新缩回边缘。
// 如果此时已有新测验（pending 非空）则不动，避免把新题缩回去。
func (a *App) QuizDismissed() {
	a.mu.Lock()
	pending := a.pending
	a.mu.Unlock()
	if pending != nil {
		return
	}
	if hwnd := platform.MainWindowHandle(); hwnd != 0 {
		platform.HidePetToRightEdge(hwnd)
	}
}

// SubmitAnswer 前端收到用户输入的释义后调用，返回判分与情感反馈指令。
func (a *App) SubmitAnswer(userInput string) scoring.Result {
	a.mu.Lock()
	card := a.pending
	a.mu.Unlock()

	if card == nil {
		logging.Debugf("SubmitAnswer: 当前没有待判分的单词")
		return scoring.Result{Correct: false, Quality: 0, Matched: ""}
	}

	entry, err := a.store.GetWord(card.Word)
	if err != nil {
		logging.Warnf("读取单词 %s 失败: %v", card.Word, err)
	}
	accepted := []string{}
	if entry != nil {
		accepted = entry.Accepted
	}

	result := scoring.Grade(userInput, accepted)

	// 用质量分更新记忆卡
	card.Review(result.Quality)
	if err := a.store.SaveCard(card); err != nil {
		logging.Warnf("保存单词 %s 的记忆卡失败: %v", card.Word, err)
	}

	// 清空 pending
	a.mu.Lock()
	a.pending = nil
	a.mu.Unlock()

	logging.Infof("判分: word=%s quality=%d correct=%v mastery=%d",
		card.Word, result.Quality, result.Correct, card.MasteryLevel())
	return result
}

// AddWord 向指定词库添加一个生词（同名词会更新释义/详情）。
// acceptedCSV 可用 , 、 ， 或 / 分隔多个释义。
func (a *App) AddWord(libraryID int64, word, acceptedCSV, pos, detail string) error {
	lib, err := a.store.GetLibrary(libraryID)
	if err != nil {
		return err
	}
	if lib == nil {
		return fmt.Errorf("词库不存在")
	}
	word = strings.TrimSpace(word)
	if word == "" {
		return fmt.Errorf("单词不能为空")
	}
	accepted := splitCSV(acceptedCSV)
	if len(accepted) == 0 {
		return fmt.Errorf("请至少填写一个可接受的中文释义")
	}
	err = a.store.UpsertWord(storage.WordEntry{
		Word: word, Accepted: accepted, Pos: strings.TrimSpace(pos), Detail: strings.TrimSpace(detail),
	})
	if err != nil {
		logging.Warnf("添加单词 %s 失败: %v", word, err)
		return err
	}
	if err := a.store.AddWordToLibrary(libraryID, word); err != nil {
		logging.Warnf("把单词 %s 加入词库 %s 失败: %v", word, lib.Name, err)
		return err
	}
	logging.Infof("已向词库 %q 添加/更新单词: %s", lib.Name, word)
	return nil
}

// UpdateWord 编辑当前词库里的单词：可以修改拼写、可接受释义、词性和详情。
// 单词的释义和记忆卡全局共享：重命名会同步到所有包含该词的词库并保留记忆进度；
// 若正在抽查的正是被重命名的单词，会取消当前测验（设置进程修改时由桌宠轮询自动完成）。
func (a *App) UpdateWord(libraryID int64, oldWord, newWord, acceptedCSV, pos, detail string) error {
	lib, err := a.store.GetLibrary(libraryID)
	if err != nil {
		return err
	}
	if lib == nil {
		return fmt.Errorf("词库不存在")
	}
	oldWord = strings.TrimSpace(oldWord)
	newWord = strings.TrimSpace(newWord)
	if oldWord == "" {
		return fmt.Errorf("原单词不能为空")
	}
	if newWord == "" {
		return fmt.Errorf("单词不能为空")
	}
	accepted := splitCSV(acceptedCSV)
	if len(accepted) == 0 {
		return fmt.Errorf("请至少填写一个可接受的中文释义")
	}
	err = a.store.UpdateWordInLibrary(libraryID, oldWord, storage.WordEntry{
		Word: newWord, Accepted: accepted, Pos: strings.TrimSpace(pos), Detail: strings.TrimSpace(detail),
	})
	if err != nil {
		logging.Warnf("编辑词库 %q 的单词 %s 失败: %v", lib.Name, oldWord, err)
		return err
	}

	if oldWord != newWord {
		a.mu.Lock()
		wasPending := a.pending != nil && a.pending.Word == oldWord
		if wasPending {
			a.pending = nil
		}
		a.mu.Unlock()
		if wasPending && a.ctx != nil {
			runtime.EventsEmit(a.ctx, "quiz:cancel")
		}
	}
	logging.Infof("已编辑词库 %q 的单词: %s -> %s", lib.Name, oldWord, newWord)
	return nil
}

// ImportWords 从 CSV 批量导入生词。CSV 格式：word,accepted(用/分隔同义词),pos,detail
func (a *App) ImportWords(csvPath string) (int, error) {
	f, err := os.Open(csvPath)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	r := csv.NewReader(f)
	rows, err := r.ReadAll()
	if err != nil {
		return 0, err
	}
	// CSV 导入统一放进“我的词库”；不存在时自动创建。
	libraryID, err := a.store.GetOrCreateLibrary("我的词库")
	if err != nil {
		return 0, err
	}
	count := 0
	for i, row := range rows {
		if i == 0 || len(row) < 2 { // 跳过表头/非法行
			continue
		}
		word := strings.TrimSpace(row[0])
		if word == "" {
			continue
		}
		accepted := splitCSV(row[1])
		if len(accepted) == 0 {
			logging.Warnf("导入跳过 %s: 没有释义", word)
			continue
		}
		pos, detail := "", ""
		if len(row) > 2 {
			pos = strings.TrimSpace(row[2])
		}
		if len(row) > 3 {
			detail = strings.TrimSpace(row[3])
		}
		if err := a.store.UpsertWord(storage.WordEntry{Word: word, Accepted: accepted, Pos: pos, Detail: detail}); err != nil {
			logging.Warnf("导入 %s 失败: %v", word, err)
			continue
		}
		if err := a.store.AddWordToLibrary(libraryID, word); err != nil {
			logging.Warnf("导入 %s 到词库失败: %v", word, err)
			continue
		}
		count++
	}
	logging.Infof("CSV 导入完成: 成功 %d 个（%s）", count, csvPath)
	return count, nil
}

// ListWords 返回指定词库里的单词（含到期时间），供设置页展示。
func (a *App) ListWords(libraryID int64) ([]storage.WordItem, error) {
	if a.store == nil {
		return []storage.WordItem{}, nil
	}
	return a.store.ListWordsByLibrary(libraryID)
}

// DeleteWord 从指定词库删除一个单词。只有它不再属于任何词库时才删除记忆卡。
// 若它正在被抽查且已从所有词库移除，会清空当前卡并通知前端收起。
func (a *App) DeleteWord(libraryID int64, word string) error {
	lib, err := a.store.GetLibrary(libraryID)
	if err != nil {
		return err
	}
	if lib == nil {
		return fmt.Errorf("词库不存在")
	}
	word = strings.TrimSpace(word)
	if word == "" {
		return fmt.Errorf("单词不能为空")
	}
	if err := a.store.DeleteWordFromLibrary(libraryID, word); err != nil {
		logging.Warnf("从词库 %q 删除单词 %s 失败: %v", lib.Name, word, err)
		return err
	}

	// 单词还存在于别的词库里时，记忆卡和当前测验继续保留。
	entry, _ := a.store.GetWord(word)
	a.mu.Lock()
	wasPending := entry == nil && a.pending != nil && a.pending.Word == word
	if wasPending {
		a.pending = nil
	}
	a.mu.Unlock()

	if wasPending && a.ctx != nil {
		runtime.EventsEmit(a.ctx, "quiz:cancel")
	}
	logging.Infof("已从词库 %q 删除单词: %s", lib.Name, word)
	return nil
}

// --- 单词库管理 ---

// ListLibraries 返回所有词库及其单词数量。
func (a *App) ListLibraries() ([]storage.Library, error) {
	if a.store == nil {
		return []storage.Library{}, nil
	}
	return a.store.ListLibraries()
}

// AddLibrary 新建一个自定义词库，返回新词库的 id。
func (a *App) AddLibrary(name string) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, fmt.Errorf("词库名称不能为空")
	}
	id, err := a.store.CreateLibrary(name, false, 0)
	if err != nil {
		logging.Warnf("新建词库 %q 失败: %v", name, err)
		return 0, err
	}
	logging.Infof("已新建词库: %s (id=%d)", name, id)
	return id, nil
}

// DeleteLibrary 删除一个自定义词库（默认词库不可删除）。
func (a *App) DeleteLibrary(id int64) error {
	if err := a.store.DeleteLibrary(id); err != nil {
		logging.Warnf("删除词库 id=%d 失败: %v", id, err)
		return err
	}
	logging.Infof("已删除词库 id=%d", id)
	return nil
}

// --- 复习计划管理 ---

// ListReviewPlans 返回所有复习计划（含内置默认计划和用户自定义计划）。
func (a *App) ListReviewPlans() ([]storage.ReviewPlan, error) {
	if a.store == nil {
		return []storage.ReviewPlan{}, nil
	}
	return a.store.ListReviewPlans()
}

// validatePlanLibraryIDs 去重并校验复习计划至少绑定了一个词库。
func validatePlanLibraryIDs(libraryIDs []int64) ([]int64, error) {
	seen := make(map[int64]bool, len(libraryIDs))
	out := make([]int64, 0, len(libraryIDs))
	for _, id := range libraryIDs {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("请至少选择一个要复习的词库")
	}
	return out, nil
}

// CreateReviewPlan 新建一个自定义复习计划，返回其 id（创建后默认未激活）。
// libraryIDs 是要绑定的词库 id 列表，可以绑定一个或多个。
func (a *App) CreateReviewPlan(name string, cfg scheduler.Config, libraryIDs []int64) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, fmt.Errorf("复习计划名称不能为空")
	}
	if err := validateConfig(cfg); err != nil {
		return 0, err
	}
	ids, err := validatePlanLibraryIDs(libraryIDs)
	if err != nil {
		return 0, err
	}
	id, err := a.store.CreateReviewPlan(name, cfg, false, ids)
	if err != nil {
		logging.Warnf("新建复习计划 %q 失败: %v", name, err)
		return 0, err
	}
	logging.Infof("已新建复习计划: %s (id=%d)", name, id)
	return id, nil
}

// UpdateReviewPlan 修改某个复习计划的配置和绑定词库；如果它是当前使用中的计划，同时热更新调度配置。
func (a *App) UpdateReviewPlan(id int64, cfg scheduler.Config, libraryIDs []int64) error {
	if err := validateConfig(cfg); err != nil {
		return err
	}
	ids, err := validatePlanLibraryIDs(libraryIDs)
	if err != nil {
		return err
	}
	plan, err := a.store.GetReviewPlan(id)
	if err != nil {
		return err
	}
	if plan == nil {
		return fmt.Errorf("复习计划不存在")
	}
	if err := a.store.UpdateReviewPlan(id, cfg, ids); err != nil {
		return err
	}
	logging.Infof("已更新复习计划 %q 的配置（绑定 %d 个词库）", plan.Name, len(ids))
	if plan.IsActive {
		return a.SetConfig(cfg)
	}
	return nil
}

// GetReviewPlanDetail 返回复习计划详情（含绑定词库的当前复习进度）。
func (a *App) GetReviewPlanDetail(id int64) (*storage.ReviewPlanDetail, error) {
	if a.store == nil {
		return nil, fmt.Errorf("数据库尚未就绪")
	}
	plan, err := a.store.GetReviewPlan(id)
	if err != nil {
		return nil, err
	}
	if plan == nil {
		return nil, fmt.Errorf("复习计划不存在")
	}
	progress, err := a.store.GetReviewPlanProgress(id)
	if err != nil {
		return nil, err
	}
	return &storage.ReviewPlanDetail{Plan: *plan, Progress: *progress}, nil
}

// ActivateReviewPlan 切换到指定复习计划，并把它的配置写给桌宠进程热更新。
func (a *App) ActivateReviewPlan(id int64) error {
	plan, err := a.store.GetReviewPlan(id)
	if err != nil {
		return err
	}
	if plan == nil {
		return fmt.Errorf("复习计划不存在")
	}
	if err := a.store.SetActiveReviewPlan(id); err != nil {
		return err
	}
	logging.Infof("已切换到复习计划: %s", plan.Name)
	return a.SetConfig(plan.Config)
}

// DeleteReviewPlan 删除自定义复习计划；若删除的是当前计划，则自动切回列表里的第一个计划。
func (a *App) DeleteReviewPlan(id int64) error {
	plan, err := a.store.GetReviewPlan(id)
	if err != nil {
		return err
	}
	if plan == nil {
		return fmt.Errorf("复习计划不存在")
	}
	if err := a.store.DeleteReviewPlan(id); err != nil {
		return err
	}
	logging.Infof("已删除复习计划: %s", plan.Name)
	if plan.IsActive {
		plans, err := a.store.ListReviewPlans()
		if err != nil {
			return err
		}
		if len(plans) > 0 {
			if err := a.store.SetActiveReviewPlan(plans[0].ID); err != nil {
				return err
			}
			return a.SetConfig(plans[0].Config)
		}
	}
	return nil
}

// GetStats 返回学习统计。
func (a *App) GetStats() (storage.Stats, error) {
	return a.store.GetStats()
}

// GetWordDetail 返回单词的详细说明（答错后"看详情"用）。
func (a *App) GetWordDetail(word string) (string, error) {
	entry, err := a.store.GetWord(word)
	if err != nil || entry == nil {
		return "", nil
	}
	return entry.Detail, nil
}

// GetConfig 返回当前调度配置。
func (a *App) GetConfig() scheduler.Config {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

// SetConfig 校验并持久化调度配置，然后热生效。
func (a *App) SetConfig(cfg scheduler.Config) error {
	if err := validateConfig(cfg); err != nil {
		return err
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	if err := a.store.SetSetting(schedulerConfigKey, string(raw)); err != nil {
		logging.Warnf("保存调度配置失败: %v", err)
		return fmt.Errorf("保存配置失败: %w", err)
	}

	a.mu.Lock()
	a.cfg = cfg
	a.mu.Unlock()

	if a.scheduler != nil {
		a.scheduler.UpdateConfig(cfg)
	}
	logging.Infof("调度配置已保存: enabled=%v interval=%d分钟 活跃=%d-%d 每日上限=%d",
		cfg.Enabled, cfg.IntervalMin, cfg.ActiveStart, cfg.ActiveEnd, cfg.DailyMax)
	return nil
}

// SetClickThrough 切换窗口鼠标交互模式。
// enabled=true  → 闲置态：启用「区域命中测试」——宠物身上可点可拖，透明区穿透到桌面。
// enabled=false → 弹测验卡/设置面板：关闭命中测试 + 整窗恢复正常交互（否则点不到输入框和按钮）。
func (a *App) SetClickThrough(enabled bool) {
	if enabled {
		// 闲置：宠物可点可拖 + 透明区穿透
		hwnd := platform.MainWindowHandle()
		if hwnd != 0 {
			platform.EnableHitTest(hwnd, a.onPetTapped, nil)
		} else {
			// 兜底：拿不到 HWND 时退化为整窗穿透
			platform.SetClickThrough(true)
		}
	} else {
		// 弹卡/设置：先摘掉子类化命中测试，再确保整窗可交互
		platform.DisableHitTest()
		platform.SetClickThrough(false)
	}
}

// UpdatePetRect 前端实时上报宠物在窗口客户区的位置矩形（CSS 像素）。
// Go 侧会按系统 DPI 换算成物理像素再交给命中测试，确保高 DPI 下热区不错位。
func (a *App) UpdatePetRect(x, y, w, h int32) {
	// 前端拿到的是 DIP（逻辑像素），命中测试用物理像素，需乘 DPI 缩放。
	scale := platform.GetDPIScale(platform.MainWindowHandle())
	if scale <= 0 {
		scale = 1
	}
	px := func(v int32) int32 { return int32(float64(v) * scale) }
	platform.UpdatePetRect(platform.Rect{
		Left:   px(x),
		Top:    px(y),
		Right:  px(x + w),
		Bottom: px(y + h),
	})
}

// onPetTapped 命中测试判定“在宠物身上松开左键”时回调（摸头）。
// 推事件给前端，由前端播放开心动画/冒心心/说话。
func (a *App) onPetTapped() {
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "pet:tapped")
	}
}

// SkipCurrent 用户点"跳过/稍后"，把当前词推迟一会儿再考，不判分。
func (a *App) SkipCurrent() {
	a.mu.Lock()
	card := a.pending
	a.pending = nil
	a.mu.Unlock()
	if card != nil {
		// 推迟 10 分钟再考，不算答错，也不改 SM-2 间隔
		card.DueAt = time.Now().Add(skipPostpone)
		if err := a.store.SaveCard(card); err != nil {
			logging.Warnf("保存单词 %s 的记忆卡失败: %v", card.Word, err)
		}
		logging.Infof("跳过本次抽查: %s（推迟到 %s）", card.Word, card.DueAt.Format("15:04:05"))
	}
}

func splitCSV(s string) []string {
	parts := strings.FieldsFunc(s, func(r rune) bool {
		switch r {
		case ',', '，', '/':
			return true
		}
		return false
	})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}
