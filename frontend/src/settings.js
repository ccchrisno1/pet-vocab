// ===== PetVocab 独立设置窗口逻辑 =====
// 这是一个标准桌面窗口（独立进程），只负责设置页，不再包含桌宠/点击穿透逻辑。
// 配置和词库都写入同一个 SQLite，桌宠进程会轮询并热更新。

const backend = window.go?.main?.App;

// --- DOM ---
const settings    = document.getElementById('settings');
const settingsBody = document.getElementById('settingsBody');
const settingsToast = document.getElementById('settingsToast');
const statsBox    = document.getElementById('statsBox');
const wordList    = document.getElementById('wordList');
const wordCount   = document.getElementById('wordCount');
const wordCountText = document.getElementById('wordCountText');
const newWord     = document.getElementById('newWord');
const newAccepted = document.getElementById('newAccepted');
const newPos      = document.getElementById('newPos');
const newDetail   = document.getElementById('newDetail');
const btnGoAdd    = document.getElementById('btnGoAdd');

let toastTimer = null;

function errorText(err) {
  if (!err) return '未知错误';
  if (typeof err === 'string') return err;
  return err.message || String(err);
}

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

function showSettingsToast(text, kind = 'ok') {
  if (!settingsToast) return;
  clearTimeout(toastTimer);
  settingsToast.textContent = text;
  settingsToast.className = 'settings__toast' + (kind === 'error' ? ' settings__toast--error' : '');
  toastTimer = setTimeout(() => settingsToast.classList.add('hidden'), 2400);
}

function switchTab(name) {
  settings.querySelectorAll('.tab').forEach((tab) => {
    const active = tab.dataset.tab === name;
    tab.classList.toggle('is-active', active);
    tab.setAttribute('aria-selected', active ? 'true' : 'false');
  });
  settings.querySelectorAll('.tab-panel').forEach((panel) => {
    panel.classList.toggle('hidden', panel.dataset.panel !== name);
  });
  if (settingsBody) settingsBody.scrollTop = 0;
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
    `<div class="stat"><span class="stat__num">${stats.totalWords}</span><span class="stat__label">词库总数</span></div>` +
    `<div class="stat"><span class="stat__num">${stats.dueWords}</span><span class="stat__label">待复习</span></div>` +
    `<div class="stat"><span class="stat__num">${stats.mastered}</span><span class="stat__label">已掌握</span></div>`;
}

function createWordItem(item) {
  const row = makeEl('div', 'word-item');
  const main = makeEl('div', 'word-item__main');

  const head = makeEl('div', 'word-item__head');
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
      showSettingsToast(`已删除：${item.word}`);
    } catch (err) {
      console.warn('删除单词失败', err);
      showSettingsToast('删除失败：' + errorText(err), 'error');
    }
  });
  row.appendChild(delBtn);
  return row;
}

async function refreshWordList() {
  if (!backend) return;
  const items = await backend.ListWords();
  const list = Array.isArray(items) ? items : [];
  if (wordCount) wordCount.textContent = String(list.length);
  if (wordCountText) wordCountText.textContent = String(list.length);
  wordList.replaceChildren();

  if (list.length === 0) {
    wordList.appendChild(makeEl('div', 'word-list__empty', '词库为空，点击右上角「添加单词」录入第一个生词吧'));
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

// ===== 标签页 =====
settings.querySelectorAll('.tab').forEach((tab) => {
  tab.addEventListener('click', async () => {
    switchTab(tab.dataset.tab);
    try {
      await refreshSettingsData();
    } catch (err) {
      console.warn('刷新设置数据失败', err);
    }
  });
});

btnGoAdd.addEventListener('click', () => {
  switchTab('add');
  newWord.focus();
});

// ===== 抽查计划 =====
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
    showSettingsToast('设置已保存，已生效');
    await refreshSettingsData();
  } catch (err) {
    console.warn('保存设置失败', err);
    showSettingsToast('保存失败：' + errorText(err), 'error');
  }
});

document.getElementById('btnTriggerNow').addEventListener('click', async () => {
  if (!backend) return;
  try {
    await backend.RequestQuiz();
    showSettingsToast('已通知桌宠立即抽查');
  } catch (err) {
    console.warn('请求抽查失败', err);
    showSettingsToast('请求失败：' + errorText(err), 'error');
  }
});

// 页内右上角 × 关闭整个设置窗口（系统标题栏的 × 也可以）
document.getElementById('btnCloseCfg').addEventListener('click', async () => {
  if (!backend) { window.close(); return; }
  try {
    await backend.CloseSettingsWindow();
  } catch (err) {
    console.warn('关闭设置窗口失败', err);
    window.close();
  }
});

// ===== 添加单词 =====
async function addWordFromForm() {
  if (!backend) return;
  const word = newWord.value.trim();
  const accepted = newAccepted.value.trim();
  if (!word) { newWord.focus(); showSettingsToast('请输入单词', 'error'); return; }
  if (!accepted) { newAccepted.focus(); showSettingsToast('请输入至少一个可接受释义', 'error'); return; }

  try {
    await backend.AddWord(word, accepted, newPos.value.trim(), newDetail.value.trim());
    newWord.value = '';
    newAccepted.value = '';
    newPos.value = '';
    newDetail.value = '';
    await Promise.all([refreshWordList(), refreshStats()]);
    newWord.focus();
    showSettingsToast(`已添加：${word}`);
  } catch (err) {
    console.warn('添加单词失败', err);
    showSettingsToast('添加失败：' + errorText(err), 'error');
  }
}

document.getElementById('btnAddWord').addEventListener('click', addWordFromForm);
[newWord, newAccepted, newPos].forEach((input) => {
  input.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' && !e.isComposing && e.keyCode !== 229) {
      e.preventDefault();
      addWordFromForm();
    }
  });
});

// 初始加载
(async function init() {
  try {
    await refreshSettingsData();
  } catch (err) {
    console.warn('加载设置数据失败', err);
    showSettingsToast('读取设置失败：' + errorText(err), 'error');
  }
})();

console.log('PetVocab 设置页前端已就绪');
