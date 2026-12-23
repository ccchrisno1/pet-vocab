package main

import (
	"encoding/csv"
	"fmt"
	"os"
	"strings"
	"time"

	"pet-vocab/internal/logging"
	"pet-vocab/internal/storage"
)

// AddWord 添加一个生词（同名词会更新释义/详情）。
// acceptedCSV 可用 , 、 ， 或 / 分隔多个释义。
func (a *App) AddWord(word, acceptedCSV, pos, detail string) error {
	entry, err := buildWordEntry(word, acceptedCSV, pos, detail)
	if err != nil {
		return err
	}
	if err := a.store.UpsertWord(entry); err != nil {
		logging.Warnf("添加单词 %s 失败: %v", entry.Word, err)
		return err
	}
	logging.Infof("已添加/更新单词: %s", entry.Word)
	return nil
}

// UpdateWord 编辑全局单词列表里的单词：可以修改拼写、可接受释义、词性和详情。
// 重命名会保留掌握程度和复习阶段；若正在复习的正是被重命名的单词，会取消当前复习组。
func (a *App) UpdateWord(oldWord, newWord, acceptedCSV, pos, detail string) error {
	oldWord = strings.TrimSpace(oldWord)
	if oldWord == "" {
		return fmt.Errorf("原单词不能为空")
	}
	entry, err := buildWordEntry(newWord, acceptedCSV, pos, detail)
	if err != nil {
		return err
	}
	if err := a.store.UpdateWord(oldWord, entry); err != nil {
		logging.Warnf("编辑单词 %s 失败: %v", oldWord, err)
		return err
	}
	if oldWord != entry.Word {
		a.cancelQuizContainingWord(oldWord)
	}
	logging.Infof("已编辑单词: %s -> %s", oldWord, entry.Word)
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

func buildWordEntry(word, acceptedCSV, pos, detail string) (storage.WordEntry, error) {
	word = strings.TrimSpace(word)
	if word == "" {
		return storage.WordEntry{}, fmt.Errorf("单词不能为空")
	}
	accepted := splitCSV(acceptedCSV)
	if len(accepted) == 0 {
		return storage.WordEntry{}, fmt.Errorf("请至少填写一个可接受的中文释义")
	}
	return storage.WordEntry{
		Word: word, Accepted: accepted, Pos: strings.TrimSpace(pos), Detail: strings.TrimSpace(detail),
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
