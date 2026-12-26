<script setup>
import {
  computed,
  inject,
  nextTick,
  onBeforeUnmount,
  onMounted,
  reactive,
  ref,
  watch,
  watchEffect,
} from 'vue'

import { backend, errorText } from '../../shared/wails'
import { formatNextReview, masteryKey, masteryLabel, masteryValue } from '../../shared/utils'
import WordEditorModal from './WordEditorModal.vue'

const props = defineProps({
  active: { type: Boolean, default: false },
})
const emit = defineEmits(['changed'])

const showToast = inject('toast', () => {})

const words = ref([])
const searchQuery = ref('')
const masteryQuery = ref('all')
const wordPage = ref(1)
const wordPageSize = ref(50)
const wordTotal = ref(0)
const wordTotalPages = ref(1)
const selectedWords = reactive(new Set())
const selectAllEl = ref(null)
const searchTimer = ref(null)

const editorOpen = ref(false)
const editorWord = ref(null)
const relearnOpen = ref(false)
const pendingRelearnWords = ref([])
const btnConfirmRelearn = ref(null)

const selectedCount = computed(() => selectedWords.size)
const allSelected = computed(() => (
  words.value.length > 0 && words.value.every((item) => selectedWords.has(item.word))
))
const someSelected = computed(() => {
  const selectedOnPage = words.value.filter((item) => selectedWords.has(item.word)).length
  return selectedOnPage > 0 && selectedOnPage < words.value.length
})
const relearnButtonText = computed(() => (
  selectedCount.value ? `重新学习所选 (${selectedCount.value})` : '重新学习所选'
))
const emptyText = computed(() => (
  (searchQuery.value.trim() !== '' || masteryQuery.value !== 'all') ? '没有符合条件的单词' : '暂无单词'
))
const relearnMessage = computed(() => {
  const list = pendingRelearnWords.value
  if (list.length === 1) {
    return `将把 "${list[0]}" 的掌握程度重置为 0，并从 20 分钟后的第一阶段重新开始复习。原有的复习进度会丢失，确定继续吗？`
  }
  return `将把所选 ${list.length} 个单词的掌握程度重置为 0，并从 20 分钟后的第一阶段重新开始复习。原有的复习进度会丢失，确定继续吗？`
})

watchEffect(() => {
  if (selectAllEl.value) selectAllEl.value.indeterminate = someSelected.value
})

async function refreshWordList() {
  if (!backend) return
  const result = await backend.ListWordsPage(
    searchQuery.value.trim(),
    masteryQuery.value,
    wordPage.value,
    wordPageSize.value,
  )
  words.value = Array.isArray(result && result.items) ? result.items : []
  wordTotal.value = Number(result && result.total) || 0
  wordPage.value = Number(result && result.page) || 1
  wordTotalPages.value = Math.max(1, Number(result && result.totalPages) || 1)
  wordPageSize.value = Number(result && result.pageSize) || 50
  // 当前页可能因为删除/重置/搜索变化而不同，只保留当前页仍然存在的选择。
  const pageWordSet = new Set(words.value.map((item) => item.word))
  for (const word of Array.from(selectedWords)) {
    if (!pageWordSet.has(word)) selectedWords.delete(word)
  }
}

function refreshWordListSafely() {
  return refreshWordList().catch((error) => {
    console.warn('读取单词列表失败', error)
    showToast('读取单词列表失败：' + errorText(error), 'error')
  })
}

function clearSelectionAndReload() {
  selectedWords.clear()
  return refreshWordListSafely()
}

function onSearchInput(event) {
  searchQuery.value = event.target.value
  wordPage.value = 1
  selectedWords.clear()
  clearTimeout(searchTimer.value)
  searchTimer.value = setTimeout(() => {
    refreshWordListSafely()
  }, 200)
}

function onMasteryChange(event) {
  masteryQuery.value = event.target.value || 'all'
  wordPage.value = 1
  clearSelectionAndReload()
}

function onPageSizeChange(event) {
  wordPageSize.value = parseInt(event.target.value, 10) || 50
  wordPage.value = 1
  clearSelectionAndReload()
}

function changePage(delta) {
  const next = wordPage.value + delta
  if (next < 1 || next > wordTotalPages.value) return
  wordPage.value = next
  clearSelectionAndReload()
}

function onSelectAllChange(event) {
  if (event.target.checked) {
    for (const item of words.value) selectedWords.add(item.word)
  } else {
    for (const item of words.value) selectedWords.delete(item.word)
  }
}

function onRowSelectionChange(word, event) {
  if (event.target.checked) selectedWords.add(word)
  else selectedWords.delete(word)
}

function isDue(value) {
  const timestamp = Number(value) || 0
  return timestamp > 0 && timestamp * 1000 <= Date.now()
}

function openAddWord() {
  editorWord.value = null
  editorOpen.value = true
}

function openWordEdit(item) {
  editorWord.value = item
  editorOpen.value = true
}

function closeEditor() {
  editorOpen.value = false
}

async function onEditorSaved() {
  editorOpen.value = false
  selectedWords.clear()
  await refreshWordListSafely()
  emit('changed')
}

function openRelearn(list) {
  pendingRelearnWords.value = Array.from(new Set(
    (list || []).map((word) => String(word).trim()).filter(Boolean),
  ))
  if (!pendingRelearnWords.value.length) return
  relearnOpen.value = true
  nextTick(() => {
    setTimeout(() => btnConfirmRelearn.value?.focus(), 30)
  })
}

function closeRelearn() {
  relearnOpen.value = false
}

async function confirmRelearn() {
  if (!backend || !pendingRelearnWords.value.length) return
  const list = [...pendingRelearnWords.value]
  btnConfirmRelearn.value && (btnConfirmRelearn.value.disabled = true)
  try {
    const count = await backend.ResetWordsForRelearning(list)
    pendingRelearnWords.value = []
    selectedWords.clear()
    relearnOpen.value = false
    await refreshWordListSafely()
    emit('changed')
    showToast(`已将 ${Number(count) || 0} 个单词重新加入复习计划`)
  } catch (error) {
    console.warn('重新学习失败', error)
    showToast('重新学习失败：' + errorText(error), 'error')
  } finally {
    if (btnConfirmRelearn.value) btnConfirmRelearn.value.disabled = false
  }
}

async function deleteWord(item) {
  if (!window.confirm(`确定删除单词 "${item.word}" 吗？\n它的释义、掌握程度和复习进度也会一并删除。`)) return
  try {
    await backend.DeleteWord(item.word)
    selectedWords.delete(item.word)
    await refreshWordListSafely()
    emit('changed')
    showToast(`已删除：${item.word}`)
  } catch (error) {
    console.warn('删除单词失败', error)
    showToast('删除失败：' + errorText(error), 'error')
  }
}

watch(
  () => props.active,
  (active) => {
    if (active) refreshWordListSafely()
  },
)

onMounted(() => {
  refreshWordListSafely()
})

onBeforeUnmount(() => {
  clearTimeout(searchTimer.value)
})
</script>

<template>
  <section class="tab-panel" data-panel="words" role="tabpanel">
    <div class="admin-toolbar">
      <input
        id="wordSearch"
        class="search-input"
        type="search"
        placeholder="搜索单词 / 释义"
        autocomplete="off"
        :value="searchQuery"
        @input="onSearchInput"
      />
      <div class="toolbar__filters">
        <select
          id="masteryFilter"
          class="select-input"
          aria-label="按掌握程度筛选"
          :value="masteryQuery"
          @change="onMasteryChange"
        >
          <option value="all">全部掌握程度</option>
          <option value="zero">未开始</option>
          <option value="low">初步掌握</option>
          <option value="mid">学习中</option>
          <option value="high">熟悉</option>
          <option value="full">已掌握</option>
        </select>
        <button
          id="btnRelearnSelected"
          class="btn btn--soft btn--sm"
          type="button"
          :disabled="selectedCount === 0"
          @click="openRelearn(Array.from(selectedWords))"
        >{{ relearnButtonText }}</button>
      </div>
      <div class="toolbar__actions">
        <button id="btnAddWordOpen" class="btn btn--primary btn--sm" type="button" @click="openAddWord">＋ 添加单词</button>
      </div>
    </div>

    <div class="table-wrap table-wrap--words">
      <table class="data-table data-table--words">
        <colgroup>
          <col style="width: 34px" />
          <col style="width: 28%" />
          <col style="width: 27%" />
          <col style="width: 17%" />
          <col style="width: 23%" />
        </colgroup>
        <thead>
          <tr>
            <th class="col-check">
              <input
                id="selectAllWords"
                ref="selectAllEl"
                type="checkbox"
                aria-label="全选当前页"
                :checked="allSelected"
                :disabled="words.length === 0"
                @change="onSelectAllChange"
              />
            </th>
            <th>单词</th>
            <th>掌握程度</th>
            <th>下次复习</th>
            <th class="col-actions">操作</th>
          </tr>
        </thead>
        <tbody id="wordTableBody">
          <tr v-if="!words.length">
            <td class="table-empty" colspan="5">{{ emptyText }}</td>
          </tr>
          <tr v-for="item in words" :key="item.word">
            <td class="cell-check">
              <input
                type="checkbox"
                class="row-check"
                :checked="selectedWords.has(item.word)"
                :aria-label="`选择 ${item.word}`"
                @change="onRowSelectionChange(item.word, $event)"
              />
            </td>
            <td>
              <div class="cell-word">{{ item.word }}</div>
              <div v-if="item.pos" class="cell-pos">{{ item.pos }}</div>
            </td>
            <td>
              <span
                class="mastery-level"
                :class="`mastery-level--${masteryKey(masteryValue(item.mastery))}`"
              >{{ masteryLabel(item) }}</span>
            </td>
            <td class="cell-next-review" :class="{ 'is-due': isDue(item.nextReviewDisplay) }">
              {{ formatNextReview(item.nextReviewDisplay) }}
            </td>
            <td>
              <div class="row-actions">
                <button
                  class="row-icon-btn row-icon-btn--detail"
                  type="button"
                  data-tip="详情"
                  aria-label="详情"
                  @click="openWordEdit(item)"
                >
                  <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M2.5 12s3.5-6.5 9.5-6.5S21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12Z" /><circle cx="12" cy="12" r="3" /></svg>
                </button>
                <button
                  class="row-icon-btn row-icon-btn--relearn"
                  type="button"
                  data-tip="重新学习"
                  aria-label="重新学习"
                  @click="openRelearn([item.word])"
                >
                  <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M20 11a8 8 0 1 0-2.3 6.1" /><path d="M20 4v7h-7" /></svg>
                </button>
                <button
                  class="row-icon-btn row-icon-btn--delete"
                  type="button"
                  data-tip="删除"
                  aria-label="删除"
                  @click="deleteWord(item)"
                >
                  <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 7h16" /><path d="M10 11v6" /><path d="M14 11v6" /><path d="M6 7l1 12h10l1-12" /><path d="M9 7V4h6v3" /></svg>
                </button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <div class="word-pagination">
      <span id="wordPageSummary" class="pagination__summary">共 {{ wordTotal }} 个单词</span>
      <div class="pagination__controls">
        <select
          id="pageSizeSelect"
          class="select-input select-input--compact"
          aria-label="每页显示数量"
          :value="wordPageSize"
          @change="onPageSizeChange"
        >
          <option value="50">50 条/页</option>
          <option value="100">100 条/页</option>
          <option value="500">500 条/页</option>
        </select>
        <button id="btnPrevPage" class="btn btn--soft btn--sm" type="button" :disabled="wordPage <= 1" @click="changePage(-1)">上一页</button>
        <span id="wordPageNumber" class="pagination__page">第 {{ wordPage }} / {{ wordTotalPages }} 页</span>
        <button id="btnNextPage" class="btn btn--soft btn--sm" type="button" :disabled="wordPage >= wordTotalPages" @click="changePage(1)">下一页</button>
      </div>
    </div>

    <WordEditorModal
      v-if="editorOpen"
      :word="editorWord"
      @close="closeEditor"
      @saved="onEditorSaved"
    />

    <div
      v-if="relearnOpen"
      id="relearnModal"
      class="modal"
      role="dialog"
      aria-modal="true"
      @mousedown.self="closeRelearn"
      @keydown.esc.stop="closeRelearn"
    >
      <div class="modal__dialog modal__dialog--sm">
        <div class="modal__head">
          <h3>重新学习</h3>
          <button class="modal__close" type="button" aria-label="关闭" @click="closeRelearn">×</button>
        </div>
        <div class="modal__body">
          <p id="relearnMessage" class="modal__message">{{ relearnMessage }}</p>
        </div>
        <div class="modal__actions">
          <button id="btnCancelRelearn" class="btn btn--ghost" type="button" @click="closeRelearn">取消</button>
          <button id="btnConfirmRelearn" ref="btnConfirmRelearn" class="btn btn--primary" type="button" @click="confirmRelearn">确定重新学习</button>
        </div>
      </div>
    </div>
  </section>
</template>
