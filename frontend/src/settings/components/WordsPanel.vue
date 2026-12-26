<script setup>
import { computed, inject, nextTick, ref, watchEffect } from 'vue'

import { backend, errorText } from '../../shared/wails'
import { clampMastery, formatDue, masteryKey, masteryLabel } from '../../shared/utils'
import { useWordList } from '../composables/useWordList'
import WordEditorModal from './WordEditorModal.vue'

const props = defineProps({
  active: { type: Boolean, default: false },
})
const emit = defineEmits(['changed'])
const showToast = inject('toast', () => {})

const {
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
} = useWordList(() => props.active, showToast)

const selectAllEl = ref(null)
const editorOpen = ref(false)
const editWord = ref(null)
const relearnOpen = ref(false)
const relearnWords = ref([])
const confirmBtn = ref(null)

const relearnLabel = computed(() => (
  count.value ? `重新学习所选 (${count.value})` : '重新学习所选'
))
const relearnText = computed(() => {
  const list = relearnWords.value
  const suffix = '掌握程度重置为 0，并从 20 分钟后的第一阶段重新开始复习。原有的复习进度会丢失，确定继续吗？'
  return list.length === 1
    ? `将把 "${list[0]}" 的${suffix}`
    : `将把所选 ${list.length} 个单词的${suffix}`
})

watchEffect(() => {
  if (selectAllEl.value) selectAllEl.value.indeterminate = someSelected.value
})

// openAdd 打开空白的新增单词弹窗。
function openAdd() {
  editWord.value = null
  editorOpen.value = true
}

// openEdit 打开已有单词的编辑弹窗。
function openEdit(item) {
  editWord.value = item
  editorOpen.value = true
}

// closeEditor 关闭单词编辑弹窗。
function closeEditor() {
  editorOpen.value = false
}

// onSaved 在单词保存后关闭弹窗并刷新列表。
async function onSaved() {
  editorOpen.value = false
  clearSelection()
  await reloadSafe()
  emit('changed')
}

// askRelearn 合并并校验待重学单词，打开确认弹窗。
function askRelearn(list) {
  relearnWords.value = Array.from(new Set(
    (list || []).map((word) => String(word).trim()).filter(Boolean),
  ))
  if (!relearnWords.value.length) return
  relearnOpen.value = true
  nextTick(() => {
    setTimeout(() => confirmBtn.value?.focus(), 30)
  })
}

// closeRelearn 关闭重新学习确认弹窗。
function closeRelearn() {
  relearnOpen.value = false
}

// confirmRelearn 重置所选单词并刷新列表。
async function confirmRelearn() {
  if (!backend || !relearnWords.value.length) return
  const list = [...relearnWords.value]
  confirmBtn.value && (confirmBtn.value.disabled = true)
  try {
    const result = await backend.ResetWordsForRelearning(list)
    relearnWords.value = []
    clearSelection()
    relearnOpen.value = false
    await reloadSafe()
    emit('changed')
    showToast(`已将 ${Number(result) || 0} 个单词重新加入复习计划`)
  } catch (error) {
    console.warn('重新学习失败', error)
    showToast('重新学习失败：' + errorText(error), 'error')
  } finally {
    if (confirmBtn.value) confirmBtn.value.disabled = false
  }
}

// removeWord 确认后删除单词并刷新列表。
async function removeWord(item) {
  if (!window.confirm(`确定删除单词 "${item.word}" 吗？\n它的释义、掌握程度和复习进度也会一并删除。`)) return
  try {
    await backend.DeleteWord(item.word)
    selected.delete(item.word)
    await reloadSafe()
    emit('changed')
    showToast(`已删除：${item.word}`)
  } catch (error) {
    console.warn('删除单词失败', error)
    showToast('删除失败：' + errorText(error), 'error')
  }
}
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
        :value="search"
        @input="onSearch"
      />
      <div class="toolbar__filters">
        <select
          id="masteryFilter"
          class="select-input"
          aria-label="按掌握程度筛选"
          :value="level"
          @change="onLevel"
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
          :disabled="count === 0"
          @click="askRelearn(Array.from(selected))"
        >{{ relearnLabel }}</button>
      </div>
      <div class="toolbar__actions">
        <button id="btnAddWordOpen" class="btn btn--primary btn--sm" type="button" @click="openAdd">＋ 添加单词</button>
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
                @change="selectAll"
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
            <td class="table-empty" colspan="5">{{ empty }}</td>
          </tr>
          <tr v-for="item in words" :key="item.word">
            <td class="cell-check">
              <input
                type="checkbox"
                class="row-check"
                :checked="selected.has(item.word)"
                :aria-label="`选择 ${item.word}`"
                @change="selectRow(item.word, $event)"
              />
            </td>
            <td>
              <div class="cell-word">{{ item.word }}</div>
              <div v-if="item.pos" class="cell-pos">{{ item.pos }}</div>
            </td>
            <td>
              <span
                class="mastery-level"
                :class="`mastery-level--${masteryKey(clampMastery(item.mastery))}`"
              >{{ masteryLabel(item) }}</span>
            </td>
            <td class="cell-next-review" :class="{ 'is-due': isDue(item.nextReviewDisplay) }">
              {{ formatDue(item.nextReviewDisplay) }}
            </td>
            <td>
              <div class="row-actions">
                <button
                  class="row-icon-btn row-icon-btn--detail"
                  type="button"
                  data-tip="详情"
                  aria-label="详情"
                  @click="openEdit(item)"
                >
                  <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M2.5 12s3.5-6.5 9.5-6.5S21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12Z" /><circle cx="12" cy="12" r="3" /></svg>
                </button>
                <button
                  class="row-icon-btn row-icon-btn--relearn"
                  type="button"
                  data-tip="重新学习"
                  aria-label="重新学习"
                  @click="askRelearn([item.word])"
                >
                  <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M20 11a8 8 0 1 0-2.3 6.1" /><path d="M20 4v7h-7" /></svg>
                </button>
                <button
                  class="row-icon-btn row-icon-btn--delete"
                  type="button"
                  data-tip="删除"
                  aria-label="删除"
                  @click="removeWord(item)"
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
      <span id="wordPageSummary" class="pagination__summary">共 {{ total }} 个单词</span>
      <div class="pagination__controls">
        <select
          id="pageSizeSelect"
          class="select-input select-input--compact"
          aria-label="每页显示数量"
          :value="size"
          @change="onSize"
        >
          <option value="50">50 条/页</option>
          <option value="100">100 条/页</option>
          <option value="500">500 条/页</option>
        </select>
        <button id="btnPrevPage" class="btn btn--soft btn--sm" type="button" :disabled="page <= 1" @click="move(-1)">上一页</button>
        <span id="wordPageNumber" class="pagination__page">第 {{ page }} / {{ pages }} 页</span>
        <button id="btnNextPage" class="btn btn--soft btn--sm" type="button" :disabled="page >= pages" @click="move(1)">下一页</button>
      </div>
    </div>

    <WordEditorModal
      v-if="editorOpen"
      :entry="editWord"
      @close="closeEditor"
      @saved="onSaved"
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
          <p id="relearnMessage" class="modal__message">{{ relearnText }}</p>
        </div>
        <div class="modal__actions">
          <button id="btnCancelRelearn" class="btn btn--ghost" type="button" @click="closeRelearn">取消</button>
          <button id="btnConfirmRelearn" ref="confirmBtn" class="btn btn--primary" type="button" @click="confirmRelearn">确定重新学习</button>
        </div>
      </div>
    </div>
  </section>
</template>
