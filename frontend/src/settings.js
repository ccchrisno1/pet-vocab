// ===== PetVocab 独立设置窗口逻辑 =====
// 标签页：复习计划 / 单词库 / 关于
// 配置、计划、词库都写入同一个 SQLite，桌宠进程会轮询并热更新。

const backend = window.go?.main?.App;

// --- DOM ---
const settings      = document.getElementById('settings');
const settingsBody  = document.getElementById('settingsBody');
const settingsToast = document.getElementById('settingsToast');
const statsBox      = document.getElementById('statsBox');
const wordCount     = document.getElementById('wordCount');

// 复习计划
const planList        = document.getElementById('planList');
const activePlanName  = document.getElementById('activePlanName');
const newPlanName     = document.getElementById('newPlanName');
const newPlanInterval = document.getElementById('newPlanInterval');
const newPlanStart    = document.getElementById('newPlanStart');
const newPlanEnd      = document.getElementById('newPlanEnd');
const newPlanMax      = document.getElementById('newPlanMax');
const btnCreatePlan   = document.getElementById('btnCreatePlan');
const cfgEnabled      = document.getElementById('cfgEnabled');
const cfgInterval     = document.getElementById('cfgInterval');
const cfgStart        = document.getElementById('cfgStart');
const cfgEnd          = document.getElementById('cfgEnd');
const cfgMax          = document.getElementById('cfgMax');

// 单词库
const libraryList        = document.getElementById('libraryList');
const btnNewLibrary      = document.getElementById('btnNewLibrary');
const newLibraryForm     = document.getElementById('newLibraryForm');
const newLibraryName     = document.getElementById('newLibraryName');
const btnCreateLibrary   = document.getElementById('btnCreateLibrary');
const btnCancelLibrary   = document.getElementById('btnCancelLibrary');
const btnToggleAddWord   = document.getElementById('btnToggleAddWord');
const btnDeleteLibrary   = document.getElementById('btnDeleteLibrary');
const currentLibraryName = document.getElementById('currentLibraryName');
const currentLibraryMeta = document.getElementById('currentLibraryMeta');
const addWordForm        = document.getElementById('addWordForm');
const addWordLibraryName = document.getElementById('addWordLibraryName');
const wordList           = document.getElementById('wordList');
const newWord            = document.getElementById('newWord');
const newAccepted        = document.getElementById('newAccepted');
const newPos             = document.getElementById('newPos');
const newDetail          = document.getElementById('newDetail');
const btnAddWord         = document.getElementById('btnAddWord');
const btnCancelAddWord   = document.getElementById('btnCancelAddWord');

let toastTimer = null;
let plans = [];
let activePlan = null;
let libraries = [];
let selectedLibraryId = null;

// ===== 通用工具 =====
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
  toastTimer = setTimeout(() => settingsToast.classList.add('hidden'), 2600);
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

// ===== 复习计划 =====
const pad2 = (n) => String(n).padStart(2, '0');

function planHours(cfg) {
  const start = pad2(cfg.activeStart);
  const end = cfg.activeEnd === 24 ? '24' : pad2(cfg.activeEnd);
  if (cfg.activeStart < cfg.activeEnd) return `${start}:00–${end}:00`;
  return `${start}:00–次日${end}:00`;
}

function planSummary(cfg) {
  const limit = cfg.dailyMax > 0 ? `每日最多 ${cfg.dailyMax} 次` : '每日不限';
  return `每 ${cfg.intervalMin} 分钟检查 · ${planHours(cfg)} · ${limit}`;
}

function renderPlans() {
  planList.replaceChildren();
  if (!plans.length) {
    planList.appendChild(makeEl('div', 'word-list__empty', '暂无复习计划'));
    return;
  }

  for (const p of plans) {
    const card = makeEl('div', 'plan-card' + (p.isActive ? ' plan-card--active' : ''));

    const head = makeEl('div', 'plan-card__head');
    head.appendChild(makeEl('span', 'plan-card__name', p.name));
    if (p.isDefault) head.appendChild(makeEl('span', 'pill pill--default', '默认'));
    if (p.isActive) head.appendChild(makeEl('span', 'pill pill--active', '使用中'));
    card.appendChild(head);

    card.appendChild(makeEl('div', 'plan-card__summary', planSummary(p.config)));

    const actions = makeEl('div', 'plan-card__actions');
    if (!p.isActive) {
      const useBtn = makeEl('button', 'btn btn--soft btn--tiny', '使用此计划');
      useBtn.addEventListener('click', async () => {
        try {
          await backend.ActivateReviewPlan(p.id);
          showSettingsToast(`已切换到：${p.name}`);
          await refreshPlanData();
        } catch (err) {
          console.warn('切换复习计划失败', err);
          showSettingsToast('切换失败：' + errorText(err), 'error');
        }
      });
      actions.appendChild(useBtn);
    }
    if (!p.isDefault) {
      const delBtn = makeEl('button', 'btn btn--danger btn--tiny', '删除');
      delBtn.addEventListener('click', async () => {
        if (!window.confirm(`确定删除复习计划「${p.name}」吗？`)) return;
        try {
          await backend.DeleteReviewPlan(p.id);
          showSettingsToast(`已删除计划：${p.name}`);
          await refreshPlanData();
        } catch (err) {
          console.warn('删除复习计划失败', err);
          showSettingsToast('删除失败：' + errorText(err), 'error');
        }
      });
      actions.appendChild(delBtn);
    }
    if (actions.childNodes.length) card.appendChild(actions);
    planList.appendChild(card);
  }
}

function fillActivePlanForm() {
  if (!activePlan) {
    activePlanName.textContent = '（暂无计划）';
    return;
  }
  activePlanName.textContent = `「${activePlan.name}」`;
  const cfg = activePlan.config;
  cfgEnabled.checked = !!cfg.enabled;
  cfgInterval.value = cfg.intervalMin;
  cfgStart.value = cfg.activeStart;
  cfgEnd.value = cfg.activeEnd;
  cfgMax.value = cfg.dailyMax;
}

async function refreshPlanData() {
  if (!backend) return;
  plans = await backend.ListReviewPlans();
  activePlan = plans.find((p) => p.isActive) || plans[0] || null;
  renderPlans();
  fillActivePlanForm();
}

function readActiveConfig() {
  return {
    enabled: cfgEnabled.checked,
    intervalMin: intVal(cfgInterval, 45),
    activeStart: intVal(cfgStart, 9),
    activeEnd: intVal(cfgEnd, 22),
    dailyMax: intVal(cfgMax, 0),
    quietFullscreen: activePlan && activePlan.config ? !!activePlan.config.quietFullscreen : true,
  };
}

document.getElementById('btnSaveCfg').addEventListener('click', async () => {
  if (!backend) return;
  if (!activePlan) {
    showSettingsToast('没有可保存的复习计划', 'error');
    return;
  }
  try {
    await backend.UpdateReviewPlan(activePlan.id, readActiveConfig());
    showSettingsToast('当前计划已保存，已生效');
    await refreshPlanData();
  } catch (err) {
    console.warn('保存复习计划失败', err);
    showSettingsToast('保存失败：' + errorText(err), 'error');
  }
});

btnCreatePlan.addEventListener('click', async () => {
  if (!backend) return;
  const name = newPlanName.value.trim();
  if (!name) { newPlanName.focus(); showSettingsToast('请输入复习计划名称', 'error'); return; }
  const cfg = {
    enabled: true,
    intervalMin: intVal(newPlanInterval, 30),
    activeStart: intVal(newPlanStart, 9),
    activeEnd: intVal(newPlanEnd, 22),
    dailyMax: intVal(newPlanMax, 20),
    quietFullscreen: true,
  };
  try {
    const id = await backend.CreateReviewPlan(name, cfg);
    await backend.ActivateReviewPlan(id);
    newPlanName.value = '';
    showSettingsToast(`已创建并启用计划：${name}`);
    await refreshPlanData();
  } catch (err) {
    console.warn('创建复习计划失败', err);
    showSettingsToast('创建失败：' + errorText(err), 'error');
  }
});

// ===== 单词库 =====
function hideNewLibraryForm() {
  newLibraryForm.classList.add('hidden');
  newLibraryName.value = '';
}

function hideAddWordForm() {
  addWordForm.classList.add('hidden');
}

function showAddWordForm() {
  if (!selectedLibraryId) { showSettingsToast('请先选择或新建一个词库', 'error'); return; }
  addWordForm.classList.remove('hidden');
  setTimeout(() => newWord.focus(), 30);
}

function selectedLibrary() {
  return libraries.find((l) => l.id === selectedLibraryId) || null;
}

function renderLibraries() {
  libraryList.replaceChildren();
  if (!libraries.length) {
    libraryList.appendChild(makeEl('div', 'word-list__empty', '还没有词库，点击「新建词库」创建一个吧'));
    return;
  }
  for (const lib of libraries) {
    const chip = makeEl('button', 'lib-chip' + (lib.id === selectedLibraryId ? ' is-active' : ''));
    chip.type = 'button';
    chip.title = lib.name;
    chip.appendChild(makeEl('span', 'lib-chip__name', lib.name));
    chip.appendChild(makeEl('span', 'lib-chip__count', String(lib.wordCount)));
    if (lib.isDefault) chip.appendChild(makeEl('span', 'lib-chip__mark', '默认'));
    chip.addEventListener('click', async () => {
      if (selectedLibraryId === lib.id) return;
      selectedLibraryId = lib.id;
      hideAddWordForm();
      renderLibraries();
      renderLibraryHead();
      await refreshWords();
    });
    libraryList.appendChild(chip);
  }
}

function renderLibraryHead() {
  const lib = selectedLibrary();
  if (!lib) {
    currentLibraryName.textContent = '未选择词库';
    currentLibraryMeta.textContent = '';
    btnDeleteLibrary.classList.add('hidden');
    addWordLibraryName.textContent = '';
    return;
  }
  currentLibraryName.textContent = lib.name;
  currentLibraryMeta.textContent = `· ${lib.wordCount} 个单词${lib.isDefault ? ' · 默认词库' : ''}`;
  btnDeleteLibrary.classList.toggle('hidden', lib.isDefault);
  addWordLibraryName.textContent = lib.name;
}

function createWordItem(item, libraryID) {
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
  delBtn.title = `从当前词库删除 ${item.word}`;
  delBtn.addEventListener('click', async () => {
    if (!window.confirm(`确定从当前词库删除单词 "${item.word}" 吗？\n如果它不再属于其他词库，它的记忆进度也会一并删除。`)) return;
    try {
      await backend.DeleteWord(libraryID, item.word);
      await refreshWordTab();
      await refreshStats();
      showSettingsToast(`已删除：${item.word}`);
    } catch (err) {
      console.warn('删除单词失败', err);
      showSettingsToast('删除失败：' + errorText(err), 'error');
    }
  });
  row.appendChild(delBtn);
  return row;
}

async function refreshWords() {
  wordList.replaceChildren();
  const lib = selectedLibrary();
  if (!lib) {
    wordList.appendChild(makeEl('div', 'word-list__empty', '请先选择或新建一个词库'));
    return;
  }
  const items = await backend.ListWords(lib.id);
  const list = Array.isArray(items) ? items : [];
  if (!list.length) {
    wordList.appendChild(makeEl('div', 'word-list__empty', '这个词库还没有单词，点击右上角「添加单词」开始吧'));
    return;
  }
  for (const item of list) {
    wordList.appendChild(createWordItem(item, lib.id));
  }
}

async function refreshWordTab() {
  if (!backend) return;
  libraries = await backend.ListLibraries();
  wordCount.textContent = String(libraries.reduce((sum, lib) => sum + (lib.wordCount || 0), 0));

  if (!libraries.some((lib) => lib.id === selectedLibraryId)) {
    selectedLibraryId = libraries.length ? libraries[0].id : null;
  }
  renderLibraries();
  renderLibraryHead();
  await refreshWords();
}

btnNewLibrary.addEventListener('click', () => {
  newLibraryForm.classList.remove('hidden');
  newLibraryName.focus();
});

btnCancelLibrary.addEventListener('click', hideNewLibraryForm);

async function createLibraryFromForm() {
  if (!backend) return;
  const name = newLibraryName.value.trim();
  if (!name) { newLibraryName.focus(); showSettingsToast('请输入词库名称', 'error'); return; }
  try {
    const id = await backend.AddLibrary(name);
    selectedLibraryId = id;
    hideNewLibraryForm();
    hideAddWordForm();
    showSettingsToast(`已创建词库：${name}`);
    await refreshWordTab();
  } catch (err) {
    console.warn('新建词库失败', err);
    showSettingsToast('创建失败：' + errorText(err), 'error');
  }
}

btnCreateLibrary.addEventListener('click', createLibraryFromForm);
newLibraryName.addEventListener('keydown', (e) => {
  if (e.key === 'Enter' && !e.isComposing && e.keyCode !== 229) {
    e.preventDefault();
    createLibraryFromForm();
  }
});

btnDeleteLibrary.addEventListener('click', async () => {
  const lib = selectedLibrary();
  if (!backend || !lib) return;
  if (!window.confirm(`确定删除词库「${lib.name}」吗？\n其中不属于其他词库的单词和记忆进度也会被删除。`)) return;
  try {
    await backend.DeleteLibrary(lib.id);
    selectedLibraryId = null;
    hideAddWordForm();
    showSettingsToast(`已删除词库：${lib.name}`);
    await refreshWordTab();
    await refreshStats();
  } catch (err) {
    console.warn('删除词库失败', err);
    showSettingsToast('删除失败：' + errorText(err), 'error');
  }
});

btnToggleAddWord.addEventListener('click', () => {
  if (addWordForm.classList.contains('hidden')) showAddWordForm();
  else hideAddWordForm();
});

btnCancelAddWord.addEventListener('click', hideAddWordForm);

async function addWordFromForm() {
  if (!backend) return;
  const lib = selectedLibrary();
  if (!lib) { showSettingsToast('请先选择或新建一个词库', 'error'); return; }
  const word = newWord.value.trim();
  const accepted = newAccepted.value.trim();
  if (!word) { newWord.focus(); showSettingsToast('请输入单词', 'error'); return; }
  if (!accepted) { newAccepted.focus(); showSettingsToast('请输入至少一个可接受释义', 'error'); return; }

  try {
    await backend.AddWord(lib.id, word, accepted, newPos.value.trim(), newDetail.value.trim());
    newWord.value = '';
    newAccepted.value = '';
    newPos.value = '';
    newDetail.value = '';
    await refreshWordTab();
    await refreshStats();
    newWord.focus();
    showSettingsToast(`已添加到「${lib.name}」：${word}`);
  } catch (err) {
    console.warn('添加单词失败', err);
    showSettingsToast('添加失败：' + errorText(err), 'error');
  }
}

btnAddWord.addEventListener('click', addWordFromForm);
[newWord, newAccepted, newPos].forEach((input) => {
  input.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' && !e.isComposing && e.keyCode !== 229) {
      e.preventDefault();
      addWordFromForm();
    }
  });
});

// ===== 立即抽查（通过 settings 表给桌宠进程发请求） =====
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

// ===== 标签页切换 =====
async function refreshCurrentTab() {
  const activeTab = settings.querySelector('.tab.is-active');
  const name = activeTab ? activeTab.dataset.tab : 'plan';
  try {
    if (name === 'plan') {
      await refreshPlanData();
      await refreshStats();
    } else if (name === 'words') {
      await refreshWordTab();
    }
  } catch (err) {
    console.warn('刷新标签页数据失败', err);
    showSettingsToast('刷新失败：' + errorText(err), 'error');
  }
}

settings.querySelectorAll('.tab').forEach((tab) => {
  tab.addEventListener('click', async () => {
    switchTab(tab.dataset.tab);
    await refreshCurrentTab();
  });
});

// ===== 初始加载 =====
(async function init() {
  try {
    await Promise.all([refreshPlanData(), refreshWordTab(), refreshStats()]);
  } catch (err) {
    console.warn('加载设置数据失败', err);
    showSettingsToast('读取设置失败：' + errorText(err), 'error');
  }
})();

console.log('PetVocab 设置页前端已就绪');
