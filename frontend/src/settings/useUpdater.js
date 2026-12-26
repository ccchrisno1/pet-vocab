import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'

import { backend, errorText, onEvent } from '../shared/wails'

export function useUpdater(showToast) {
  const checking = ref(false)
  const dialogVisible = ref(false)
  const phase = ref('idle')
  const info = ref(null)
  const error = ref('')
  const cancelRequested = ref(false)
  const progress = reactive({
    phase: '',
    downloaded: 0,
    total: 0,
    percent: 0,
  })

  let progressOff = () => {}

  const busy = computed(() => (
    phase.value === 'downloading' || phase.value === 'verifying' || phase.value === 'installing'
  ))
  const canCancel = computed(() => phase.value === 'downloading')

  function onUpdateProgress(payload) {
    if (!payload) return
    progress.phase = payload.phase || ''
    progress.downloaded = Number(payload.downloaded) || 0
    progress.total = Number(payload.total) || 0
    progress.percent = Number(payload.percent) || 0
    if (phase.value === 'downloading' || phase.value === 'verifying') {
      if (payload.phase === 'downloaded') phase.value = 'downloaded'
      else if (payload.phase === 'downloading' || payload.phase === 'verifying') phase.value = payload.phase
    }
  }

  async function checkForUpdate() {
    if (!backend || checking.value || busy.value) return
    checking.value = true
    error.value = ''
    try {
      const result = await backend.CheckForUpdate()
      info.value = result
      if (result && result.hasUpdate) {
        phase.value = result.downloaded ? 'downloaded' : 'available'
        dialogVisible.value = true
      } else {
        phase.value = 'idle'
        const latest = result && result.latestVersion ? ` v${result.latestVersion}` : ''
        showToast(`未发现新版本（GitHub 最新发布${latest}）`)
      }
    } catch (err) {
      console.warn('检查更新失败', err)
      showToast('检查更新失败：' + errorText(err), 'error')
    } finally {
      checking.value = false
    }
  }

  function openDialog() {
    if (info.value && info.value.hasUpdate) dialogVisible.value = true
  }

  function closeDialog() {
    if (busy.value) return
    dialogVisible.value = false
  }

  async function startDownload() {
    if (!backend || !info.value || !info.value.hasUpdate || busy.value) return
    error.value = ''
    cancelRequested.value = false
    phase.value = 'downloading'
    progress.phase = 'downloading'
    progress.downloaded = 0
    progress.total = Number(info.value.assetSize) || 0
    progress.percent = 0
    try {
      await backend.DownloadUpdate()
      phase.value = 'downloaded'
      progress.phase = 'downloaded'
      progress.percent = 100
      if (!progress.total) progress.total = Number(info.value.assetSize) || 0
      showToast('更新包已下载并校验完成')
    } catch (err) {
      if (cancelRequested.value) {
        phase.value = 'available'
        error.value = ''
        progress.phase = ''
        progress.percent = 0
        showToast('已取消下载')
        return
      }
      phase.value = 'error'
      error.value = '下载更新失败：' + errorText(err)
      console.warn('下载更新失败', err)
      showToast(error.value, 'error')
    }
  }

  function cancelDownload() {
    if (!backend || phase.value !== 'downloading') return
    cancelRequested.value = true
    backend.CancelUpdateDownload()
  }

  async function installUpdate() {
    if (!backend || !info.value || !info.value.hasUpdate || phase.value !== 'downloaded') return
    error.value = ''
    phase.value = 'installing'
    try {
      await backend.InstallUpdate()
    } catch (err) {
      phase.value = 'downloaded'
      error.value = '启动安装程序失败：' + errorText(err)
      console.warn('启动更新安装程序失败', err)
      showToast(error.value, 'error')
    }
  }

  onMounted(() => {
    progressOff = onEvent('update:progress', onUpdateProgress)
  })

  onBeforeUnmount(() => {
    progressOff?.()
  })

  return {
    checking,
    dialogVisible,
    phase,
    info,
    error,
    progress,
    busy,
    canCancel,
    checkForUpdate,
    openDialog,
    closeDialog,
    startDownload,
    cancelDownload,
    installUpdate,
  }
}
