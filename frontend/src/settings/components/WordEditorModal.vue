<script setup>
import { computed, inject, nextTick, onBeforeUnmount, onMounted, reactive, ref } from 'vue'

import { backend, errorText, speak } from '../../shared/wails'

const props = defineProps({
  entry: { type: Object, default: null },
})
const emit = defineEmits(['close', 'saved'])

const showToast = inject('toast', () => {})

const original = props.entry ? props.entry.word : null
const isEdit = original !== null

const form = reactive({
  word: props.entry?.word || '',
  phonetic: props.entry?.phonetic || '',
  translation: props.entry?.translation || '',
  definition: props.entry?.definition || '',
  forms: props.entry?.forms || '',
  tags: props.entry?.tags || '',
})
const tab = ref('translation')
const editing = ref(null)
const lookup = reactive({
  text: isEdit
    ? '编辑已有单词：点击字段右侧的铅笔即可修改。'
    : '输入英文单词后，会自动从本地 ECDICT 词库匹配词典内容。',
  kind: '',
})
const saving = ref(false)
const wordEl = ref(null)
const editorEl = ref(null)

let timer = null
let seq = 0

const FIELD_NAMES = {
  translation: '释义',
  definition: '英文释义',
  forms: '词形变化',
  tags: '标签',
}

const phonetic = computed(() => {
  const value = form.phonetic.trim().replace(/^\/+|\/+$/g, '')
  return value ? `/${value}/` : '—'
})
const text = computed(() => (form[tab.value] || '').trim())
const emptyHint = computed(() => (
  tab.value === 'translation'
    ? '暂无释义，点击右侧铅笔填写'
    : '暂无英文释义，点击右侧铅笔填写'
))
const editHint = computed(() => (
  tab.value === 'translation'
    ? '每行一个词性及释义，例如：\nn. 善行, 好处\na. 好的, 优良的'
    : '每行一条英文释义'
))
const tagList = computed(() => (form.tags || '')
  .split(/\s*[\/,，]\s*/)
  .map((tag) => tag.trim())
  .filter(Boolean))

function setStatus(message, kind = '') {
  lookup.text = message || ''
  lookup.kind = kind
}

function clearDict() {
  form.phonetic = ''
  form.translation = ''
  form.definition = ''
  form.forms = ''
  form.tags = ''
}

function setTab(value) {
  tab.value = value === 'definition' ? 'definition' : 'translation'
  editing.value = null
}

function focusEditor() {
  nextTick(() => {
    const editor = editorEl.value
    if (!editor) return
    editor.focus()
    if (editor.tagName === 'INPUT') editor.select()
  })
}

function toggleField(field) {
  editing.value = editing.value === field ? null : field
  if (editing.value) focusEditor()
}

function finishField() {
  editing.value = null
}

function pencilLabel(field) {
  return editing.value === field
    ? `完成编辑${FIELD_NAMES[field]}`
    : `编辑${FIELD_NAMES[field]}`
}

function cancelLookup() {
  clearTimeout(timer)
  timer = null
  seq += 1
}

// onInput 在输入停顿后查询本地词典；后续输入或关闭弹窗时丢弃旧结果。
function onInput(event) {
  if (isEdit) return
  clearTimeout(timer)
  const query = event.target.value.trim()
  const current = ++seq
  if (!query) {
    clearDict()
    editing.value = null
    setStatus('输入英文单词后，会自动从本地 ECDICT 词库匹配词典内容。')
    return
  }
  setStatus('正在本地 ECDICT 词库中查找…')
  timer = setTimeout(async () => {
    if (current !== seq || isEdit || !backend) return
    try {
      const entry = await backend.LookupWord(query)
      if (current !== seq) return
      if (entry && entry.word) {
        form.phonetic = entry.phonetic || ''
        form.translation = entry.translation || ''
        form.definition = entry.definition || ''
        form.forms = entry.forms || ''
        form.tags = entry.tags || ''
        editing.value = null
        setStatus(`已匹配本地 ECDICT 词条：${entry.word}。点击字段右侧铅笔可修改任意内容。`, 'ok')
      } else {
        clearDict()
        editing.value = null
        setStatus('本地 ECDICT 未收录这个单词，可点击铅笔手动填写。', 'warn')
      }
    } catch (error) {
      if (current === seq) {
        setStatus('查询本地 ECDICT 失败：' + errorText(error), 'error')
      }
    }
  }, 350)
}

function onKeydown(event) {
  if (event.key !== 'Enter' || event.isComposing || event.keyCode === 229) return
  event.preventDefault()
  save()
}

function speakWord() {
  const word = form.word.trim()
  if (!word) {
    showToast('请先输入英文单词', 'error')
    return
  }
  const result = speak(word)
  if (result.ok) return
  showToast(result.reason === 'unsupported' ? '当前环境不支持系统朗读' : '朗读失败：' + errorText(result.reason), 'error')
}

// save 提交表单；成功后通知父组件关闭弹窗，失败时保留当前内容并提示。
async function save() {
  if (!backend || saving.value) return
  const word = form.word.trim()
  if (!word) {
    wordEl.value?.focus()
    showToast('请输入英文单词', 'error')
    return
  }
  if (!form.translation.trim()) {
    showToast('请点击“释义”右侧的铅笔填写中文释义', 'error')
    return
  }
  saving.value = true
  try {
    await backend.SaveWordForm({
      originalWord: original === null ? '' : original,
      word,
      phonetic: form.phonetic.trim(),
      translation: form.translation,
      definition: form.definition,
      forms: form.forms.trim(),
      tags: form.tags.trim(),
    })
    cancelLookup()
    showToast(isEdit ? `已保存：${word}` : `已添加：${word}`)
    emit('saved')
  } catch (error) {
    console.warn('保存单词失败', error)
    showToast((isEdit ? '保存失败：' : '添加失败：') + errorText(error), 'error')
  } finally {
    saving.value = false
  }
}

function close() {
  if (saving.value) return
  emit('close')
}

function onEscape(event) {
  if (event.key === 'Escape') close()
}

onMounted(() => {
  document.addEventListener('keydown', onEscape)
  setTimeout(() => {
    const input = wordEl.value
    if (!input) return
    input.focus()
    if (isEdit) input.select()
  }, 30)
})

onBeforeUnmount(() => {
  document.removeEventListener('keydown', onEscape)
  cancelLookup()
})
</script>

<template>
  <div id="wordModal" class="modal" role="dialog" aria-modal="true" @mousedown.self="close">
    <div class="modal__dialog modal__dialog--word">
      <div class="modal__head">
        <h3 id="wordModalTitle">{{ isEdit ? '编辑单词' : '添加单词' }}</h3>
        <button class="modal__close" type="button" aria-label="关闭" @click="close">×</button>
      </div>
      <div class="modal__body">
        <div class="word-head">
          <label class="word-head__word">
            <span class="word-head__label">单词 <em>*</em></span>
            <input
              id="newWord"
              ref="wordEl"
              v-model="form.word"
              type="text"
              placeholder="输入英文单词，例如 good"
              autocomplete="off"
              @input="onInput"
              @keydown="onKeydown"
            />
          </label>
          <div class="word-head__phonetic">
            <span class="word-head__label">音标</span>
            <div id="wordPhoneticArea" class="word-phonetic-area">
              <span class="word-phonetic-text">{{ phonetic }}</span>
              <button class="word-speak-btn" type="button" title="朗读单词" aria-label="朗读单词" @click="speakWord">🔊</button>
            </div>
          </div>
        </div>
        <div
          id="wordLookupStatus"
          class="word-lookup__status"
          :class="lookup.kind ? `word-lookup__status--${lookup.kind}` : ''"
        >{{ lookup.text }}</div>
        <div class="word-tabs" role="tablist" aria-label="释义类型">
          <button
            class="word-tab"
            :class="{ 'is-active': tab === 'translation' }"
            type="button"
            role="tab"
            :aria-selected="tab === 'translation'"
            @click="setTab('translation')"
          >释义</button>
          <button
            class="word-tab"
            :class="{ 'is-active': tab === 'definition' }"
            type="button"
            role="tab"
            :aria-selected="tab === 'definition'"
            @click="setTab('definition')"
          >英文释义</button>
        </div>
        <div id="wordDict" class="word-dict">
          <div class="word-def-panel">
            <div class="word-def-panel__content">
              <textarea
                v-if="editing === tab"
                ref="editorEl"
                v-model="form[tab]"
                class="dict-editor word-def-editor"
                :rows="tab === 'translation' ? 5 : 4"
                :placeholder="editHint"
                @keydown.esc.stop.prevent="finishField"
              ></textarea>
              <pre v-else-if="text" class="word-def-text">{{ text }}</pre>
              <span v-else class="dict-placeholder">{{ emptyHint }}</span>
            </div>
            <button
              class="dict-pencil"
              type="button"
              :title="pencilLabel(tab)"
              :aria-label="pencilLabel(tab)"
              @click="toggleField(tab)"
            >{{ editing === tab ? '✓' : '✎' }}</button>
          </div>

          <div class="word-section__title">词形变化</div>
          <div class="word-inline-section">
            <input
              v-if="editing === 'forms'"
              ref="editorEl"
              v-model="form.forms"
              type="text"
              class="dict-editor"
              placeholder="例如：最高级：best；比较级：better"
              @keydown.enter.stop.prevent="finishField"
              @keydown.esc.stop.prevent="finishField"
            />
            <div v-else-if="form.forms.trim()" class="word-forms-text">{{ form.forms.trim() }}</div>
            <span v-else class="dict-placeholder">暂无词形变化，点击右侧铅笔填写</span>
            <button
              class="dict-pencil"
              type="button"
              :title="pencilLabel('forms')"
              :aria-label="pencilLabel('forms')"
              @click="toggleField('forms')"
            >{{ editing === 'forms' ? '✓' : '✎' }}</button>
          </div>

          <div class="word-section__title">标签</div>
          <div class="word-inline-section">
            <input
              v-if="editing === 'tags'"
              ref="editorEl"
              v-model="form.tags"
              type="text"
              class="dict-editor"
              placeholder="例如：中考 / 高考 / 雅思"
              @keydown.enter.stop.prevent="finishField"
              @keydown.esc.stop.prevent="finishField"
            />
            <div v-else-if="tagList.length" class="word-tags">
              <span v-for="tag in tagList" :key="tag" class="word-tag">{{ tag }}</span>
            </div>
            <span v-else class="dict-placeholder">暂无标签，点击右侧铅笔填写</span>
            <button
              class="dict-pencil"
              type="button"
              :title="pencilLabel('tags')"
              :aria-label="pencilLabel('tags')"
              @click="toggleField('tags')"
            >{{ editing === 'tags' ? '✓' : '✎' }}</button>
          </div>
        </div>
      </div>
      <div class="modal__actions">
        <button class="btn btn--ghost" type="button" @click="close">取消</button>
        <button id="btnAddWord" class="btn btn--primary" type="button" :disabled="saving" @click="save">
          {{ isEdit ? '保存' : '添加' }}
        </button>
      </div>
    </div>
  </div>
</template>
