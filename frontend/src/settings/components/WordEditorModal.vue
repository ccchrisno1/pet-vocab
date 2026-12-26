<script setup>
import { computed, inject, nextTick, onBeforeUnmount, onMounted, reactive, ref } from 'vue'

import { backend, errorText, speak } from '../../shared/wails'

const props = defineProps({
  word: { type: Object, default: null },
})
const emit = defineEmits(['close', 'saved'])

const showToast = inject('toast', () => {})

const editingWord = props.word ? props.word.word : null
const isEditing = editingWord !== null

const form = reactive({
  word: props.word?.word || '',
  phonetic: props.word?.phonetic || '',
  translation: props.word?.translation || '',
  definition: props.word?.definition || '',
  forms: props.word?.forms || '',
  tags: props.word?.tags || '',
})
const activeDictTab = ref('translation')
const editingDictField = ref(null)
const lookupStatus = reactive({
  text: isEditing
    ? '编辑已有单词：点击字段右侧的铅笔即可修改。'
    : '输入英文单词后，会自动从本地 ECDICT 词库匹配词典内容。',
  kind: '',
})
const saving = ref(false)
const wordInputEl = ref(null)
const editorEl = ref(null)

let lookupTimer = null
let lookupSeq = 0

const FIELD_LABELS = {
  translation: '释义',
  definition: '英文释义',
  forms: '词形变化',
  tags: '标签',
}

const phoneticDisplay = computed(() => {
  const phonetic = form.phonetic.trim()
  return phonetic ? `/${phonetic.replace(/^\/+|\/+$/g, '')}/` : '—'
})

const dictText = computed(() => (form[activeDictTab.value] || '').trim())
const dictPlaceholder = computed(() => (
  activeDictTab.value === 'translation'
    ? '暂无释义，点击右侧铅笔填写'
    : '暂无英文释义，点击右侧铅笔填写'
))
const dictEditorPlaceholder = computed(() => (
  activeDictTab.value === 'translation'
    ? '每行一个词性及释义，例如：\nn. 善行, 好处\na. 好的, 优良的'
    : '每行一条英文释义'
))
const tags = computed(() => (form.tags || '')
  .split(/\s*[\/,，]\s*/)
  .map((tag) => tag.trim())
  .filter(Boolean))

function setLookupStatus(text, kind = '') {
  lookupStatus.text = text || ''
  lookupStatus.kind = kind
}

function resetDictFields() {
  form.phonetic = ''
  form.translation = ''
  form.definition = ''
  form.forms = ''
  form.tags = ''
}

function setActiveDictTab(tab) {
  activeDictTab.value = tab === 'definition' ? 'definition' : 'translation'
  editingDictField.value = null
}

function focusEditor() {
  nextTick(() => {
    const editor = editorEl.value
    if (!editor) return
    editor.focus()
    if (editor.tagName === 'INPUT') editor.select()
  })
}

function toggleDictField(field) {
  editingDictField.value = editingDictField.value === field ? null : field
  if (editingDictField.value) focusEditor()
}

function finishDictField() {
  editingDictField.value = null
}

function pencilTitle(field) {
  return editingDictField.value === field
    ? `完成编辑${FIELD_LABELS[field]}`
    : `编辑${FIELD_LABELS[field]}`
}

function cancelWordLookup() {
  clearTimeout(lookupTimer)
  lookupTimer = null
  lookupSeq += 1
}

function onWordInput(event) {
  if (isEditing) return
  clearTimeout(lookupTimer)
  const query = event.target.value.trim()
  const seq = ++lookupSeq
  if (!query) {
    resetDictFields()
    editingDictField.value = null
    setLookupStatus('输入英文单词后，会自动从本地 ECDICT 词库匹配词典内容。')
    return
  }
  setLookupStatus('正在本地 ECDICT 词库中查找…')
  lookupTimer = setTimeout(async () => {
    if (seq !== lookupSeq || isEditing || !backend) return
    try {
      const entry = await backend.LookupWord(query)
      if (seq !== lookupSeq) return
      if (entry && entry.word) {
        form.phonetic = entry.phonetic || ''
        form.translation = entry.translation || ''
        form.definition = entry.definition || ''
        form.forms = entry.forms || ''
        form.tags = entry.tags || ''
        editingDictField.value = null
        setLookupStatus(`已匹配本地 ECDICT 词条：${entry.word}。点击字段右侧铅笔可修改任意内容。`, 'ok')
      } else {
        resetDictFields()
        editingDictField.value = null
        setLookupStatus('本地 ECDICT 未收录这个单词，可点击铅笔手动填写。', 'warn')
      }
    } catch (error) {
      if (seq === lookupSeq) {
        setLookupStatus('查询本地 ECDICT 失败：' + errorText(error), 'error')
      }
    }
  }, 350)
}

function onWordKeydown(event) {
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

async function save() {
  if (!backend || saving.value) return
  const word = form.word.trim()
  if (!word) {
    wordInputEl.value?.focus()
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
      originalWord: editingWord === null ? '' : editingWord,
      word,
      phonetic: form.phonetic.trim(),
      translation: form.translation,
      definition: form.definition,
      forms: form.forms.trim(),
      tags: form.tags.trim(),
    })
    cancelWordLookup()
    showToast(editingWord !== null ? `已保存：${word}` : `已添加：${word}`)
    emit('saved')
  } catch (error) {
    console.warn('保存单词失败', error)
    showToast((editingWord !== null ? '保存失败：' : '添加失败：') + errorText(error), 'error')
  } finally {
    saving.value = false
  }
}

function close() {
  if (saving.value) return
  emit('close')
}

function onDocumentKeydown(event) {
  if (event.key === 'Escape') close()
}

onMounted(() => {
  document.addEventListener('keydown', onDocumentKeydown)
  nextTick(() => {
    setTimeout(() => {
      const input = wordInputEl.value
      if (!input) return
      input.focus()
      if (isEditing) input.select()
    }, 30)
  })
})

onBeforeUnmount(() => {
  document.removeEventListener('keydown', onDocumentKeydown)
  cancelWordLookup()
})
</script>

<template>
  <div id="wordModal" class="modal" role="dialog" aria-modal="true" @mousedown.self="close">
    <div class="modal__dialog modal__dialog--word">
      <div class="modal__head">
        <h3 id="wordModalTitle">{{ isEditing ? '编辑单词' : '添加单词' }}</h3>
        <button class="modal__close" type="button" aria-label="关闭" @click="close">×</button>
      </div>
      <div class="modal__body">
        <div class="word-head">
          <label class="word-head__word">
            <span class="word-head__label">单词 <em>*</em></span>
            <input
              id="newWord"
              ref="wordInputEl"
              v-model="form.word"
              type="text"
              placeholder="输入英文单词，例如 good"
              autocomplete="off"
              @input="onWordInput"
              @keydown="onWordKeydown"
            />
          </label>
          <div class="word-head__phonetic">
            <span class="word-head__label">音标</span>
            <div id="wordPhoneticArea" class="word-phonetic-area">
              <span class="word-phonetic-text">{{ phoneticDisplay }}</span>
              <button class="word-speak-btn" type="button" title="朗读单词" aria-label="朗读单词" @click="speakWord">🔊</button>
            </div>
          </div>
        </div>
        <div
          id="wordLookupStatus"
          class="word-lookup__status"
          :class="lookupStatus.kind ? `word-lookup__status--${lookupStatus.kind}` : ''"
        >{{ lookupStatus.text }}</div>
        <div class="word-tabs" role="tablist" aria-label="释义类型">
          <button
            class="word-tab"
            :class="{ 'is-active': activeDictTab === 'translation' }"
            type="button"
            role="tab"
            :aria-selected="activeDictTab === 'translation'"
            @click="setActiveDictTab('translation')"
          >释义</button>
          <button
            class="word-tab"
            :class="{ 'is-active': activeDictTab === 'definition' }"
            type="button"
            role="tab"
            :aria-selected="activeDictTab === 'definition'"
            @click="setActiveDictTab('definition')"
          >英文释义</button>
        </div>
        <div id="wordDict" class="word-dict">
          <div class="word-def-panel">
            <div class="word-def-panel__content">
              <textarea
                v-if="editingDictField === activeDictTab"
                ref="editorEl"
                v-model="form[activeDictTab]"
                class="dict-editor word-def-editor"
                :rows="activeDictTab === 'translation' ? 5 : 4"
                :placeholder="dictEditorPlaceholder"
                @keydown.esc.stop.prevent="finishDictField"
              ></textarea>
              <pre v-else-if="dictText" class="word-def-text">{{ dictText }}</pre>
              <span v-else class="dict-placeholder">{{ dictPlaceholder }}</span>
            </div>
            <button
              class="dict-pencil"
              type="button"
              :title="pencilTitle(activeDictTab)"
              :aria-label="pencilTitle(activeDictTab)"
              @click="toggleDictField(activeDictTab)"
            >{{ editingDictField === activeDictTab ? '✓' : '✎' }}</button>
          </div>

          <div class="word-section__title">词形变化</div>
          <div class="word-inline-section">
            <input
              v-if="editingDictField === 'forms'"
              ref="editorEl"
              v-model="form.forms"
              type="text"
              class="dict-editor"
              placeholder="例如：最高级：best；比较级：better"
              @keydown.enter.stop.prevent="finishDictField"
              @keydown.esc.stop.prevent="finishDictField"
            />
            <div v-else-if="form.forms.trim()" class="word-forms-text">{{ form.forms.trim() }}</div>
            <span v-else class="dict-placeholder">暂无词形变化，点击右侧铅笔填写</span>
            <button
              class="dict-pencil"
              type="button"
              :title="pencilTitle('forms')"
              :aria-label="pencilTitle('forms')"
              @click="toggleDictField('forms')"
            >{{ editingDictField === 'forms' ? '✓' : '✎' }}</button>
          </div>

          <div class="word-section__title">标签</div>
          <div class="word-inline-section">
            <input
              v-if="editingDictField === 'tags'"
              ref="editorEl"
              v-model="form.tags"
              type="text"
              class="dict-editor"
              placeholder="例如：中考 / 高考 / 雅思"
              @keydown.enter.stop.prevent="finishDictField"
              @keydown.esc.stop.prevent="finishDictField"
            />
            <div v-else-if="tags.length" class="word-tags">
              <span v-for="tag in tags" :key="tag" class="word-tag">{{ tag }}</span>
            </div>
            <span v-else class="dict-placeholder">暂无标签，点击右侧铅笔填写</span>
            <button
              class="dict-pencil"
              type="button"
              :title="pencilTitle('tags')"
              :aria-label="pencilTitle('tags')"
              @click="toggleDictField('tags')"
            >{{ editingDictField === 'tags' ? '✓' : '✎' }}</button>
          </div>
        </div>
      </div>
      <div class="modal__actions">
        <button class="btn btn--ghost" type="button" @click="close">取消</button>
        <button id="btnAddWord" class="btn btn--primary" type="button" :disabled="saving" @click="save">
          {{ isEditing ? '保存' : '添加' }}
        </button>
      </div>
    </div>
  </div>
</template>
