package main

import (
	"encoding/csv"
	"fmt"
	"os"
	"strings"

	"pet-vocab/internal/logging"
	"pet-vocab/internal/storage"
)

// AddWord 向指定词库添加一个生词（同名词会更新释义/详情）。
// acceptedCSV 可用 , 、 ， 或 / 分隔多个释义。
func (a *App) AddWord(libraryID int64, word, acceptedCSV, pos, detail string) error {
	lib, err := a.libraryOrError(libraryID)
	if err != nil {
		return err
	}
	entry, err := buildWordEntry(word, acceptedCSV, pos, detail)
	if err != nil {
		return err
	}
	err = a.store.UpsertWord(entry)
	if err != nil {
		logging.Warnf("添加单词 %s 失败: %v", entry.Word, err)
		return err
	}
	if err := a.store.AddWordToLibrary(libraryID, entry.Word); err != nil {
		logging.Warnf("把单词 %s 加入词库 %s 失败: %v", entry.Word, lib.Name, err)
		return err
	}
	logging.Infof("已向词库 %q 添加/更新单词: %s", lib.Name, entry.Word)
	return nil
}

// UpdateWord 编辑当前词库里的单词：可以修改拼写、可接受释义、词性和详情。
// 单词的释义和记忆卡全局共享：重命名会同步到所有包含该词的词库并保留记忆进度；
// 若正在抽查的正是被重命名的单词，会取消当前测验（设置进程修改时由桌宠轮询自动完成）。
func (a *App) UpdateWord(libraryID int64, oldWord, newWord, acceptedCSV, pos, detail string) error {
	lib, err := a.libraryOrError(libraryID)
	if err != nil {
		return err
	}
	oldWord = strings.TrimSpace(oldWord)
	if oldWord == "" {
		return fmt.Errorf("原单词不能为空")
	}
	entry, err := buildWordEntry(newWord, acceptedCSV, pos, detail)
	if err != nil {
		return err
	}
	err = a.store.UpdateWordInLibrary(libraryID, oldWord, entry)
	if err != nil {
		logging.Warnf("编辑词库 %q 的单词 %s 失败: %v", lib.Name, oldWord, err)
		return err
	}

	if oldWord != entry.Word {
		a.cancelPendingQuestion(oldWord)
	}
	logging.Infof("已编辑词库 %q 的单词: %s -> %s", lib.Name, oldWord, entry.Word)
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
	lib, err := a.libraryOrError(libraryID)
	if err != nil {
		return err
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
	if entry == nil {
		a.cancelPendingQuestion(word)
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

func (a *App) libraryOrError(libraryID int64) (*storage.Library, error) {
	lib, err := a.store.GetLibrary(libraryID)
	if err != nil {
		return nil, err
	}
	if lib == nil {
		return nil, fmt.Errorf("词库不存在")
	}
	return lib, nil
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
