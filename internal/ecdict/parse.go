package ecdict

import (
	"regexp"
	"strings"
)

// Data 是从一条 ECDICT 词条转换出的、本应用可以直接使用的信息。
type Data struct {
	Pos         string
	Phonetic    string
	Accepted    []string
	Translation string // 中文释义原文（带 n./a. 等词性标记，每行一条）
	Definition  string // 英文释义原文
	Forms       string // 词形变化，例如“最高级：best；比较级：better”
	Tags        string // 考试标签，例如“中考 / 高考 / 雅思”
	Detail      string // 旧的“看详情”纯文本
}

// Sense 是同一个词性下的一组中文释义。
type Sense struct {
	Pos      string   `json:"pos"`      // 规范化词性标记，如 n.、v.、adj.
	Label    string   `json:"label"`    // 中文词性名，如“名词”“形容词”
	Meanings []string `json:"meanings"` // 该词性下的可接受释义
}

var (
	leadingBracketRe = regexp.MustCompile(`^\[[^\]]+\]\s*`)
	posPrefixRe      = regexp.MustCompile(`^([A-Za-z]{1,7}\.)\s*`)
	// 有些词条把词形变化说明写在释义后的括号里，例如：
	// “v. 沮丧的( dispirited的过去分词 )”。括号里不是要考的词义，
	// 但前面的中文释义仍然有效，需要保留。
	inflectionNoteRe = regexp.MustCompile(`[（(][^()（）]*的(?:过去式|过去分词|现在分词|复数|第三人称单数|比较级|最高级|缩写)[^()（）]*[）)]`)
)

var posLabels = map[string]string{
	"n.":      "n.",
	"v.":      "v.",
	"vt.":     "v.",
	"vi.":     "v.",
	"a.":      "adj.",
	"adj.":    "adj.",
	"ad.":     "adv.",
	"adv.":    "adv.",
	"prep.":   "prep.",
	"pron.":   "pron.",
	"conj.":   "conj.",
	"num.":    "num.",
	"art.":    "art.",
	"int.":    "int.",
	"interj.": "int.",
	"aux.":    "aux.",
	"abbr.":   "abbr.",
	"pref.":   "pref.",
	"suf.":    "suf.",
	"pl.":     "pl.",
	"det.":    "det.",
	"vbl.":    "v.",
}

var posChineseNames = map[string]string{
	"n.":    "名词",
	"v.":    "动词",
	"adj.":  "形容词",
	"adv.":  "副词",
	"prep.": "介词",
	"pron.": "代词",
	"conj.": "连词",
	"num.":  "数词",
	"art.":  "冠词",
	"int.":  "感叹词",
	"aux.":  "助动词",
	"abbr.": "缩写",
	"pref.": "前缀",
	"suf.":  "后缀",
	"pl.":   "复数",
	"det.":  "限定词",
}

var exchangeLabels = map[string]string{
	"p": "过去式",
	"d": "过去分词",
	"i": "现在分词",
	"3": "第三人称单数",
	"r": "比较级",
	"t": "最高级",
	"s": "复数",
	"0": "原形",
}

var tagLabels = map[string]string{
	"zk":    "中考",
	"gk":    "高考",
	"cet4":  "四级",
	"cet6":  "六级",
	"ky":    "考研",
	"toefl": "托福",
	"ielts": "雅思",
	"gre":   "GRE",
}

// ToWordData 把原始词条转成词性、可接受释义列表、结构化词典字段和可读的详细说明。
func (e Entry) ToWordData() Data {
	forms := formatExchange(e.Exchange, e.Word)
	tags := formatTags(e.Tags)
	return BuildData(e.Word, e.Phonetic, e.Translation, e.Definition, forms, tags)
}

// BuildData 从表单里的结构化字段重新计算词性、可接受释义和详情。
func BuildData(word, phonetic, translation, definition, forms, tags string) Data {
	translation = normalizeNewlines(translation)
	definition = normalizeNewlines(definition)
	forms = strings.TrimSpace(forms)
	tags = strings.TrimSpace(tags)
	pos, accepted := parseTranslation(translation)
	if pos == "" {
		pos = posFromDefinition(definition)
	}
	return Data{
		Pos:         pos,
		Phonetic:    strings.Trim(strings.TrimSpace(phonetic), "/"),
		Accepted:    accepted,
		Translation: translation,
		Definition:  definition,
		Forms:       forms,
		Tags:        tags,
		Detail:      buildDetail(phonetic, pos, translation, definition, forms, tags),
	}
}

func posFromDefinition(definition string) string {
	wnLabels := map[string]string{"n.": "n.", "v.": "v.", "a.": "adj.", "s.": "adj.", "r.": "adv."}
	seen := map[string]bool{}
	order := make([]string, 0, 2)
	for _, line := range nonEmptyLines(definition) {
		m := posPrefixRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		label, ok := wnLabels[strings.ToLower(m[1])]
		if !ok || seen[label] {
			continue
		}
		seen[label] = true
		order = append(order, label)
	}
	return strings.Join(order, " / ")
}

func normalizeNewlines(s string) string {
	s = strings.ReplaceAll(s, `\r\n`, "\n")
	s = strings.ReplaceAll(s, `\n`, "\n")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.TrimSpace(s)
}

func nonEmptyLines(s string) []string {
	raw := strings.Split(s, "\n")
	out := make([]string, 0, len(raw))
	for _, line := range raw {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

type parsedMeaningLine struct {
	tagged   bool
	tokens   []string // 规范化词性标记
	meanings []string
}

func parseMeaningLines(translation string) []parsedMeaningLine {
	out := make([]parsedMeaningLine, 0, 6)
	for _, raw := range nonEmptyLines(translation) {
		tagged := false
		s := raw
		for {
			m := leadingBracketRe.FindString(s)
			if m == "" {
				break
			}
			tagged = true
			s = strings.TrimSpace(s[len(m):])
		}
		tokensRaw, rest := consumePOS(s)
		if strings.TrimSpace(rest) == "" {
			rest = s
		}
		tokens := make([]string, 0, len(tokensRaw))
		seenTokens := map[string]bool{}
		for _, token := range tokensRaw {
			if label, ok := posLabels[strings.ToLower(token)]; ok && !seenTokens[label] {
				seenTokens[label] = true
				tokens = append(tokens, label)
			}
		}
		meanings := make([]string, 0, 6)
		seen := map[string]bool{}
		for _, part := range strings.FieldsFunc(rest, func(r rune) bool {
			switch r {
			case ',', '，', ';', '；':
				return true
			}
			return false
		}) {
			meaning := strings.TrimSpace(inflectionNoteRe.ReplaceAllString(part, ""))
			if meaning == "" || looksLikeInflectionNote(meaning) || strings.Contains(meaning, "人名") || strings.Contains(meaning, "地名") {
				continue
			}
			if seen[meaning] {
				continue
			}
			seen[meaning] = true
			meanings = append(meanings, meaning)
		}
		out = append(out, parsedMeaningLine{tagged: tagged, tokens: tokens, meanings: meanings})
	}
	return out
}

// ParseSenses 把中文释义拆成按词性分组的释义组，用于复习时按词性随机提问。
func ParseSenses(translation string) []Sense {
	lines := parseMeaningLines(normalizeNewlines(translation))
	groups := make([]*Sense, 0, 3)
	index := map[string]int{}
	seenMeanings := map[string]map[string]bool{}
	add := func(pos string, meanings []string) {
		if pos == "" {
			pos = ""
		}
		idx, ok := index[pos]
		if !ok {
			idx = len(groups)
			index[pos] = idx
			groups = append(groups, &Sense{Pos: pos, Label: posChineseNames[pos]})
			seenMeanings[pos] = map[string]bool{}
		}
		if groups[idx].Label == "" && pos == "" {
			groups[idx].Label = "其他"
		}
		for _, meaning := range meanings {
			if seenMeanings[pos][meaning] {
				continue
			}
			seenMeanings[pos][meaning] = true
			groups[idx].Meanings = append(groups[idx].Meanings, meaning)
		}
	}

	for _, line := range lines {
		if line.tagged {
			continue
		}
		if len(line.tokens) > 0 {
			for _, token := range line.tokens {
				add(token, line.meanings)
			}
		} else if len(line.meanings) > 0 {
			add("", line.meanings)
		}
	}

	// 如果整条释义都带领域标签（例如只有 [医] ...），就把标签行作为兜底释义组。
	hasUntagged := false
	for _, g := range groups {
		if len(g.Meanings) > 0 {
			hasUntagged = true
			break
		}
	}
	if !hasUntagged {
		fallback := make([]string, 0, 4)
		seen := map[string]bool{}
		for _, line := range lines {
			if !line.tagged {
				continue
			}
			for _, meaning := range line.meanings {
				if !seen[meaning] {
					seen[meaning] = true
					fallback = append(fallback, meaning)
				}
			}
		}
		if len(fallback) > 0 {
			add("", fallback)
		}
	}

	out := make([]Sense, 0, len(groups))
	for _, g := range groups {
		if len(g.Meanings) > 0 {
			out = append(out, *g)
		}
	}
	return out
}

// parseTranslation 从 ECDICT 的中文释义里提取词性和用于抽查判分的简短释义。
// ECDICT 的 pos 字段在 CSV 里为空，因此词性从每行释义开头的 n./vt./a. 等标记得出。
func parseTranslation(translation string) (string, []string) {
	senses := ParseSenses(translation)
	posOrder := make([]string, 0, 3)
	posSeen := map[string]bool{}
	accepted := make([]string, 0, 12)
	acceptedSeen := map[string]bool{}
	for _, sense := range senses {
		if sense.Pos != "" && !posSeen[sense.Pos] {
			posSeen[sense.Pos] = true
			posOrder = append(posOrder, sense.Pos)
		}
		for _, meaning := range sense.Meanings {
			if !acceptedSeen[meaning] {
				acceptedSeen[meaning] = true
				accepted = append(accepted, meaning)
			}
		}
	}
	if len(accepted) > 24 {
		accepted = accepted[:24]
	}
	return strings.Join(posOrder, " / "), accepted
}

func consumePOS(s string) ([]string, string) {
	var tokens []string
	for {
		m := posPrefixRe.FindStringSubmatch(s)
		if m == nil {
			break
		}
		token := strings.ToLower(m[1])
		if _, ok := posLabels[token]; !ok {
			break
		}
		tokens = append(tokens, token)
		s = strings.TrimSpace(s[len(m[0]):])
		if strings.HasPrefix(s, "&") || strings.HasPrefix(s, "/") || strings.HasPrefix(s, "和") {
			rest := []rune(s)
			s = strings.TrimSpace(string(rest[1:]))
			continue
		}
		break
	}
	return tokens, s
}

func looksLikeInflectionNote(meaning string) bool {
	for _, marker := range []string{"的过去式", "的过去分词", "的现在分词", "的复数", "第三人称单数", "的比较级", "的最高级", "的缩写"} {
		if strings.Contains(meaning, marker) {
			return true
		}
	}
	return false
}

func buildDetail(phonetic, pos, translation, definition, forms, tags string) string {
	parts := make([]string, 0, 6)
	if phonetic = strings.Trim(strings.TrimSpace(phonetic), "/"); phonetic != "" {
		parts = append(parts, "音标：/"+phonetic+"/")
	}
	if pos != "" {
		parts = append(parts, "词性："+pos)
	}
	if translation != "" {
		parts = append(parts, "中文释义：\n"+previewLines(translation, 12))
	}
	if definition != "" {
		parts = append(parts, "英文释义：\n"+previewLines(definition, 6))
	}
	if forms != "" {
		parts = append(parts, "词形变化："+forms)
	}
	if tags != "" {
		parts = append(parts, "考试标签："+tags)
	}
	return strings.Join(parts, "\n")
}

func previewLines(s string, max int) string {
	lines := nonEmptyLines(s)
	if len(lines) <= max {
		return strings.Join(lines, "\n")
	}
	return strings.Join(lines[:max], "\n") + "\n…"
}

func formatExchange(exchange, word string) string {
	seen := map[string]bool{}
	parts := make([]string, 0, 5)
	for _, item := range strings.Split(exchange, "/") {
		kv := strings.SplitN(strings.TrimSpace(item), ":", 2)
		if len(kv) != 2 {
			continue
		}
		code := strings.TrimSpace(kv[0])
		value := strings.TrimSpace(kv[1])
		if value == "" || code == "1" {
			continue
		}
		label, ok := exchangeLabels[code]
		if !ok {
			continue
		}
		if code == "0" && strings.EqualFold(value, word) {
			continue
		}
		part := label + "：" + value
		if !seen[part] {
			seen[part] = true
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, "；")
}

func formatTags(tags string) string {
	seen := map[string]bool{}
	out := make([]string, 0, 4)
	for _, tag := range strings.Fields(tags) {
		label := tag
		if mapped, ok := tagLabels[strings.ToLower(tag)]; ok {
			label = mapped
		}
		if !seen[label] {
			seen[label] = true
			out = append(out, label)
		}
	}
	return strings.Join(out, " / ")
}
