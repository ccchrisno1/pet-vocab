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
			if got.Quality != sm2QualityWrong {
				t.Fatalf("Quality = %d, want %d", got.Quality, sm2QualityWrong)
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
	})
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	var m map[string]interface{}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("反序列化失败: %v", err)
	}
	for _, key := range []string{"correct", "quality", "matched", "userInput", "normalized"} {
		if _, ok := m[key]; !ok {
			t.Fatalf("JSON 缺少字段 %q: %s", key, b)
		}
	}
	for _, key := range []string{"Correct", "Quality", "Matched", "UserInput", "Normalized"} {
		if _, ok := m[key]; ok {
			t.Fatalf("JSON 不应包含大写字段 %q: %s", key, b)
		}
	}
	if m["correct"] != true || m["matched"] != "好的" {
		t.Fatalf("JSON 字段值不符合预期: %s", b)
	}
}
