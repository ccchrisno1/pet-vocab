package main

import (
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"pet-vocab/internal/ecdict"
	"pet-vocab/internal/logging"
	"pet-vocab/internal/storage"
)

// dictionary 懒加载内置 ECDICT 本地词典（第一次使用时才会解压到用户数据目录）。
func (a *App) dictionary() (*ecdict.Dictionary, error) {
	a.dictMu.Lock()
	defer a.dictMu.Unlock()
	if a.dict != nil {
		return a.dict, nil
	}
	dataDir := a.dataDir
	if dataDir == "" {
		dbFile, err := appDatabasePath()
		if err != nil {
			return nil, err
		}
		dataDir = filepath.Dir(dbFile)
	}
	dict, err := ecdict.Open(dataDir)
	if err != nil {
		return nil, err
	}
	a.dict = dict
	return dict, nil
}

// LookupWord 从本地 ECDICT 查询单词，返回自动填充好的词条内容（不写入数据库）。
// 找不到时返回零值 WordEntry 和 nil 错误。
func (a *App) LookupWord(word string) (storage.WordEntry, error) {
	word = strings.TrimSpace(word)
	if word == "" {
		return storage.WordEntry{}, nil
	}
	dict, err := a.dictionary()
	if err != nil {
		logging.Warnf("打开本地 ECDICT 词典失败: %v", err)
		return storage.WordEntry{}, err
	}
	found, err := dict.Lookup(word)
	if err != nil {
		logging.Warnf("查询本地 ECDICT 词典失败: %v", err)
		return storage.WordEntry{}, err
	}
	if found == nil {
		return storage.WordEntry{}, nil
	}
	data := found.ToWordData()
	return storage.WordEntry{
		Word: found.Word, Phonetic: data.Phonetic, Accepted: data.Accepted, Pos: data.Pos, Detail: data.Detail,
		Translation: data.Translation, Definition: data.Definition, Forms: data.Forms, Tags: data.Tags,
	}, nil
}

// AddWord 只接收英文单词，自动从内置 ECDICT 本地词典填充词性、中文释义和详情。
// 同名词再次添加会更新词典内容，但已有的掌握程度和复习阶段会保留。
func (a *App) AddWord(word string) error {
	word = strings.TrimSpace(word)
	if word == "" {
		return fmt.Errorf("请输入要添加的英文单词")
	}
	entry, err := a.LookupWord(word)
	if err != nil {
		return err
	}
	if entry.Word == "" {
		return fmt.Errorf("本地 ECDICT 词库未收录单词：%s", word)
	}
	if len(entry.Accepted) == 0 {
		return fmt.Errorf("本地 ECDICT 词库中没有找到该单词的中文释义：%s", word)
	}
	if err := a.store.UpsertWord(entry); err != nil {
		logging.Warnf("添加单词 %s 失败: %v", entry.Word, err)
		return err
	}
	logging.Infof("已通过本地 ECDICT 自动填充并添加单词: %s（%d 个释义，词性=%q）",
		entry.Word, len(entry.Accepted), entry.Pos)
	return nil
}

// SaveWord 保存单词表单：originalWord 为空表示新增，否则表示编辑/重命名。
// 音标、词性、释义和详情都可以来自 ECDICT 自动填充，也可以由用户用铅笔手工修改。
func (a *App) SaveWord(originalWord, word, phonetic, acceptedCSV, pos, detail string) error {
	originalWord = strings.TrimSpace(originalWord)
	entry, err := buildWordEntry(word, phonetic, acceptedCSV, pos, detail)
	if err != nil {
		return err
	}
	if originalWord == "" {
		if err := a.store.UpsertWord(entry); err != nil {
			logging.Warnf("添加单词 %s 失败: %v", entry.Word, err)
			return err
		}
		logging.Infof("已保存单词: %s", entry.Word)
		return nil
	}
	if err := a.store.UpdateWord(originalWord, entry); err != nil {
		logging.Warnf("编辑单词 %s 失败: %v", originalWord, err)
		return err
	}
	if originalWord != entry.Word {
		a.cancelQuizContainingWord(originalWord)
	}
	logging.Infof("已编辑单词: %s -> %s", originalWord, entry.Word)
	return nil
}

// WordForm 是设置页词典式单词表单提交的数据。
type WordForm struct {
	OriginalWord string `json:"originalWord"`
	Word         string `json:"word"`
	Phonetic     string `json:"phonetic"`
	Translation  string `json:"translation"`
	Definition   string `json:"definition"`
	Forms        string `json:"forms"`
	Tags         string `json:"tags"`
}

// SaveWordForm 保存词典式表单：词性、可接受释义和纯文本详情由结构化字段重新计算。
func (a *App) SaveWordForm(form WordForm) error {
	originalWord := strings.TrimSpace(form.OriginalWord)
	word := strings.TrimSpace(form.Word)
	if word == "" {
		return fmt.Errorf("单词不能为空")
	}
	data := ecdict.BuildData(word, form.Phonetic, form.Translation, form.Definition, form.Forms, form.Tags)
	if len(data.Accepted) == 0 {
		return fmt.Errorf("请至少填写一条包含中文释义的内容（例如：n. 苹果）")
	}
	entry := storage.WordEntry{
		Word: word, Phonetic: data.Phonetic, Accepted: data.Accepted, Pos: data.Pos, Detail: data.Detail,
		Translation: data.Translation, Definition: data.Definition, Forms: data.Forms, Tags: data.Tags,
	}
	if originalWord == "" {
		if err := a.store.UpsertWord(entry); err != nil {
			logging.Warnf("添加单词 %s 失败: %v", entry.Word, err)
			return err
		}
		logging.Infof("已保存单词: %s", entry.Word)
		return nil
	}
	if err := a.store.UpdateWord(originalWord, entry); err != nil {
		logging.Warnf("编辑单词 %s 失败: %v", originalWord, err)
		return err
	}
	if originalWord != entry.Word {
		a.cancelQuizContainingWord(originalWord)
	}
	logging.Infof("已编辑单词: %s -> %s", originalWord, entry.Word)
	return nil
}

// UpdateWord 保留旧的编辑 API（不修改音标时使用）；新表单使用 SaveWord。
func (a *App) UpdateWord(oldWord, newWord, acceptedCSV, pos, detail string) error {
	phonetic := ""
	if current, err := a.store.GetWord(strings.TrimSpace(oldWord)); err == nil && current != nil {
		phonetic = current.Phonetic
	}
	return a.SaveWord(oldWord, newWord, phonetic, acceptedCSV, pos, detail)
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

// ListWordsPage 返回全局单词列表的分页结果，支持搜索和掌握程度筛选。
func (a *App) ListWordsPage(search, masteryFilter string, page, pageSize int) (storage.WordPage, error) {
	if a.store == nil {
		size := storage.NormalizeWordPageSize(pageSize)
		return storage.WordPage{Items: []storage.WordItem{}, Page: 1, PageSize: size, TotalPages: 1}, nil
	}
	return a.store.ListWordsPage(search, masteryFilter, page, pageSize)
}

// DeleteWord 从全局单词列表删除一个单词及其记忆卡。
func (a *App) DeleteWord(word string) error {
	word = strings.TrimSpace(word)
	if word == "" {
		return fmt.Errorf("单词不能为空")
	}
	if err := a.store.DeleteWord(word); err != nil {
		logging.Warnf("删除单词 %s 失败: %v", word, err)
		return err
	}
	a.cancelQuizContainingWord(word)
	logging.Infof("已删除单词: %s", word)
	return nil
}

// ResetWordsForRelearning 把选中的单词掌握程度清零，并从第一阶段（20 分钟后）重新加入复习计划。
func (a *App) ResetWordsForRelearning(words []string) (int, error) {
	n, err := a.store.ResetWordsForRelearning(words, time.Now())
	if err != nil {
		logging.Warnf("重置重新学习失败: %v", err)
		return 0, err
	}
	for _, word := range words {
		a.cancelQuizContainingWord(strings.TrimSpace(word))
	}
	if n > 0 {
		logging.Infof("已将 %d 个单词重置为重新学习", n)
	}
	return n, nil
}

func buildWordEntry(word, phonetic, acceptedCSV, pos, detail string) (storage.WordEntry, error) {
	word = strings.TrimSpace(word)
	if word == "" {
		return storage.WordEntry{}, fmt.Errorf("单词不能为空")
	}
	accepted := splitCSV(acceptedCSV)
	if len(accepted) == 0 {
		return storage.WordEntry{}, fmt.Errorf("请至少填写一个可接受的中文释义")
	}
	return storage.WordEntry{
		Word: word, Phonetic: strings.Trim(strings.TrimSpace(phonetic), "/"),
		Accepted: accepted, Pos: strings.TrimSpace(pos), Detail: strings.TrimSpace(detail),
	}, nil
}

// GetWordDetail 返回单词的详细说明（答错后"看详情"用）。
func (a *App) GetWordDetail(word string) (string, error) {
	entry, err := a.store.GetWord(word)
	if err != nil || entry == nil {
		return "", nil
	}
	return entry.Detail, nil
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
