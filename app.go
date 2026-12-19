package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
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
	skipPostpone       = 10 * time.Minute // 点"稍后"后推迟多久再考
)

// App 是 Wails 后端主结构，所有方法都会暴露给前端调用。
type App struct {
	ctx       context.Context
	store     *storeWrap
	scheduler *scheduler.Scheduler
	cfg       scheduler.Config
	mu        sync.Mutex
	pending   *sm2.Card // 当前正在抽查的卡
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
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx

	st, err := storage.Open(dbPath)
	if err != nil {
		logging.Fatalf("打开数据库失败: %v", err)
	}
	a.store = &storeWrap{st}

	// 读取已保存的配置，首次运行时使用默认配置
	a.cfg = a.loadConfig()

	// 建调度器：到点触发抽查 -> 通知前端
	a.scheduler = scheduler.New(a.cfg, a.triggerQuiz)
	if a.cfg.Enabled {
		a.scheduler.Start()
	}

	logging.Infof("PetVocab 后端已启动，数据库=%s，配置: enabled=%v interval=%d分钟 活跃=%d-%d 每日上限=%d",
		dbPath, a.cfg.Enabled, a.cfg.IntervalMin, a.cfg.ActiveStart, a.cfg.ActiveEnd, a.cfg.DailyMax)
}

func (a *App) shutdown(ctx context.Context) {
	if a.scheduler != nil {
		a.scheduler.Stop()
	}
	if a.store != nil {
		a.store.Close()
	}
	logging.Infof("PetVocab 后端已关闭")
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

// triggerQuiz 找一张到期卡，推给前端弹卡。
// 返回 true 表示确实弹出了测验卡；没有到期词、已有卡片未完成或出错时返回 false。
func (a *App) triggerQuiz() bool {
	if a.store == nil {
		return false
	}
	cards, err := a.store.DueCards()
	if err != nil {
		logging.Warnf("查询到期单词失败: %v", err)
		return false
	}
	if len(cards) == 0 {
		logging.Debugf("暂无到期单词，本次跳过")
		return false
	}

	a.mu.Lock()
	if a.pending != nil {
		pendingWord := a.pending.Word
		a.mu.Unlock()
		logging.Debugf("上一张测验卡尚未完成（%s），本次跳过", pendingWord)
		return false
	}
	card := cards[0]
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
	// 让前端：宠物跑出来 + 弹测验卡
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "quiz:show", QuizPayload{
			Word: card.Word, Pos: pos, Detail: detail,
		})
	}
	logging.Infof("抽查: 弹出单词 %s（当前到期 %d 个）", card.Word, len(cards))
	return true
}

// TriggerNow 手动触发一次抽查（忽略调度时段与每日上限，但仍只抽取到期单词）。
// 用于设置页的"立即抽查"按钮，返回是否弹出了测验卡。
func (a *App) TriggerNow() bool {
	logging.Infof("用户手动触发抽查")
	return a.triggerQuiz()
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

// AddWord 用户手动添加一个生词。acceptedCSV 可用 , 、 ， 或 / 分隔多个释义。
func (a *App) AddWord(word, acceptedCSV, pos, detail string) error {
	word = strings.TrimSpace(word)
	if word == "" {
		return fmt.Errorf("单词不能为空")
	}
	accepted := splitCSV(acceptedCSV)
	if len(accepted) == 0 {
		return fmt.Errorf("请至少填写一个可接受的中文释义")
	}
	err := a.store.UpsertWord(storage.WordEntry{
		Word: word, Accepted: accepted, Pos: strings.TrimSpace(pos), Detail: strings.TrimSpace(detail),
	})
	if err != nil {
		logging.Warnf("添加单词 %s 失败: %v", word, err)
		return err
	}
	logging.Infof("已添加/更新单词: %s", word)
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
		count++
	}
	logging.Infof("CSV 导入完成: 成功 %d 个（%s）", count, csvPath)
	return count, nil
}

// ListWords 返回当前词库（含到期时间），供设置页展示。
func (a *App) ListWords() ([]storage.WordItem, error) {
	if a.store == nil {
		return []storage.WordItem{}, nil
	}
	return a.store.ListWords()
}

// DeleteWord 删除一个单词及其记忆卡。若它正在被抽查，会清空当前卡并通知前端收起。
func (a *App) DeleteWord(word string) error {
	word = strings.TrimSpace(word)
	if word == "" {
		return fmt.Errorf("单词不能为空")
	}
	if err := a.store.DeleteWord(word); err != nil {
		logging.Warnf("删除单词 %s 失败: %v", word, err)
		return err
	}

	a.mu.Lock()
	wasPending := a.pending != nil && a.pending.Word == word
	if wasPending {
		a.pending = nil
	}
	a.mu.Unlock()

	if wasPending && a.ctx != nil {
		runtime.EventsEmit(a.ctx, "quiz:cancel")
	}
	logging.Infof("已删除单词: %s", word)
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
