// Wails 注入的全局后端与运行时；浏览器 mock 环境下可能为空。
const runtime = window.runtime ?? null
export const backend = window.go?.main?.App ?? null

// onEvent 订阅 Wails 事件，返回取消订阅函数；运行时不支持事件时返回空函数。
export function onEvent(name, listener) {
  if (!runtime || typeof runtime.EventsOn !== 'function') {
    return () => {}
  }
  const off = runtime.EventsOn(name, listener)
  return typeof off === 'function' ? off : () => {}
}

// errorText 从异常中提取可展示的文本。
export function errorText(error) {
  if (!error) return '未知错误'
  if (typeof error === 'string') return error
  return error.message || String(error)
}

// openExternal 用系统浏览器打开链接；Wails 运行时不可用时退回 window.open。
export function openExternal(url) {
  const target = String(url || '').trim()
  if (!target) return
  if (runtime && typeof runtime.BrowserOpenURL === 'function') {
    runtime.BrowserOpenURL(target)
    return
  }
  window.open(target, '_blank', 'noopener,noreferrer')
}

// cancelSpeech 停止系统语音朗读。
export function cancelSpeech() {
  if (!('speechSynthesis' in window) || !window.speechSynthesis) return
  try {
    window.speechSynthesis.cancel()
  } catch (error) {
    console.warn('停止读音失败', error)
  }
}

// speak 朗读英文文本；返回 { ok } 或 { ok:false, reason }，失败原因由调用方决定如何展示。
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
