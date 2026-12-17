// ===== PetVocab 前端主逻辑 =====
// 职责：接收后端"到点抽查"事件 -> 宠物跑出来 + 弹测验卡 -> 提交答案 -> 根据判分驱动情感动画

const { EventsEmit, EventsOn } = window.runtime || {};
// Wails v2 前端运行时：go.main.App.SubmitAnswer 等绑定方法挂在 window.go.main.App 上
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
const settings    = document.getElementById('settings');

let currentWord = '';
let lastResult  = null;

// ===== 点击穿透控制 =====
// 闲置（只有宠物）→ 穿透：透明区不挡鼠标，宠物变纯装饰，点到的是下面的桌面/浏览器
// 弹测验卡 / 开设置 → 关闭穿透：否则点不到输入框和按钮
function setThrough(enabled) {
  if (backend && backend.SetClickThrough) backend.SetClickThrough(enabled);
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

// ===== 到点抽查：后端推送 quiz:show =====
EventsOn && EventsOn('quiz:show', (payload) => {
  currentWord = payload.word;
  lastResult = null;
  // 宠物兴奋跳出来
  setPetState('excited');
  showSpeech('考你一个词~');
  // 弹卡期间必须可交互 → 关闭穿透
  setThrough(false);
  // 填卡并展示
  quizWord.textContent = payload.word;
  quizPos.textContent  = payload.pos || '';
  quizCard.classList.remove('hidden');
  detailPrompt.classList.add('hidden');
  detailBox.classList.add('hidden');
  detailBox.textContent = '';
  answerInput.value = '';
  answerInput.classList.remove('shake');
  setTimeout(() => answerInput.focus(), 300);
  // 兴奋态几秒后回闲置
  setTimeout(() => setPetState('idle'), 1600);
});

// ===== 提交答案 =====
async function submitAnswer() {
  const val = answerInput.value.trim();
  if (!val) { answerInput.classList.add('shake'); return; }
  if (!backend) { console.warn('后端未就绪'); return; }

  const result = await backend.SubmitAnswer(val);
  lastResult = result;

  if (result.correct) {
    // ✅ 答对：开心 + 竖大拇指 + 连击鼓励
    setPetState('happy');
    const combo = 0; // 可扩展：读 result 里的 streak
    showEmote('👍');
    const praises = ['答对啦!', '漂亮!', '记得很牢~', '就是这么准!'];
    showSpeech(praises[Math.floor(Math.random()*praises.length)]);
    quizCard.classList.add('hidden');
    setThrough(true); // 卡片收起 → 恢复穿透
    setTimeout(() => setPetState('idle'), 1800);
  } else {
    // ❌ 答错：歪头 + 给正确答案 + 问要不要看详情
    setPetState('sad');
    answerInput.classList.add('shake');
    showEmote('🤔');
    showSpeech(`正确答案：${result.matched || ''}`);
    detailPrompt.classList.remove('hidden');
  }
}

// ===== 事件绑定 =====
btnSubmit.addEventListener('click', submitAnswer);
answerInput.addEventListener('keydown', (e) => { if (e.key === 'Enter') submitAnswer(); });

btnSkip.addEventListener('click', async () => {
  if (backend) await backend.SkipCurrent();
  quizCard.classList.add('hidden');
  setThrough(true); // 卡片收起 → 恢复穿透
  setPetState('idle');
  showSpeech('那下次再考你~', 1500);
});

btnDetail.addEventListener('click', () => {
  if (lastResult && backend) {
    // 从后端拿详情（存在词库里）。这里直接展示已推送的 detail。
    backend.GetWordDetail && backend.GetWordDetail(currentWord).then(d => {
      detailBox.textContent = d || '（暂无详细说明）';
      detailBox.classList.remove('hidden');
    });
  }
});

// ===== 宠物点击：摸头互动 =====
// 注意：闲置态用的是「区域命中测试」（Go 侧 WM_NCHITTEST），鼠标在宠物身上时
// 窗口返回 HTCAPTION，松开左键由 Go 回调并推送 pet:tapped 事件过来。
// 因此这里不再用 DOM click（整窗穿透/命中测试下 DOM 收不到 click），改听事件。
function doPetTapped() {
  if (!quizCard.classList.contains('hidden')) return; // 答题中不被摸头打断
  showEmote('❤️', 1000);
  showSpeech('喵~', 1200);
  setPetState('happy');
  setTimeout(() => setPetState('idle'), 1200);
}
EventsOn && EventsOn('pet:tapped', doPetTapped);

// 兜底：若以后关掉命中测试、窗口可交互时，DOM click 也能摸头（不冲突）
pet.addEventListener('click', doPetTapped);

// ===== 实时上报宠物矩形给 Go（命中测试热区）=====
// 呼吸/跳动动画会让宠物位置变化，所以定时上报；窗口 resize 也刷新一次。
function reportPetRect() {
  if (!backend || !backend.UpdatePetRect) return;
  // 用宠物本体（emoji 那层）的包围盒作为可点热区；找不到就退回整个 .pet
  const el = document.querySelector('.pet__face') || document.querySelector('.pet__body') || pet;
  if (!el) return;
  const r = el.getBoundingClientRect();
  // getBoundingClientRect 是相对视口（=窗口客户区），正是命中测试需要的坐标
  backend.UpdatePetRect(
    Math.round(r.left), Math.round(r.top),
    Math.round(r.width), Math.round(r.height),
  );
}
setInterval(reportPetRect, 150);   // 150ms 一次，覆盖呼吸动画位移
window.addEventListener('resize', reportPetRect);
// 首帧 + 短暂延时各报一次，确保命中测试尽早拿到有效矩形
reportPetRect();
setTimeout(reportPetRect, 300);
setTimeout(reportPetRect, 1000);

// ===== 设置面板（右键宠物打开）=====
pet.addEventListener('contextmenu', async (e) => {
  e.preventDefault();
  if (!backend) return;
  const cfg = await backend.GetConfig();
  document.getElementById('cfgEnabled').checked  = cfg.enabled;
  document.getElementById('cfgInterval').value   = cfg.intervalMin;
  document.getElementById('cfgStart').value      = cfg.activeStart;
  document.getElementById('cfgEnd').value        = cfg.activeEnd;
  document.getElementById('cfgMax').value        = cfg.dailyMax;
  const stats = await backend.GetStats();
  document.getElementById('statsBox').innerHTML =
    `词库总数：${stats.totalWords}<br>待复习：${stats.dueWords}<br>已掌握：${stats.mastered}`;
  settings.classList.remove('hidden');
  setThrough(false); // 设置面板要交互 → 关闭穿透
});

document.getElementById('btnSaveCfg').addEventListener('click', async () => {
  const cfg = {
    enabled:     document.getElementById('cfgEnabled').checked,
    intervalMin: parseInt(document.getElementById('cfgInterval').value) || 45,
    activeStart: parseInt(document.getElementById('cfgStart').value) || 9,
    activeEnd:   parseInt(document.getElementById('cfgEnd').value) || 22,
    dailyMax:    parseInt(document.getElementById('cfgMax').value) || 0,
    quietFullscreen: true,
  };
  if (backend) await backend.SetConfig(cfg);
  settings.classList.add('hidden');
  setThrough(true); // 设置面板关闭 → 恢复穿透
  showSpeech('设置已保存', 1500);
});

document.getElementById('btnCloseCfg').addEventListener('click', () => {
  settings.classList.add('hidden');
  setThrough(true); // 设置面板关闭 → 恢复穿透
});

console.log('PetVocab 前端已就绪');

// 启动即进入「闲置穿透」态：只有宠物显示，透明区不挡鼠标
setThrough(true);
