<script setup>
import { computed, onBeforeUnmount, onMounted } from 'vue'

import { openExternal } from '../../shared/wails'

const props = defineProps({
  info: { type: Object, required: true },
  phase: { type: String, default: 'available' },
  progress: { type: Object, default: () => ({}) },
  error: { type: String, default: '' },
})
const emit = defineEmits(['close', 'download', 'cancel', 'install'])

const busy = computed(() => (
  props.phase === 'downloading' || props.phase === 'verifying' || props.phase === 'installing'
))
const percent = computed(() => {
  const value = Number(props.progress.percent)
  if (Number.isFinite(value)) return Math.max(0, Math.min(100, Math.round(value)))
  const total = Number(props.progress.total) || 0
  const downloaded = Number(props.progress.downloaded) || 0
  return total > 0 ? Math.max(0, Math.min(100, Math.round(downloaded * 100 / total))) : 0
})
const title = computed(() => {
  if (props.phase === 'downloading' || props.phase === 'verifying') return '正在下载更新'
  if (props.phase === 'downloaded') return '更新已准备好'
  if (props.phase === 'installing') return '正在安装更新'
  if (props.phase === 'error') return '下载更新失败'
  return `发现新版本 v${props.info.latestVersion}`
})
const assetMeta = computed(() => {
  const parts = []
  if (props.info.assetName) parts.push(props.info.assetName)
  if (Number(props.info.assetSize) > 0) parts.push(formatBytes(props.info.assetSize))
  return parts.join(' · ')
})
const progressText = computed(() => {
  if (props.phase === 'verifying') return '下载完成，正在校验 SHA-256…'
  const downloaded = Number(props.progress.downloaded) || 0
  const total = Number(props.progress.total) || 0
  if (total > 0) {
    return `下载中 ${percent.value}% · ${formatBytes(downloaded)} / ${formatBytes(total)}`
  }
  return `已下载 ${formatBytes(downloaded)}`
})
const dismissText = computed(() => (props.phase === 'error' ? '关闭' : '稍后'))

function formatBytes(value) {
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

function close() {
  if (busy.value) return
  emit('close')
}

function onBackdrop() {
  close()
}

function openRelease() {
  openExternal(props.info.releaseUrl)
}

function onDocumentKeydown(event) {
  if (event.key === 'Escape') close()
}

onMounted(() => document.addEventListener('keydown', onDocumentKeydown))
onBeforeUnmount(() => document.removeEventListener('keydown', onDocumentKeydown))
</script>

<template>
  <div
    id="updateModal"
    class="modal"
    role="dialog"
    aria-modal="true"
    aria-labelledby="updateModalTitle"
    @mousedown.self="onBackdrop"
  >
    <div class="modal__dialog modal__dialog--update">
      <div class="modal__head">
        <h3 id="updateModalTitle">{{ title }}</h3>
        <button class="modal__close" type="button" aria-label="关闭" :disabled="busy" @click="close">×</button>
      </div>
      <div class="modal__body">
        <div class="update-version-row">
          <div class="update-version">
            <span>当前版本</span>
            <strong>{{ info.currentVersion }}</strong>
          </div>
          <div class="update-version__arrow" aria-hidden="true">→</div>
          <div class="update-version update-version--new">
            <span>最新版本</span>
            <strong>v{{ info.latestVersion }}</strong>
          </div>
        </div>

        <div v-if="assetMeta" class="update-asset">{{ assetMeta }}</div>
        <div class="update-integrity">
          {{ info.digest ? '安装包会校验文件大小与 SHA-256。' : '安装包会校验文件大小。' }}
        </div>

        <section class="update-notes" aria-labelledby="updateNotesTitle">
          <div class="update-notes__head">
            <h4 id="updateNotesTitle">更新说明</h4>
            <button
              v-if="info.releaseUrl"
              class="btn btn--ghost btn--sm"
              type="button"
              @click="openRelease"
            >查看发布页面</button>
          </div>
          <pre class="update-notes__body">{{ info.releaseNotes || '本次更新没有附加说明。' }}</pre>
        </section>

        <div v-if="phase === 'downloading' || phase === 'verifying'" class="update-progress">
          <div class="update-progress__bar" role="progressbar" :aria-valuenow="percent" aria-valuemin="0" aria-valuemax="100">
            <span :style="{ width: `${percent}%` }"></span>
          </div>
          <div class="update-progress__text">{{ progressText }}</div>
        </div>

        <div v-if="phase === 'downloaded'" class="update-ready">
          下载和完整性校验已完成。点击“立即安装”后，桌宠和设置窗口会关闭，随后启动安装程序；请按安装向导完成升级。
        </div>
        <div v-if="phase === 'installing'" class="update-ready">
          正在关闭 wordling 并启动安装程序，请稍候…
        </div>
        <div v-if="error" class="update-error" role="alert">{{ error }}</div>
      </div>
      <div class="modal__actions">
        <button
          v-if="phase === 'downloading'"
          class="btn btn--ghost"
          type="button"
          @click="$emit('cancel')"
        >取消下载</button>
        <button
          v-else
          class="btn btn--ghost"
          type="button"
          :disabled="busy"
          @click="close"
        >{{ dismissText }}</button>

        <button
          v-if="phase === 'downloading' || phase === 'verifying' || phase === 'installing'"
          class="btn btn--primary"
          type="button"
          disabled
        >{{ phase === 'verifying' ? '正在校验…' : phase === 'installing' ? '正在启动安装程序…' : '正在下载…' }}</button>
        <button
          v-else-if="phase === 'downloaded'"
          class="btn btn--primary"
          type="button"
          @click="$emit('install')"
        >立即安装</button>
        <button
          v-else
          class="btn btn--primary"
          type="button"
          @click="$emit('download')"
        >{{ phase === 'error' ? '重试下载' : '下载更新' }}</button>
      </div>
    </div>
  </div>
</template>
