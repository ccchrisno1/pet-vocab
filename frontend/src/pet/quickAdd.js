import { formatPhonetic } from '../shared/utils'

// emptyDict 返回快速添加卡片的空白词典字段。
export function emptyDict() {
  return { phonetic: '', definition: '', forms: '', tags: '' }
}

/**
 * readEntry 把本地词典结果转换为快速添加卡片的显示字段。
 * entry 可为空；有词条时返回可直接合并进卡片状态的对象，无词条时返回 null。
 */
export function readEntry(entry) {
  if (!entry || !entry.word) return null
  const translation = entry.translation || ''
  return {
    word: entry.word,
    phoneticText: formatPhonetic(entry.phonetic, '暂无音标'),
    translation,
    dict: {
      phonetic: entry.phonetic || '',
      definition: entry.definition || '',
      forms: entry.forms || '',
      tags: entry.tags || '',
    },
    statusText: translation.trim()
      ? '已从本地词典填充，可按 Enter 保存。'
      : '已匹配词条，请补充中文释义后保存。',
    statusKind: translation.trim() ? 'ok' : 'warn',
  }
}

// formOf 构造快速添加的保存表单；word 和 translation 需由调用方校验并 trim。
export function formOf(word, translation, dict) {
  return {
    originalWord: '',
    word,
    phonetic: dict.phonetic,
    translation,
    definition: dict.definition,
    forms: dict.forms,
    tags: dict.tags,
  }
}
