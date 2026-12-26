<script setup>
import { computed, inject, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'

import { backend, errorText } from '../../shared/wails'
import { useHotkeys } from '../composables/useHotkeys'
import { useUpdater } from '../composables/useUpdater'
import UpdateDialog from './UpdateDialog.vue'

const props = defineProps({
  active: { type: Boolean, default: false },
})

const showToast = inject('toast', () => {})
const {
  checking,
  visible,
  phase,
  info,
  error: updateError,
  progress,
  busy,
  check,
  show,
  hide,
  download,
  cancel,
  install,
} = useUpdater(showToast)

const settings = reactive({
  version: '',
  autoStart: false,
  doNotDisturb: false,
  gameDetected: false,
  hotkeys: [],
})
const loaded = ref(false)
const autoSaving = ref(false)
const dndSaving = ref(false)
let pollTimer = null

const dndHint = computed(() => (
  settings.gameDetected
    ? '检测到游戏正在运行，已自动开启。'
    : '开启后桌宠不会滑出，也不会主动提问。'
))
const updateLabel = computed(() => {
  if (checking.value) return '检查中…'
  if (phase.value === 'downloading') return '下载中…'
  if (phase.value === 'verifying') return '校验中…'
  if (phase.value === 'installing') return '安装中…'
  if (info.value && info.value.hasUpdate) {
    return phase.value === 'downloaded' ? '安装更新' : '查看更新'
  }
  return '检查更新'
})
const versionText = computed(() => {
  const current = settings.version || '未知'
  if (checking.value) return `当前版本 ${current}，正在检查更新…`
  const item = info.value
  if (!item || !item.hasUpdate) return `当前版本 ${current}`
  if (phase.value === 'downloaded') return `当前版本 ${current}，v${item.latestVersion} 更新包已下载`
  if (phase.value === 'installing') return `当前版本 ${current}，正在启动安装程序…`
  if (phase.value === 'downloading' || phase.value === 'verifying') {
    return `当前版本 ${current}，正在下载 v${item.latestVersion}`
  }
  return `当前版本 ${current}，发现 v${item.latestVersion}`
})

// reload 读取设置并更新页面状态；请求失败时抛出错误。
async function reload() {
  if (!backend) return
  const result = await backend.GetAppSettings()
  settings.version = (result && result.version) || ''
  settings.autoStart = !!(result && result.autoStart)
  settings.doNotDisturb = !!(result && result.doNotDisturb)
  settings.gameDetected = !!(result && result.gameDetected)
  settings.hotkeys = Array.isArray(result && result.hotkeys) ? result.hotkeys : []
  loaded.value = true
}

// reloadSafe 重新读取设置，失败时提示；用于初始化和手动切换标签。
function reloadSafe() {
  return reload().catch((error) => {
    console.warn('刷新软件设置失败', error)
    showToast('刷新设置失败：' + errorText(error), 'error')
  })
}

// reloadQuiet 重新读取设置，失败时只记录日志；用于轮询。
function reloadQuiet() {
  return reload().catch((error) => {
    console.warn('刷新软件设置失败', error)
  })
}

// onAutoStart 保存开机自启开关，失败时恢复原状态。
async function onAutoStart(event) {
  if (!backend) return
  const enabled = event.target.checked
  autoSaving.value = true
  try {
    await backend.SetAutoStart(enabled)
    settings.autoStart = enabled
    showToast(enabled ? '已开启开机自启' : '已关闭开机自启')
  } catch (error) {
    event.target.checked = !enabled
    console.warn('开机自启设置失败', error)
    showToast('开机自启设置失败：' + errorText(error), 'error')
  } finally {
    autoSaving.value = false
  }
}

// onDnd 保存勿扰模式开关，失败时恢复原状态。
async function onDnd(event) {
  if (!backend) return
  const enabled = event.target.checked
  dndSaving.value = true
  try {
    await backend.SetDoNotDisturb(enabled)
    showToast(enabled ? '已开启勿扰模式' : '已关闭勿扰模式')
    await reload()
  } catch (error) {
    event.target.checked = !enabled
    console.warn('勿扰模式设置失败', error)
    showToast('勿扰模式设置失败：' + errorText(error), 'error')
  } finally {
    dndSaving.value = false
  }
}

// onUpdate 在已知更新时打开弹窗，否则发起检查。
function onUpdate() {
  if (info.value && info.value.hasUpdate) show()
  else check()
}

const {
  recording,
  saving,
  isRecording,
  rowStatus,
  buttonLabel,
  buttonClass,
  ariaLabel,
  start,
  reset,
} = useHotkeys(reload, showToast)

watch(
  () => props.active,
  (active) => {
    if (active) reloadSafe()
  },
)

onMounted(() => {
  reloadSafe()
  pollTimer = setInterval(() => {
    if (!props.active || dndSaving.value || autoSaving.value || recording.value || saving.value) return
    reloadQuiet()
  }, 3000)
})

onBeforeUnmount(() => {
  clearInterval(pollTimer)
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
              :checked="settings.autoStart"
              :disabled="!loaded || autoSaving"
              @change="onAutoStart"
            />
            <span class="switch__track"><span class="switch__thumb"></span></span>
          </label>
        </div>
        <div class="settings-row">
          <div class="settings-row__text">
            <span class="settings-row__label">勿扰模式</span>
            <span id="doNotDisturbDescription" class="settings-row__hint">{{ dndHint }}</span>
          </div>
          <label class="switch" aria-label="勿扰模式">
            <input
              id="doNotDisturbToggle"
              type="checkbox"
              :checked="settings.doNotDisturb"
              :disabled="!loaded || settings.gameDetected || dndSaving"
              @change="onDnd"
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
            <span id="appVersionText" class="settings-row__hint">{{ versionText }}</span>
          </div>
          <button
            id="btnCheckUpdate"
            class="btn btn--soft btn--sm"
            type="button"
            :disabled="checking || busy"
            @click="onUpdate"
          >{{ updateLabel }}</button>
        </div>
      </section>

      <section class="settings-section" aria-labelledby="hotkeySettingsTitle">
        <div class="settings-section__head">
          <h3 id="hotkeySettingsTitle" class="settings-section__title">全局快捷键</h3>
          <button
            id="btnResetHotkeys"
            class="btn btn--soft btn--sm"
            type="button"
            :disabled="saving"
            @click="reset"
          >恢复默认</button>
        </div>
        <div id="hotkeyList" class="hotkey-list" aria-live="polite">
          <div v-if="!settings.hotkeys.length" class="hotkey-empty">暂无快捷键配置</div>
          <div
            v-for="item in settings.hotkeys"
            :key="item.action"
            class="hotkey-row"
            :data-action="item.action"
          >
            <div class="hotkey-row__text">
              <div class="hotkey-row__label">{{ item.label || '快捷键' }}</div>
              <div v-if="item.description" class="hotkey-row__desc">{{ item.description }}</div>
              <div class="hotkey-row__status" :class="rowStatus(item).kind">
                {{ rowStatus(item).text }}
              </div>
            </div>
            <button
              class="hotkey-key"
              :class="buttonClass(item)"
              type="button"
              :disabled="saving"
              :title="isRecording(item) ? '按下新的组合键' : '点击重新录制'"
              :aria-label="ariaLabel(item)"
              @click.stop="start(item.action)"
            >{{ buttonLabel(item) }}</button>
          </div>
        </div>
        <p class="settings-hint">点击快捷键后按下新的组合键（至少包含 Ctrl、Alt、Shift、Win 之一）；按 Esc 取消，按 Backspace 清除当前快捷键。</p>
      </section>
    </div>

    <UpdateDialog
      v-if="visible && info"
      :info="info"
      :phase="phase"
      :progress="progress"
      :error="updateError"
      @close="hide"
      @download="download"
      @cancel="cancel"
      @install="install"
    />
  </section>
</template>
