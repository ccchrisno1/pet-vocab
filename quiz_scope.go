package main

import (
	"math/rand"

	"pet-vocab/internal/ecdict"
	"pet-vocab/internal/storage"
)

// quizScope 是某一次提问的范围：通常对应一个词性，如“名词”或“形容词”。
type quizScope struct {
	Label    string
	Accepted []string
}

// quizChoices 根据单词的中文释义生成可随机选择的考察方案。
// 只有一个词性时只考这个词性；有多个词性时，候选方案为：
//   - 只考第一个词性
//   - 只考第二个词性 ...
//   - 依次考察所有词性（例如 good 先考名词、再考形容词）
//
// 每个方案由若干个连续的 quizScope 回答步骤组成；一个单词有多个词性时，
// 仍然只算复习组里的一个单词。
func quizChoices(entry *storage.WordEntry) [][]quizScope {
	if entry == nil {
		return nil
	}
	senses := ecdict.ParseSenses(entry.Translation)
	named := make([]ecdict.Sense, 0, 3)
	generic := make([]string, 0, 4)
	genericSeen := map[string]bool{}
	for _, sense := range senses {
		if len(sense.Meanings) == 0 {
			continue
		}
		if sense.Pos == "" {
			for _, meaning := range sense.Meanings {
				if !genericSeen[meaning] {
					genericSeen[meaning] = true
					generic = append(generic, meaning)
				}
			}
		} else {
			named = append(named, sense)
		}
	}

	if len(named) == 0 && len(generic) == 0 {
		if len(entry.Accepted) > 0 {
			return [][]quizScope{{{Label: "", Accepted: append([]string{}, entry.Accepted...)}}}
		}
		return nil
	}
	if len(named) == 0 {
		return [][]quizScope{{{Label: "", Accepted: generic}}}
	}

	labelOf := func(sense ecdict.Sense) string {
		if sense.Label != "" {
			return sense.Label
		}
		return sense.Pos
	}
	if len(named) == 1 {
		accepted := append([]string{}, named[0].Meanings...)
		if len(generic) > 0 {
			seen := map[string]bool{}
			for _, m := range accepted {
				seen[m] = true
			}
			for _, m := range generic {
				if !seen[m] {
					accepted = append(accepted, m)
				}
			}
		}
		return [][]quizScope{{{Label: labelOf(named[0]), Accepted: accepted}}}
	}

	choices := make([][]quizScope, 0, len(named)+1)
	allSteps := make([]quizScope, 0, len(named))
	for _, sense := range named {
		step := quizScope{Label: labelOf(sense), Accepted: append([]string{}, sense.Meanings...)}
		choices = append(choices, []quizScope{step})
		allSteps = append(allSteps, step)
	}
	// “两个词性都提问”不是一张卡接受所有释义，而是同一个单词连续出现两张卡：
	// 先问第一个词性，回答完后再问下一个词性的释义。
	choices = append(choices, allSteps)
	return choices
}

func chooseQuizPrompts(entry *storage.WordEntry) []quizScope {
	choices := quizChoices(entry)
	if len(choices) == 0 {
		return []quizScope{{}}
	}
	return choices[rand.Intn(len(choices))]
}
