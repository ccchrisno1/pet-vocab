// ===== PetVocab 桌宠窗口逻辑 =====
// 只负责：桌宠/测验卡、判分交互、点击穿透、拖拽命中区域、打开独立设置窗口。
// 设置页在另一个进程/窗口里，见 src/settings.js。

const { EventsOn } = window.runtime || {};
const backend = window.go?.main?.App;

// --- DOM ---
const pet         = document.getElementById('pet');
const emote       = document.getElementById('emote');
const speech      = document.getElementById('speech');
const quizCard    = document.getElementById('quizCard');
const quizWord    = document.getElementById('quizWord');
const quizPos     = document.getElementById('quizPos');
const answerInput = document.getElementById('answerInput');
const btnSubmit   = document.getElementById('btnSubmit');
const btnSkip     = document.getElementById('btnSkip');
const detailPrompt= document.getElementById('detailPrompt');
const detailBox   = document.getElementById('detailBox');
const btnDetail   = document.getElementById('btnDetail');

let currentWord = '';
let lastResult  = null;
let answerLocked = false; // 当前卡已判分或正在提交，防止重复提交
let imeComposing = false; // 中文输入法正在选词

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
function syncInteraction() {
  return setThrough(!isQuizOpen());
}

// ===== 情感动画状态机 =====
function setPetState(state) {
  pet.classList.remove('pet--idle','pet--excited','pet--happy','pet--sad','pet--sleep');
  pet.classList.add('pet--' + state);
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

// 测验卡收起后通知后端：如果桌宠处于自动停靠状态，就缩回屏幕右边缘。
function notifyQuizDismissed() {
  if (backend && backend.QuizDismissed) {
    Promise.resolve(backend.QuizDismissed()).catch((err) => console.warn('收起桌宠失败', err));
  }
}

// ===== 到点抽查：后端推送 quiz:show =====
EventsOn && EventsOn('quiz:show', (payload) => {
  currentWord = payload.word;
  lastResult = null;
  answerLocked = false;
  imeComposing = false;

  // 宠物兴奋跳出来
  setPetState('excited');
  showSpeech('考你一个词~');
  // 填卡并展示
  quizWord.textContent = payload.word;
  quizPos.textContent  = payload.pos || '';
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
  setTimeout(() => setPetState('idle'), 1600);
});

// 当前正在抽查的词被删除时，后端通知收起测验卡
EventsOn && EventsOn('quiz:cancel', () => {
  quizCard.classList.add('hidden');
  currentWord = '';
  lastResult = null;
  answerLocked = false;
  setPetState('idle');
  syncInteraction();
  setTimeout(notifyQuizDismissed, 250);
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
    const praises = ['答对啦!', '漂亮!', '记得很牢~', '就是这么准!'];
    showSpeech(praises[Math.floor(Math.random()*praises.length)]);
    quizCard.classList.add('hidden');
    syncInteraction(); // 卡片收起 → 恢复宠物热区模式
    // 让夸奖动画展示一会儿，再缩回屏幕右边缘（若用户已手动拖动过则后端不会缩回）
    setTimeout(notifyQuizDismissed, 1900);
    setTimeout(() => setPetState('idle'), 1800);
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
  const resolved = answerLocked; // 已判分（答错后按钮显示"知道了"），不是真正跳过
  if (backend && !resolved) {
    try { await backend.SkipCurrent(); } catch (err) { console.warn('跳过失败', err); }
  }
  quizCard.classList.add('hidden');
  answerLocked = false;
  answerInput.disabled = false;
  btnSubmit.disabled = false;
  btnSkip.disabled = false;
  btnSkip.textContent = '稍后';
  syncInteraction(); // 卡片收起 → 恢复宠物热区模式
  setPetState('idle');
  if (resolved) {
    setTimeout(notifyQuizDismissed, 250);
  } else {
    showSpeech('那下次再考你~', 1500);
    setTimeout(notifyQuizDismissed, 1600);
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

// ===== 宠物点击：摸头互动 =====
function doPetTapped() {
  if (isQuizOpen()) return; // 答题中不被摸头打断
  showEmote('❤️', 1000);
  showSpeech('喵~', 1200);
  setPetState('happy');
  setTimeout(() => setPetState('idle'), 1200);
}
EventsOn && EventsOn('pet:tapped', doPetTapped);

// 兜底：窗口可交互时 DOM click 也能摸头
pet.addEventListener('click', doPetTapped);

// 右键宠物 → 打开独立的设置窗口（标准 PC 窗口）
pet.addEventListener('contextmenu', async (e) => {
  e.preventDefault();
  if (!backend || !backend.OpenSettings) return;
  try {
    await backend.OpenSettings();
  } catch (err) {
    console.warn('打开设置窗口失败', err);
    showSpeech('打开设置失败', 2000);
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

// 启动：先进入「宠物可点可拖 + 透明区穿透」态；拿到真实宠物矩形后再精确停靠一次右边缘。
syncInteraction();
setTimeout(() => {
  reportPetRect();
  if (backend && backend.DockPet) {
    Promise.resolve(backend.DockPet()).catch((err) => console.warn('停靠右侧失败', err));
  }
}, 400);

console.log('PetVocab 桌宠前端已就绪');
