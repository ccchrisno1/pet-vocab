package main

import (
	"context"
	"encoding/csv"
	"log"
	"os"
	"strings"
	"sync"

	"pet-vocab/internal/platform"
	"pet-vocab/internal/scheduler"
	"pet-vocab/internal/scoring"
	"pet-vocab/internal/sm2"
	"pet-vocab/internal/storage"

	"github.com/wailsapp/wails/v2/pkg/runtime"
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

	dbPath := "pet-vocab.db"
	st, err := storage.Open(dbPath)
	if err != nil {
		log.Fatalf("打开数据库失败: %v", err)
	}
	a.store = &storeWrap{st}

	// 读取/初始化配置
	a.cfg = scheduler.DefaultConfig()

	// 建调度器：到点触发抽查 -> 通知前端
	a.scheduler = scheduler.New(a.cfg, func() {
		a.triggerQuiz()
	})
	if a.cfg.Enabled {
		a.scheduler.Start()
	}

	log.Println("PetVocab 后端已启动")
}

func (a *App) shutdown(ctx context.Context) {
	if a.scheduler != nil {
		a.scheduler.Stop()
	}
	if a.store != nil {
		a.store.Close()
	}
}

// --- 前端可见 API ---

// QuizPayload 推送给前端的一轮测验数据。
type QuizPayload struct {
	Word   string `json:"word"`
	Pos    string `json:"pos"`
	Detail string `json:"detail"` // 答错时"看详情"用
}

// triggerQuiz 找一张到期卡，推给前端弹卡。无到期词时静默跳过。
func (a *App) triggerQuiz() {
	cards, err := a.store.DueCards()
	if err != nil || len(cards) == 0 {
		log.Println("暂无到期单词，本次跳过")
		return
	}
	card := cards[0]
	a.mu.Lock()
	a.pending = card
	a.mu.Unlock()

	entry, _ := a.store.GetWord(card.Word)
	pos, detail := "", ""
	if entry != nil {
		pos = entry.Pos
		detail = entry.Detail
	}
	// 让前端：宠物跑出来 + 弹测验卡
	runtime.EventsEmit(a.ctx, "quiz:show", QuizPayload{
		Word: card.Word, Pos: pos, Detail: detail,
	})
}

// SubmitAnswer 前端收到用户输入的释义后调用，返回判分与情感反馈指令。
func (a *App) SubmitAnswer(userInput string) scoring.Result {
	a.mu.Lock()
	card := a.pending
	a.mu.Unlock()

	if card == nil {
		return scoring.Result{Correct: false, Quality: 0, Matched: ""}
	}

	entry, _ := a.store.GetWord(card.Word)
	accepted := []string{}
	if entry != nil {
		accepted = entry.Accepted
	}

	result := scoring.Grade(userInput, accepted)

	// 用质量分更新记忆卡
	card.Review(result.Quality)
	a.store.SaveCard(card)

	// 清空 pending
	a.mu.Lock()
	a.pending = nil
	a.mu.Unlock()

	log.Printf("判分: word=%s quality=%d correct=%v mastery=%d",
		card.Word, result.Quality, result.Correct, card.MasteryLevel())
	return result
}

// AddWord 用户手动添加一个生词。
func (a *App) AddWord(word, acceptedCSV, pos, detail string) error {
	accepted := splitCSV(acceptedCSV)
	return a.store.UpsertWord(storage.WordEntry{
		Word: word, Accepted: accepted, Pos: pos, Detail: detail,
	})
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
		accepted := strings.Split(row[1], "/")
		for j := range accepted {
			accepted[j] = strings.TrimSpace(accepted[j])
		}
		pos, detail := "", ""
		if len(row) > 2 {
			pos = strings.TrimSpace(row[2])
		}
		if len(row) > 3 {
			detail = strings.TrimSpace(row[3])
		}
		if err := a.store.UpsertWord(storage.WordEntry{Word: word, Accepted: accepted, Pos: pos, Detail: detail}); err != nil {
			log.Printf("导入 %s 失败: %v", word, err)
			continue
		}
		count++
	}
	return count, nil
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
	return a.cfg
}

// SetConfig 更新调度配置并热生效。
func (a *App) SetConfig(cfg scheduler.Config) {
	a.cfg = cfg
	if a.scheduler != nil {
		a.scheduler.UpdateConfig(cfg)
	}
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

// SkipCurrent 用户点"跳过/稍后"，把当前词推迟一点再考，不判分。
func (a *App) SkipCurrent() {
	a.mu.Lock()
	card := a.pending
	a.pending = nil
	a.mu.Unlock()
	if card != nil {
		// 推迟10分钟再考，不算答错
		card.DueAt = card.DueAt.Add(0) // 保持原到期，稍后可由调度再取
		a.store.SaveCard(card)
	}
}

func splitCSV(s string) []string {
	parts := strings.Split(s, ",")
	out := []string{}
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}
