// ===== wordling 桌宠窗口逻辑 =====
// 只负责：桌宠/测验卡、判分交互、点击穿透、拖拽命中区域、打开独立设置窗口。
// 设置页在另一个进程/窗口里，见 settings/settings.js。

const { EventsOn } = window.runtime || {};
const backend = window.go?.main?.App;

// --- DOM ---
const pet         = document.getElementById('pet');
const emote       = document.getElementById('emote');
const speech      = document.getElementById('speech');
const quizCard    = document.getElementById('quizCard');
const quizWord    = document.getElementById('quizWord');
const quizPhonetic= document.getElementById('quizPhonetic');
const quizOverdue = document.getElementById('quizOverdue');
const quizOverdueTime = document.getElementById('quizOverdueTime');
const btnSpeakWord= document.getElementById('btnSpeakWord');
const quizProgress= document.getElementById('quizProgress');
const quizScope   = document.getElementById('quizScope');
const answerInput = document.getElementById('answerInput');
const btnSubmit   = document.getElementById('btnSubmit');
const btnSkip     = document.getElementById('btnSkip');
const detailPrompt= document.getElementById('detailPrompt');
const detailBox   = document.getElementById('detailBox');
const btnDetail   = document.getElementById('btnDetail');
const live2dCanvas = document.getElementById('live2dCanvas');
const quickAddCard = document.getElementById('quickAddCard');
const quickAddWord = document.getElementById('quickAddWord');
const quickAddPhonetic = document.getElementById('quickAddPhonetic');
const quickAddStatus = document.getElementById('quickAddStatus');
const quickAddTranslation = document.getElementById('quickAddTranslation');
const btnQuickAddSave = document.getElementById('btnQuickAddSave');
const btnQuickAddCancel = document.getElementById('btnQuickAddCancel');
const btnQuickAddSpeak = document.getElementById('btnQuickAddSpeak');

let currentWord = '';
let groupIndex  = 1;
let groupTotal  = 1;
let lastResult  = null;
let answerLocked = false; // 当前卡已判分或正在提交，防止重复提交
let imeComposing = false; // 中文输入法正在选词
let live2dModel = null;
let quickAddSession = 0;
let quickAddLookupLoading = false;
let quickAddSaving = false;
let quickAddDict = { phonetic: '', definition: '', forms: '', tags: '' };
let quickAddDismissTimer = null;

// ===== 点击穿透控制 =====
// 闲置且没有测验卡时：开启「宠物热区可点可拖 + 透明区穿透」；
// 弹测验卡时：整窗可交互。设置窗口是独立进程，不会再受这里影响。
function setThrough(enabled) {
  if (backend && backend.SetClickThrough) {
    return backend.SetClickThrough(enabled);
  }
  return Promise.resolve();
}

function isQuizOpen() { return !quizCard.classList.contains('hidden'); }
function isQuickAddOpen() { return !quickAddCard.classList.contains('hidden'); }
function syncInteraction() {
  return setThrough(!isQuizOpen() && !isQuickAddOpen());
}

// ===== Live2D 桌宠 =====
const LIVE2D_MODEL_URL = '/live2d/Haru/Haru.model3.json';
// 动作 / 表情名称来自模型的 .model3.json，Haru 的表情只有 F01~F08。
const LIVE2D_EXPRESSIONS = {
  idle: 'F01',
  excited: 'F06',
  happy: 'F05',
  sad: 'F04',
  sleep: 'F05',
};

function applyLive2DState(state) {
  if (!live2dModel) return;
  const expression = LIVE2D_EXPRESSIONS[state];
  if (expression) live2dModel.expression(expression);
  if (state === 'idle') live2dModel.motion('Idle');
  else if (state === 'excited' || state === 'happy' || state === 'sleep') live2dModel.motion('TapBody');
}

async function initLive2D() {
  const live2d = window.PIXI && window.PIXI.live2d;
  if (!live2d || !live2d.Live2DModel || !live2dCanvas) return;
  try {
    const container = document.getElementById('petFace');
    const width = container.clientWidth || 142;
    const height = container.clientHeight || 266;
    const app = new PIXI.Application({
      view: live2dCanvas,
      width,
      height,
      backgroundAlpha: 0,
      antialias: true,
      autoDensity: true,
      resolution: window.devicePixelRatio || 1,
    });
    const model = await live2d.Live2DModel.from(LIVE2D_MODEL_URL, { autoInteract: false });
    app.stage.addChild(model);

    // 按画布尺寸等比缩放，底部居中；模型原始尺寸是 2400 × 4500。
    const scale = Math.min(app.screen.width / model.width, app.screen.height / model.height);
    model.scale.set(scale);
    model.anchor.set(0.5, 1);
    model.x = app.screen.width / 2;
    model.y = app.screen.height;

    live2dModel = model;
    pet.classList.add('pet--live2d');

    const currentState = ['excited', 'happy', 'sad', 'sleep']
      .find((state) => pet.classList.contains('pet--' + state)) || 'idle';
    applyLive2DState(currentState);
  } catch (err) {
    console.warn('Live2D 加载失败，继续使用 emoji 兜底', err);
  }
}

// ===== 情感动画状态机 =====
function setPetState(state) {
  pet.classList.remove('pet--idle','pet--excited','pet--happy','pet--sad','pet--sleep');
  pet.classList.add('pet--' + state);
  applyLive2DState(state);
}

function showEmote(icon, duration = 1600) {
  emote.textContent = icon;
  emote.classList.remove('hidden');
  // 重新触发弹出动画
  emote.style.animation = 'none';
  emote.offsetHeight; // reflow
  emote.style.animation = '';
  setTimeout(() => emote.classList.add('hidden'), duration);
}

function showSpeech(text, duration = 2200) {
  speech.textContent = text;
  speech.classList.remove('hidden');
  setTimeout(() => speech.classList.add('hidden'), duration);
}

function cancelPronunciation() {
  if (!('speechSynthesis' in window) || !window.speechSynthesis) return;
  try { window.speechSynthesis.cancel(); } catch (err) { console.warn('停止读音失败', err); }
}

function speakWord(word) {
  if (!word) return;
  if (!('speechSynthesis' in window) || typeof window.SpeechSynthesisUtterance !== 'function') {
    showSpeech('当前系统不支持单词朗读', 1800);
    return;
  }
  try {
    window.speechSynthesis.cancel();
    const utterance = new window.SpeechSynthesisUtterance(word);
    utterance.lang = 'en-US';
    utterance.rate = 0.9;
    window.speechSynthesis.speak(utterance);
  } catch (err) {
    console.warn('朗读单词失败', err);
    showSpeech('单词朗读失败，请检查系统语音设置', 1800);
  }
}

// ===== 全局快捷键：剪贴板快速添加单词 =====
function quickAddErrorText(err) {
  if (!err) return '未知错误';
  if (typeof err === 'string') return err;
  return err.message || String(err);
}

function emptyQuickAddDict() {
  return { phonetic: '', definition: '', forms: '', tags: '' };
}

function setQuickAddStatus(text, kind = '') {
  quickAddStatus.textContent = text || '';
  quickAddStatus.className = 'quick-add-card__status' + (kind ? ' is-' + kind : '');
}

function setQuickAddControlsDisabled(disabled) {
  [quickAddWord, quickAddTranslation, btnQuickAddSave, btnQuickAddSpeak].forEach((el) => {
    el.disabled = disabled;
  });
}

function clearQuickAddDismissTimer() {
  if (quickAddDismissTimer !== null) {
    clearTimeout(quickAddDismissTimer);
    quickAddDismissTimer = null;
  }
}

function notifyQuickAddDismissed(delay = 250) {
  const session = quickAddSession;
  clearQuickAddDismissTimer();
  quickAddDismissTimer = setTimeout(() => {
    quickAddDismissTimer = null;
    if (session !== quickAddSession) return;
    if (backend && backend.QuickAddDismissed) {
      Promise.resolve(backend.QuickAddDismissed()).catch((err) => console.warn('收起快速添加卡片失败', err));
    }
  }, delay);
}

function closeQuickAdd({ dismissDelay = 250 } = {}) {
  quickAddSession++;
  quickAddLookupLoading = false;
  quickAddSaving = false;
  quickAddCard.classList.add('hidden');
  quickAddWord.value = '';
  quickAddTranslation.value = '';
  quickAddPhonetic.textContent = '';
  setQuickAddStatus('');
  notifyQuickAddDismissed(dismissDelay);
  syncInteraction();
  setPetState('idle');
}

async function openQuickAdd(rawWord) {
  if (!backend) return;
  const word = String(rawWord || '').trim();
  if (!word) return;

  clearQuickAddDismissTimer();
  const session = ++quickAddSession;
  quickAddSaving = false;
  quickAddLookupLoading = true;
  quickAddDict = emptyQuickAddDict();
  quickAddWord.value = word;
  quickAddPhonetic.textContent = '正在查词…';
  quickAddTranslation.value = '';
  setQuickAddControlsDisabled(true);
  btnQuickAddCancel.disabled = false;
  setQuickAddStatus('正在从本地词典查词…');
  quickAddCard.classList.remove('hidden');
  syncInteraction();
  cancelPronunciation();
  setPetState('excited');
  showSpeech('已读取剪贴板，确认一下就收进单词本~', 2000);
  setTimeout(() => {
    if (session === quickAddSession && isQuickAddOpen() && pet.classList.contains('pet--excited')) {
      setPetState('idle');
    }
  }, 1600);
  setTimeout(() => {
    // 查词较慢时先让单词输入框保持可见；查词完成后会改为聚焦中文释义输入框。
    if (session === quickAddSession && isQuickAddOpen() && quickAddLookupLoading) {
      quickAddWord.focus();
    }
  }, 300);

  try {
    const entry = await backend.LookupWord(word);
    if (session !== quickAddSession) return;
    if (entry && entry.word) {
      quickAddWord.value = entry.word;
      const phonetic = String(entry.phonetic || '').trim().replace(/^\/+|\/+$/g, '');
      quickAddPhonetic.textContent = phonetic ? `/${phonetic}/` : '暂无音标';
      quickAddTranslation.value = entry.translation || '';
      quickAddDict = {
        phonetic: entry.phonetic || '',
        definition: entry.definition || '',
        forms: entry.forms || '',
        tags: entry.tags || '',
      };
      if ((entry.translation || '').trim()) {
        setQuickAddStatus('已从本地词典填充，可按 Enter 保存。', 'ok');
      } else {
        setQuickAddStatus('已匹配词条，请补充中文释义后保存。', 'warn');
      }
    } else {
      quickAddPhonetic.textContent = '暂无音标';
      setQuickAddStatus('本地词典未收录，可直接填写中文释义后保存。', 'warn');
    }
  } catch (err) {
    if (session !== quickAddSession) return;
    quickAddPhonetic.textContent = '暂无音标';
    setQuickAddStatus('查询本地词典失败：' + quickAddErrorText(err), 'error');
  } finally {
    if (session === quickAddSession && isQuickAddOpen()) {
      quickAddLookupLoading = false;
      setQuickAddControlsDisabled(false);
      quickAddTranslation.focus();
    }
  }
}

async function saveQuickAdd() {
  if (!backend || !isQuickAddOpen() || quickAddSaving || quickAddLookupLoading) return;
  const word = quickAddWord.value.trim();
  const translation = quickAddTranslation.value.trim();
  if (!word) {
    setQuickAddStatus('没有可保存的单词。', 'error');
    return;
  }
  if (!translation) {
    setQuickAddStatus('请先填写中文释义再保存。', 'error');
    quickAddTranslation.focus();
    return;
  }

  quickAddSaving = true;
  setQuickAddControlsDisabled(true);
  btnQuickAddCancel.disabled = true;
  setQuickAddStatus('正在保存…');
  const session = quickAddSession;
  try {
    await backend.SaveWordForm({
      originalWord: '',
      word,
      phonetic: quickAddDict.phonetic,
      translation,
      definition: quickAddDict.definition,
      forms: quickAddDict.forms,
      tags: quickAddDict.tags,
    });
    if (session !== quickAddSession) return;
    closeQuickAdd({ dismissDelay: 900 });
    setPetState('happy');
    showEmote('👍');
    showSpeech(`已添加 ${word}`, 1800);
    setTimeout(() => {
      if (!isQuizOpen() && !isQuickAddOpen() && pet.classList.contains('pet--happy')) setPetState('idle');
    }, 1800);
  } catch (err) {
    if (session !== quickAddSession || !isQuickAddOpen()) return;
    quickAddSaving = false;
    setQuickAddControlsDisabled(false);
    btnQuickAddCancel.disabled = false;
    setQuickAddStatus('添加失败：' + quickAddErrorText(err), 'error');
    quickAddTranslation.focus();
  }
}

function shakeInput() {
  answerInput.classList.remove('shake');
  void answerInput.offsetWidth; // reflow，让动画可以重复播放
  answerInput.classList.add('shake');
}

function isCorrectResult(result) {
  // 后端返回小写 JSON 字段；保留大写兜底，防止字段大小写变化再次导致误判。
  return result.correct === true || result.Correct === true;
}

function matchedAnswer(result) {
  return result.matched ?? result.Matched ?? '';
}

// 测验卡收起后通知后端：解除测验保持，必要时缩回所吸附的边缘。
function notifyQuizDismissed() {
  if (backend && backend.QuizDismissed) {
    Promise.resolve(backend.QuizDismissed()).catch((err) => console.warn('收起桌宠失败', err));
  }
}

// ===== 到点抽查：后端推送 quiz:show =====
EventsOn && EventsOn('quiz:show', (payload) => {
  currentWord = payload.word;
  cancelPronunciation();
  groupIndex = Number(payload.index) || 1;
  groupTotal = Number(payload.total) || 1;
  const promptIndex = Number(payload.promptIndex) || 1;
  const promptTotal = Number(payload.promptTotal) || 1;
  lastResult = null;
  answerLocked = false;
  imeComposing = false;
  const scope = payload.scope ? String(payload.scope) : '';
  const phonetic = String(payload.phonetic || '').trim().replace(/^\/+|\/+$/g, '');
  const overdue = payload.overdue === true;

  // 宠物兴奋跳出来
  setPetState('excited');
  if (overdue) {
    showSpeech(`这些单词已经过期了，先补复习吧~`);
  } else {
    showSpeech(scope ? `请说出它的${scope}含义~` : (groupTotal > 1 ? `一组 ${groupTotal} 个单词，第 ${groupIndex} 个~` : '考你一个词~'));
  }
  // 填卡并展示
  quizWord.textContent = payload.word;
  quizPhonetic.textContent = phonetic ? `/${phonetic}/` : '暂无音标';
  quizPhonetic.classList.remove('hidden');
  quizOverdue.classList.toggle('hidden', !overdue);
  quizOverdueTime.textContent = overdue ? `已过期 ${payload.overdueText || '不到 1 分钟'}` : '';
  quizProgress.textContent = groupTotal > 1 ? `第 ${groupIndex} / ${groupTotal} 个` : '';
  quizProgress.classList.toggle('hidden', groupTotal <= 1);
  quizScope.textContent = scope
    ? `只考：${scope}${promptTotal > 1 ? `（词性 ${promptIndex}/${promptTotal}）` : ''}`
    : '';
  quizScope.classList.toggle('hidden', !scope);
  answerInput.placeholder = scope ? `输入${scope}含义，回车提交` : '输入中文意思，回车提交';
  quizCard.classList.remove('hidden');
  // 弹卡期间必须可交互 → 关闭穿透
  syncInteraction();
  detailPrompt.classList.add('hidden');
  detailBox.classList.add('hidden');
  detailBox.textContent = '';
  answerInput.value = '';
  answerInput.disabled = false;
  btnSubmit.disabled = false;
  btnSkip.disabled = false;
  btnSkip.textContent = '稍后';
  answerInput.classList.remove('shake');
  setTimeout(() => answerInput.focus(), 300);
  // 兴奋态几秒后回闲置
  setTimeout(() => {
    if (pet.classList.contains('pet--excited')) setPetState('idle');
  }, 1600);
});

// 当前正在抽查的词被删除时，后端通知收起测验卡
EventsOn && EventsOn('quiz:cancel', () => {
  cancelPronunciation();
  quizCard.classList.add('hidden');
  currentWord = '';
  lastResult = null;
  answerLocked = false;
  setPetState('idle');
  syncInteraction();
  setTimeout(notifyQuizDismissed, 250);
});

// 全局快捷键读取剪贴板后，后端推送 quickadd:show；卡片内自动查词并允许修改释义。
EventsOn && EventsOn('quickadd:show', (payload) => {
  if (isQuizOpen()) {
    showSpeech('先完成当前复习再添加单词~', 1800);
    if (backend && backend.QuickAddDismissed) {
      Promise.resolve(backend.QuickAddDismissed()).catch((err) => console.warn('清除快速添加状态失败', err));
    }
    return;
  }
  openQuickAdd(payload && payload.word);
});

// ===== 提交答案 =====
async function submitAnswer() {
  if (answerLocked) return; // 已判分 / 正在提交，忽略重复回车和点击

  const val = answerInput.value.trim();
  if (!val) { shakeInput(); return; }
  if (!backend) { console.warn('后端未就绪'); return; }

  const submittedWord = currentWord;
  answerLocked = true;
  answerInput.disabled = true;
  btnSubmit.disabled = true;
  btnSkip.disabled = true;

  let result;
  try {
    result = await backend.SubmitAnswer(val);
  } catch (err) {
    console.warn('提交答案失败', err);
    answerLocked = false;
    answerInput.disabled = false;
    btnSubmit.disabled = false;
    btnSkip.disabled = false;
    showSpeech('提交失败，请再试一次', 1800);
    return;
  }

  // 提交期间如果已经切到下一题，丢弃这次旧结果
  if (currentWord !== submittedWord) return;

  lastResult = result;

  if (isCorrectResult(result)) {
    // ✅ 答对：开心 + 竖大拇指
    setPetState('happy');
    showEmote('👍');
    const matchType = result.matchType ?? result.MatchType ?? '';
    const isFuzzyMatch = matchType === 'typo' || matchType === 'synonym';
    const praises = ['答对啦!', '漂亮!', '记得很牢~', '就是这么准!'];
    if (matchType === 'typo') {
      showSpeech(`近似正确，标准写法是「${matchedAnswer(result)}」`, 2200);
    } else if (matchType === 'synonym') {
      showSpeech(`同义表达，算对啦！标准释义：${matchedAnswer(result)}`, 2200);
    } else {
      showSpeech(praises[Math.floor(Math.random()*praises.length)]);
    }
    quizCard.classList.add('hidden');
    syncInteraction(); // 卡片收起 → 恢复宠物热区模式
    // 一组复习：播完短暂的夸奖反馈后继续组内下一个单词；最后一个答完再收起。
    setTimeout(async () => {
      try {
        const hasNext = await backend.NextQuizWord();
        if (!hasNext) setTimeout(notifyQuizDismissed, 250);
      } catch (err) {
        console.warn('切换到下一个单词失败', err);
        setTimeout(notifyQuizDismissed, 250);
      }
    }, isFuzzyMatch ? 1900 : 1000);
    setTimeout(() => {
      if (pet.classList.contains('pet--happy')) setPetState('idle');
    }, 1800);
  } else {
    // ❌ 答错：歪头 + 给正确答案 + 问要不要看详情
    setPetState('sad');
    shakeInput();
    showEmote('🤔');
    showSpeech(`正确答案：${matchedAnswer(result) || '（暂无释义）'}`);
    detailPrompt.classList.remove('hidden');
    btnSkip.disabled = false;
    btnSkip.textContent = '知道了';
  }
}

// ===== 事件绑定 =====
btnSubmit.addEventListener('click', submitAnswer);
btnSpeakWord.addEventListener('click', () => speakWord(currentWord));

// 中文输入法（IME）选词时按 Enter 只是确认候选词，不能当成提交答案。
answerInput.addEventListener('compositionstart', () => { imeComposing = true; });
answerInput.addEventListener('compositionend', () => { imeComposing = false; });
answerInput.addEventListener('keydown', (e) => {
  if (e.key !== 'Enter') return;
  if (e.isComposing || imeComposing || e.keyCode === 229) return; // 交给输入法处理
  e.preventDefault();
  submitAnswer();
});

btnSkip.addEventListener('click', async () => {
  if (!backend) return;
  const resolved = answerLocked; // 已判分（答错后按钮显示"知道了"），不是真正跳过
  btnSkip.disabled = true;

  if (!resolved) {
    let hasNext = false;
    try {
      hasNext = await backend.SkipCurrent();
    } catch (err) {
      console.warn('跳过失败', err);
    }
    if (hasNext) return; // 后端已推送组内下一个单词，quiz:show 会重置卡片

    quizCard.classList.add('hidden');
    answerLocked = false;
    answerInput.disabled = false;
    btnSubmit.disabled = false;
    btnSkip.disabled = false;
    btnSkip.textContent = '稍后';
    quizProgress.classList.add('hidden');
    syncInteraction(); // 卡片收起 → 恢复宠物热区模式
    setPetState('idle');
    showSpeech('那下次再考你~', 1500);
    setTimeout(notifyQuizDismissed, 1600);
    return;
  }

  // 已看到答错的正确答案：收起当前卡，继续组内下一个单词。
  quizCard.classList.add('hidden');
  answerLocked = false;
  answerInput.disabled = false;
  btnSubmit.disabled = false;
  btnSkip.disabled = false;
  btnSkip.textContent = '稍后';
  quizProgress.classList.add('hidden');
  syncInteraction();
  setPetState('idle');
  try {
    const hasNext = await backend.NextQuizWord();
    if (!hasNext) setTimeout(notifyQuizDismissed, 250);
  } catch (err) {
    console.warn('切换到下一个单词失败', err);
    setTimeout(notifyQuizDismissed, 250);
  }
});

btnDetail.addEventListener('click', () => {
  if (lastResult && backend) {
    backend.GetWordDetail && backend.GetWordDetail(currentWord).then(d => {
      detailBox.textContent = d || '（暂无详细说明）';
      detailBox.classList.remove('hidden');
    });
  }
});

btnQuickAddSave.addEventListener('click', saveQuickAdd);
btnQuickAddCancel.addEventListener('click', () => closeQuickAdd());
btnQuickAddSpeak.addEventListener('click', () => speakWord(quickAddWord.value.trim()));
quickAddCard.addEventListener('keydown', (e) => {
  if (e.key === 'Escape' && !e.isComposing && !quickAddSaving) {
    e.preventDefault();
    e.stopPropagation();
    closeQuickAdd();
    return;
  }
  const editing = e.target === quickAddWord || e.target === quickAddTranslation;
  if (!editing || e.key !== 'Enter' || e.isComposing || e.keyCode === 229) return;
  if (e.target === quickAddTranslation && e.shiftKey) return;
  e.preventDefault();
  saveQuickAdd();
});

// ===== 宠物点击：摸头互动 =====
function doPetTapped() {
  if (isQuizOpen() || isQuickAddOpen()) return; // 答题/快速添加中不被摸头打断
  showEmote('❤️', 1000);
  showSpeech('喵~', 1200);
  setPetState('happy');
  setTimeout(() => {
    if (pet.classList.contains('pet--happy')) setPetState('idle');
  }, 1200);
}
EventsOn && EventsOn('pet:tapped', doPetTapped);

// 后端提示（例如“开始复习”时没有可复习的单词）
EventsOn && EventsOn('pet:notice', (text) => {
  if (text) showSpeech(String(text), 2400);
});

// 兜底：窗口可交互时 DOM click 也能摸头
pet.addEventListener('click', doPetTapped);

// 右键宠物 → 弹出原生菜单（开始复习 / 设置 / 退出）
pet.addEventListener('contextmenu', async (e) => {
  e.preventDefault();
  if (!backend || !backend.OpenPetContextMenu) return;
  try {
    await backend.OpenPetContextMenu();
  } catch (err) {
    console.warn('打开右键菜单失败', err);
  }
});

// ===== 实时上报宠物矩形给 Go（命中测试热区）=====
function reportPetRect() {
  if (!backend || !backend.UpdatePetRect) return;
  const el = document.querySelector('.pet__face') || document.querySelector('.pet__body') || pet;
  if (!el) return;
  const r = el.getBoundingClientRect();
  backend.UpdatePetRect(
    Math.round(r.left), Math.round(r.top),
    Math.round(r.width), Math.round(r.height),
  );
}
setInterval(reportPetRect, 150);
window.addEventListener('resize', reportPetRect);
reportPetRect();
setTimeout(reportPetRect, 300);
setTimeout(reportPetRect, 1000);

// 启动：先进入「宠物可点可拖 + 透明区穿透」态。
// 默认停靠右边缘已由 Go 启动时完成；之后靠近任意屏幕边缘会自动吸附，鼠标悬停会完整展开。
syncInteraction();
initLive2D();

console.log('wordling 桌宠前端已就绪');
