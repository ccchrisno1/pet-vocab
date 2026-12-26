<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref } from 'vue'

import { backend, cancelSpeech, errorText, onEvent, speak } from '../shared/wails'
import { createAvatar } from './live2d'
import { readQuiz, readResult } from './quiz'
import { emptyDict, formOf, readEntry } from './quickAdd'

const faceEl = ref(null)
const canvasEl = ref(null)
const answerEl = ref(null)
const quickWordEl = ref(null)
const quickTranslationEl = ref(null)

const petState = ref('idle')
const avatarReady = ref(false)
let avatar = null

const petClasses = computed(() => [
  `pet--${petState.value}`,
  { 'pet--live2d': avatarReady.value },
])

const emote = reactive({ visible: false, icon: '', key: 0 })
const speech = reactive({ visible: false, text: '', key: 0 })

const quiz = reactive({
  visible: false,
  word: '',
  phoneticText: '暂无音标',
  overdue: false,
  overdueTimeText: '',
  progressText: '',
  progressHidden: true,
  scopeText: '',
  placeholder: '输入中文意思，回车提交',
})

const answer = reactive({
  text: '',
  locked: false,
  composing: false,
  result: null,
  shake: false,
  disabled: false,
  submitDisabled: false,
  skipDisabled: false,
  skipText: '稍后',
})
const detail = reactive({
  prompt: false,
  box: false,
  text: '',
})

const quickAdd = reactive({
  visible: false,
  word: '',
  phoneticText: '',
  statusText: '',
  statusKind: '',
  translation: '',
  lookupLoading: false,
  saving: false,
  dict: emptyDict(),
  session: 0,
})

let emoteTimer = null
let speechTimer = null
let stateTimer = null
let shakeTimer = null
let focusTimer = null
let nextTimer = null
let dismissTimer = null
let wordFocusTimer = null
let rectTimer = null
let rectWarmups = []
let offs = []

// syncInteraction 根据测验卡和快速添加卡是否显示，切换桌宠的点击穿透。
function syncInteraction() {
  if (!backend || !backend.SetClickThrough) return Promise.resolve()
  return Promise.resolve(backend.SetClickThrough(!quiz.visible && !quickAdd.visible))
    .catch((error) => console.warn('同步桌宠交互状态失败', error))
}

// initAvatar 创建 Live2D 实例并同步当前宠物状态。
async function initAvatar() {
  const instance = await createAvatar({ canvas: canvasEl.value, host: faceEl.value })
  if (!instance) return
  avatar = instance
  avatarReady.value = true
  avatar.setState(petState.value)
}

// setPetState 切换宠物表情状态；回 idle 的计时由调用方决定。
function setPetState(state) {
  clearTimeout(stateTimer)
  stateTimer = null
  petState.value = state
  avatar?.setState(state)
}

// returnToIdleAfter 在 delay 毫秒后恢复 idle；期间状态已改变则忽略。
function returnToIdleAfter(delay, expectedState) {
  clearTimeout(stateTimer)
  stateTimer = setTimeout(() => {
    if (petState.value === expectedState) setPetState('idle')
  }, delay)
}

// showEmote 显示一个表情气泡，duration 毫秒后自动隐藏。
function showEmote(icon, duration = 1600) {
  clearTimeout(emoteTimer)
  emote.icon = icon
  emote.key += 1
  emote.visible = true
  emoteTimer = setTimeout(() => {
    emote.visible = false
  }, duration)
}

// showSpeech 显示一句气泡文字，duration 毫秒后自动隐藏。
function showSpeech(text, duration = 2200) {
  clearTimeout(speechTimer)
  speech.text = text
  speech.key += 1
  speech.visible = true
  speechTimer = setTimeout(() => {
    speech.visible = false
  }, duration)
}

// speakText 朗读单词；系统不支持或朗读失败时改用气泡提示。
function speakText(word) {
  const result = speak(word)
  if (result.ok) return
  if (result.reason === 'empty') return
  if (result.reason === 'unsupported') {
    showSpeech('当前系统不支持单词朗读', 1800)
  } else {
    showSpeech('单词朗读失败，请检查系统语音设置', 1800)
  }
}

// speakCurrentWord 朗读当前测验单词。
function speakCurrentWord() {
  speakText(quiz.word)
}

// shakeInput 触发一次输入框抖动反馈。
function shakeInput() {
  answer.shake = false
  nextTick(() => {
    answer.shake = true
    clearTimeout(shakeTimer)
    shakeTimer = setTimeout(() => {
      answer.shake = false
    }, 400)
  })
}

// notifyQuizDismissed 通知后端收起已完成的复习卡。
function notifyQuizDismissed() {
  if (backend && backend.QuizDismissed) {
    Promise.resolve(backend.QuizDismissed()).catch((error) => console.warn('收起桌宠失败', error))
  }
}

// onQuizShow 展示一张新的复习卡，并重置回答、详情和宠物状态。
function onQuizShow(payload = {}) {
  const { view, intro } = readQuiz(payload)
  cancelSpeech()
  Object.assign(quiz, view)
  quiz.visible = true

  answer.result = null
  answer.locked = false
  answer.composing = false
  answer.text = ''
  answer.disabled = false
  answer.submitDisabled = false
  answer.skipDisabled = false
  answer.skipText = '稍后'
  answer.shake = false
  detail.prompt = false
  detail.box = false
  detail.text = ''

  syncInteraction()
  setPetState('excited')
  showSpeech(intro)
  returnToIdleAfter(1600, 'excited')

  clearTimeout(focusTimer)
  focusTimer = setTimeout(() => answerEl.value?.focus(), 300)
}

// onQuizCancel 关闭当前复习卡并恢复待机状态。
function onQuizCancel() {
  cancelSpeech()
  clearTimeout(focusTimer)
  clearTimeout(nextTimer)
  quiz.visible = false
  quiz.word = ''
  answer.result = null
  answer.locked = false
  answer.disabled = false
  answer.submitDisabled = false
  answer.skipDisabled = false
  answer.skipText = '稍后'
  setPetState('idle')
  syncInteraction()
  setTimeout(notifyQuizDismissed, 250)
}

// onWordKeydown 在非输入法状态下按 Enter 提交答案。
function onWordKeydown(event) {
  if (event.key !== 'Enter') return
  if (event.isComposing || answer.composing || event.keyCode === 229) return
  event.preventDefault()
  submitAnswer()
}

// onCompositionStart 标记输入法开始组合。
function onCompositionStart() {
  answer.composing = true
}

// onCompositionEnd 标记输入法结束组合。
function onCompositionEnd() {
  answer.composing = false
}

// submitAnswer 提交当前答案；题目已变化时丢弃结果，答对进入下一题，答错显示答案和详情入口。
async function submitAnswer() {
  if (!backend || answer.locked) return

  const value = answer.text.trim()
  if (!value) {
    shakeInput()
    return
  }

  const submittedWord = quiz.word
  answer.locked = true
  answer.disabled = true
  answer.submitDisabled = true
  answer.skipDisabled = true

  let response
  try {
    response = await backend.SubmitAnswer(value)
  } catch (error) {
    console.warn('提交答案失败', error)
    answer.locked = false
    answer.disabled = false
    answer.submitDisabled = false
    answer.skipDisabled = false
    showSpeech('提交失败，请再试一次', 1800)
    return
  }

  if (quiz.word !== submittedWord) return
  const result = readResult(response)
  answer.result = result

  if (result.correct) {
    setPetState('happy')
    showEmote('👍')
    const praises = ['答对啦!', '漂亮!', '记得很牢~', '就是这么准!']
    if (result.type === 'typo') {
      showSpeech(`近似正确，标准写法是「${result.matched}」`, 2200)
    } else if (result.type === 'synonym') {
      showSpeech(`同义表达，算对啦！标准释义：${result.matched}`, 2200)
    } else {
      showSpeech(praises[Math.floor(Math.random() * praises.length)])
    }
    quiz.visible = false
    syncInteraction()
    clearTimeout(nextTimer)
    nextTimer = setTimeout(async () => {
      try {
        const hasNext = await backend.NextQuizWord()
        if (!hasNext) setTimeout(notifyQuizDismissed, 250)
      } catch (error) {
        console.warn('切换到下一个单词失败', error)
        setTimeout(notifyQuizDismissed, 250)
      }
    }, result.fuzzy ? 1900 : 1000)
    returnToIdleAfter(1800, 'happy')
    return
  }

  setPetState('sad')
  shakeInput()
  showEmote('🤔')
  showSpeech(`正确答案：${result.matched || '（暂无释义）'}`)
  detail.prompt = true
  answer.skipDisabled = false
  answer.skipText = '知道了'
}

// onSkip 跳过当前题，或在查看答案后继续下一题；没有下一题时收起桌宠。
async function onSkip() {
  if (!backend) return
  const resolved = answer.locked
  answer.skipDisabled = true

  if (!resolved) {
    let hasNext = false
    try {
      hasNext = await backend.SkipCurrent()
    } catch (error) {
      console.warn('跳过失败', error)
    }
    if (hasNext) return

    quiz.visible = false
    answer.locked = false
    answer.disabled = false
    answer.submitDisabled = false
    answer.skipDisabled = false
    answer.skipText = '稍后'
    syncInteraction()
    setPetState('idle')
    showSpeech('那下次再考你~', 1500)
    setTimeout(notifyQuizDismissed, 1600)
    return
  }

  quiz.visible = false
  answer.locked = false
  answer.disabled = false
  answer.submitDisabled = false
  answer.skipDisabled = false
  answer.skipText = '稍后'
  syncInteraction()
  setPetState('idle')
  try {
    const hasNext = await backend.NextQuizWord()
    if (!hasNext) setTimeout(notifyQuizDismissed, 250)
  } catch (error) {
    console.warn('切换到下一个单词失败', error)
    setTimeout(notifyQuizDismissed, 250)
  }
}

// showDetail 读取并显示当前单词的详细释义。
async function showDetail() {
  if (!answer.result || !backend || !backend.GetWordDetail) return
  try {
    const detail = await backend.GetWordDetail(quiz.word)
    detail.text = detail || '（暂无详细说明）'
    detail.box = true
  } catch (error) {
    console.warn('读取单词详情失败', error)
  }
}

// clearDismiss 取消快速添加卡的收起通知计时。
function clearDismiss() {
  clearTimeout(dismissTimer)
  dismissTimer = null
}

// notifyQuickDismissed 延迟通知后端快速添加卡已收起；session 改变时丢弃通知。
function notifyQuickDismissed(delay = 250) {
  const session = quickAdd.session
  clearDismiss()
  dismissTimer = setTimeout(() => {
    dismissTimer = null
    if (session !== quickAdd.session) return
    if (backend && backend.QuickAddDismissed) {
      Promise.resolve(backend.QuickAddDismissed()).catch((error) => console.warn('收起快速添加卡片失败', error))
    }
  }, delay)
}

// closeQuick 关闭并清空快速添加卡；dismissDelay 控制通知后端的延迟。
function closeQuick({ dismissDelay = 250 } = {}) {
  clearDismiss()
  clearTimeout(wordFocusTimer)
  quickAdd.session += 1
  quickAdd.lookupLoading = false
  quickAdd.saving = false
  quickAdd.visible = false
  quickAdd.word = ''
  quickAdd.translation = ''
  quickAdd.phoneticText = ''
  quickAdd.statusText = ''
  quickAdd.statusKind = ''
  notifyQuickDismissed(dismissDelay)
  syncInteraction()
  setPetState('idle')
}

// openQuick 打开快速添加卡并查询本地词典；过期查询结果会被丢弃。
async function openQuick(rawWord) {
  if (!backend) return
  const word = String(rawWord || '').trim()
  if (!word) return

  clearDismiss()
  clearTimeout(wordFocusTimer)
  quickAdd.session += 1
  const session = quickAdd.session
  quickAdd.saving = false
  quickAdd.lookupLoading = true
  quickAdd.dict = emptyDict()
  quickAdd.word = word
  quickAdd.phoneticText = '正在查词…'
  quickAdd.translation = ''
  quickAdd.statusText = '正在从本地词典查词…'
  quickAdd.statusKind = ''
  quickAdd.visible = true

  syncInteraction()
  cancelSpeech()
  setPetState('excited')
  showSpeech('已读取剪贴板，确认一下就收进单词本~', 2000)
  returnToIdleAfter(1600, 'excited')
  wordFocusTimer = setTimeout(() => {
    if (session === quickAdd.session && quickAdd.visible && quickAdd.lookupLoading) {
      quickWordEl.value?.focus()
    }
  }, 300)

  try {
    const entry = await backend.LookupWord(word)
    if (session !== quickAdd.session) return
    const view = readEntry(entry)
    if (view) {
      Object.assign(quickAdd, view)
    } else {
      quickAdd.phoneticText = '暂无音标'
      quickAdd.statusText = '本地词典未收录，可直接填写中文释义后保存。'
      quickAdd.statusKind = 'warn'
    }
  } catch (error) {
    if (session !== quickAdd.session) return
    quickAdd.phoneticText = '暂无音标'
    quickAdd.statusText = '查询本地词典失败：' + errorText(error)
    quickAdd.statusKind = 'error'
  } finally {
    if (session === quickAdd.session && quickAdd.visible) {
      quickAdd.lookupLoading = false
      await nextTick()
      quickTranslationEl.value?.focus()
    }
  }
}

// saveQuick 保存快速添加卡；成功后关闭卡片并给出反馈。
async function saveQuick() {
  if (!backend || !quickAdd.visible || quickAdd.saving || quickAdd.lookupLoading) return
  const word = quickAdd.word.trim()
  const translation = quickAdd.translation.trim()
  if (!word) {
    quickAdd.statusText = '没有可保存的单词。'
    quickAdd.statusKind = 'error'
    return
  }
  if (!translation) {
    quickAdd.statusText = '请先填写中文释义再保存。'
    quickAdd.statusKind = 'error'
    quickTranslationEl.value?.focus()
    return
  }

  quickAdd.saving = true
  quickAdd.statusText = '正在保存…'
  quickAdd.statusKind = ''
  const session = quickAdd.session
  try {
    await backend.SaveWordForm(formOf(word, translation, quickAdd.dict))
    if (session !== quickAdd.session) return
    closeQuick({ dismissDelay: 900 })
    setPetState('happy')
    showEmote('👍')
    showSpeech(`已添加 ${word}`, 1800)
    returnToIdleAfter(1800, 'happy')
  } catch (error) {
    if (session !== quickAdd.session || !quickAdd.visible) return
    quickAdd.saving = false
    quickAdd.statusText = '添加失败：' + errorText(error)
    quickAdd.statusKind = 'error'
    quickTranslationEl.value?.focus()
  }
}

// onQuickShow 处理 quickadd:show；测验进行中时要求先完成复习。
function onQuickShow(payload = {}) {
  if (quiz.visible) {
    showSpeech('先完成当前复习再添加单词~', 1800)
    if (backend && backend.QuickAddDismissed) {
      Promise.resolve(backend.QuickAddDismissed()).catch((error) => console.warn('清除快速添加状态失败', error))
    }
    return
  }
  openQuick(payload.word)
}

// onQuickKeydown 处理快速添加卡的 Esc 取消和 Enter 保存。
function onQuickKeydown(event) {
  if (event.key === 'Escape' && !event.isComposing && !quickAdd.saving) {
    event.preventDefault()
    event.stopPropagation()
    closeQuick()
    return
  }
  const editing = event.target === quickWordEl.value || event.target === quickTranslationEl.value
  if (!editing || event.key !== 'Enter' || event.isComposing || event.keyCode === 229) return
  if (event.target === quickTranslationEl.value && event.shiftKey) return
  event.preventDefault()
  saveQuick()
}

function speakQuickWord() {
  speakText(quickAdd.word.trim())
}

// onPetTap 点击宠物时给出短反馈；卡片显示中不响应。
function onPetTap() {
  if (quiz.visible || quickAdd.visible) return
  showEmote('❤️', 1000)
  showSpeech('喵~', 1200)
  setPetState('happy')
  returnToIdleAfter(1200, 'happy')
}

// onNotice 显示后端发来的通知文本。
function onNotice(text) {
  if (text) showSpeech(String(text), 2400)
}

// onContextMenu 请后端在桌宠窗口弹出原生右键菜单。
async function onContextMenu() {
  if (!backend || !backend.OpenPetContextMenu) return
  try {
    await backend.OpenPetContextMenu()
  } catch (error) {
    console.warn('打开右键菜单失败', error)
  }
}

// reportRect 把宠物实际矩形上报给后端，用于命中测试。
function reportRect() {
  if (!backend || !backend.UpdatePetRect) return
  const element = faceEl.value
  if (!element) return
  const rect = element.getBoundingClientRect()
  backend.UpdatePetRect(
    Math.round(rect.left),
    Math.round(rect.top),
    Math.round(rect.width),
    Math.round(rect.height),
  )
}

onMounted(() => {
  offs = [
    onEvent('quiz:show', onQuizShow),
    onEvent('quiz:cancel', onQuizCancel),
    onEvent('quickadd:show', onQuickShow),
    onEvent('pet:tapped', onPetTap),
    onEvent('pet:notice', onNotice),
  ]

  window.addEventListener('resize', reportRect)
  rectTimer = setInterval(reportRect, 150)
  rectWarmups = [setTimeout(reportRect, 300), setTimeout(reportRect, 1000)]
  reportRect()
  syncInteraction()
  initAvatar()
})

onBeforeUnmount(() => {
  offs.forEach((off) => off?.())
  window.removeEventListener('resize', reportRect)
  clearInterval(rectTimer)
  rectWarmups.forEach(clearTimeout)
  clearTimeout(emoteTimer)
  clearTimeout(speechTimer)
  clearTimeout(stateTimer)
  clearTimeout(shakeTimer)
  clearTimeout(focusTimer)
  clearTimeout(nextTimer)
  clearTimeout(dismissTimer)
  clearTimeout(wordFocusTimer)
  cancelSpeech()
  if (avatar) {
    try {
      avatar.destroy()
    } catch (error) {
      console.warn('销毁 Live2D 失败', error)
    }
  }
})
</script>

<template>
  <div
    id="pet"
    class="pet"
    :class="petClasses"
    title="点我互动"
    @click="onPetTap"
    @contextmenu.prevent="onContextMenu"
  >
    <div class="pet__body">
      <div id="petFace" ref="faceEl" class="pet__face">
        <canvas id="live2dCanvas" ref="canvasEl" aria-label="Live2D 桌宠"></canvas>
        <span id="petFallback" class="pet__fallback">🐱</span>
      </div>
    </div>
    <div v-if="emote.visible" :key="emote.key" class="emote">{{ emote.icon }}</div>
    <div v-if="speech.visible" :key="speech.key" class="speech">{{ speech.text }}</div>
  </div>

  <div v-show="quiz.visible" id="quizCard" class="quiz-card">
    <div class="quiz-card__head">
      <span id="quizWord" class="quiz-card__word">{{ quiz.word }}</span>
      <span id="quizProgress" class="quiz-card__progress" :class="{ hidden: quiz.progressHidden }">{{ quiz.progressText }}</span>
    </div>
    <div class="quiz-card__phonetic-line">
      <span id="quizPhonetic" class="quiz-card__phonetic">{{ quiz.phoneticText }}</span>
      <button id="btnSpeakWord" class="quiz-card__speak" type="button" aria-label="朗读单词" title="朗读单词" @click="speakCurrentWord">
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <path d="M4 9v6h4l5 4V5L8 9H4Z" />
          <path d="M16 8.5a5 5 0 0 1 0 7" />
          <path d="M18.5 6a8.5 8.5 0 0 1 0 12" />
        </svg>
      </button>
    </div>
    <div id="quizOverdue" class="quiz-card__overdue" :class="{ hidden: !quiz.overdue }">
      <strong>已过期单词</strong>
      <span id="quizOverdueTime">{{ quiz.overdueTimeText }}</span>
    </div>
    <div id="quizScope" class="quiz-card__scope" :class="{ hidden: !quiz.scopeText }">{{ quiz.scopeText }}</div>
    <input
      id="answerInput"
      ref="answerEl"
      v-model="answer.text"
      class="quiz-card__input"
      :class="{ shake: answer.shake }"
      type="text"
      :placeholder="quiz.placeholder"
      :disabled="answer.disabled"
      autocomplete="off"
      @keydown="onWordKeydown"
      @compositionstart="onCompositionStart"
      @compositionend="onCompositionEnd"
    />
    <div class="quiz-card__actions">
      <button id="btnSubmit" class="btn btn--primary" type="button" :disabled="answer.submitDisabled" @click="submitAnswer">答对了?</button>
      <button id="btnSkip" class="btn btn--ghost" type="button" :disabled="answer.skipDisabled" @click="onSkip">{{ answer.skipText }}</button>
    </div>
    <div id="detailPrompt" v-show="detail.prompt" class="detail-prompt">
      <span>要看看详细说明吗？</span>
      <button id="btnDetail" class="btn btn--tiny" type="button" @click="showDetail">看详情</button>
    </div>
    <div id="detailBox" v-show="detail.box" class="detail-box">{{ detail.text }}</div>
  </div>

  <div
    v-show="quickAdd.visible"
    id="quickAddCard"
    class="quiz-card quick-add-card"
    @keydown="onQuickKeydown"
  >
    <div class="quick-add-card__head">
      <span class="quick-add-card__title">快速添加单词</span>
    </div>
    <input
      id="quickAddWord"
      ref="quickWordEl"
      class="quiz-card__input quick-add-card__word"
      type="text"
      :value="quickAdd.word"
      :disabled="quickAdd.lookupLoading || quickAdd.saving"
      placeholder="英文单词"
      autocomplete="off"
      readonly
    />
    <div class="quiz-card__phonetic-line">
      <span id="quickAddPhonetic" class="quiz-card__phonetic">{{ quickAdd.phoneticText }}</span>
      <button
        id="btnQuickAddSpeak"
        class="quiz-card__speak"
        type="button"
        aria-label="朗读单词"
        title="朗读单词"
        :disabled="quickAdd.lookupLoading || quickAdd.saving"
        @click="speakQuickWord"
      >
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <path d="M4 9v6h4l5 4V5L8 9H4Z" />
          <path d="M16 8.5a5 5 0 0 1 0 7" />
          <path d="M18.5 6a8.5 8.5 0 0 1 0 12" />
        </svg>
      </button>
    </div>
    <div id="quickAddStatus" class="quick-add-card__status" :class="quickAdd.statusKind ? `is-${quickAdd.statusKind}` : ''">
      {{ quickAdd.statusText }}
    </div>
    <textarea
      id="quickAddTranslation"
      ref="quickTranslationEl"
      v-model="quickAdd.translation"
      class="quiz-card__input quick-add-card__translation"
      rows="3"
      :disabled="quickAdd.lookupLoading || quickAdd.saving"
      placeholder="中文释义（可修改后保存）"
    ></textarea>
    <div class="quick-add-card__hint">Enter 保存 · Shift+Enter 换行 · Esc 取消</div>
    <div class="quiz-card__actions">
      <button id="btnQuickAddSave" class="btn btn--primary" type="button" :disabled="quickAdd.lookupLoading || quickAdd.saving" @click="saveQuick">保存</button>
      <button id="btnQuickAddCancel" class="btn btn--ghost" type="button" :disabled="quickAdd.saving" @click="closeQuick()">取消</button>
    </div>
  </div>
</template>
