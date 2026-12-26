import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'

import { backend, errorText } from '../../shared/wails'

/**
 * useWordList 管理单词列表的查询、分页和勾选状态。
 * active 返回当前标签是否可见，showToast 展示错误；返回列表数据和操作。
 */
export function useWordList(active, showToast) {
  const words = ref([])
  const search = ref('')
  const level = ref('all')
  const page = ref(1)
  const size = ref(50)
  const total = ref(0)
  const pages = ref(1)
  const selected = reactive(new Set())
  let searchTimer = null

  const count = computed(() => selected.size)
  const allSelected = computed(() => (
    words.value.length > 0 && words.value.every((item) => selected.has(item.word))
  ))
  const someSelected = computed(() => {
    const checked = words.value.filter((item) => selected.has(item.word)).length
    return checked > 0 && checked < words.value.length
  })
  const empty = computed(() => (
    search.value.trim() !== '' || level.value !== 'all' ? '没有符合条件的单词' : '暂无单词'
  ))

  // reload 读取当前筛选和分页；请求失败时抛出错误，由调用方决定如何提示。
  async function reload() {
    if (!backend) return
    const result = await backend.ListWordsPage(search.value.trim(), level.value, page.value, size.value)
    words.value = Array.isArray(result && result.items) ? result.items : []
    total.value = Number(result && result.total) || 0
    page.value = Number(result && result.page) || 1
    pages.value = Math.max(1, Number(result && result.totalPages) || 1)
    size.value = Number(result && result.pageSize) || 50
    const visible = new Set(words.value.map((item) => item.word))
    for (const word of Array.from(selected)) {
      if (!visible.has(word)) selected.delete(word)
    }
  }

  // reloadSafe 重新读取当前页，失败时提示。
  function reloadSafe() {
    return reload().catch((error) => {
      console.warn('读取单词列表失败', error)
      showToast('读取单词列表失败：' + errorText(error), 'error')
    })
  }

  function clearSelection() {
    selected.clear()
  }

  // resetAndReload 清空勾选并重新读取当前页。
  function resetAndReload() {
    selected.clear()
    return reloadSafe()
  }

  function onSearch(event) {
    search.value = event.target.value
    page.value = 1
    selected.clear()
    clearTimeout(searchTimer)
    searchTimer = setTimeout(() => reloadSafe(), 200)
  }

  function onLevel(event) {
    level.value = event.target.value || 'all'
    page.value = 1
    resetAndReload()
  }

  function onSize(event) {
    size.value = parseInt(event.target.value, 10) || 50
    page.value = 1
    resetAndReload()
  }

  function move(delta) {
    const next = page.value + delta
    if (next < 1 || next > pages.value) return
    page.value = next
    resetAndReload()
  }

  function selectAll(event) {
    for (const item of words.value) {
      if (event.target.checked) selected.add(item.word)
      else selected.delete(item.word)
    }
  }

  function selectRow(word, event) {
    if (event.target.checked) selected.add(word)
    else selected.delete(word)
  }

  function isDue(value) {
    const timestamp = Number(value) || 0
    return timestamp > 0 && timestamp * 1000 <= Date.now()
  }

  watch(active, (visible) => {
    if (visible) reloadSafe()
  }, { immediate: true })

  onBeforeUnmount(() => {
    clearTimeout(searchTimer)
  })

  return {
    words,
    search,
    level,
    page,
    size,
    total,
    pages,
    selected,
    count,
    allSelected,
    someSelected,
    empty,
    reloadSafe,
    clearSelection,
    onSearch,
    onLevel,
    onSize,
    move,
    selectAll,
    selectRow,
    isDue,
  }
}
