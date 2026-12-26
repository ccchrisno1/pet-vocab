// formatDue 把秒级时间戳格式化为“今天 HH:mm”等文本；空值返回“暂无”。
export function formatDue(nextReviewAt) {
  if (!nextReviewAt) return '暂无'
  const ms = nextReviewAt * 1000
  const date = new Date(ms)
  if (Number.isNaN(date.getTime())) return '暂无'
  if (ms <= Date.now()) return '现在'
  const pad = (value) => String(value).padStart(2, '0')
  const time = `${pad(date.getHours())}:${pad(date.getMinutes())}`
  const sameDay = date.toDateString() === new Date().toDateString()
  if (sameDay) return `今天 ${time}`
  const sameYear = date.getFullYear() === new Date().getFullYear()
  return sameYear
    ? `${date.getMonth() + 1}月${date.getDate()}日 ${time}`
    : `${date.getFullYear()}年${date.getMonth() + 1}月${date.getDate()}日 ${time}`
}

// clampMastery 把掌握程度转换为 0 到 100 的整数，非法值按 0 处理。
export function clampMastery(value) {
  const number = Number(value)
  if (!Number.isFinite(number)) return 0
  return Math.max(0, Math.min(100, Math.round(number)))
}

// masteryKey 把掌握程度映射为样式类名片段。
export function masteryKey(mastery) {
  if (mastery >= 100) return 'full'
  if (mastery >= 80) return 'high'
  if (mastery >= 40) return 'mid'
  if (mastery >= 1) return 'low'
  return 'zero'
}

// masteryLabel 返回单词的掌握程度文案，优先使用后端给出的标签。
export function masteryLabel(item) {
  const key = masteryKey(clampMastery(item && item.mastery))
  return (item && item.masteryLabel) || {
    zero: '未开始',
    low: '初步掌握',
    mid: '学习中',
    high: '熟悉',
    full: '已掌握',
  }[key]
}

// formatPhonetic 去掉音标两侧的斜线并重新包裹；空值返回 fallback。
export function formatPhonetic(value, fallback = '') {
  const text = String(value ?? '').trim().replace(/^\/+|\/+$/g, '')
  return text ? `/${text}/` : fallback
}

// formatSize 把字节数格式化为带单位的文本。
export function formatSize(value) {
  let bytes = Number(value) || 0
  if (bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB']
  let unit = 0
  while (bytes >= 1024 && unit < units.length - 1) {
    bytes /= 1024
    unit += 1
  }
  return `${bytes >= 100 || unit === 0 ? bytes.toFixed(0) : bytes.toFixed(1)} ${units[unit]}`
}
