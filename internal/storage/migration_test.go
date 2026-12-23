package storage

import (
	"path/filepath"
	"testing"
	"time"

	"pet-vocab/internal/ebbinghaus"
)

func TestOpenRemovesDefaultLibrariesAndOrphanWords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defaultID, err := st.CreateLibrary("日常高频词", true, 0)
	if err != nil {
		t.Fatal(err)
	}
	myID, err := st.CreateLibrary("我的词库", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, libID := range []int64{defaultID, myID} {
		if err := st.UpsertWord(WordEntry{Word: "shared", Accepted: []string{"共享"}}); err != nil {
			t.Fatal(err)
		}
		if err := st.AddWordToLibrary(libID, "shared"); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.UpsertWord(WordEntry{Word: "default-only", Accepted: []string{"默认词库专用"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.AddWordToLibrary(defaultID, "default-only"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertWord(WordEntry{Word: "mine-only", Accepted: []string{"我的词库专用"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.AddWordToLibrary(myID, "mine-only"); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	st, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	libs, err := st.ListLibraries()
	if err != nil {
		t.Fatal(err)
	}
	if len(libs) != 1 || libs[0].Name != "我的词库" || libs[0].IsDefault {
		t.Fatalf("默认词库应被删除、我的词库应保留: %+v", libs)
	}
	if got, _ := st.GetWord("default-only"); got != nil {
		t.Fatalf("只属于默认词库的单词应被清理: %+v", got)
	}
	if got, _ := st.GetCard("default-only"); got != nil {
		t.Fatalf("只属于默认词库的记忆卡应被清理: %+v", got)
	}
	if got, _ := st.GetWord("shared"); got == nil {
		t.Fatal("同时属于自定义词库的单词应保留")
	}
	if got, _ := st.GetCard("shared"); got == nil {
		t.Fatal("同时属于自定义词库的记忆卡应保留")
	}
	if got, _ := st.GetWord("mine-only"); got == nil {
		t.Fatal("我的词库里的单词应保留")
	}
}

func TestOpenMigratesLegacySM2Cards(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`DROP TABLE cards`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`CREATE TABLE cards (
		word TEXT PRIMARY KEY, easiness REAL NOT NULL, interval REAL NOT NULL,
		repetitions INTEGER NOT NULL, due_at INTEGER NOT NULL, last_review INTEGER NOT NULL,
		lapses INTEGER NOT NULL, streak INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	lastReview := time.Now().Add(-2 * time.Hour).Unix()
	if _, err := st.db.Exec(
		`INSERT INTO cards(word,easiness,interval,repetitions,due_at,last_review,lapses,streak) VALUES(?,?,?,?,?,?,?,?)`,
		"legacy", 2.5, 6, 2, lastReview+6*86400, lastReview, 1, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(
		`INSERT INTO cards(word,easiness,interval,repetitions,due_at,last_review,lapses,streak) VALUES(?,?,?,?,?,?,?,?)`,
		"fresh", 2.5, 0, 0, 0, 0, 0, 0); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	st, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if ok, err := st.tableHasColumn("cards", "mastery"); err != nil || !ok {
		t.Fatalf("迁移后 cards 表应包含 mastery 字段: ok=%v err=%v", ok, err)
	}
	legacy, err := st.GetCard("legacy")
	if err != nil || legacy == nil {
		t.Fatalf("读取迁移后的旧卡失败: %+v err=%v", legacy, err)
	}
	if legacy.Stage != 2 || legacy.Mastery != ebbinghaus.MasteryForStage(2) || legacy.Lapses != 1 {
		t.Fatalf("旧卡迁移后的掌握程度/阶段不符合预期: %+v", legacy)
	}
	wantDue := time.Unix(lastReview, 0).Add(ebbinghaus.IntervalAt(2)).Unix()
	if legacy.DueAt.Unix() != wantDue {
		t.Fatalf("旧卡迁移后的下次复习时间 = %d, want %d", legacy.DueAt.Unix(), wantDue)
	}
	fresh, err := st.GetCard("fresh")
	if err != nil || fresh == nil {
		t.Fatalf("读取迁移后的新卡失败: %+v err=%v", fresh, err)
	}
	wait := time.Until(fresh.DueAt)
	if fresh.Stage != 0 || fresh.Mastery != 0 || wait < 19*time.Minute || wait > 21*time.Minute {
		t.Fatalf("未复习过的旧卡应安排在约 20 分钟后: %+v (wait=%v)", fresh, wait)
	}
}

func TestOpenMigratesDictionaryPhonetic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`DROP TABLE dictionary`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`CREATE TABLE dictionary (
		word TEXT PRIMARY KEY, accepted TEXT NOT NULL, pos TEXT NOT NULL, detail TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(
		`INSERT INTO dictionary(word, accepted, pos, detail) VALUES(?,?,?,?)`,
		"legacy", "旧释义", "n.",
		"音标：/legəsi/\n词性：n.\n中文释义：\nn. 旧释义，遗产\na. 旧的\n英文释义：\nn. old meaning\n词形变化：复数：legacies\n考试标签：中考 / 高考"); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if ok, err := st.tableHasColumn("dictionary", "phonetic"); err != nil || !ok {
		t.Fatalf("迁移后 dictionary 应包含 phonetic 字段: ok=%v err=%v", ok, err)
	}
	got, err := st.GetWord("legacy")
	if err != nil || got == nil {
		t.Fatalf("迁移后读取单词失败: %+v err=%v", got, err)
	}
	if got.Phonetic != "legəsi" {
		t.Fatalf("应从旧详情中恢复音标，得到 %q", got.Phonetic)
	}
	if got.Translation != "n. 旧释义，遗产\na. 旧的" || got.Definition != "n. old meaning" {
		t.Fatalf("应从旧详情中恢复翻译和英文释义: %+v", got)
	}
	if got.Forms != "复数：legacies" || got.Tags != "中考 / 高考" {
		t.Fatalf("应从旧详情中恢复词形变化和考试标签: %+v", got)
	}
}
