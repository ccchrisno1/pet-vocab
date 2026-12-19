// Package scoring 负责把"用户输入的中文释义"与"单词的标准释义"比对，
// 输出 SM-2 需要的质量分(0-5)以及给前端的反馈信息。
// 判分要宽容：学习场景里，意思对就行，不应因措辞不同判错。
package scoring

import (
	"strings"
	"unicode"
)

// Result 判分结果，会返回给前端驱动情感动画。
// 注意：JSON tag 必须与前端读取的字段名（小写开头）保持一致，
// 否则 Wails 序列化成 Correct/Matched，前端读 result.correct 会是 undefined。
type Result struct {
	Correct    bool   `json:"correct"`    // 是否答对（质量>=3）
	Quality    int    `json:"quality"`    // 映射到 SM-2 的质量分 0-5
	Matched    string `json:"matched"`    // 命中的标准释义（答对时展示）
	UserInput  string `json:"userInput"`  // 用户输入原文
	Normalized string `json:"normalized"` // 归一化后的输入
}

// Grade 对用户答案判分。
//   - userInput：用户敲进去的中文释义
//   - accepted：这个词可接受的标准释义列表（可配多个同义词）
func Grade(userInput string, accepted []string) Result {
	norm := normalize(userInput)
	r := Result{UserInput: userInput, Normalized: norm}

	if norm == "" {
		r.Correct = false
		r.Quality = sm2QualityWrong
		return r
	}

	// 1) 完全命中某个标准释义
	for _, a := range accepted {
		if norm == normalize(a) {
			r.Correct = true
			r.Quality = sm2QualityEasy
			r.Matched = a
			return r
		}
	}

	// 2) 包含关系：用户输入包含标准释义，或标准释义包含用户输入
	//    （比如标准"高兴的"，用户答"很高兴快乐"→含"高兴"；或用户答"高兴"匹配"高兴的"）
	for _, a := range accepted {
		na := normalize(a)
		if na != "" && (strings.Contains(norm, na) || strings.Contains(na, norm)) {
			r.Correct = true
			r.Quality = sm2QualityGood
			r.Matched = a
			return r
		}
	}

	// 3) 关键字符重叠度判定（应对"近义表达"）
	//    计算用户输入与每个标准释义的字符重合比例，高则视为"勉强对"
	bestRatio := 0.0
	bestMatch := ""
	for _, a := range accepted {
		ratio := overlapRatio(norm, normalize(a))
		if ratio > bestRatio {
			bestRatio = ratio
			bestMatch = a
		}
	}
	if bestRatio >= 0.6 {
		r.Correct = true
		r.Quality = sm2QualityHard // 意思接近但不精确，算勉强对
		r.Matched = bestMatch
		return r
	}

	// 4) 答错
	r.Correct = false
	r.Quality = sm2QualityWrong
	if len(accepted) > 0 {
		r.Matched = accepted[0]
	}
	return r
}

// 质量分常量（与 sm2 包保持一致，这里复制避免循环依赖）
const (
	sm2QualityWrong = 1
	sm2QualityHard  = 3
	sm2QualityGood  = 4
	sm2QualityEasy  = 5
)

// normalize 归一化文本：去空格、去标点、转小写，便于宽松比对。
func normalize(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.IsSpace(r):
			continue
		case unicode.IsPunct(r) || unicode.IsSymbol(r):
			continue
		default:
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// overlapRatio 计算 a 中字符有多少比例出现在 b 中（基于 rune 集合）。
func overlapRatio(a, b string) float64 {
	if a == "" || b == "" {
		return 0
	}
	bs := map[rune]bool{}
	for _, r := range b {
		bs[r] = true
	}
	hit := 0
	for _, r := range a {
		if bs[r] {
			hit++
		}
	}
	if hit == 0 {
		return 0
	}
	// 用较长者做分母，避免短输入虚高
	maxLen := len([]rune(a))
	if lb := len([]rune(b)); lb > maxLen {
		maxLen = lb
	}
	return float64(hit) / float64(maxLen)
}
