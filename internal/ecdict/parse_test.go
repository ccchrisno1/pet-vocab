package ecdict

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func contains(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

func TestParseTranslationAndDetail(t *testing.T) {
	apple := Entry{
		Word:        "apple",
		Phonetic:    "'æpl",
		Translation: `n. 苹果, 家伙\n[医] 苹果`,
		Definition:  `n. fruit with red or yellow or green skin\nn. native Eurasian tree`,
		Exchange:    "s:apples",
		Tags:        "zk gk ielts",
	}
	data := apple.ToWordData()
	if data.Pos != "n." {
		t.Fatalf("apple 词性 = %q, want n.", data.Pos)
	}
	if data.Phonetic != "'æpl" {
		t.Fatalf("apple 音标 = %q", data.Phonetic)
	}
	if !contains(data.Accepted, "苹果") || !contains(data.Accepted, "家伙") {
		t.Fatalf("apple 释义 = %v", data.Accepted)
	}
	if contains(data.Accepted, "苹果") == false || len(data.Accepted) != 2 {
		t.Fatalf("领域标签中的重复释义不应混入核心释义: %v", data.Accepted)
	}
	for _, want := range []string{"音标：/'æpl/", "词性：n.", "中文释义", "英文释义", "词形变化：复数：apples", "考试标签：中考 / 高考 / 雅思"} {
		if !strings.Contains(data.Detail, want) {
			t.Fatalf("apple 详情缺少 %q:\n%s", want, data.Detail)
		}
	}

	above := Entry{
		Word:        "above",
		Phonetic:    "ә'bʌv",
		Translation: `prep. 在上方, 超出\nadv. 在上面\na. 上述的, 上面的`,
	}
	aboveData := above.ToWordData()
	if aboveData.Pos != "prep. / adv. / adj." {
		t.Fatalf("above 词性 = %q", aboveData.Pos)
	}
	for _, want := range []string{"在上方", "超出", "在上面", "上述的", "上面的"} {
		if !contains(aboveData.Accepted, want) {
			t.Fatalf("above 释义缺少 %q: %v", want, aboveData.Accepted)
		}
	}

	run := Entry{
		Word:        "run",
		Translation: `n. 跑, 赛跑\nvi. 跑, 奔跑\nvt. 管理, 经营\na. 熔化的`,
		Exchange:    "p:ran/i:running/d:run/0:run/1:d/3:runs/s:runs",
	}
	runData := run.ToWordData()
	if !strings.Contains(runData.Pos, "n.") || !strings.Contains(runData.Pos, "v.") || !strings.Contains(runData.Pos, "adj.") {
		t.Fatalf("run 词性 = %q", runData.Pos)
	}
	for _, want := range []string{"过去式：ran", "现在分词：running", "第三人称单数：runs", "复数：runs"} {
		if !strings.Contains(runData.Detail, want) {
			t.Fatalf("run 详情缺少 %q:\n%s", want, runData.Detail)
		}
	}
	if strings.Contains(runData.Detail, "原形：run") {
		t.Fatalf("原形和单词相同时不应重复显示: %s", runData.Detail)
	}
}

func TestTaggedTranslationFallback(t *testing.T) {
	e := Entry{Word: "ephemeral", Translation: `[医] 暂时的`}
	data := e.ToWordData()
	if len(data.Accepted) != 1 || data.Accepted[0] != "暂时的" {
		t.Fatalf("只有领域标签释义时应作为兜底: %+v", data)
	}
}

func TestPOSFallsBackToEnglishDefinition(t *testing.T) {
	e := Entry{Word: "sample", Translation: "样品", Definition: "n. a small part intended as representative"}
	data := e.ToWordData()
	if data.Pos != "n." {
		t.Fatalf("中文释义没有词性时应从英文释义推断词性，得到 %q", data.Pos)
	}
}

func TestParseSensesByPartOfSpeech(t *testing.T) {
	senses := ParseSenses(`n. 善行, 好处, 利益\na. 好的, 优良的, 上等的`)
	if len(senses) != 2 {
		t.Fatalf("应拆成名词和形容词两组，得到 %+v", senses)
	}
	if senses[0].Pos != "n." || senses[0].Label != "名词" || len(senses[0].Meanings) != 3 {
		t.Fatalf("名词释义组不符合预期: %+v", senses[0])
	}
	if senses[1].Pos != "adj." || senses[1].Label != "形容词" || len(senses[1].Meanings) != 3 {
		t.Fatalf("形容词释义组不符合预期: %+v", senses[1])
	}

	data := Entry{
		Word:        "good",
		Phonetic:    "gʊd",
		Translation: `n. 善行, 好处, 利益\na. 好的, 优良的, 上等的`,
		Definition:  `n. benefit\na. having desirable qualities`,
		Exchange:    "t:best/r:better",
		Tags:        "zk gk ielts",
	}.ToWordData()
	if data.Forms != "最高级：best；比较级：better" {
		t.Fatalf("good 词形变化 = %q", data.Forms)
	}
	if data.Tags != "中考 / 高考 / 雅思" {
		t.Fatalf("good 考试标签 = %q", data.Tags)
	}
	if data.Translation == "" || data.Definition == "" {
		t.Fatalf("应保留原始中英文释义: %+v", data)
	}
}

func TestInflectionNoteKeepsChineseMeaning(t *testing.T) {
	for _, translation := range []string{
		`v. 沮丧的( dispirited的过去分词 )`,
		`v. 沮丧的（dispirited的过去分词）`,
		`n. 苹果( apple的复数 )`,
	} {
		data := Entry{Word: "form", Translation: translation}.ToWordData()
		if len(data.Accepted) == 0 {
			t.Fatalf("词形变化说明不应导致中文释义被清空: translation=%q data=%+v", translation, data)
		}
		for _, accepted := range data.Accepted {
			if strings.Contains(accepted, "过去分词") || strings.Contains(accepted, "的复数") {
				t.Fatalf("括号中的词形变化说明不应作为释义: translation=%q accepted=%v", translation, data.Accepted)
			}
		}
	}

	dispiriting := Entry{Word: "dispiriting", Translation: `v. 沮丧的( dispirited的过去分词 )`}.ToWordData()
	if len(dispiriting.Accepted) != 1 || dispiriting.Accepted[0] != "沮丧的" {
		t.Fatalf("dispiriting 应保留中文释义“沮丧的”: %+v", dispiriting)
	}
}

func TestLookupEmbeddedECDICT(t *testing.T) {
	dir := t.TempDir()
	dict, err := Open(dir)
	if err != nil {
		t.Fatalf("打开内置 ECDICT 失败: %v", err)
	}
	defer dict.Close()
	if _, err := os.Stat(filepath.Join(dir, databaseFileName)); err != nil {
		t.Fatalf("词典应已解压到用户数据目录: %v", err)
	}

	entry, err := dict.Lookup("Apple")
	if err != nil || entry == nil {
		t.Fatalf("查找 Apple 失败: entry=%v err=%v", entry, err)
	}
	if entry.Word != "apple" {
		t.Fatalf("应返回 ECDICT 的标准拼写 apple，得到 %q", entry.Word)
	}
	data := entry.ToWordData()
	if len(data.Accepted) == 0 || !contains(data.Accepted, "苹果") {
		t.Fatalf("Apple 自动释义不符合预期: %+v", data)
	}
	if data.Pos != "n." {
		t.Fatalf("Apple 词性 = %q", data.Pos)
	}

	missing, err := dict.Lookup("zzzz-not-in-dictionary")
	if err != nil || missing != nil {
		t.Fatalf("不存在的词应返回 nil,nil: entry=%v err=%v", missing, err)
	}
}
