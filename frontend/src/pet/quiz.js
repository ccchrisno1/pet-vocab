import { formatPhonetic } from '../shared/utils'

/**
 * readQuiz 把 quiz:show 载荷转换为卡片内容和提示语。
 * payload 可缺省；返回 { view, intro }。
 */
export function readQuiz(payload = {}) {
  const scope = payload.scope ? String(payload.scope) : ''
  const index = Number(payload.index) || 1
  const total = Number(payload.total) || 1
  const promptIndex = Number(payload.promptIndex) || 1
  const promptTotal = Number(payload.promptTotal) || 1
  const overdue = payload.overdue === true

  const view = {
    word: String(payload.word || ''),
    phoneticText: formatPhonetic(payload.phonetic, '暂无音标'),
    overdue,
    overdueTimeText: overdue ? `已过期 ${payload.overdueText || '不到 1 分钟'}` : '',
    progressText: total > 1 ? `第 ${index} / ${total} 个` : '',
    progressHidden: total <= 1,
    scopeText: scope
      ? `只考：${scope}${promptTotal > 1 ? `（词性 ${promptIndex}/${promptTotal}）` : ''}`
      : '',
    placeholder: scope ? `输入${scope}含义，回车提交` : '输入中文意思，回车提交',
  }
  const intro = overdue
    ? '这些单词已经过期了，先补复习吧~'
    : scope
      ? `请说出它的${scope}含义~`
      : total > 1
        ? `一组 ${total} 个单词，第 ${index} 个~`
        : '考你一个词~'
  return { view, intro }
}

// readResult 标准化后端判分结果；返回 correct、matched、type 和 fuzzy。
export function readResult(result = {}) {
  const type = result.matchType ?? result.MatchType ?? ''
  return {
    correct: result.correct === true || result.Correct === true,
    matched: result.matched ?? result.Matched ?? '',
    type,
    fuzzy: type === 'typo' || type === 'synonym',
  }
}
