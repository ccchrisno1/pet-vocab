// ===== PetVocab 前端主逻辑 =====
// 职责：接收后端"到点抽查"事件 -> 宠物跑出来 + 弹测验卡 -> 提交答案 -> 根据判分驱动情感动画
// 设置面板：抽查配置 + 统计 + 单词库（查看 / 添加 / 删除）

const { EventsOn } = window.runtime || {};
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
const statsBox    = document.getElementById('statsBox');
const wordList    = document.getElementById('wordList');
const wordCount   = document.getElementById('wordCount');
const newWord     = document.getElementById('newWord');
const newAccepted = document.getElementById('newAccepted');
const newPos      = document.getElementById('newPos');
const newDetail   = document.getElementById('newDetail');

let currentWord = '';
let lastResult  = null;

// ===== 点击穿透控制 =====
// 只有既没有测验卡、也没有设置面板时，窗口才进入闲置穿透态；
// 任一界面打开都必须关闭穿透，否则点不到输入框和按钮。
function setThrough(enabled) {
  if (backend && backend.SetClickThrough) backend.SetClickThrough(enabled);
}

function isQuizOpen() { return !quizCard.classList.contains('hidden'); }
function isSettingsOpen() { return !settings.classList.contains('hidden'); }
function syncInteraction() {
  setThrough(!(isQuizOpen() || isSettingsOpen()));
}

function hideSettings() {
  settings.classList.add('hidden');
  syncInteraction();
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

function errorText(err) {
  if (!err) return '未知错误';
  if (typeof err === 'string') return err;
  return err.message || String(err);
}

// ===== 到点抽查：后端推送 quiz:show =====
EventsOn && EventsOn('quiz:show', (payload) => {
  currentWord = payload.word;
  lastResult = null;
  // 测验优先：收起设置面板，避免和卡片重叠
  settings.classList.add('hidden');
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
  answerInput.classList.remove('shake');
  setTimeout(() => answerInput.focus(), 300);
  // 兴奋态几秒后回闲置
  setTimeout(() => setPetState('idle'), 1600);
});

// 当前正在抽查的词被删除时，后端通知收起测验卡
EventsOn && EventsOn('quiz:cancel', () => {
  quizCard.classList.add('hidden');
  setPetState('idle');
  syncInteraction();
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
    showEmote('👍');
    const praises = ['答对啦!', '漂亮!', '记得很牢~', '就是这么准!'];
    showSpeech(praises[Math.floor(Math.random()*praises.length)]);
    quizCard.classList.add('hidden');
    syncInteraction(); // 卡片收起 → 若设置未开则恢复穿透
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
  syncInteraction(); // 卡片收起 → 若设置未开则恢复穿透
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
  if (isQuizOpen() || isSettingsOpen()) return; // 答题/设置中不被摸头打断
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
function makeEl(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}

function intVal(input, fallback) {
  const v = parseInt(input.value, 10);
  return Number.isFinite(v) ? v : fallback;
}

function formatDue(dueAt) {
  if (!dueAt) return { text: '未排程', now: false };
  const ms = dueAt * 1000;
  const d = new Date(ms);
  if (Number.isNaN(d.getTime())) return { text: '未排程', now: false };
  if (ms <= Date.now()) return { text: '待复习', now: true };
  const pad = (n) => String(n).padStart(2, '0');
  const time = `${pad(d.getHours())}:${pad(d.getMinutes())}`;
  const sameDay = d.toDateString() === new Date().toDateString();
  const dateText = sameDay ? `今天 ${time}` : `${d.getMonth() + 1}/${d.getDate()} ${time}`;
  return { text: `下次复习：${dateText}`, now: false };
}

async function refreshStats() {
  if (!backend) return;
  const stats = await backend.GetStats();
  statsBox.innerHTML =
    `词库总数：${stats.totalWords}<br>待复习：${stats.dueWords}<br>已掌握：${stats.mastered}`;
}

function createWordItem(item) {
  const row = makeEl('div', 'word-item');
  const main = makeEl('div', 'word-item__main');

  const head = makeEl('div');
  head.appendChild(makeEl('span', 'word-item__word', item.word));
  if (item.pos) head.appendChild(makeEl('span', 'word-item__pos', item.pos));
  main.appendChild(head);

  const meanings = (item.accepted || []).join(' / ');
  main.appendChild(makeEl('div', 'word-item__meanings', meanings || '（未填写释义）'));
  if (item.detail) main.appendChild(makeEl('div', 'word-item__detail', item.detail));

  const due = formatDue(item.dueAt);
  main.appendChild(makeEl('div', 'word-item__due' + (due.now ? ' word-item__due--now' : ''), due.text));
  row.appendChild(main);

  const delBtn = makeEl('button', 'btn btn--danger btn--tiny', '删除');
  delBtn.title = `删除 ${item.word}`;
  delBtn.addEventListener('click', async () => {
    if (!window.confirm(`确定删除单词 "${item.word}" 吗？\n这会同时删除它的记忆进度。`)) return;
    try {
      await backend.DeleteWord(item.word);
      await Promise.all([refreshWordList(), refreshStats()]);
      showSpeech('已删除');
    } catch (err) {
      console.warn('删除单词失败', err);
      showSpeech('删除失败：' + errorText(err), 3000);
    }
  });
  row.appendChild(delBtn);
  return row;
}

async function refreshWordList() {
  if (!backend) return;
  const items = await backend.ListWords();
  const list = Array.isArray(items) ? items : [];
  wordCount.textContent = `（${list.length}）`;
  wordList.replaceChildren();

  if (list.length === 0) {
    wordList.appendChild(makeEl('div', 'word-list__empty', '词库为空，先在下面添加一个单词吧'));
    return;
  }
  for (const item of list) {
    wordList.appendChild(createWordItem(item));
  }
}

async function refreshSettingsData() {
  if (!backend) return;
  const [cfg] = await Promise.all([backend.GetConfig(), refreshStats(), refreshWordList()]);
  document.getElementById('cfgEnabled').checked = cfg.enabled;
  document.getElementById('cfgInterval').value  = cfg.intervalMin;
  document.getElementById('cfgStart').value     = cfg.activeStart;
  document.getElementById('cfgEnd').value       = cfg.activeEnd;
  document.getElementById('cfgMax').value       = cfg.dailyMax;
}

pet.addEventListener('contextmenu', async (e) => {
  e.preventDefault();
  if (!backend) return;
  settings.classList.remove('hidden');
  syncInteraction(); // 设置面板要交互 → 关闭穿透
  try {
    await refreshSettingsData();
  } catch (err) {
    console.warn('读取设置失败', err);
    showSpeech('读取设置失败', 2000);
  }
});

document.getElementById('btnSaveCfg').addEventListener('click', async () => {
  if (!backend) return;
  const cfg = {
    enabled:         document.getElementById('cfgEnabled').checked,
    intervalMin:     intVal(document.getElementById('cfgInterval'), 45),
    activeStart:     intVal(document.getElementById('cfgStart'), 9),
    activeEnd:       intVal(document.getElementById('cfgEnd'), 22),
    dailyMax:        intVal(document.getElementById('cfgMax'), 0),
    quietFullscreen: true,
  };
  try {
    await backend.SetConfig(cfg);
    hideSettings();
    showSpeech('设置已保存', 1500);
  } catch (err) {
    console.warn('保存设置失败', err);
    showSpeech('保存失败：' + errorText(err), 3000);
  }
});

document.getElementById('btnTriggerNow').addEventListener('click', async () => {
  if (!backend) return;
  try {
    const shown = await backend.TriggerNow();
    if (!shown) {
      showSpeech('暂无到期单词或还有未答完的卡片', 2200);
    }
  } catch (err) {
    console.warn('触发抽查失败', err);
    showSpeech('触发失败', 2000);
  }
});

document.getElementById('btnCloseCfg').addEventListener('click', () => {
  hideSettings();
});

// ===== 添加单词 =====
async function addWordFromForm() {
  if (!backend) return;
  const word = newWord.value.trim();
  const accepted = newAccepted.value.trim();
  if (!word) { newWord.focus(); showSpeech('请输入单词'); return; }
  if (!accepted) { newAccepted.focus(); showSpeech('请输入释义'); return; }

  try {
    await backend.AddWord(word, accepted, newPos.value.trim(), newDetail.value.trim());
    newWord.value = '';
    newAccepted.value = '';
    newPos.value = '';
    newDetail.value = '';
    await Promise.all([refreshWordList(), refreshStats()]);
    newWord.focus();
    showSpeech('已添加', 1500);
  } catch (err) {
    console.warn('添加单词失败', err);
    showSpeech('添加失败：' + errorText(err), 3000);
  }
}

document.getElementById('btnAddWord').addEventListener('click', addWordFromForm);
[newWord, newAccepted, newPos].forEach((input) => {
  input.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') {
      e.preventDefault();
      addWordFromForm();
    }
  });
});

console.log('PetVocab 前端已就绪');

// 启动即进入「闲置穿透」态：只有宠物显示，透明区不挡鼠标
syncInteraction();
