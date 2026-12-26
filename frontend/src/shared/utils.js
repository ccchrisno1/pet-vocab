export function formatNextReview(nextReviewAt) {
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

export function masteryValue(value) {
  const number = Number(value)
  if (!Number.isFinite(number)) return 0
  return Math.max(0, Math.min(100, Math.round(number)))
}

export function masteryKey(mastery) {
  if (mastery >= 100) return 'full'
  if (mastery >= 80) return 'high'
  if (mastery >= 40) return 'mid'
  if (mastery >= 1) return 'low'
  return 'zero'
}

export function masteryLabel(item) {
  const key = masteryKey(masteryValue(item && item.mastery))
  return (item && item.masteryLabel) || {
    zero: '未开始',
    low: '初步掌握',
    mid: '学习中',
    high: '熟悉',
    full: '已掌握',
  }[key]
}
