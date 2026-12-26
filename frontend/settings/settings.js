// ===== wordling 独立设置窗口逻辑 =====
// 标签页：复习计划 / 单词库 / 软件设置 / 关于
// 复习计划显示内置自动节奏和整体进度；单词库支持搜索、按掌握程度筛选、分页和重新学习。

const backend = window.go?.main?.App;

// --- DOM ---
const settings      = document.getElementById('settings');
const settingsToast = document.getElementById('settingsToast');
const wordCount     = document.getElementById('wordCount');

const stageTableBody    = document.getElementById('stageTableBody');
const overviewTotal     = document.getElementById('overviewTotal');
const overviewMastered  = document.getElementById('overviewMastered');
const overviewDue       = document.getElementById('overviewDue');
const nextReviewAt      = document.getElementById('nextReviewAt');
const reviewPetName     = document.getElementById('reviewPetName');
const reviewTimeHelp    = document.getElementById('reviewTimeHelp');
const reviewTimeTip     = document.getElementById('reviewTimeTip');
const btnGoAbout        = document.getElementById('btnGoAbout');
const autoStartToggle   = document.getElementById('autoStartToggle');
const doNotDisturbToggle= document.getElementById('doNotDisturbToggle');
const doNotDisturbDescription = document.getElementById('doNotDisturbDescription');
const appVersionText    = document.getElementById('appVersionText');
const hotkeyList        = document.getElementById('hotkeyList');
const btnResetHotkeys   = document.getElementById('btnResetHotkeys');

const wordSearch        = document.getElementById('wordSearch');
const masteryFilter     = document.getElementById('masteryFilter');
const btnRelearnSelected= document.getElementById('btnRelearnSelected');
const btnAddWordOpen    = document.getElementById('btnAddWordOpen');
const wordTableBody     = document.getElementById('wordTableBody');
const selectAllWords    = document.getElementById('selectAllWords');

const wordPageSummary   = document.getElementById('wordPageSummary');
const pageSizeSelect    = document.getElementById('pageSizeSelect');
const btnPrevPage       = document.getElementById('btnPrevPage');
const wordPageNumber    = document.getElementById('wordPageNumber');
const btnNextPage       = document.getElementById('btnNextPage');

const wordModal         = document.getElementById('wordModal');
const wordModalTitle    = document.getElementById('wordModalTitle');
const newWord           = document.getElementById('newWord');
const wordLookupStatus  = document.getElementById('wordLookupStatus');
const wordPhoneticArea  = document.getElementById('wordPhoneticArea');
const wordDict          = document.getElementById('wordDict');
const wordTabs          = document.querySelectorAll('.word-tab');
const btnAddWord        = document.getElementById('btnAddWord');

const relearnModal      = document.getElementById('relearnModal');
const relearnMessage    = document.getElementById('relearnMessage');
const btnConfirmRelearn = document.getElementById('btnConfirmRelearn');

let toastTimer = null;
let words = [];
let wordQuery = '';
let masteryQuery = 'all';
let wordPage = 1;
let wordPageSize = 50;
let wordTotal = 0;
let wordTotalPages = 1;
let selectedWords = new Set();
let editingWord = null;
let pendingRelearnWords = [];
let searchTimer = null;
let dictState = { phonetic: '', translation: '', definition: '', forms: '', tags: '' };
let activeDictTab = 'translation';
let editingDictField = null;
let lookupSeq = 0;
let lookupTimer = null;
let doNotDisturbGameDetected = false;
let doNotDisturbSaving = false;
let hotkeyConfigs = [];
let capturingHotkeyAction = null;
let hotkeySaving = false;
let hotkeyStatusRefreshTimer = null;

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

function formatNextReview(nextReviewAt) {
  if (!nextReviewAt) return '暂无';
  const ms = nextReviewAt * 1000;
  const d = new Date(ms);
  if (Number.isNaN(d.getTime())) return '暂无';
  if (ms <= Date.now()) return '现在';
  const pad = (n) => String(n).padStart(2, '0');
  const time = `${pad(d.getHours())}:${pad(d.getMinutes())}`;
  const sameDay = d.toDateString() === new Date().toDateString();
  if (sameDay) return `今天 ${time}`;
  const sameYear = d.getFullYear() === new Date().getFullYear();
  return sameYear ? `${d.getMonth() + 1}月${d.getDate()}日 ${time}` : `${d.getFullYear()}年${d.getMonth() + 1}月${d.getDate()}日 ${time}`;
}

// ===== 复习计划总览 =====
const ROW_ACTION_ICONS = {
  detail: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M2.5 12s3.5-6.5 9.5-6.5S21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12Z"/><circle cx="12" cy="12" r="3"/></svg>',
  relearn: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M20 11a8 8 0 1 0-2.3 6.1"/><path d="M20 4v7h-7"/></svg>',
  delete: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 7h16"/><path d="M10 11v6"/><path d="M14 11v6"/><path d="M6 7l1 12h10l1-12"/><path d="M9 7V4h6v3"/></svg>',
};

function iconActionButton(tip, className, svg, handler) {
  const btn = makeEl('button', 'row-icon-btn ' + className);
  btn.type = 'button';
  btn.dataset.tip = tip;
  btn.setAttribute('aria-label', tip);
  btn.innerHTML = svg;
  btn.addEventListener('click', handler);
  return btn;
}

function masteryValue(value) {
  const n = Number(value);
  if (!Number.isFinite(n)) return 0;
  return Math.max(0, Math.min(100, Math.round(n)));
}

function renderReviewOverview(overview) {
  const stages = Array.isArray(overview && overview.stages) ? overview.stages : [];
  stageTableBody.replaceChildren();
  if (!stages.length) {
    const tr = document.createElement('tr');
    const td = makeEl('td', 'table-empty', '暂无复习阶段');
    td.colSpan = 2;
    tr.appendChild(td);
    stageTableBody.appendChild(tr);
  } else {
    for (const stage of stages) {
      const tr = document.createElement('tr');
      tr.appendChild(makeEl('td', 'cell-stage', `第 ${stage.number} 阶段`));
      tr.appendChild(makeEl('td', 'cell-interval', stage.interval));
      stageTableBody.appendChild(tr);
    }
  }
  const total = Number(overview && overview.totalWords) || 0;
  overviewTotal.textContent = String(total);
  overviewMastered.textContent = String(Number(overview && overview.masteredWords) || 0);
  overviewDue.textContent = String(Number(overview && overview.dueWords) || 0);
  nextReviewAt.textContent = formatNextReview(overview && overview.nextReviewAt);
  reviewPetName.textContent = (overview && overview.petName) || 'Haru';
  wordCount.textContent = String(total);
}

async function refreshReviewOverview() {
  if (!backend) return;
  const overview = await backend.GetReviewOverview();
  renderReviewOverview(overview);
}

async function refreshAppSettings() {
  if (!backend) return;
  const appSettings = await backend.GetAppSettings();
  if (autoStartToggle) {
    autoStartToggle.checked = !!(appSettings && appSettings.autoStart);
    autoStartToggle.disabled = false;
  }
  if (doNotDisturbToggle) {
    doNotDisturbGameDetected = !!(appSettings && appSettings.gameDetected);
    doNotDisturbToggle.checked = !!(appSettings && appSettings.doNotDisturb);
    doNotDisturbToggle.disabled = doNotDisturbGameDetected || doNotDisturbSaving;
    if (doNotDisturbDescription) {
      doNotDisturbDescription.textContent = doNotDisturbGameDetected
        ? '检测到游戏正在运行，已自动开启勿扰模式。'
        : '开启后，鼠标移到屏幕边缘时桌宠不会滑出，也不会主动提问。';
    }
  }
  const version = (appSettings && appSettings.version) || '0.1.0';
  appVersionText.textContent = `当前版本 ${version}`;
  hotkeyConfigs = Array.isArray(appSettings && appSettings.hotkeys) ? appSettings.hotkeys : [];
  if (!capturingHotkeyAction) renderHotkeyList();
}

// ===== 全局快捷键 =====
const HOTKEY_CODE_KEYS = (() => {
  const keys = {};
  for (let c = 65; c <= 90; c++) {
    const letter = String.fromCharCode(c);
    keys['Key' + letter] = letter;
  }
  for (let d = 0; d <= 9; d++) keys['Digit' + d] = String(d);
  for (let i = 1; i <= 12; i++) keys['F' + i] = 'F' + i;
  Object.assign(keys, {
    Comma: ',', Period: '.', Slash: '/', Semicolon: ';', Quote: "'",
    BracketLeft: '[', BracketRight: ']', Backslash: '\\', Minus: '-',
    Equal: '=', Backquote: '`', Space: 'Space', Enter: 'Enter', Tab: 'Tab',
    Backspace: 'Backspace', Delete: 'Delete', Insert: 'Insert', Home: 'Home',
    End: 'End', PageUp: 'PageUp', PageDown: 'PageDown', ArrowUp: 'Up',
    ArrowDown: 'Down', ArrowLeft: 'Left', ArrowRight: 'Right',
  });
  return keys;
})();

function hotkeyStatusInfo(item) {
  if (!item || !item.accelerator) return { text: '未设置，不会触发', kind: 'is-empty' };
  if (item.error) return { text: `未生效：${item.error}`, kind: 'is-error' };
  if (item.registered) return { text: '已生效', kind: 'is-ok' };
  return { text: '等待桌宠生效…', kind: 'is-pending' };
}

function renderHotkeyList() {
  if (!hotkeyList) return;
  hotkeyList.replaceChildren();
  if (!hotkeyConfigs.length) {
    hotkeyList.appendChild(makeEl('div', 'hotkey-empty', '暂无快捷键配置'));
    return;
  }
  for (const item of hotkeyConfigs) {
    const row = makeEl('div', 'hotkey-row');
    row.dataset.action = item.action || '';

    const text = makeEl('div', 'hotkey-row__text');
    text.appendChild(makeEl('div', 'hotkey-row__label', item.label || '快捷键'));
    if (item.description) text.appendChild(makeEl('div', 'hotkey-row__desc', item.description));

    const capturing = capturingHotkeyAction === item.action;
    const statusInfo = capturing
      ? { text: '请按下新的组合键；按 Esc 取消，按 Backspace 清除。', kind: 'is-pending' }
      : hotkeyStatusInfo(item);
    text.appendChild(makeEl('div', 'hotkey-row__status ' + statusInfo.kind, statusInfo.text));
    row.appendChild(text);

    let keyText = item.accelerator || '未设置';
    if (capturing) keyText = '请按下快捷键…';
    const keyBtn = makeEl('button',
      'hotkey-key' + (!item.accelerator ? ' is-empty' : '') + (capturing ? ' is-capturing' : ''),
      keyText);
    keyBtn.type = 'button';
    keyBtn.disabled = hotkeySaving;
    keyBtn.title = capturing ? '按下新的组合键' : '点击重新录制';
    keyBtn.setAttribute('aria-label', capturing
      ? `${item.label || '快捷键'}：请按下新的组合键`
      : `${item.label || '快捷键'}：${item.accelerator || '未设置'}，点击重新录制`);
    keyBtn.addEventListener('click', (e) => {
      e.stopPropagation();
      startHotkeyCapture(item.action);
    });
    row.appendChild(keyBtn);
    hotkeyList.appendChild(row);
  }
}

function startHotkeyCapture(action) {
  if (!backend || hotkeySaving || !action) return;
  if (capturingHotkeyAction === action) return;
  capturingHotkeyAction = action;
  renderHotkeyList();
}

function acceleratorFromKeyEvent(e) {
  const key = HOTKEY_CODE_KEYS[e.code];
  if (!key) return '';
  const modifiers = [];
  if (e.ctrlKey) modifiers.push('Ctrl');
  if (e.altKey) modifiers.push('Alt');
  if (e.shiftKey) modifiers.push('Shift');
  if (e.metaKey) modifiers.push('Win');
  if (!modifiers.length) return '';
  return `${modifiers.join('+')}+${key}`;
}

function scheduleHotkeyStatusRefresh() {
  clearTimeout(hotkeyStatusRefreshTimer);
  hotkeyStatusRefreshTimer = setTimeout(async () => {
    hotkeyStatusRefreshTimer = null;
    if (capturingHotkeyAction || hotkeySaving) return;
    try {
      await refreshAppSettings();
    } catch (err) {
      console.warn('刷新快捷键状态失败', err);
    }
  }, 900);
}

async function saveHotkey(action, accelerator) {
  if (!backend) return;
  hotkeySaving = true;
  renderHotkeyList();
  try {
    await backend.SetHotkey(action, accelerator);
    showSettingsToast(accelerator ? `已保存快捷键：${accelerator}` : '已清除该快捷键');
    await refreshAppSettings();
    scheduleHotkeyStatusRefresh();
  } catch (err) {
    console.warn('保存快捷键失败', err);
    showSettingsToast('保存快捷键失败：' + errorText(err), 'error');
  } finally {
    hotkeySaving = false;
    if (!capturingHotkeyAction) renderHotkeyList();
  }
}

document.addEventListener('keydown', (e) => {
  if (!capturingHotkeyAction) return;
  e.preventDefault();
  e.stopPropagation();
  e.stopImmediatePropagation();

  const action = capturingHotkeyAction;
  const noModifiers = !e.ctrlKey && !e.altKey && !e.shiftKey && !e.metaKey;
  if (e.key === 'Escape' && noModifiers) {
    capturingHotkeyAction = null;
    renderHotkeyList();
    return;
  }
  if (noModifiers && (e.key === 'Backspace' || e.key === 'Delete')) {
    capturingHotkeyAction = null;
    saveHotkey(action, '');
    return;
  }
  if (['Control', 'Alt', 'Shift', 'Meta'].includes(e.key)) return;
  const accelerator = acceleratorFromKeyEvent(e);
  if (!accelerator) {
    showSettingsToast('请至少按下一个修饰键（Ctrl / Alt / Shift / Win）和一个主键', 'error');
    return;
  }
  capturingHotkeyAction = null;
  saveHotkey(action, accelerator);
}, true);

document.addEventListener('mousedown', (e) => {
  if (!capturingHotkeyAction) return;
  if (e.target instanceof Element && e.target.closest('.hotkey-key')) return;
  capturingHotkeyAction = null;
  renderHotkeyList();
});

btnResetHotkeys.addEventListener('click', async () => {
  if (!backend || hotkeySaving) return;
  if (!window.confirm('确定将所有全局快捷键恢复为默认值吗？')) return;
  capturingHotkeyAction = null;
  hotkeySaving = true;
  renderHotkeyList();
  try {
    await backend.ResetHotkeys();
    showSettingsToast('已恢复默认快捷键');
    await refreshAppSettings();
    scheduleHotkeyStatusRefresh();
  } catch (err) {
    console.warn('恢复默认快捷键失败', err);
    showSettingsToast('恢复默认快捷键失败：' + errorText(err), 'error');
  } finally {
    hotkeySaving = false;
    if (!capturingHotkeyAction) renderHotkeyList();
  }
});

function bindToggleSetting(toggle, {
  save, enabledToast, disabledToast, failureLabel,
  onStart, onSaved, onFinish, isLocked,
}) {
  if (!toggle) return;
  toggle.addEventListener('change', async () => {
    if (!backend) return;
    const enabled = toggle.checked;
    toggle.disabled = true;
    if (onStart) onStart();
    try {
      await save(enabled);
      showSettingsToast(enabled ? enabledToast : disabledToast);
      if (onSaved) await onSaved();
    } catch (err) {
      toggle.checked = !enabled;
      console.warn(failureLabel, err);
      showSettingsToast(`${failureLabel}：${errorText(err)}`, 'error');
    } finally {
      if (onFinish) onFinish();
      toggle.disabled = isLocked ? isLocked() : false;
    }
  });
}

bindToggleSetting(autoStartToggle, {
  save: (enabled) => backend.SetAutoStart(enabled),
  enabledToast: '已开启开机自启',
  disabledToast: '已关闭开机自启',
  failureLabel: '开机自启设置失败',
});

bindToggleSetting(doNotDisturbToggle, {
  save: (enabled) => backend.SetDoNotDisturb(enabled),
  enabledToast: '已开启勿扰模式',
  disabledToast: '已关闭勿扰模式',
  failureLabel: '勿扰模式设置失败',
  onStart: () => { doNotDisturbSaving = true; },
  onSaved: refreshAppSettings,
  onFinish: () => { doNotDisturbSaving = false; },
  isLocked: () => doNotDisturbGameDetected,
});

let reviewTipTimer = null;

function showReviewTimeTip() {
  clearTimeout(reviewTipTimer);
  reviewTimeTip.classList.add('is-visible');
  reviewTimeHelp.setAttribute('aria-expanded', 'true');
}

function hideReviewTimeTipSoon() {
  clearTimeout(reviewTipTimer);
  reviewTipTimer = setTimeout(() => {
    reviewTimeTip.classList.remove('is-visible');
    reviewTimeHelp.setAttribute('aria-expanded', 'false');
  }, 160);
}

reviewTimeHelp.addEventListener('mouseenter', showReviewTimeTip);
reviewTimeHelp.addEventListener('mouseleave', hideReviewTimeTipSoon);
reviewTimeHelp.addEventListener('focus', showReviewTimeTip);
reviewTimeHelp.addEventListener('blur', hideReviewTimeTipSoon);
reviewTimeTip.addEventListener('mouseenter', showReviewTimeTip);
reviewTimeTip.addEventListener('mouseleave', hideReviewTimeTipSoon);
reviewTimeHelp.addEventListener('click', (e) => { e.preventDefault(); showReviewTimeTip(); });
reviewTimeHelp.addEventListener('keydown', (e) => {
  if (e.key === 'Enter' || e.key === ' ') {
    e.preventDefault();
    showReviewTimeTip();
  }
});
btnGoAbout.addEventListener('click', async () => {
  reviewTimeTip.classList.remove('is-visible');
  reviewTimeHelp.setAttribute('aria-expanded', 'false');
  switchTab('about');
  const body = document.getElementById('settingsBody');
  if (body) body.scrollTop = 0;
  await refreshCurrentTab();
});

// ===== 单词列表（全局，不分词库） =====
function syncSelectionControls() {
  const boxes = wordTableBody.querySelectorAll('input.row-check');
  boxes.forEach((box) => { box.checked = selectedWords.has(box.dataset.word); });
  const count = selectedWords.size;
  btnRelearnSelected.disabled = count === 0;
  btnRelearnSelected.textContent = count ? `重新学习所选 (${count})` : '重新学习所选';

  const pageWords = words.map((item) => item.word);
  const selectedOnPage = pageWords.filter((word) => selectedWords.has(word)).length;
  selectAllWords.disabled = pageWords.length === 0;
  selectAllWords.checked = pageWords.length > 0 && selectedOnPage === pageWords.length;
  selectAllWords.indeterminate = selectedOnPage > 0 && selectedOnPage < pageWords.length;
}

function renderPagination() {
  wordPageSummary.textContent = `共 ${wordTotal} 个单词`;
  wordPageNumber.textContent = `第 ${wordPage} / ${wordTotalPages} 页`;
  btnPrevPage.disabled = wordPage <= 1;
  btnNextPage.disabled = wordPage >= wordTotalPages;
  pageSizeSelect.value = String(wordPageSize);
}

function renderWords() {
  wordTableBody.replaceChildren();
  if (!words.length) {
    const tr = document.createElement('tr');
    const isFiltered = wordQuery.trim() !== '' || masteryQuery !== 'all';
    const td = makeEl('td', 'table-empty', isFiltered ? '没有符合条件的单词' : '暂无单词');
    td.colSpan = 5;
    tr.appendChild(td);
    wordTableBody.appendChild(tr);
    syncSelectionControls();
    return;
  }

  for (const item of words) {
    const tr = document.createElement('tr');

    const checkTd = document.createElement('td');
    checkTd.className = 'cell-check';
    const checkbox = document.createElement('input');
    checkbox.type = 'checkbox';
    checkbox.className = 'row-check';
    checkbox.dataset.word = item.word;
    checkbox.checked = selectedWords.has(item.word);
    checkbox.setAttribute('aria-label', `选择 ${item.word}`);
    checkbox.addEventListener('change', () => {
      if (checkbox.checked) selectedWords.add(item.word);
      else selectedWords.delete(item.word);
      syncSelectionControls();
    });
    checkTd.appendChild(checkbox);
    tr.appendChild(checkTd);

    const wordTd = document.createElement('td');
    wordTd.appendChild(makeEl('div', 'cell-word', item.word));
    if (item.pos) wordTd.appendChild(makeEl('div', 'cell-pos', item.pos));
    tr.appendChild(wordTd);

    const mastery = masteryValue(item.mastery);
    const masteryKey = mastery >= 100 ? 'full' : mastery >= 80 ? 'high' : mastery >= 40 ? 'mid' : mastery >= 1 ? 'low' : 'zero';
    const masteryLabel = item.masteryLabel || {
      zero: '未开始', low: '初步掌握', mid: '学习中', high: '熟悉', full: '已掌握',
    }[masteryKey];
    const masteryTd = document.createElement('td');
    masteryTd.appendChild(makeEl('span', `mastery-level mastery-level--${masteryKey}`, masteryLabel));
    tr.appendChild(masteryTd);

    const nextReviewDisplay = Number(item.nextReviewDisplay) || 0;
    const nextIsDue = nextReviewDisplay > 0 && nextReviewDisplay * 1000 <= Date.now();
    tr.appendChild(makeEl('td', 'cell-next-review' + (nextIsDue ? ' is-due' : ''), formatNextReview(nextReviewDisplay)));

    const actionTd = document.createElement('td');
    const actions = makeEl('div', 'row-actions');
    actions.appendChild(iconActionButton('详情', 'row-icon-btn--detail', ROW_ACTION_ICONS.detail, () => openWordEdit(item)));
    actions.appendChild(iconActionButton('重新学习', 'row-icon-btn--relearn', ROW_ACTION_ICONS.relearn, () => openRelearnModal([item.word])));
    actions.appendChild(iconActionButton('删除', 'row-icon-btn--delete', ROW_ACTION_ICONS.delete, async () => {
      if (!window.confirm(`确定删除单词 "${item.word}" 吗？\n它的释义、掌握程度和复习进度也会一并删除。`)) return;
      try {
        await backend.DeleteWord(item.word);
        selectedWords.delete(item.word);
        await refreshWordListSafely();
        await refreshReviewOverview();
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
  syncSelectionControls();
}

async function refreshWordList() {
  if (!backend) return;
  const result = await backend.ListWordsPage(wordQuery.trim(), masteryQuery, wordPage, wordPageSize);
  words = Array.isArray(result && result.items) ? result.items : [];
  wordTotal = Number(result && result.total) || 0;
  wordPage = Number(result && result.page) || 1;
  wordTotalPages = Math.max(1, Number(result && result.totalPages) || 1);
  wordPageSize = Number(result && result.pageSize) || 50;
  // 当前页可能因为删除/重置/搜索变化而不同，只保留当前页仍然存在的选择。
  const pageWordSet = new Set(words.map((w) => w.word));
  for (const word of Array.from(selectedWords)) {
    if (!pageWordSet.has(word)) selectedWords.delete(word);
  }
  renderWords();
  renderPagination();
}

async function refreshWordListSafely() {
  try {
    await refreshWordList();
  } catch (err) {
    console.warn('读取单词列表失败', err);
    showSettingsToast('读取单词列表失败：' + errorText(err), 'error');
  }
}

function clearSelectionAndReload() {
  selectedWords.clear();
  return refreshWordListSafely();
}

selectAllWords.addEventListener('change', () => {
  if (selectAllWords.checked) {
    for (const item of words) selectedWords.add(item.word);
  } else {
    for (const item of words) selectedWords.delete(item.word);
  }
  syncSelectionControls();
});

wordSearch.addEventListener('input', () => {
  wordQuery = wordSearch.value;
  wordPage = 1;
  selectedWords.clear();
  clearTimeout(searchTimer);
  searchTimer = setTimeout(() => { refreshWordListSafely(); }, 200);
});

masteryFilter.addEventListener('change', () => {
  masteryQuery = masteryFilter.value || 'all';
  wordPage = 1;
  clearSelectionAndReload();
});

pageSizeSelect.addEventListener('change', () => {
  wordPageSize = parseInt(pageSizeSelect.value, 10) || 50;
  wordPage = 1;
  clearSelectionAndReload();
});

btnPrevPage.addEventListener('click', () => {
  if (wordPage <= 1) return;
  wordPage--;
  clearSelectionAndReload();
});

btnNextPage.addEventListener('click', () => {
  if (wordPage >= wordTotalPages) return;
  wordPage++;
  clearSelectionAndReload();
});

// ===== 重新学习 =====
function openRelearnModal(list) {
  pendingRelearnWords = Array.from(new Set((list || []).map((word) => String(word).trim()).filter(Boolean)));
  if (!pendingRelearnWords.length) return;
  const count = pendingRelearnWords.length;
  if (count === 1) {
    relearnMessage.textContent = `将把 "${pendingRelearnWords[0]}" 的掌握程度重置为 0，并从 20 分钟后的第一阶段重新开始复习。原有的复习进度会丢失，确定继续吗？`;
  } else {
    relearnMessage.textContent = `将把所选 ${count} 个单词的掌握程度重置为 0，并从 20 分钟后的第一阶段重新开始复习。原有的复习进度会丢失，确定继续吗？`;
  }
  openModal(relearnModal);
  setTimeout(() => btnConfirmRelearn.focus(), 30);
}

btnRelearnSelected.addEventListener('click', () => {
  openRelearnModal(Array.from(selectedWords));
});

btnConfirmRelearn.addEventListener('click', async () => {
  if (!backend || !pendingRelearnWords.length) return;
  btnConfirmRelearn.disabled = true;
  try {
    const count = await backend.ResetWordsForRelearning(pendingRelearnWords);
    pendingRelearnWords = [];
    selectedWords.clear();
    closeAllModals();
    await refreshWordListSafely();
    await refreshReviewOverview();
    showSettingsToast(`已将 ${Number(count) || 0} 个单词重新加入复习计划`);
  } catch (err) {
    console.warn('重新学习失败', err);
    showSettingsToast('重新学习失败：' + errorText(err), 'error');
  } finally {
    btnConfirmRelearn.disabled = false;
  }
});

// ===== 添加 / 编辑单词（词典布局） =====
function emptyDictState() {
  return { phonetic: '', translation: '', definition: '', forms: '', tags: '' };
}

function setLookupStatus(text, kind = '') {
  wordLookupStatus.textContent = text || '';
  wordLookupStatus.className = 'word-lookup__status' + (kind ? ' word-lookup__status--' + kind : '');
}

function setActiveDictTab(tab) {
  activeDictTab = tab === 'definition' ? 'definition' : 'translation';
  wordTabs.forEach((btn) => {
    const active = btn.dataset.dictTab === activeDictTab;
    btn.classList.toggle('is-active', active);
    btn.setAttribute('aria-selected', active ? 'true' : 'false');
  });
}

function dictPencilButton(fieldKey, label) {
  const isEditing = editingDictField === fieldKey;
  const pencil = makeEl('button', 'dict-pencil', isEditing ? '✓' : '✎');
  pencil.type = 'button';
  pencil.title = isEditing ? `完成编辑${label}` : `编辑${label}`;
  pencil.setAttribute('aria-label', pencil.title);
  pencil.addEventListener('click', () => {
    editingDictField = isEditing ? null : fieldKey;
    renderWordDict(editingDictField);
  });
  return pencil;
}

function speakWord() {
  const word = newWord.value.trim();
  if (!word) { showSettingsToast('请先输入英文单词', 'error'); return; }
  if (!('speechSynthesis' in window) || typeof SpeechSynthesisUtterance === 'undefined') {
    showSettingsToast('当前环境不支持系统朗读', 'error');
    return;
  }
  try {
    window.speechSynthesis.cancel();
    const utterance = new SpeechSynthesisUtterance(word);
    utterance.lang = 'en-US';
    utterance.rate = 0.9;
    window.speechSynthesis.speak(utterance);
  } catch (err) {
    console.warn('朗读单词失败', err);
    showSettingsToast('朗读失败：' + errorText(err), 'error');
  }
}

function renderWordPhonetic() {
  wordPhoneticArea.replaceChildren();
  const text = dictState.phonetic.trim() ? `/${dictState.phonetic.replace(/^\/+|\/+$/g, '')}/` : '—';
  wordPhoneticArea.appendChild(makeEl('span', 'word-phonetic-text', text));
  const speak = makeEl('button', 'word-speak-btn', '🔊');
  speak.type = 'button';
  speak.title = '朗读单词';
  speak.setAttribute('aria-label', '朗读单词');
  speak.addEventListener('click', speakWord);
  wordPhoneticArea.appendChild(speak);
}

function renderWordDict(focusField) {
  renderWordPhonetic();
  wordDict.replaceChildren();

  // 释义 / 英文释义 tab 内容
  const panel = makeEl('div', 'word-def-panel');
  const panelContent = makeEl('div', 'word-def-panel__content');
  const activeKey = activeDictTab;
  const tabEditing = editingDictField === activeKey;
  if (tabEditing) {
    const editor = document.createElement('textarea');
    editor.className = 'dict-editor word-def-editor';
    editor.rows = activeKey === 'translation' ? 5 : 4;
    editor.value = dictState[activeKey] || '';
    editor.placeholder = activeKey === 'translation' ? '每行一个词性及释义，例如：\nn. 善行, 好处\na. 好的, 优良的' : '每行一条英文释义';
    editor.addEventListener('input', () => { dictState[activeKey] = editor.value; });
    editor.addEventListener('keydown', (e) => {
      if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); editingDictField = null; renderWordDict(); }
    });
    panelContent.appendChild(editor);
  } else {
    const text = (dictState[activeKey] || '').trim();
    if (text) {
      panelContent.appendChild(makeEl('pre', 'word-def-text', text));
    } else {
      panelContent.appendChild(makeEl('span', 'dict-placeholder', activeKey === 'translation' ? '暂无释义，点击右侧铅笔填写' : '暂无英文释义，点击右侧铅笔填写'));
    }
  }
  panel.appendChild(panelContent);
  panel.appendChild(dictPencilButton(activeKey, activeKey === 'translation' ? '释义' : '英文释义'));
  wordDict.appendChild(panel);

  // 词形变化（最高级、比较级、复数等）
  wordDict.appendChild(makeEl('div', 'word-section__title', '词形变化'));
  const formsRow = makeEl('div', 'word-inline-section');
  if (editingDictField === 'forms') {
    const editor = document.createElement('input');
    editor.type = 'text';
    editor.className = 'dict-editor';
    editor.value = dictState.forms || '';
    editor.placeholder = '例如：最高级：best；比较级：better';
    editor.addEventListener('input', () => { dictState.forms = editor.value; });
    editor.addEventListener('keydown', (e) => { if (e.key === 'Enter' || e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); editingDictField = null; renderWordDict(); } });
    formsRow.appendChild(editor);
  } else if ((dictState.forms || '').trim()) {
    formsRow.appendChild(makeEl('div', 'word-forms-text', dictState.forms.trim()));
  } else {
    formsRow.appendChild(makeEl('span', 'dict-placeholder', '暂无词形变化，点击右侧铅笔填写'));
  }
  formsRow.appendChild(dictPencilButton('forms', '词形变化'));
  wordDict.appendChild(formsRow);

  // 标签（中考、高考、雅思等）
  wordDict.appendChild(makeEl('div', 'word-section__title', '标签'));
  const tagsRow = makeEl('div', 'word-inline-section');
  if (editingDictField === 'tags') {
    const editor = document.createElement('input');
    editor.type = 'text';
    editor.className = 'dict-editor';
    editor.value = dictState.tags || '';
    editor.placeholder = '例如：中考 / 高考 / 雅思';
    editor.addEventListener('input', () => { dictState.tags = editor.value; });
    editor.addEventListener('keydown', (e) => { if (e.key === 'Enter' || e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); editingDictField = null; renderWordDict(); } });
    tagsRow.appendChild(editor);
  } else {
    const tags = (dictState.tags || '').split(/\s*[\/,，]\s*/).map((s) => s.trim()).filter(Boolean);
    if (tags.length) {
      const wrap = makeEl('div', 'word-tags');
      for (const tag of tags) wrap.appendChild(makeEl('span', 'word-tag', tag));
      tagsRow.appendChild(wrap);
    } else {
      tagsRow.appendChild(makeEl('span', 'dict-placeholder', '暂无标签，点击右侧铅笔填写'));
    }
  }
  tagsRow.appendChild(dictPencilButton('tags', '标签'));
  wordDict.appendChild(tagsRow);

  if (focusField && focusField !== 'phonetic') {
    const editor = wordDict.querySelector('.dict-editor');
    if (editor) { editor.focus(); if (editor.tagName === 'INPUT') editor.select(); }
  }
}

wordTabs.forEach((tab) => {
  tab.addEventListener('click', () => {
    setActiveDictTab(tab.dataset.dictTab);
    editingDictField = null;
    renderWordDict();
  });
});

function cancelWordLookup() {
  clearTimeout(lookupTimer);
  lookupTimer = null;
  lookupSeq++;
}

newWord.addEventListener('input', () => {
  if (editingWord !== null) return;
  clearTimeout(lookupTimer);
  const query = newWord.value.trim();
  const seq = ++lookupSeq;
  if (!query) {
    dictState = emptyDictState();
    editingDictField = null;
    setLookupStatus('输入英文单词后，会自动从本地 ECDICT 词库匹配词典内容。');
    renderWordDict();
    return;
  }
  setLookupStatus('正在本地 ECDICT 词库中查找…');
  lookupTimer = setTimeout(async () => {
    if (seq !== lookupSeq || editingWord !== null) return;
    try {
      const entry = await backend.LookupWord(query);
      if (seq !== lookupSeq || editingWord !== null) return;
      if (entry && entry.word) {
        dictState = {
          phonetic: entry.phonetic || '',
          translation: entry.translation || '',
          definition: entry.definition || '',
          forms: entry.forms || '',
          tags: entry.tags || '',
        };
        editingDictField = null;
        setLookupStatus(`已匹配本地 ECDICT 词条：${entry.word}。点击字段右侧铅笔可修改任意内容。`, 'ok');
      } else {
        dictState = emptyDictState();
        editingDictField = null;
        setLookupStatus('本地 ECDICT 未收录这个单词，可点击铅笔手动填写。', 'warn');
      }
      renderWordDict();
    } catch (err) {
      if (seq === lookupSeq) {
        setLookupStatus('查询本地 ECDICT 失败：' + errorText(err), 'error');
      }
    }
  }, 350);
});

btnAddWordOpen.addEventListener('click', () => {
  editingWord = null;
  cancelWordLookup();
  dictState = emptyDictState();
  editingDictField = null;
  setActiveDictTab('translation');
  wordModalTitle.textContent = '添加单词';
  btnAddWord.textContent = '添加';
  newWord.value = '';
  setLookupStatus('输入英文单词后，会自动从本地 ECDICT 词库匹配词典内容。');
  renderWordDict();
  openModal(wordModal);
  setTimeout(() => newWord.focus(), 30);
});

function openWordEdit(item) {
  editingWord = item.word;
  cancelWordLookup();
  dictState = {
    phonetic: item.phonetic || '',
    translation: item.translation || '',
    definition: item.definition || '',
    forms: item.forms || '',
    tags: item.tags || '',
  };
  editingDictField = null;
  setActiveDictTab('translation');
  wordModalTitle.textContent = '编辑单词';
  btnAddWord.textContent = '保存';
  newWord.value = item.word;
  setLookupStatus('编辑已有单词：点击字段右侧的铅笔即可修改。');
  renderWordDict();
  openModal(wordModal);
  setTimeout(() => { newWord.focus(); newWord.select(); }, 30);
}

async function saveWordFromForm() {
  if (!backend) return;
  const word = newWord.value.trim();
  const originalWord = editingWord;
  if (!word) { newWord.focus(); showSettingsToast('请输入英文单词', 'error'); return; }
  if (!(dictState.translation || '').trim()) {
    showSettingsToast('请点击“释义”右侧的铅笔填写中文释义', 'error');
    return;
  }
  btnAddWord.disabled = true;
  try {
    await backend.SaveWordForm({
      originalWord: originalWord === null ? '' : originalWord,
      word,
      phonetic: (dictState.phonetic || '').trim(),
      translation: dictState.translation,
      definition: dictState.definition,
      forms: (dictState.forms || '').trim(),
      tags: (dictState.tags || '').trim(),
    });
    cancelWordLookup();
    editingWord = null;
    closeAllModals();
    selectedWords.clear();
    await refreshWordListSafely();
    await refreshReviewOverview();
    showSettingsToast(originalWord !== null ? `已保存：${word}` : `已添加：${word}`);
  } catch (err) {
    console.warn('保存单词失败', err);
    showSettingsToast((originalWord !== null ? '保存失败：' : '添加失败：') + errorText(err), 'error');
  } finally {
    btnAddWord.disabled = false;
  }
}

btnAddWord.addEventListener('click', saveWordFromForm);
newWord.addEventListener('keydown', (e) => {
  if (e.key === 'Enter' && !e.isComposing && e.keyCode !== 229) {
    e.preventDefault();
    saveWordFromForm();
  }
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
document.getElementById('btnCancelAddWord').addEventListener('click', closeAllModals);
document.getElementById('btnCancelRelearn').addEventListener('click', closeAllModals);

// ===== 标签页切换 =====
async function refreshCurrentTab() {
  const activeTab = settings.querySelector('.tab.is-active');
  const name = activeTab ? activeTab.dataset.tab : 'plan';
  try {
  if (name === 'plan') {
    await refreshReviewOverview();
  } else if (name === 'words') {
    await refreshWordList();
  } else if (name === 'app') {
    await refreshAppSettings();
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

// 软件设置页打开期间定时刷新游戏检测状态，让自动勿扰的作用和原因及时展示。
setInterval(async () => {
  const activeTab = settings.querySelector('.tab.is-active');
  if (!activeTab || activeTab.dataset.tab !== 'app' || doNotDisturbSaving ||
      capturingHotkeyAction || hotkeySaving) return;
  try {
    await refreshAppSettings();
  } catch (err) {
    console.warn('刷新软件设置失败', err);
  }
}, 3000);

// ===== 初始加载 =====
(async function init() {
  try {
    await refreshReviewOverview();
    await refreshWordList();
    await refreshAppSettings();
  } catch (err) {
    console.warn('加载设置数据失败', err);
    showSettingsToast('读取设置失败：' + errorText(err), 'error');
  }
})();

console.log('wordling 设置页前端已就绪');
