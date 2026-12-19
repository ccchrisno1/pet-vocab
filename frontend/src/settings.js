// ===== PetVocab 独立设置窗口逻辑 =====
// 标签页：复习计划 / 单词库 / 关于
// 复习计划和单词库采用后台管理式布局：顶部搜索 + 创建按钮 + 表格列表。

const backend = window.go?.main?.App;

// --- DOM ---
const settings      = document.getElementById('settings');
const settingsToast = document.getElementById('settingsToast');
const wordCount     = document.getElementById('wordCount');

const planSearch     = document.getElementById('planSearch');
const planTableBody  = document.getElementById('planTableBody');
const btnNewPlan     = document.getElementById('btnNewPlan');
const btnTriggerNow  = document.getElementById('btnTriggerNow');
const planListView   = document.getElementById('planListView');
const planDetailView = document.getElementById('planDetailView');
const btnPlanBack    = document.getElementById('btnPlanBack');
const planDetailName = document.getElementById('planDetailName');
const planDetailBadges = document.getElementById('planDetailBadges');
const btnPlanDetailUse  = document.getElementById('btnPlanDetailUse');
const btnPlanDetailEdit = document.getElementById('btnPlanDetailEdit');
const planDetailFacts   = document.getElementById('planDetailFacts');
const planDetailLibraries = document.getElementById('planDetailLibraries');
const planProgressLabel = document.getElementById('planProgressLabel');
const planProgressPercent = document.getElementById('planProgressPercent');
const planProgressFill  = document.getElementById('planProgressFill');
const planStatMastered  = document.getElementById('planStatMastered');
const planStatLearning  = document.getElementById('planStatLearning');
const planStatNew       = document.getElementById('planStatNew');
const planStatDue       = document.getElementById('planStatDue');
const planStatTotal     = document.getElementById('planStatTotal');

const planModal      = document.getElementById('planModal');
const planModalTitle = document.getElementById('planModalTitle');
const newPlanName    = document.getElementById('newPlanName');
const newPlanInterval= document.getElementById('newPlanInterval');
const newPlanStart   = document.getElementById('newPlanStart');
const newPlanEnd     = document.getElementById('newPlanEnd');
const newPlanMax     = document.getElementById('newPlanMax');
const cfgEnabled     = document.getElementById('cfgEnabled');
const btnSavePlan    = document.getElementById('btnSavePlan');
const planLibraryPicker = document.getElementById('planLibraryPicker');

const wordSearch        = document.getElementById('wordSearch');
const librarySelect     = document.getElementById('librarySelect');
const btnDeleteLibrary  = document.getElementById('btnDeleteLibrary');
const btnNewLibrary     = document.getElementById('btnNewLibrary');
const btnAddWordOpen    = document.getElementById('btnAddWordOpen');
const wordTableBody     = document.getElementById('wordTableBody');

const libraryModal      = document.getElementById('libraryModal');
const newLibraryName    = document.getElementById('newLibraryName');
const btnCreateLibrary  = document.getElementById('btnCreateLibrary');

const wordModal         = document.getElementById('wordModal');
const wordModalTitle    = document.getElementById('wordModalTitle');
const newWord           = document.getElementById('newWord');
const newPos            = document.getElementById('newPos');
const newAccepted       = document.getElementById('newAccepted');
const newDetail         = document.getElementById('newDetail');
const btnAddWord        = document.getElementById('btnAddWord');

let toastTimer = null;
let plans = [];
let planQuery = '';
let editingPlanId = null;
let detailPlanId = null;
let detailPlan = null;
let libraries = [];
let selectedLibraryId = null;
let words = [];
let wordQuery = '';
let editingWord = null;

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
}

function openModal(modal) {
  closeAllModals();
  modal.classList.remove('hidden');
}

function closeAllModals() {
  document.querySelectorAll('.modal').forEach((m) => m.classList.add('hidden'));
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
  return { text: dateText, now: false };
}

// ===== 复习计划 =====
const pad2 = (n) => String(n).padStart(2, '0');

function planHours(cfg) {
  const start = pad2(cfg.activeStart);
  const end = cfg.activeEnd === 24 ? '24' : pad2(cfg.activeEnd);
  if (cfg.activeStart < cfg.activeEnd) return `${start}:00–${end}:00`;
  return `${start}:00–次日${end}:00`;
}

function planRuleText(cfg) {
  const limit = cfg.dailyMax > 0 ? `每日最多 ${cfg.dailyMax} 次` : '每日不限';
  return `每 ${cfg.intervalMin} 分钟 · ${planHours(cfg)} · ${limit}`;
}

function actionButton(text, className, handler) {
  const btn = makeEl('button', className, text);
  btn.type = 'button';
  btn.addEventListener('click', handler);
  return btn;
}

function libraryNamesForIDs(ids) {
  return (ids || []).map((id) => {
    const lib = libraries.find((item) => item.id === id);
    return lib ? lib.name : null;
  }).filter(Boolean);
}

function renderPlans() {
  const q = planQuery.trim().toLowerCase();
  const list = q ? plans.filter((p) => p.name.toLowerCase().includes(q)) : plans;
  planTableBody.replaceChildren();

  if (!list.length) {
    const tr = document.createElement('tr');
    const td = makeEl('td', 'table-empty', plans.length ? '没有匹配的复习计划' : '暂无复习计划');
    td.colSpan = 4;
    tr.appendChild(td);
    planTableBody.appendChild(tr);
    return;
  }

  for (const p of list) {
    const tr = document.createElement('tr');

    const nameTd = document.createElement('td');
    const nameBtn = actionButton(p.name, 'link-name', () => openPlanDetail(p.id));
    nameBtn.title = '查看计划详情';
    nameTd.appendChild(nameBtn);
    if (p.isDefault) nameTd.appendChild(makeEl('span', 'pill pill--muted', '默认'));
    const libNames = libraryNamesForIDs(p.libraryIds);
    nameTd.appendChild(makeEl('div', 'cell-sub', libNames.length ? libNames.join('、') : '未绑定词库'));
    tr.appendChild(nameTd);

    tr.appendChild(makeEl('td', 'cell-rule', planRuleText(p.config)));

    const statusTd = document.createElement('td');
    if (p.isActive) {
      if (p.config.enabled) statusTd.appendChild(makeEl('span', 'pill pill--active', '使用中'));
      else statusTd.appendChild(makeEl('span', 'pill pill--muted', '已停用'));
    } else {
      statusTd.appendChild(makeEl('span', 'cell-dash', '—'));
    }
    tr.appendChild(statusTd);

    const actionTd = document.createElement('td');
    const actions = makeEl('div', 'row-actions');
    if (!p.isActive) {
      actions.appendChild(actionButton('使用', 'btn btn--table btn--table-primary', async () => {
        try {
          await backend.ActivateReviewPlan(p.id);
          showSettingsToast(`已切换到：${p.name}`);
          await refreshPlanData();
        } catch (err) {
          console.warn('切换复习计划失败', err);
          showSettingsToast('切换失败：' + errorText(err), 'error');
        }
      }));
    }
    actions.appendChild(actionButton('编辑', 'btn btn--table', () => openPlanEdit(p)));
    if (!p.isDefault) {
      actions.appendChild(actionButton('删除', 'btn btn--table btn--table-danger', async () => {
        if (!window.confirm(`确定删除复习计划「${p.name}」吗？`)) return;
        try {
          await backend.DeleteReviewPlan(p.id);
          showSettingsToast(`已删除计划：${p.name}`);
          await refreshPlanData();
        } catch (err) {
          console.warn('删除复习计划失败', err);
          showSettingsToast('删除失败：' + errorText(err), 'error');
        }
      }));
    }
    actionTd.appendChild(actions);
    tr.appendChild(actionTd);
    planTableBody.appendChild(tr);
  }
}

async function refreshPlanData() {
  if (!backend) return;
  plans = await backend.ListReviewPlans();
  renderPlans();
}

function renderPlanLibraryPicker(selectedIds) {
  planLibraryPicker.replaceChildren();
  if (!libraries.length) {
    planLibraryPicker.appendChild(makeEl('div', 'picker-empty', '还没有词库，请先到「单词库」页创建'));
    return;
  }
  const selected = new Set((selectedIds || []).map((id) => Number(id)));
  for (const lib of libraries) {
    const label = makeEl('label', 'check-item');
    const cb = document.createElement('input');
    cb.type = 'checkbox';
    cb.name = 'planLibrary';
    cb.value = String(lib.id);
    cb.checked = selected.has(lib.id);
    label.appendChild(cb);
    label.appendChild(makeEl('span', '', lib.name));
    planLibraryPicker.appendChild(label);
  }
}

function selectedPlanLibraryIDs() {
  return Array.from(planLibraryPicker.querySelectorAll('input[name="planLibrary"]:checked'))
    .map((cb) => parseInt(cb.value, 10))
    .filter((id) => Number.isFinite(id));
}

function openPlanCreate() {
  editingPlanId = null;
  planModalTitle.textContent = '新建复习计划';
  btnSavePlan.textContent = '创建并启用';
  newPlanName.disabled = false;
  newPlanName.value = '';
  newPlanInterval.value = 30;
  newPlanMax.value = 20;
  newPlanStart.value = 9;
  newPlanEnd.value = 22;
  cfgEnabled.checked = true;
  const activePlan = plans.find((p) => p.isActive);
  const initialLibraries = activePlan && activePlan.libraryIds && activePlan.libraryIds.length
    ? activePlan.libraryIds
    : libraries.map((lib) => lib.id);
  renderPlanLibraryPicker(initialLibraries);
  openModal(planModal);
  setTimeout(() => newPlanName.focus(), 30);
}

function openPlanEdit(plan) {
  editingPlanId = plan.id;
  planModalTitle.textContent = '编辑复习计划';
  btnSavePlan.textContent = '保存';
  newPlanName.disabled = true;
  newPlanName.value = plan.name;
  const cfg = plan.config;
  newPlanInterval.value = cfg.intervalMin;
  newPlanMax.value = cfg.dailyMax;
  newPlanStart.value = cfg.activeStart;
  newPlanEnd.value = cfg.activeEnd;
  cfgEnabled.checked = !!cfg.enabled;
  renderPlanLibraryPicker(plan.libraryIds || []);
  openModal(planModal);
}

async function savePlan() {
  if (!backend) return;
  const name = newPlanName.value.trim();
  if (!editingPlanId && !name) {
    newPlanName.focus();
    showSettingsToast('请输入计划名称', 'error');
    return;
  }
  const selectedLibraries = selectedPlanLibraryIDs();
  if (!selectedLibraries.length) {
    showSettingsToast('请至少选择一个要复习的词库', 'error');
    return;
  }
  const existing = editingPlanId ? plans.find((p) => p.id === editingPlanId) : null;
  const cfg = {
    enabled: cfgEnabled.checked,
    intervalMin: intVal(newPlanInterval, 30),
    activeStart: intVal(newPlanStart, 9),
    activeEnd: intVal(newPlanEnd, 22),
    dailyMax: intVal(newPlanMax, 20),
    quietFullscreen: existing && existing.config ? !!existing.config.quietFullscreen : true,
  };
  try {
    if (editingPlanId) {
      await backend.UpdateReviewPlan(editingPlanId, cfg, selectedLibraries);
      showSettingsToast('计划已保存');
    } else {
      const id = await backend.CreateReviewPlan(name, cfg, selectedLibraries);
      await backend.ActivateReviewPlan(id);
      showSettingsToast(`已创建并启用：${name}`);
    }
    closeAllModals();
    await refreshPlanData();
    if (detailPlanId) await openPlanDetail(detailPlanId);
  } catch (err) {
    console.warn('保存复习计划失败', err);
    showSettingsToast('保存失败：' + errorText(err), 'error');
  }
}

function renderPlanDetail(detail) {
  const plan = detail.plan;
  const cfg = plan.config;
  const progress = detail.progress || {};
  detailPlan = plan;
  planDetailName.textContent = plan.name;

  planDetailBadges.replaceChildren();
  if (plan.isDefault) planDetailBadges.appendChild(makeEl('span', 'pill pill--muted', '默认'));
  if (plan.isActive) {
    if (cfg.enabled) planDetailBadges.appendChild(makeEl('span', 'pill pill--active', '使用中'));
    else planDetailBadges.appendChild(makeEl('span', 'pill pill--muted', '已停用'));
  } else {
    planDetailBadges.appendChild(makeEl('span', 'pill pill--muted', '未使用'));
  }

  planDetailFacts.replaceChildren();
  const facts = [
    ['检查间隔', `每 ${cfg.intervalMin} 分钟`],
    ['活跃时段', planHours(cfg)],
    ['每日上限', cfg.dailyMax > 0 ? `${cfg.dailyMax} 次` : '不限'],
  ];
  for (const [label, value] of facts) {
    const fact = makeEl('div', 'detail-fact');
    fact.appendChild(makeEl('span', '', label));
    fact.appendChild(makeEl('b', '', value));
    planDetailFacts.appendChild(fact);
  }

  planDetailLibraries.replaceChildren();
  const names = libraryNamesForIDs(plan.libraryIds);
  if (names.length) {
    for (const name of names) planDetailLibraries.appendChild(makeEl('span', 'chip', name));
  } else {
    planDetailLibraries.appendChild(makeEl('span', 'chip chip--muted', '未绑定词库'));
  }

  const total = Number(progress.totalWords) || 0;
  const due = Number(progress.dueWords) || 0;
  const reviewed = Number(progress.reviewedWords) || 0;
  const mastered = Number(progress.masteredWords) || 0;
  const learning = Math.max(0, reviewed - mastered);
  const newCount = Math.max(0, total - reviewed);
  const percent = total > 0 ? Math.round((mastered * 100) / total) : 0;

  planProgressLabel.textContent = `已掌握 ${mastered} / 总词数 ${total}`;
  planProgressPercent.textContent = `${percent}%`;
  planProgressFill.style.width = `${percent}%`;
  planStatMastered.textContent = String(mastered);
  planStatLearning.textContent = String(learning);
  planStatNew.textContent = String(newCount);
  planStatDue.textContent = String(due);
  planStatTotal.textContent = String(total);
  btnPlanDetailUse.classList.toggle('hidden', !!plan.isActive);
}

async function openPlanDetail(planId) {
  if (!backend) return;
  try {
    const detail = await backend.GetReviewPlanDetail(planId);
    detailPlanId = detail.plan.id;
    detailPlan = detail.plan;
    renderPlanDetail(detail);
    planListView.classList.add('hidden');
    planDetailView.classList.remove('hidden');
    const body = document.getElementById('settingsBody');
    if (body) body.scrollTop = 0;
  } catch (err) {
    console.warn('读取复习计划详情失败', err);
    showSettingsToast('读取详情失败：' + errorText(err), 'error');
  }
}

function closePlanDetail() {
  detailPlanId = null;
  detailPlan = null;
  planDetailView.classList.add('hidden');
  planListView.classList.remove('hidden');
}

btnPlanBack.addEventListener('click', async () => {
  closePlanDetail();
  try {
    await refreshPlanData();
  } catch (err) {
    console.warn('刷新复习计划列表失败', err);
  }
});
btnPlanDetailEdit.addEventListener('click', () => {
  if (detailPlan) openPlanEdit(detailPlan);
});
btnPlanDetailUse.addEventListener('click', async () => {
  if (!backend || !detailPlanId) return;
  try {
    await backend.ActivateReviewPlan(detailPlanId);
    showSettingsToast(`已切换到：${detailPlan ? detailPlan.name : '该计划'}`);
    await refreshPlanData();
    await openPlanDetail(detailPlanId);
  } catch (err) {
    console.warn('切换复习计划失败', err);
    showSettingsToast('切换失败：' + errorText(err), 'error');
  }
});

btnNewPlan.addEventListener('click', openPlanCreate);
btnSavePlan.addEventListener('click', savePlan);
planSearch.addEventListener('input', () => {
  planQuery = planSearch.value;
  renderPlans();
});

// ===== 单词库 =====
function selectedLibrary() {
  return libraries.find((l) => l.id === selectedLibraryId) || null;
}

function renderLibrarySelect() {
  librarySelect.replaceChildren();
  if (!libraries.length) {
    const opt = document.createElement('option');
    opt.value = '';
    opt.textContent = '暂无词库';
    librarySelect.appendChild(opt);
    librarySelect.disabled = true;
    return;
  }
  librarySelect.disabled = false;
  for (const lib of libraries) {
    const opt = document.createElement('option');
    opt.value = String(lib.id);
    opt.textContent = `${lib.name}（${lib.wordCount}）`;
    librarySelect.appendChild(opt);
  }
  librarySelect.value = String(selectedLibraryId);
}

function updateLibraryDeleteButton() {
  const lib = selectedLibrary();
  const show = !!lib && !lib.isDefault;
  btnDeleteLibrary.classList.toggle('hidden', !show);
}

function renderWords() {
  const q = wordQuery.trim().toLowerCase();
  const list = q ? words.filter((w) => {
    const hay = [w.word, (w.accepted || []).join(' '), w.pos || '', w.detail || ''].join(' ').toLowerCase();
    return hay.includes(q);
  }) : words;

  wordTableBody.replaceChildren();
  if (!list.length) {
    const tr = document.createElement('tr');
    const td = makeEl('td', 'table-empty', words.length ? '没有匹配的单词' : '暂无单词');
    td.colSpan = 4;
    tr.appendChild(td);
    wordTableBody.appendChild(tr);
    return;
  }

  for (const item of list) {
    const tr = document.createElement('tr');

    const wordTd = document.createElement('td');
    wordTd.appendChild(makeEl('div', 'cell-word', item.word));
    if (item.pos) wordTd.appendChild(makeEl('div', 'cell-pos', item.pos));
    tr.appendChild(wordTd);

    const meanTd = makeEl('td', 'cell-meanings', (item.accepted || []).join(' / ') || '—');
    tr.appendChild(meanTd);

    const due = formatDue(item.dueAt);
    tr.appendChild(makeEl('td', 'cell-due' + (due.now ? ' is-due' : ''), due.text));

    const actionTd = document.createElement('td');
    const actions = makeEl('div', 'row-actions');
    actions.appendChild(actionButton('编辑', 'btn btn--table', () => openWordEdit(item)));
    actions.appendChild(actionButton('删除', 'btn btn--table btn--table-danger', async () => {
      if (!window.confirm(`确定从当前词库删除单词 "${item.word}" 吗？\n如果它不再属于其他词库，它的记忆进度也会一并删除。`)) return;
      try {
        await backend.DeleteWord(selectedLibraryId, item.word);
        await refreshWordTab();
        showSettingsToast(`已删除：${item.word}`);
      } catch (err) {
        console.warn('删除单词失败', err);
        showSettingsToast('删除失败：' + errorText(err), 'error');
      }
    }));
    actionTd.appendChild(actions);
    tr.appendChild(actionTd);
    wordTableBody.appendChild(tr);
  }
}

async function refreshWords() {
  if (!selectedLibraryId) {
    words = [];
    renderWords();
    return;
  }
  const items = await backend.ListWords(selectedLibraryId);
  words = Array.isArray(items) ? items : [];
  renderWords();
}

async function refreshWordTab() {
  if (!backend) return;
  libraries = await backend.ListLibraries();
  wordCount.textContent = String(libraries.reduce((sum, lib) => sum + (lib.wordCount || 0), 0));
  if (!libraries.some((lib) => lib.id === selectedLibraryId)) {
    selectedLibraryId = libraries.length ? libraries[0].id : null;
  }
  renderLibrarySelect();
  updateLibraryDeleteButton();
  await refreshWords();
}

librarySelect.addEventListener('change', async () => {
  selectedLibraryId = parseInt(librarySelect.value, 10) || null;
  updateLibraryDeleteButton();
  await refreshWords();
});

wordSearch.addEventListener('input', () => {
  wordQuery = wordSearch.value;
  renderWords();
});

btnNewLibrary.addEventListener('click', () => {
  newLibraryName.value = '';
  openModal(libraryModal);
  setTimeout(() => newLibraryName.focus(), 30);
});

async function createLibrary() {
  if (!backend) return;
  const name = newLibraryName.value.trim();
  if (!name) { newLibraryName.focus(); showSettingsToast('请输入词库名称', 'error'); return; }
  try {
    const id = await backend.AddLibrary(name);
    selectedLibraryId = id;
    closeAllModals();
    showSettingsToast(`已创建词库：${name}`);
    await refreshWordTab();
  } catch (err) {
    console.warn('新建词库失败', err);
    showSettingsToast('创建失败：' + errorText(err), 'error');
  }
}

btnCreateLibrary.addEventListener('click', createLibrary);

btnDeleteLibrary.addEventListener('click', async () => {
  const lib = selectedLibrary();
  if (!backend || !lib) return;
  if (!window.confirm(`确定删除词库「${lib.name}」吗？\n其中不属于其他词库的单词和记忆进度也会被删除。`)) return;
  try {
    await backend.DeleteLibrary(lib.id);
    selectedLibraryId = null;
    showSettingsToast(`已删除词库：${lib.name}`);
    await refreshWordTab();
  } catch (err) {
    console.warn('删除词库失败', err);
    showSettingsToast('删除失败：' + errorText(err), 'error');
  }
});

btnAddWordOpen.addEventListener('click', () => {
  const lib = selectedLibrary();
  if (!lib) { showSettingsToast('请先新建一个词库', 'error'); return; }
  editingWord = null;
  wordModalTitle.textContent = `添加单词 · ${lib.name}`;
  btnAddWord.textContent = '添加';
  newWord.value = '';
  newPos.value = '';
  newAccepted.value = '';
  newDetail.value = '';
  openModal(wordModal);
  setTimeout(() => newWord.focus(), 30);
});

function openWordEdit(item) {
  const lib = selectedLibrary();
  if (!lib) return;
  editingWord = item.word;
  wordModalTitle.textContent = `编辑单词 · ${lib.name}`;
  btnAddWord.textContent = '保存';
  newWord.value = item.word;
  newPos.value = item.pos || '';
  newAccepted.value = (item.accepted || []).join(' / ');
  newDetail.value = item.detail || '';
  openModal(wordModal);
  setTimeout(() => { newWord.focus(); newWord.select(); }, 30);
}

async function addWordFromForm() {
  if (!backend) return;
  const lib = selectedLibrary();
  if (!lib) { showSettingsToast('请先新建一个词库', 'error'); return; }
  const word = newWord.value.trim();
  const accepted = newAccepted.value.trim();
  if (!word) { newWord.focus(); showSettingsToast('请输入单词', 'error'); return; }
  if (!accepted) { newAccepted.focus(); showSettingsToast('请输入至少一个可接受释义', 'error'); return; }
  const originalWord = editingWord;
  try {
    if (originalWord !== null) {
      await backend.UpdateWord(lib.id, originalWord, word, accepted, newPos.value.trim(), newDetail.value.trim());
      editingWord = null;
      closeAllModals();
      await refreshWordTab();
      showSettingsToast(`已保存：${word}`);
    } else {
      await backend.AddWord(lib.id, word, accepted, newPos.value.trim(), newDetail.value.trim());
      closeAllModals();
      await refreshWordTab();
      showSettingsToast(`已添加到「${lib.name}」：${word}`);
    }
  } catch (err) {
    console.warn('保存单词失败', err);
    showSettingsToast((originalWord !== null ? '保存失败：' : '添加失败：') + errorText(err), 'error');
  }
}

btnAddWord.addEventListener('click', addWordFromForm);

// Enter 提交（避开输入法选词状态）
[newLibraryName].forEach((input) => {
  input.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' && !e.isComposing && e.keyCode !== 229) {
      e.preventDefault();
      createLibrary();
    }
  });
});
[newWord, newAccepted, newPos].forEach((input) => {
  input.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' && !e.isComposing && e.keyCode !== 229) {
      e.preventDefault();
      addWordFromForm();
    }
  });
});
[newPlanName, newPlanInterval, newPlanMax, newPlanStart, newPlanEnd].forEach((input) => {
  input.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' && !e.isComposing && e.keyCode !== 229) {
      e.preventDefault();
      savePlan();
    }
  });
});

// 关闭模态框：右上角 ×、取消按钮、点击遮罩、Esc
document.querySelectorAll('[data-close]').forEach((btn) => {
  btn.addEventListener('click', () => document.getElementById(btn.dataset.close).classList.add('hidden'));
});
document.querySelectorAll('.modal').forEach((modal) => {
  modal.addEventListener('mousedown', (e) => {
    if (e.target === modal) modal.classList.add('hidden');
  });
});
document.addEventListener('keydown', (e) => {
  if (e.key === 'Escape') closeAllModals();
});
document.getElementById('btnCancelPlan').addEventListener('click', closeAllModals);
document.getElementById('btnCancelLibrary').addEventListener('click', closeAllModals);
document.getElementById('btnCancelAddWord').addEventListener('click', closeAllModals);

// ===== 立即抽查 =====
btnTriggerNow.addEventListener('click', async () => {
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
      if (detailPlanId) await openPlanDetail(detailPlanId);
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
    await refreshWordTab();
    await refreshPlanData();
  } catch (err) {
    console.warn('加载设置数据失败', err);
    showSettingsToast('读取设置失败：' + errorText(err), 'error');
  }
})();

console.log('PetVocab 设置页前端已就绪');
