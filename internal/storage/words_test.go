package storage

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUpdateWordGlobally(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	defer st.Close()

	if err := st.UpsertWord(WordEntry{
		Word: "apple", Phonetic: "æpl", Accepted: []string{"苹果"}, Pos: "n.", Detail: "旧例句",
	}); err != nil {
		t.Fatalf("写入 apple 失败: %v", err)
	}
	if err := st.UpsertWord(WordEntry{Word: "banana", Accepted: []string{"香蕉"}}); err != nil {
		t.Fatalf("写入 banana 失败: %v", err)
	}

	// 先做一次复习，确认重命名后记忆进度不丢。
	card, _ := st.GetCard("apple")
	card.Mastery = 60
	card.Stage = 3
	card.DueAt = time.Now().Add(time.Hour)
	if err := st.SaveCard(card); err != nil {
		t.Fatalf("保存 apple 卡片失败: %v", err)
	}

	// 重命名为已存在的单词应失败，原数据保持不变。
	if err := st.UpdateWord("apple", WordEntry{Word: "banana", Accepted: []string{"苹果"}}); err == nil {
		t.Fatal("重命名为已存在的单词应被拒绝")
	}
	if got, _ := st.GetWord("apple"); got == nil || got.Pos != "n." {
		t.Fatalf("失败的重命名不应改动原单词: %+v", got)
	}

	// 只修改释义、音标、词性、详情，单词拼写不变。
	if err := st.UpdateWord("apple", WordEntry{
		Word: "apple", Phonetic: "ˈæpl", Accepted: []string{"苹果", "苹果公司"}, Pos: "n./v.", Detail: "新例句",
	}); err != nil {
		t.Fatalf("编辑同名单词失败: %v", err)
	}
	got, _ := st.GetWord("apple")
	if got == nil || got.Phonetic != "ˈæpl" || got.Pos != "n./v." || got.Detail != "新例句" ||
		strings.Join(got.Accepted, "|") != "苹果|苹果公司" {
		t.Fatalf("编辑后的单词内容不符合预期: %+v", got)
	}

	// 重命名：词典条目和记忆卡一起改名，掌握进度保留。
	if err := st.UpdateWord("apple", WordEntry{
		Word: "apples", Phonetic: "ˈæplz", Accepted: []string{"苹果们", "苹果公司"}, Pos: "n.", Detail: "复数",
	}); err != nil {
		t.Fatalf("重命名单词失败: %v", err)
	}
	if old, _ := st.GetWord("apple"); old != nil {
		t.Fatalf("重命名后旧单词不应存在: %+v", old)
	}
	renamed, _ := st.GetWord("apples")
	if renamed == nil || renamed.Phonetic != "ˈæplz" || renamed.Pos != "n." || renamed.Detail != "复数" ||
		strings.Join(renamed.Accepted, "|") != "苹果们|苹果公司" {
		t.Fatalf("重命名后的单词内容不符合预期: %+v", renamed)
	}
	newCard, _ := st.GetCard("apples")
	if newCard == nil || newCard.Mastery != 60 || newCard.Stage != 3 {
		t.Fatalf("重命名后记忆进度应保留: %+v", newCard)
	}
	if oldCard, _ := st.GetCard("apple"); oldCard != nil {
		t.Fatalf("重命名后旧记忆卡不应存在: %+v", oldCard)
	}

	// 不存在的单词不能编辑。
	if err := st.UpdateWord("missing", WordEntry{Word: "missing", Accepted: []string{"不存在"}}); err == nil {
		t.Fatal("不存在的单词应拒绝编辑")
	}
}
