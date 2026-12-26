<script setup>
import { computed, inject, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'

import { backend, errorText } from '../../shared/wails'
import { acceleratorFromKeyEvent, hotkeyStatusInfo } from '../hotkeys'
import { useUpdater } from '../useUpdater'
import UpdateDialog from './UpdateDialog.vue'

const props = defineProps({
  active: { type: Boolean, default: false },
})

const showToast = inject('toast', () => {})
const {
  checking: updateChecking,
  dialogVisible: updateDialogVisible,
  phase: updatePhase,
  info: updateInfo,
  error: updateError,
  progress: updateProgress,
  busy: updateBusy,
  checkForUpdate,
  openDialog: openUpdateDialog,
  closeDialog: closeUpdateDialog,
  startDownload: downloadUpdate,
  cancelDownload: cancelUpdateDownload,
  installUpdate,
} = useUpdater(showToast)

const appSettings = reactive({
  version: '',
  autoStart: false,
  doNotDisturb: false,
  gameDetected: false,
  hotkeys: [],
})
const loaded = ref(false)
const autoStartSaving = ref(false)
const doNotDisturbSaving = ref(false)
const capturingHotkeyAction = ref(null)
const hotkeySaving = ref(false)

let pollTimer = null
let hotkeyStatusRefreshTimer = null

const doNotDisturbHint = computed(() => (
  appSettings.gameDetected
    ? '检测到游戏正在运行，已自动开启。'
    : '开启后桌宠不会滑出，也不会主动提问。'
))
const updateButtonText = computed(() => {
  if (updateChecking.value) return '检查中…'
  if (updatePhase.value === 'downloading') return '下载中…'
  if (updatePhase.value === 'verifying') return '校验中…'
  if (updatePhase.value === 'installing') return '安装中…'
  if (updateInfo.value && updateInfo.value.hasUpdate) {
    return updatePhase.value === 'downloaded' ? '安装更新' : '查看更新'
  }
  return '检查更新'
})
const versionHint = computed(() => {
  const current = appSettings.version || '未知'
  if (updateChecking.value) return `当前版本 ${current}，正在检查更新…`
  const info = updateInfo.value
  if (info && info.hasUpdate) {
    if (updatePhase.value === 'downloaded') return `当前版本 ${current}，v${info.latestVersion} 更新包已下载`
    if (updatePhase.value === 'installing') return `当前版本 ${current}，正在启动安装程序…`
    if (updatePhase.value === 'downloading' || updatePhase.value === 'verifying') {
      return `当前版本 ${current}，正在下载 v${info.latestVersion}`
    }
    return `当前版本 ${current}，发现 v${info.latestVersion}`
  }
  return `当前版本 ${current}`
})

async function refreshAppSettings() {
  if (!backend) return
  const settings = await backend.GetAppSettings()
  appSettings.version = (settings && settings.version) || ''
  appSettings.autoStart = !!(settings && settings.autoStart)
  appSettings.doNotDisturb = !!(settings && settings.doNotDisturb)
  appSettings.gameDetected = !!(settings && settings.gameDetected)
  appSettings.hotkeys = Array.isArray(settings && settings.hotkeys) ? settings.hotkeys : []
  loaded.value = true
}

function refreshAppSettingsSafely() {
  return refreshAppSettings().catch((error) => {
    console.warn('刷新软件设置失败', error)
    showToast('刷新设置失败：' + errorText(error), 'error')
  })
}

function refreshAppSettingsSilently() {
  return refreshAppSettings().catch((error) => {
    console.warn('刷新软件设置失败', error)
  })
}

async function onAutoStartChange(event) {
  if (!backend) return
  const enabled = event.target.checked
  autoStartSaving.value = true
  try {
    await backend.SetAutoStart(enabled)
    appSettings.autoStart = enabled
    showToast(enabled ? '已开启开机自启' : '已关闭开机自启')
  } catch (error) {
    event.target.checked = !enabled
    console.warn('开机自启设置失败', error)
    showToast('开机自启设置失败：' + errorText(error), 'error')
  } finally {
    autoStartSaving.value = false
  }
}

async function onDoNotDisturbChange(event) {
  if (!backend) return
  const enabled = event.target.checked
  doNotDisturbSaving.value = true
  try {
    await backend.SetDoNotDisturb(enabled)
    showToast(enabled ? '已开启勿扰模式' : '已关闭勿扰模式')
    await refreshAppSettings()
  } catch (error) {
    event.target.checked = !enabled
    console.warn('勿扰模式设置失败', error)
    showToast('勿扰模式设置失败：' + errorText(error), 'error')
  } finally {
    doNotDisturbSaving.value = false
  }
}

function onUpdateAction() {
  if (updateInfo.value && updateInfo.value.hasUpdate) openUpdateDialog()
  else checkForUpdate()
}

function isCapturing(item) {
  return capturingHotkeyAction.value === item.action
}

function hotkeyRowStatus(item) {
  if (isCapturing(item)) {
    return { text: '请按下新的组合键；按 Esc 取消，按 Backspace 清除。', kind: 'is-pending' }
  }
  return hotkeyStatusInfo(item)
}

function hotkeyButtonText(item) {
  if (isCapturing(item)) return '请按下快捷键…'
  return item.accelerator || '未设置'
}

function hotkeyButtonClass(item) {
  return [
    'hotkey-key',
    { 'is-empty': !item.accelerator, 'is-capturing': isCapturing(item) },
  ]
}

function hotkeyAriaLabel(item) {
  if (isCapturing(item)) return `${item.label || '快捷键'}：请按下新的组合键`
  return `${item.label || '快捷键'}：${item.accelerator || '未设置'}，点击重新录制`
}

function startHotkeyCapture(action) {
  if (!backend || hotkeySaving.value || !action) return
  if (capturingHotkeyAction.value === action) return
  capturingHotkeyAction.value = action
}

function scheduleHotkeyStatusRefresh() {
  clearTimeout(hotkeyStatusRefreshTimer)
  hotkeyStatusRefreshTimer = setTimeout(() => {
    hotkeyStatusRefreshTimer = null
    if (capturingHotkeyAction.value || hotkeySaving.value) return
    refreshAppSettingsSafely()
  }, 900)
}

async function saveHotkey(action, accelerator) {
  if (!backend) return
  hotkeySaving.value = true
  try {
    await backend.SetHotkey(action, accelerator)
    showToast(accelerator ? `已保存快捷键：${accelerator}` : '已清除该快捷键')
    await refreshAppSettings()
    scheduleHotkeyStatusRefresh()
  } catch (error) {
    console.warn('保存快捷键失败', error)
    showToast('保存快捷键失败：' + errorText(error), 'error')
  } finally {
    hotkeySaving.value = false
  }
}

function onHotkeyKeydown(event) {
  if (!capturingHotkeyAction.value) return
  event.preventDefault()
  event.stopPropagation()
  event.stopImmediatePropagation()

  const action = capturingHotkeyAction.value
  const noModifiers = !event.ctrlKey && !event.altKey && !event.shiftKey && !event.metaKey
  if (event.key === 'Escape' && noModifiers) {
    capturingHotkeyAction.value = null
    return
  }
  if (noModifiers && (event.key === 'Backspace' || event.key === 'Delete')) {
    capturingHotkeyAction.value = null
    saveHotkey(action, '')
    return
  }
  if (['Control', 'Alt', 'Shift', 'Meta'].includes(event.key)) return

  const accelerator = acceleratorFromKeyEvent(event)
  if (!accelerator) {
    showToast('请至少按下一个修饰键（Ctrl / Alt / Shift / Win）和一个主键', 'error')
    return
  }
  capturingHotkeyAction.value = null
  saveHotkey(action, accelerator)
}

function onDocumentMousedown(event) {
  if (!capturingHotkeyAction.value) return
  if (event.target instanceof Element && event.target.closest('.hotkey-key')) return
  capturingHotkeyAction.value = null
}

async function resetHotkeys() {
  if (!backend || hotkeySaving.value) return
  if (!window.confirm('确定将所有全局快捷键恢复为默认值吗？')) return
  capturingHotkeyAction.value = null
  hotkeySaving.value = true
  try {
    await backend.ResetHotkeys()
    showToast('已恢复默认快捷键')
    await refreshAppSettings()
    scheduleHotkeyStatusRefresh()
  } catch (error) {
    console.warn('恢复默认快捷键失败', error)
    showToast('恢复默认快捷键失败：' + errorText(error), 'error')
  } finally {
    hotkeySaving.value = false
  }
}

watch(
  () => props.active,
  (active) => {
    if (active) refreshAppSettingsSafely()
  },
)

onMounted(() => {
  refreshAppSettingsSafely()
  document.addEventListener('keydown', onHotkeyKeydown, true)
  document.addEventListener('mousedown', onDocumentMousedown)
  pollTimer = setInterval(() => {
    if (!props.active || doNotDisturbSaving.value || autoStartSaving.value ||
        capturingHotkeyAction.value || hotkeySaving.value) return
    refreshAppSettingsSilently()
  }, 3000)
})

onBeforeUnmount(() => {
  document.removeEventListener('keydown', onHotkeyKeydown, true)
  document.removeEventListener('mousedown', onDocumentMousedown)
  clearInterval(pollTimer)
  clearTimeout(hotkeyStatusRefreshTimer)
})
</script>

<template>
  <section class="tab-panel" data-panel="app" role="tabpanel">
    <div class="app-settings">
      <section class="settings-section" aria-labelledby="generalSettingsTitle">
        <div class="settings-section__head">
          <h3 id="generalSettingsTitle" class="settings-section__title">通用</h3>
        </div>
        <div class="settings-row">
          <span class="settings-row__label">开机自启</span>
          <label class="switch" aria-label="开机自启">
            <input
              id="autoStartToggle"
              type="checkbox"
              :checked="appSettings.autoStart"
              :disabled="!loaded || autoStartSaving"
              @change="onAutoStartChange"
            />
            <span class="switch__track"><span class="switch__thumb"></span></span>
          </label>
        </div>
        <div class="settings-row">
          <div class="settings-row__text">
            <span class="settings-row__label">勿扰模式</span>
            <span id="doNotDisturbDescription" class="settings-row__hint">{{ doNotDisturbHint }}</span>
          </div>
          <label class="switch" aria-label="勿扰模式">
            <input
              id="doNotDisturbToggle"
              type="checkbox"
              :checked="appSettings.doNotDisturb"
              :disabled="!loaded || appSettings.gameDetected || doNotDisturbSaving"
              @change="onDoNotDisturbChange"
            />
            <span class="switch__track"><span class="switch__thumb"></span></span>
          </label>
        </div>
        <div class="settings-row settings-row--disabled">
          <span class="settings-row__label">主题</span>
          <span class="settings-status">浅色</span>
        </div>
        <div class="settings-row">
          <div class="settings-row__text">
            <span class="settings-row__label">版本更新</span>
            <span id="appVersionText" class="settings-row__hint">{{ versionHint }}</span>
          </div>
          <button
            id="btnCheckUpdate"
            class="btn btn--soft btn--sm"
            type="button"
            :disabled="updateChecking || updateBusy"
            @click="onUpdateAction"
          >{{ updateButtonText }}</button>
        </div>
      </section>

      <section class="settings-section" aria-labelledby="hotkeySettingsTitle">
        <div class="settings-section__head">
          <h3 id="hotkeySettingsTitle" class="settings-section__title">全局快捷键</h3>
          <button
            id="btnResetHotkeys"
            class="btn btn--soft btn--sm"
            type="button"
            :disabled="hotkeySaving"
            @click="resetHotkeys"
          >恢复默认</button>
        </div>
        <div id="hotkeyList" class="hotkey-list" aria-live="polite">
          <div v-if="!appSettings.hotkeys.length" class="hotkey-empty">暂无快捷键配置</div>
          <div
            v-for="item in appSettings.hotkeys"
            :key="item.action"
            class="hotkey-row"
            :data-action="item.action"
          >
            <div class="hotkey-row__text">
              <div class="hotkey-row__label">{{ item.label || '快捷键' }}</div>
              <div v-if="item.description" class="hotkey-row__desc">{{ item.description }}</div>
              <div class="hotkey-row__status" :class="hotkeyRowStatus(item).kind">
                {{ hotkeyRowStatus(item).text }}
              </div>
            </div>
            <button
              class="hotkey-key"
              :class="hotkeyButtonClass(item)"
              type="button"
              :disabled="hotkeySaving"
              :title="isCapturing(item) ? '按下新的组合键' : '点击重新录制'"
              :aria-label="hotkeyAriaLabel(item)"
              @click.stop="startHotkeyCapture(item.action)"
            >{{ hotkeyButtonText(item) }}</button>
          </div>
        </div>
        <p class="settings-hint">点击快捷键后按下新的组合键（至少包含 Ctrl、Alt、Shift、Win 之一）；按 Esc 取消，按 Backspace 清除当前快捷键。</p>
      </section>
    </div>

    <UpdateDialog
      v-if="updateDialogVisible && updateInfo"
      :info="updateInfo"
      :phase="updatePhase"
      :progress="updateProgress"
      :error="updateError"
      @close="closeUpdateDialog"
      @download="downloadUpdate"
      @cancel="cancelUpdateDownload"
      @install="installUpdate"
    />
  </section>
</template>
