package scoring

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"strings"
	"sync"
)

// 同义词组数据来自 internal/scoring/data 的紧凑压缩副本，见该目录 NOTICE.md。
//
//go:embed data/synonyms.txt.gz
var synonymGzip []byte

var (
	synonymOnce   sync.Once
	synonymGroups [][]string
	synonymIndex  map[string][]int // 归一化词 -> 所在同义词组编号
)

func loadSynonyms() {
	synonymOnce.Do(func() {
		zr, err := gzip.NewReader(bytes.NewReader(synonymGzip))
		if err != nil {
			return
		}
		defer zr.Close()
		synonymIndex = make(map[string][]int)
		scanner := bufio.NewScanner(zr)
		scanner.Buffer(make([]byte, 64*1024), 1024*1024)
		for scanner.Scan() {
			fields := strings.Fields(scanner.Text())
			if len(fields) < 2 {
				continue
			}
			keys := make([]string, 0, len(fields))
			seen := make(map[string]bool, len(fields))
			for _, field := range fields {
				key := synonymKey(field)
				if key == "" || seen[key] {
					continue
				}
				seen[key] = true
				keys = append(keys, key)
			}
			if len(keys) < 2 {
				continue
			}
			groupID := len(synonymGroups)
			synonymGroups = append(synonymGroups, keys)
			for _, key := range keys {
				synonymIndex[key] = append(synonymIndex[key], groupID)
			}
		}
	})
}

// synonymKey 去掉末尾常见的形容词/副词助词，让 "好的" 可以查到词组里的 "好"。
func synonymKey(s string) string {
	key := normalize(s)
	if key == "" {
		return ""
	}
	runes := []rune(key)
	if len(runes) > 1 {
		switch runes[len(runes)-1] {
		case '的', '地', '得':
			return string(runes[:len(runes)-1])
		}
	}
	return key
}

// primarySynonymGroups 取该词的首个同义词组和最大同义词组，避免多义词把
// 不同义项混在一起（例如 "好" 既是"良好"也是程度副词"好痛"，
// "开心" 既表示高兴也表示开玩笑）。
func primarySynonymGroups(term string) [][]string {
	ids := synonymIndex[term]
	if len(ids) == 0 {
		return nil
	}
	first, best := ids[0], ids[0]
	for _, id := range ids[1:] {
		if len(synonymGroups[id]) > len(synonymGroups[best]) {
			best = id
		}
	}
	if best == first {
		return [][]string{synonymGroups[first]}
	}
	return [][]string{synonymGroups[first], synonymGroups[best]}
}

// findSynonymAccepted 查找用户答案是否与某个标准释义同一同义词组。
// 返回命中时展示的标准释义。
func findSynonymAccepted(input string, accepted []string) (string, bool) {
	loadSynonyms()
	inKey := synonymKey(input)
	if inKey == "" || len(synonymIndex) == 0 {
		return "", false
	}
	for _, a := range accepted {
		aKey := synonymKey(a)
		if aKey == "" || aKey == inKey {
			continue
		}
		for _, group := range primarySynonymGroups(aKey) {
			for _, term := range group {
				if term == inKey {
					return a, true
				}
			}
		}
	}
	return "", false
}

// findSynonymTypo 允许用户把标准释义的同义词也打出同音错字，
// 例如标准释义是 "好的"，同义词 "不错" 被输入为 "不措"。
func findSynonymTypo(input string, accepted []string) (string, bool) {
	loadSynonyms()
	if len(synonymIndex) == 0 {
		return "", false
	}
	for _, a := range accepted {
		aKey := synonymKey(a)
		if aKey == "" {
			continue
		}
		for _, group := range primarySynonymGroups(aKey) {
			for _, term := range group {
				if isTypo(input, term) {
					return a, true
				}
			}
		}
	}
	return "", false
}
