package storage

import (
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func addTestCard(t *testing.T, st *Store, word string, due time.Time) {
	t.Helper()
	if err := st.UpsertWord(WordEntry{Word: word, Accepted: []string{word + "的释义"}}); err != nil {
		t.Fatalf("写入 %s 失败: %v", word, err)
	}
	card, err := st.GetCard(word)
	if err != nil || card == nil {
		t.Fatalf("读取 %s 记忆卡失败: %v", word, err)
	}
	card.DueAt = due
	if err := st.SaveCard(card); err != nil {
		t.Fatalf("保存 %s 记忆卡失败: %v", word, err)
	}
}

func TestReviewGroupsUsesTenMinuteWindowWithoutCardLimit(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Now().Truncate(time.Second)
	addTestCard(t, st, "a", now.Add(-2*time.Minute))
	addTestCard(t, st, "b", now.Add(-1*time.Minute))
	addTestCard(t, st, "c", now.Add(5*time.Minute)) // 还没到期，但和最早到期的 a 大致匹配
	addTestCard(t, st, "d", now.Add(30*time.Minute))

	groups, err := st.ReviewGroups(10 * time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 {
		t.Fatalf("应划分为 2 组，得到 %d 组", len(groups))
	}
	got := make([]string, 0, len(groups[0].Cards))
	for _, c := range groups[0].Cards {
		got = append(got, c.Word)
	}
	if want := []string{"a", "b", "c"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("第一组单词 = %v, want %v", got, want)
	}
	if !groups[0].ScheduledAt.Equal(now.Add(-2*time.Minute)) || groups[1].Cards[0].Word != "d" {
		t.Fatalf("统一时间或第二组不符合预期: %+v", groups)
	}

	// 同组超过 10 个单词时也不能截断。
	st2, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	start := time.Now().Add(time.Hour).Truncate(time.Second)
	for i := 0; i < 15; i++ {
		addTestCard(t, st2, fmt.Sprintf("word%02d", i), start.Add(time.Duration(i)*30*time.Second))
	}
	large, err := st2.ReviewGroups(10 * time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if len(large) != 1 || len(large[0].Cards) != 15 {
		t.Fatalf("窗口内 15 个单词应全部在同一组，不设数量上限: %+v", large)
	}
}

func TestGetCardStats(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Now()
	addTestCard(t, st, "a", now.Add(-time.Minute))
	addTestCard(t, st, "b", now.Add(time.Hour))
	card, _ := st.GetCard("a")
	card.Mastery = 100
	_ = st.SaveCard(card)
	card, _ = st.GetCard("b")
	card.Mastery = 80
	_ = st.SaveCard(card)

	stats, err := st.GetCardStats()
	if err != nil {
		t.Fatal(err)
	}
	if stats.TotalWords != 2 || stats.MasteredWords != 1 {
		t.Fatalf("统计不符合预期: %+v", stats)
	}
}
