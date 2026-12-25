package scoring

import (
	"encoding/json"
	"testing"
)

func TestGradeCorrectAnswers(t *testing.T) {
	cases := []struct {
		name     string
		input    string
		accepted []string
		want     bool
		quality  int
		matched  string
	}{
		{"exact", "好的", []string{"好的"}, true, 5, "好的"},
		{"exact with spaces and punctuation", " 好 的！", []string{"好的"}, true, 5, "好的"},
		{"shorter user answer contained in accepted", "好", []string{"好的"}, true, 4, "好的"},
		{"user answer contains accepted", "好的，漂亮的", []string{"好的"}, true, 4, "好的"},
		{"one of multiple accepted", "良好的", []string{"好的", "良好的"}, true, 5, "良好的"},
		{"close enough by overlap", "兴高", []string{"高兴的"}, true, 3, "高兴的"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Grade(c.input, c.accepted)
			if got.Correct != c.want {
				t.Fatalf("Correct = %v, want %v (result=%+v)", got.Correct, c.want, got)
			}
			if got.Quality != c.quality {
				t.Fatalf("Quality = %d, want %d", got.Quality, c.quality)
			}
			if got.Matched != c.matched {
				t.Fatalf("Matched = %q, want %q", got.Matched, c.matched)
			}
		})
	}
}

func TestGradeWrongAnswers(t *testing.T) {
	cases := []struct {
		name     string
		input    string
		accepted []string
	}{
		{"totally different", "坏的", []string{"好的"}},
		{"empty input", "   ", []string{"好的"}},
		{"empty accepted", "好的", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Grade(c.input, c.accepted)
			if got.Correct {
				t.Fatalf("Correct = true, want false (result=%+v)", got)
			}
			if got.Quality != qualityWrong {
				t.Fatalf("Quality = %d, want %d", got.Quality, qualityWrong)
			}
		})
	}
}

func TestGradeTypoAndSynonymMatches(t *testing.T) {
	cases := []struct {
		name      string
		input     string
		accepted  []string
		correct   bool
		quality   int
		matched   string
		matchType string
	}{
		{"同音错别字-平果", "平果", []string{"苹果"}, true, 3, "苹果", "typo"},
		{"同音错别字-苹国", "苹国", []string{"苹果"}, true, 3, "苹果", "typo"},
		{"助词同音错别字", "好得", []string{"好的"}, true, 3, "好的", "typo"},
		{"同义词-不错", "不错", []string{"好的"}, true, 4, "好的", "synonym"},
		{"带助词的同义词", "开心的", []string{"高兴的"}, true, 4, "高兴的", "synonym"},
		{"同义词-优异", "优异", []string{"优秀的"}, true, 4, "优秀的", "synonym"},
		{"同义词-好看", "好看", []string{"漂亮的"}, true, 4, "漂亮的", "synonym"},
		{"同义词也有同音笔误", "不措", []string{"好的"}, true, 3, "好的", "typo"},
		{"反义词不应按笔误放行", "坏的", []string{"好的"}, false, 1, "好的", "wrong"},
		{"多义词的另一义项不应放行", "开玩笑", []string{"开心的"}, false, 1, "开心的", "wrong"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Grade(c.input, c.accepted)
			if got.Correct != c.correct || got.Quality != c.quality ||
				got.Matched != c.matched || got.MatchType != c.matchType {
				t.Fatalf("Grade(%q, %v) = %+v, want correct=%v quality=%d matched=%q type=%q",
					c.input, c.accepted, got, c.correct, c.quality, c.matched, c.matchType)
			}
		})
	}
}

// 前端通过 result.correct / result.matched 读取判分结果，
// 这里锁定 JSON 字段名，防止再次出现"答对了却显示答错"的大小写不匹配。
func TestResultJSONFieldNames(t *testing.T) {
	b, err := json.Marshal(Result{
		Correct:    true,
		Quality:    5,
		Matched:    "好的",
		UserInput:  "好的",
		Normalized: "好的",
		MatchType:  "exact",
	})
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	var m map[string]interface{}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("反序列化失败: %v", err)
	}
	for _, key := range []string{"correct", "quality", "matched", "userInput", "normalized", "matchType"} {
		if _, ok := m[key]; !ok {
			t.Fatalf("JSON 缺少字段 %q: %s", key, b)
		}
	}
	for _, key := range []string{"Correct", "Quality", "Matched", "UserInput", "Normalized", "MatchType"} {
		if _, ok := m[key]; ok {
			t.Fatalf("JSON 不应包含大写字段 %q: %s", key, b)
		}
	}
	if m["correct"] != true || m["matched"] != "好的" || m["matchType"] != "exact" {
		t.Fatalf("JSON 字段值不符合预期: %s", b)
	}
}
