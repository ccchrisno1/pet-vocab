package storage

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func addTestCard(t *testing.T, st *Store, libID int64, word string, due time.Time) {
	t.Helper()
	if err := st.UpsertWord(WordEntry{Word: word, Accepted: []string{word + "的释义"}}); err != nil {
		t.Fatalf("写入 %s 失败: %v", word, err)
	}
	if err := st.AddWordToLibrary(libID, word); err != nil {
		t.Fatalf("加入词库失败: %v", err)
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

func TestNextDueReviewGroupAllowsApproximateDueTimes(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	libID, err := st.CreateLibrary("测试词库", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	addTestCard(t, st, libID, "a", now.Add(-2*time.Minute))
	addTestCard(t, st, libID, "b", now.Add(-1*time.Minute))
	addTestCard(t, st, libID, "c", now.Add(5*time.Minute)) // 还没到期，但和最早到期的 a 大致匹配
	addTestCard(t, st, libID, "d", now.Add(30*time.Minute))

	group, err := st.NextDueReviewGroup(now, 10*time.Minute, 10)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(group))
	for _, c := range group {
		got = append(got, c.Word)
	}
	if want := []string{"a", "b", "c"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("到期分组 = %v, want %v", got, want)
	}

	limited, err := st.NextDueReviewGroup(now, 10*time.Minute, 2)
	if err != nil || len(limited) != 2 || limited[0].Word != "a" || limited[1].Word != "b" {
		t.Fatalf("数量限制后的分组不符合预期: %v err=%v", limited, err)
	}
}

func TestNextUpcomingReviewGroup(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	libID, err := st.CreateLibrary("测试词库", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	addTestCard(t, st, libID, "a", now.Add(time.Hour))
	addTestCard(t, st, libID, "b", now.Add(time.Hour+5*time.Minute))
	addTestCard(t, st, libID, "c", now.Add(3*time.Hour))

	group, err := st.NextUpcomingReviewGroup(10*time.Minute, 10)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(group))
	for _, c := range group {
		got = append(got, c.Word)
	}
	if want := []string{"a", "b"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("最近的一组 = %v, want %v", got, want)
	}
}

func TestGetCardStats(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	libID, _ := st.CreateLibrary("测试词库", false, 0)
	now := time.Now()
	addTestCard(t, st, libID, "a", now.Add(-time.Minute))
	addTestCard(t, st, libID, "b", now.Add(time.Hour))
	card, _ := st.GetCard("a")
	card.Mastery = 40
	_ = st.SaveCard(card)
	card, _ = st.GetCard("b")
	card.Mastery = 80
	_ = st.SaveCard(card)

	stats, err := st.GetCardStats(now)
	if err != nil {
		t.Fatal(err)
	}
	if stats.TotalWords != 2 || stats.DueWords != 1 || stats.AverageMastery != 60 {
		t.Fatalf("统计不符合预期: %+v", stats)
	}
}
