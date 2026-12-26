<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref } from 'vue'

import { backend, cancelSpeech, errorText, onEvent, speak } from '../shared/wails'

const LIVE2D_MODEL_URL = '/live2d/Haru/Haru.model3.json'
// 动作 / 表情名称来自模型的 .model3.json，Haru 的表情只有 F01~F08。
const LIVE2D_EXPRESSIONS = {
  idle: 'F01',
  excited: 'F06',
  happy: 'F05',
  sad: 'F04',
  sleep: 'F05',
}

const petFaceEl = ref(null)
const live2dCanvasEl = ref(null)
const answerInputEl = ref(null)
const quickAddWordEl = ref(null)
const quickAddTranslationEl = ref(null)

const petState = ref('idle')
const live2dReady = ref(false)
let live2dModel = null
let live2dApp = null

const petClasses = computed(() => [
  `pet--${petState.value}`,
  { 'pet--live2d': live2dReady.value },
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

const answerValue = ref('')
const answerLocked = ref(false)
const imeComposing = ref(false)
const lastResult = ref(null)
const answerShake = ref(false)
const answerDisabled = ref(false)
const submitDisabled = ref(false)
const skipDisabled = ref(false)
const skipText = ref('稍后')
const detailPromptVisible = ref(false)
const detailBoxVisible = ref(false)
const detailText = ref('')

const quickAdd = reactive({
  visible: false,
  word: '',
  phoneticText: '',
  statusText: '',
  statusKind: '',
  translation: '',
  lookupLoading: false,
  saving: false,
  dict: emptyQuickAddDict(),
  session: 0,
})

let emoteTimer = null
let speechTimer = null
let stateTimer = null
let answerShakeTimer = null
let focusAnswerTimer = null
let nextQuizTimer = null
let quickAddDismissTimer = null
let quickAddWordFocusTimer = null
let reportRectTimer = null
let reportWarmupTimers = []
let eventOffs = []

function emptyQuickAddDict() {
  return { phonetic: '', definition: '', forms: '', tags: '' }
}

// ===== 点击穿透控制 =====
function syncInteraction() {
  if (!backend || !backend.SetClickThrough) return Promise.resolve()
  return Promise.resolve(backend.SetClickThrough(!quiz.visible && !quickAdd.visible))
    .catch((error) => console.warn('同步桌宠交互状态失败', error))
}

// ===== Live2D 桌宠 =====
function applyLive2DState(state) {
  if (!live2dModel) return
  const expression = LIVE2D_EXPRESSIONS[state]
  if (expression) live2dModel.expression(expression)
  if (state === 'idle') live2dModel.motion('Idle')
  else if (state === 'excited' || state === 'happy' || state === 'sleep') live2dModel.motion('TapBody')
}

async function initLive2D() {
  const pixi = window.PIXI
  const live2d = pixi && pixi.live2d
  if (!live2d || !live2d.Live2DModel || !live2dCanvasEl.value || !petFaceEl.value) return
  try {
    const container = petFaceEl.value
    const width = container.clientWidth || 142
    const height = container.clientHeight || 266
    live2dApp = new pixi.Application({
      view: live2dCanvasEl.value,
      width,
      height,
      backgroundAlpha: 0,
      antialias: true,
      autoDensity: true,
      resolution: window.devicePixelRatio || 1,
    })
    const model = await live2d.Live2DModel.from(LIVE2D_MODEL_URL, { autoInteract: false })
    live2dApp.stage.addChild(model)

    // 按画布尺寸等比缩放，底部居中；模型原始尺寸是 2400 × 4500。
    const scale = Math.min(live2dApp.screen.width / model.width, live2dApp.screen.height / model.height)
    model.scale.set(scale)
    model.anchor.set(0.5, 1)
    model.x = live2dApp.screen.width / 2
    model.y = live2dApp.screen.height

    live2dModel = model
    live2dReady.value = true
    applyLive2DState(petState.value)
  } catch (error) {
    console.warn('Live2D 加载失败，继续使用 emoji 兜底', error)
  }
}

function setPetState(state) {
  clearTimeout(stateTimer)
  stateTimer = null
  petState.value = state
  applyLive2DState(state)
}

function returnToIdleAfter(delay, expectedState) {
  clearTimeout(stateTimer)
  stateTimer = setTimeout(() => {
    if (petState.value === expectedState) setPetState('idle')
  }, delay)
}

function showEmote(icon, duration = 1600) {
  clearTimeout(emoteTimer)
  emote.icon = icon
  emote.key += 1
  emote.visible = true
  emoteTimer = setTimeout(() => {
    emote.visible = false
  }, duration)
}

function showSpeech(text, duration = 2200) {
  clearTimeout(speechTimer)
  speech.text = text
  speech.key += 1
  speech.visible = true
  speechTimer = setTimeout(() => {
    speech.visible = false
  }, duration)
}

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

function speakCurrentWord() {
  speakText(quiz.word)
}

function isCorrectResult(result) {
  // 后端返回小写 JSON 字段；保留大写兜底，防止字段大小写变化再次导致误判。
  return result.correct === true || result.Correct === true
}

function matchedAnswer(result) {
  return result.matched ?? result.Matched ?? ''
}

function shakeInput() {
  answerShake.value = false
  nextTick(() => {
    answerShake.value = true
    clearTimeout(answerShakeTimer)
    answerShakeTimer = setTimeout(() => {
      answerShake.value = false
    }, 400)
  })
}

function notifyQuizDismissed() {
  if (backend && backend.QuizDismissed) {
    Promise.resolve(backend.QuizDismissed()).catch((error) => console.warn('收起桌宠失败', error))
  }
}

// ===== 到点抽查：后端推送 quiz:show =====
function onQuizShow(payload = {}) {
  const phonetic = String(payload.phonetic || '').trim().replace(/^\/+|\/+$/g, '')
  const scope = payload.scope ? String(payload.scope) : ''
  const groupIndex = Number(payload.index) || 1
  const groupTotal = Number(payload.total) || 1
  const promptIndex = Number(payload.promptIndex) || 1
  const promptTotal = Number(payload.promptTotal) || 1
  const overdue = payload.overdue === true

  cancelSpeech()
  quiz.word = payload.word
  quiz.phoneticText = phonetic ? `/${phonetic}/` : '暂无音标'
  quiz.overdue = overdue
  quiz.overdueTimeText = overdue ? `已过期 ${payload.overdueText || '不到 1 分钟'}` : ''
  quiz.progressText = groupTotal > 1 ? `第 ${groupIndex} / ${groupTotal} 个` : ''
  quiz.progressHidden = groupTotal <= 1
  quiz.scopeText = scope
    ? `只考：${scope}${promptTotal > 1 ? `（词性 ${promptIndex}/${promptTotal}）` : ''}`
    : ''
  quiz.placeholder = scope ? `输入${scope}含义，回车提交` : '输入中文意思，回车提交'
  quiz.visible = true

  lastResult.value = null
  answerLocked.value = false
  imeComposing.value = false
  answerValue.value = ''
  answerDisabled.value = false
  submitDisabled.value = false
  skipDisabled.value = false
  skipText.value = '稍后'
  answerShake.value = false
  detailPromptVisible.value = false
  detailBoxVisible.value = false
  detailText.value = ''

  syncInteraction()
  setPetState('excited')
  if (overdue) {
    showSpeech('这些单词已经过期了，先补复习吧~')
  } else if (scope) {
    showSpeech(`请说出它的${scope}含义~`)
  } else if (groupTotal > 1) {
    showSpeech(`一组 ${groupTotal} 个单词，第 ${groupIndex} 个~`)
  } else {
    showSpeech('考你一个词~')
  }
  returnToIdleAfter(1600, 'excited')

  clearTimeout(focusAnswerTimer)
  focusAnswerTimer = setTimeout(() => answerInputEl.value?.focus(), 300)
}

function onQuizCancel() {
  cancelSpeech()
  clearTimeout(focusAnswerTimer)
  clearTimeout(nextQuizTimer)
  quiz.visible = false
  quiz.word = ''
  lastResult.value = null
  answerLocked.value = false
  answerDisabled.value = false
  submitDisabled.value = false
  skipDisabled.value = false
  skipText.value = '稍后'
  setPetState('idle')
  syncInteraction()
  setTimeout(notifyQuizDismissed, 250)
}

function onWordKeydown(event) {
  if (event.key !== 'Enter') return
  if (event.isComposing || imeComposing.value || event.keyCode === 229) return
  event.preventDefault()
  submitAnswer()
}

function onCompositionStart() {
  imeComposing.value = true
}

function onCompositionEnd() {
  imeComposing.value = false
}

async function submitAnswer() {
  if (!backend || answerLocked.value) return

  const value = answerValue.value.trim()
  if (!value) {
    shakeInput()
    return
  }

  const submittedWord = quiz.word
  answerLocked.value = true
  answerDisabled.value = true
  submitDisabled.value = true
  skipDisabled.value = true

  let result
  try {
    result = await backend.SubmitAnswer(value)
  } catch (error) {
    console.warn('提交答案失败', error)
    answerLocked.value = false
    answerDisabled.value = false
    submitDisabled.value = false
    skipDisabled.value = false
    showSpeech('提交失败，请再试一次', 1800)
    return
  }

  // 提交期间如果已经切到下一题，丢弃这次旧结果。
  if (quiz.word !== submittedWord) return
  lastResult.value = result

  if (isCorrectResult(result)) {
    setPetState('happy')
    showEmote('👍')
    const matchType = result.matchType ?? result.MatchType ?? ''
    const isFuzzyMatch = matchType === 'typo' || matchType === 'synonym'
    const praises = ['答对啦!', '漂亮!', '记得很牢~', '就是这么准!']
    if (matchType === 'typo') {
      showSpeech(`近似正确，标准写法是「${matchedAnswer(result)}」`, 2200)
    } else if (matchType === 'synonym') {
      showSpeech(`同义表达，算对啦！标准释义：${matchedAnswer(result)}`, 2200)
    } else {
      showSpeech(praises[Math.floor(Math.random() * praises.length)])
    }
    quiz.visible = false
    syncInteraction()
    clearTimeout(nextQuizTimer)
    nextQuizTimer = setTimeout(async () => {
      try {
        const hasNext = await backend.NextQuizWord()
        if (!hasNext) setTimeout(notifyQuizDismissed, 250)
      } catch (error) {
        console.warn('切换到下一个单词失败', error)
        setTimeout(notifyQuizDismissed, 250)
      }
    }, isFuzzyMatch ? 1900 : 1000)
    returnToIdleAfter(1800, 'happy')
    return
  }

  setPetState('sad')
  shakeInput()
  showEmote('🤔')
  showSpeech(`正确答案：${matchedAnswer(result) || '（暂无释义）'}`)
  detailPromptVisible.value = true
  skipDisabled.value = false
  skipText.value = '知道了'
}

async function onSkip() {
  if (!backend) return
  const resolved = answerLocked.value
  skipDisabled.value = true

  if (!resolved) {
    let hasNext = false
    try {
      hasNext = await backend.SkipCurrent()
    } catch (error) {
      console.warn('跳过失败', error)
    }
    if (hasNext) return

    quiz.visible = false
    answerLocked.value = false
    answerDisabled.value = false
    submitDisabled.value = false
    skipDisabled.value = false
    skipText.value = '稍后'
    syncInteraction()
    setPetState('idle')
    showSpeech('那下次再考你~', 1500)
    setTimeout(notifyQuizDismissed, 1600)
    return
  }

  // 已看到答错的正确答案：收起当前卡，继续组内下一个单词。
  quiz.visible = false
  answerLocked.value = false
  answerDisabled.value = false
  submitDisabled.value = false
  skipDisabled.value = false
  skipText.value = '稍后'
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

async function showDetail() {
  if (!lastResult.value || !backend || !backend.GetWordDetail) return
  try {
    const detail = await backend.GetWordDetail(quiz.word)
    detailText.value = detail || '（暂无详细说明）'
    detailBoxVisible.value = true
  } catch (error) {
    console.warn('读取单词详情失败', error)
  }
}

// ===== 全局快捷键：剪贴板快速添加单词 =====
function clearQuickAddDismissTimer() {
  clearTimeout(quickAddDismissTimer)
  quickAddDismissTimer = null
}

function notifyQuickAddDismissed(delay = 250) {
  const session = quickAdd.session
  clearQuickAddDismissTimer()
  quickAddDismissTimer = setTimeout(() => {
    quickAddDismissTimer = null
    if (session !== quickAdd.session) return
    if (backend && backend.QuickAddDismissed) {
      Promise.resolve(backend.QuickAddDismissed()).catch((error) => console.warn('收起快速添加卡片失败', error))
    }
  }, delay)
}

function closeQuickAdd({ dismissDelay = 250 } = {}) {
  clearQuickAddDismissTimer()
  clearTimeout(quickAddWordFocusTimer)
  quickAdd.session += 1
  quickAdd.lookupLoading = false
  quickAdd.saving = false
  quickAdd.visible = false
  quickAdd.word = ''
  quickAdd.translation = ''
  quickAdd.phoneticText = ''
  quickAdd.statusText = ''
  quickAdd.statusKind = ''
  notifyQuickAddDismissed(dismissDelay)
  syncInteraction()
  setPetState('idle')
}

async function openQuickAdd(rawWord) {
  if (!backend) return
  const word = String(rawWord || '').trim()
  if (!word) return

  clearQuickAddDismissTimer()
  clearTimeout(quickAddWordFocusTimer)
  quickAdd.session += 1
  const session = quickAdd.session
  quickAdd.saving = false
  quickAdd.lookupLoading = true
  quickAdd.dict = emptyQuickAddDict()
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
  quickAddWordFocusTimer = setTimeout(() => {
    // 查词较慢时先让单词输入框保持可见；查词完成后会改为聚焦中文释义输入框。
    if (session === quickAdd.session && quickAdd.visible && quickAdd.lookupLoading) {
      quickAddWordEl.value?.focus()
    }
  }, 300)

  try {
    const entry = await backend.LookupWord(word)
    if (session !== quickAdd.session) return
    if (entry && entry.word) {
      quickAdd.word = entry.word
      const phonetic = String(entry.phonetic || '').trim().replace(/^\/+|\/+$/g, '')
      quickAdd.phoneticText = phonetic ? `/${phonetic}/` : '暂无音标'
      quickAdd.translation = entry.translation || ''
      quickAdd.dict = {
        phonetic: entry.phonetic || '',
        definition: entry.definition || '',
        forms: entry.forms || '',
        tags: entry.tags || '',
      }
      if ((entry.translation || '').trim()) {
        quickAdd.statusText = '已从本地词典填充，可按 Enter 保存。'
        quickAdd.statusKind = 'ok'
      } else {
        quickAdd.statusText = '已匹配词条，请补充中文释义后保存。'
        quickAdd.statusKind = 'warn'
      }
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
      quickAddTranslationEl.value?.focus()
    }
  }
}

async function saveQuickAdd() {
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
    quickAddTranslationEl.value?.focus()
    return
  }

  quickAdd.saving = true
  quickAdd.statusText = '正在保存…'
  quickAdd.statusKind = ''
  const session = quickAdd.session
  try {
    await backend.SaveWordForm({
      originalWord: '',
      word,
      phonetic: quickAdd.dict.phonetic,
      translation,
      definition: quickAdd.dict.definition,
      forms: quickAdd.dict.forms,
      tags: quickAdd.dict.tags,
    })
    if (session !== quickAdd.session) return
    closeQuickAdd({ dismissDelay: 900 })
    setPetState('happy')
    showEmote('👍')
    showSpeech(`已添加 ${word}`, 1800)
    returnToIdleAfter(1800, 'happy')
  } catch (error) {
    if (session !== quickAdd.session || !quickAdd.visible) return
    quickAdd.saving = false
    quickAdd.statusText = '添加失败：' + errorText(error)
    quickAdd.statusKind = 'error'
    quickAddTranslationEl.value?.focus()
  }
}

function onQuickAddShow(payload = {}) {
  if (quiz.visible) {
    showSpeech('先完成当前复习再添加单词~', 1800)
    if (backend && backend.QuickAddDismissed) {
      Promise.resolve(backend.QuickAddDismissed()).catch((error) => console.warn('清除快速添加状态失败', error))
    }
    return
  }
  openQuickAdd(payload.word)
}

function onQuickAddKeydown(event) {
  if (event.key === 'Escape' && !event.isComposing && !quickAdd.saving) {
    event.preventDefault()
    event.stopPropagation()
    closeQuickAdd()
    return
  }
  const editing = event.target === quickAddWordEl.value || event.target === quickAddTranslationEl.value
  if (!editing || event.key !== 'Enter' || event.isComposing || event.keyCode === 229) return
  if (event.target === quickAddTranslationEl.value && event.shiftKey) return
  event.preventDefault()
  saveQuickAdd()
}

function speakQuickAddWord() {
  speakText(quickAdd.word.trim())
}

// ===== 宠物互动 =====
function doPetTapped() {
  if (quiz.visible || quickAdd.visible) return
  showEmote('❤️', 1000)
  showSpeech('喵~', 1200)
  setPetState('happy')
  returnToIdleAfter(1200, 'happy')
}

function onPetNotice(text) {
  if (text) showSpeech(String(text), 2400)
}

async function openPetContextMenu() {
  if (!backend || !backend.OpenPetContextMenu) return
  try {
    await backend.OpenPetContextMenu()
  } catch (error) {
    console.warn('打开右键菜单失败', error)
  }
}

// 实时上报宠物矩形给 Go（命中测试热区）。
function reportPetRect() {
  if (!backend || !backend.UpdatePetRect) return
  const element = petFaceEl.value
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
  eventOffs = [
    onEvent('quiz:show', onQuizShow),
    onEvent('quiz:cancel', onQuizCancel),
    onEvent('quickadd:show', onQuickAddShow),
    onEvent('pet:tapped', doPetTapped),
    onEvent('pet:notice', onPetNotice),
  ]

  window.addEventListener('resize', reportPetRect)
  reportRectTimer = setInterval(reportPetRect, 150)
  reportWarmupTimers = [setTimeout(reportPetRect, 300), setTimeout(reportPetRect, 1000)]
  reportPetRect()
  syncInteraction()
  initLive2D()
})

onBeforeUnmount(() => {
  eventOffs.forEach((off) => off?.())
  window.removeEventListener('resize', reportPetRect)
  clearInterval(reportRectTimer)
  reportWarmupTimers.forEach(clearTimeout)
  clearTimeout(emoteTimer)
  clearTimeout(speechTimer)
  clearTimeout(stateTimer)
  clearTimeout(answerShakeTimer)
  clearTimeout(focusAnswerTimer)
  clearTimeout(nextQuizTimer)
  clearTimeout(quickAddDismissTimer)
  clearTimeout(quickAddWordFocusTimer)
  cancelSpeech()
  if (live2dApp) {
    try {
      live2dApp.destroy(true)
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
    @click="doPetTapped"
    @contextmenu.prevent="openPetContextMenu"
  >
    <div class="pet__body">
      <div id="petFace" ref="petFaceEl" class="pet__face">
        <canvas id="live2dCanvas" ref="live2dCanvasEl" aria-label="Live2D 桌宠"></canvas>
        <span id="petFallback" class="pet__fallback">🐱</span>
      </div>
    </div>
    <div v-if="emote.visible" :key="emote.key" class="emote">{{ emote.icon }}</div>
    <div v-if="speech.visible" :key="speech.key" class="speech">{{ speech.text }}</div>
  </div>

  <!-- 测验卡：到点从宠物旁弹出 -->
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
      ref="answerInputEl"
      v-model="answerValue"
      class="quiz-card__input"
      :class="{ shake: answerShake }"
      type="text"
      :placeholder="quiz.placeholder"
      :disabled="answerDisabled"
      autocomplete="off"
      @keydown="onWordKeydown"
      @compositionstart="onCompositionStart"
      @compositionend="onCompositionEnd"
    />
    <div class="quiz-card__actions">
      <button id="btnSubmit" class="btn btn--primary" type="button" :disabled="submitDisabled" @click="submitAnswer">答对了?</button>
      <button id="btnSkip" class="btn btn--ghost" type="button" :disabled="skipDisabled" @click="onSkip">{{ skipText }}</button>
    </div>
    <div id="detailPrompt" v-show="detailPromptVisible" class="detail-prompt">
      <span>要看看详细说明吗？</span>
      <button id="btnDetail" class="btn btn--tiny" type="button" @click="showDetail">看详情</button>
    </div>
    <div id="detailBox" v-show="detailBoxVisible" class="detail-box">{{ detailText }}</div>
  </div>

  <!-- 快速添加：全局快捷键读取剪贴板后弹出 -->
  <div
    v-show="quickAdd.visible"
    id="quickAddCard"
    class="quiz-card quick-add-card"
    @keydown="onQuickAddKeydown"
  >
    <div class="quick-add-card__head">
      <span class="quick-add-card__title">快速添加单词</span>
    </div>
    <input
      id="quickAddWord"
      ref="quickAddWordEl"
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
        @click="speakQuickAddWord"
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
      ref="quickAddTranslationEl"
      v-model="quickAdd.translation"
      class="quiz-card__input quick-add-card__translation"
      rows="3"
      :disabled="quickAdd.lookupLoading || quickAdd.saving"
      placeholder="中文释义（可修改后保存）"
    ></textarea>
    <div class="quick-add-card__hint">Enter 保存 · Shift+Enter 换行 · Esc 取消</div>
    <div class="quiz-card__actions">
      <button id="btnQuickAddSave" class="btn btn--primary" type="button" :disabled="quickAdd.lookupLoading || quickAdd.saving" @click="saveQuickAdd">保存</button>
      <button id="btnQuickAddCancel" class="btn btn--ghost" type="button" :disabled="quickAdd.saving" @click="closeQuickAdd()">取消</button>
    </div>
  </div>
</template>
