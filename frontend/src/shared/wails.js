// Wails 在页面脚本执行前注入 window.go 和 window.runtime。
export const backend = window.go?.main?.App ?? null
export const runtime = window.runtime ?? null

export function onEvent(name, listener) {
  if (!runtime || typeof runtime.EventsOn !== 'function') {
    return () => {}
  }
  const off = runtime.EventsOn(name, listener)
  return typeof off === 'function' ? off : () => {}
}

export function errorText(error) {
  if (!error) return '未知错误'
  if (typeof error === 'string') return error
  return error.message || String(error)
}

export function openExternal(url) {
  const target = String(url || '').trim()
  if (!target) return
  if (runtime && typeof runtime.BrowserOpenURL === 'function') {
    runtime.BrowserOpenURL(target)
    return
  }
  window.open(target, '_blank', 'noopener,noreferrer')
}

export function cancelSpeech() {
  if (!('speechSynthesis' in window) || !window.speechSynthesis) return
  try {
    window.speechSynthesis.cancel()
  } catch (error) {
    console.warn('停止读音失败', error)
  }
}

// 返回 true 表示已交给系统语音合成；失败信息由调用方决定如何展示。
export function speak(text) {
  const value = String(text || '').trim()
  if (!value) return { ok: false, reason: 'empty' }
  if (!('speechSynthesis' in window) || typeof window.SpeechSynthesisUtterance !== 'function') {
    return { ok: false, reason: 'unsupported' }
  }
  try {
    window.speechSynthesis.cancel()
    const utterance = new window.SpeechSynthesisUtterance(value)
    utterance.lang = 'en-US'
    utterance.rate = 0.9
    window.speechSynthesis.speak(utterance)
    return { ok: true }
  } catch (error) {
    console.warn('朗读单词失败', error)
    return { ok: false, reason: error }
  }
}
