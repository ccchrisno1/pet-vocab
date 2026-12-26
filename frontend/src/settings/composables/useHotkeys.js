import { onBeforeUnmount, onMounted, ref } from 'vue'

import { backend, errorText } from '../../shared/wails'
import { hotkeyStatus, keyToAccelerator } from '../hotkeys'

/**
 * useHotkeys 管理全局快捷键的录制、清除和恢复默认。
 * refresh 重新读取配置，showToast 展示结果；返回渲染所需的状态和操作。
 */
export function useHotkeys(refresh, showToast) {
  const recording = ref('')
  const saving = ref(false)
  let refreshTimer = null

  function isRecording(item) {
    return recording.value === item.action
  }

  function rowStatus(item) {
    if (isRecording(item)) {
      return { text: '请按下新的组合键；按 Esc 取消，按 Backspace 清除。', kind: 'is-pending' }
    }
    return hotkeyStatus(item)
  }

  function buttonLabel(item) {
    if (isRecording(item)) return '请按下快捷键…'
    return item.accelerator || '未设置'
  }

  function buttonClass(item) {
    return [
      'hotkey-key',
      { 'is-empty': !item.accelerator, 'is-capturing': isRecording(item) },
    ]
  }

  function ariaLabel(item) {
    if (isRecording(item)) return `${item.label || '快捷键'}：请按下新的组合键`
    return `${item.label || '快捷键'}：${item.accelerator || '未设置'}，点击重新录制`
  }

  function start(action) {
    if (!backend || saving.value || !action) return
    if (recording.value === action) return
    recording.value = action
  }

  function scheduleRefresh() {
    clearTimeout(refreshTimer)
    refreshTimer = setTimeout(() => {
      refreshTimer = null
      if (recording.value || saving.value) return
      Promise.resolve(refresh()).catch((error) => console.warn('刷新快捷键状态失败', error))
    }, 900)
  }

  // save 保存快捷键配置，成功后重新读取状态。
  async function save(action, accelerator) {
    if (!backend) return
    saving.value = true
    try {
      await backend.SetHotkey(action, accelerator)
      showToast(accelerator ? `已保存快捷键：${accelerator}` : '已清除该快捷键')
    } catch (error) {
      console.warn('保存快捷键失败', error)
      showToast('保存快捷键失败：' + errorText(error), 'error')
      return
    } finally {
      saving.value = false
    }
    try {
      await refresh()
    } catch (error) {
      console.warn('刷新快捷键状态失败', error)
    }
    scheduleRefresh()
  }

  // onKeydown 处理录制中的键盘输入。
  function onKeydown(event) {
    if (!recording.value) return
    event.preventDefault()
    event.stopPropagation()
    event.stopImmediatePropagation()

    const action = recording.value
    const plain = !event.ctrlKey && !event.altKey && !event.shiftKey && !event.metaKey
    if (event.key === 'Escape' && plain) {
      recording.value = ''
      return
    }
    if (plain && (event.key === 'Backspace' || event.key === 'Delete')) {
      recording.value = ''
      save(action, '')
      return
    }
    if (['Control', 'Alt', 'Shift', 'Meta'].includes(event.key)) return

    const accelerator = keyToAccelerator(event)
    if (!accelerator) {
      showToast('请至少按下一个修饰键（Ctrl / Alt / Shift / Win）和一个主键', 'error')
      return
    }
    recording.value = ''
    save(action, accelerator)
  }

  function onMousedown(event) {
    if (!recording.value) return
    if (event.target instanceof Element && event.target.closest('.hotkey-key')) return
    recording.value = ''
  }

  // reset 确认后恢复默认快捷键。
  async function reset() {
    if (!backend || saving.value) return
    if (!window.confirm('确定将所有全局快捷键恢复为默认值吗？')) return
    recording.value = ''
    saving.value = true
    try {
      await backend.ResetHotkeys()
      showToast('已恢复默认快捷键')
    } catch (error) {
      console.warn('恢复默认快捷键失败', error)
      showToast('恢复默认快捷键失败：' + errorText(error), 'error')
      return
    } finally {
      saving.value = false
    }
    try {
      await refresh()
    } catch (error) {
      console.warn('刷新快捷键状态失败', error)
    }
    scheduleRefresh()
  }

  onMounted(() => {
    document.addEventListener('keydown', onKeydown, true)
    document.addEventListener('mousedown', onMousedown)
  })

  onBeforeUnmount(() => {
    document.removeEventListener('keydown', onKeydown, true)
    document.removeEventListener('mousedown', onMousedown)
    clearTimeout(refreshTimer)
  })

  return {
    recording,
    saving,
    isRecording,
    rowStatus,
    buttonLabel,
    buttonClass,
    ariaLabel,
    start,
    reset,
  }
}
