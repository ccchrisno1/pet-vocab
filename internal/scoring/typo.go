package scoring

import (
	"strings"

	"github.com/mozillazg/go-pinyin"
)

var typoPinyinArgs = func() pinyin.Args {
	args := pinyin.NewArgs()
	args.Style = pinyin.Normal
	args.Fallback = func(r rune, _ pinyin.Args) []string {
		return []string{strings.ToLower(string(r))}
	}
	return args
}()

func pinyinSyllables(s string) []string {
	rows := pinyin.Pinyin(s, typoPinyinArgs)
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		if len(row) > 0 && row[0] != "" {
			out = append(out, row[0])
		}
	}
	return out
}

// samePronunciation 忽略声调比较两个词的拼音；用于识别输入法选错同音字的笔误。
func samePronunciation(a, b string) bool {
	pa, pb := pinyinSyllables(a), pinyinSyllables(b)
	if len(pa) == 0 || len(pa) != len(pb) {
		return false
	}
	for i := range pa {
		if pa[i] != pb[i] {
			return false
		}
	}
	return true
}

// editDistance 计算两个 rune 序列的 Levenshtein 距离。
func editDistance(a, b string) int {
	ar, br := []rune(a), []rune(b)
	if len(ar) == 0 {
		return len(br)
	}
	if len(br) == 0 {
		return len(ar)
	}
	prev := make([]int, len(br)+1)
	cur := make([]int, len(br)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ar); i++ {
		cur[0] = i
		for j := 1; j <= len(br); j++ {
			cost := 1
			if ar[i-1] == br[j-1] {
				cost = 0
			}
			cur[j] = min3(cur[j-1]+1, prev[j]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(br)]
}

func min3(a, b, c int) int {
	if b < a {
		a = b
	}
	if c < a {
		a = c
	}
	return a
}

// isTypo 判断输入是否是目标释义的近似笔误：长度相同、只差一个字、且读音相同。
// 例如 苹果→平果/苹国，好的→好得。反义词（好的→坏的）因读音不同不会被误判。
func isTypo(input, target string) bool {
	ri, rt := []rune(input), []rune(target)
	if len(ri) < 2 || len(ri) != len(rt) || input == target {
		return false
	}
	if editDistance(input, target) != 1 {
		return false
	}
	return samePronunciation(input, target)
}
