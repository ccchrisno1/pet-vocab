import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'

import { backend, errorText, onEvent } from '../../shared/wails'

/**
 * useUpdater 管理更新检查和更新包的生命周期。
 * showToast(text, kind) 用于展示结果；返回弹窗状态、进度和检查/下载/安装操作。
 */
export function useUpdater(showToast) {
  const checking = ref(false)
  const visible = ref(false)
  const phase = ref('idle')
  const info = ref(null)
  const error = ref('')
  const canceled = ref(false)
  const progress = reactive({
    phase: '',
    downloaded: 0,
    total: 0,
    percent: 0,
  })

  let off = () => {}

  const busy = computed(() => (
    phase.value === 'downloading' || phase.value === 'verifying' || phase.value === 'installing'
  ))

  // onProgress 更新进度，并同步 downloading/verifying/downloaded 阶段。
  function onProgress(payload) {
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

  // check 查询最新版本；有更新时打开弹窗并保留版本信息。
  async function check() {
    if (!backend || checking.value || busy.value) return
    checking.value = true
    error.value = ''
    try {
      const result = await backend.CheckUpdate()
      info.value = result
      if (result && result.hasUpdate) {
        phase.value = result.downloaded ? 'downloaded' : 'available'
        visible.value = true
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

  // show 在已知有更新时重新打开更新弹窗。
  function show() {
    if (info.value && info.value.hasUpdate) visible.value = true
  }

  // hide 关闭更新弹窗；下载或安装进行中时忽略。
  function hide() {
    if (busy.value) return
    visible.value = false
  }

  // download 下载已检查到的更新包；成功后 phase 变为 downloaded。
  async function download() {
    if (!backend || !info.value || !info.value.hasUpdate || busy.value) return
    error.value = ''
    canceled.value = false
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
      if (canceled.value) {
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

  function cancel() {
    if (!backend || phase.value !== 'downloading') return
    canceled.value = true
    backend.CancelUpdate()
  }

  // install 启动安装程序；失败时回到 downloaded 状态并保留错误提示。
  async function install() {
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
    off = onEvent('update:progress', onProgress)
  })

  onBeforeUnmount(() => {
    off?.()
  })

  return {
    checking,
    visible,
    phase,
    info,
    error,
    progress,
    busy,
    check,
    show,
    hide,
    download,
    cancel,
    install,
  }
}
