// ===== PetVocab 独立设置窗口逻辑 =====
// 标签页：复习计划 / 单词库 / 关于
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
const groupNote         = document.getElementById('groupNote');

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
const newPos            = document.getElementById('newPos');
const newAccepted       = document.getElementById('newAccepted');
const newDetail         = document.getElementById('newDetail');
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
function actionButton(text, className, handler) {
  const btn = makeEl('button', className, text);
  btn.type = 'button';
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
  const windowMinutes = Number(overview && overview.groupWindowMinutes) || 10;
  const groupLimit = Number(overview && overview.groupLimit) || 10;
  groupNote.textContent = `下次复习时间相差不超过 ${windowMinutes} 分钟的单词会自动编成一组（每组最多 ${groupLimit} 个）；到期的单词会按时间先后继续分组复习。`;
}

async function refreshReviewOverview() {
  if (!backend) return;
  const overview = await backend.GetReviewOverview();
  renderReviewOverview(overview);
}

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
    td.colSpan = 6;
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

    const meanTd = makeEl('td', 'cell-meanings', (item.accepted || []).join(' / ') || '—');
    tr.appendChild(meanTd);

    const mastery = masteryValue(item.mastery);
    const masteryTd = document.createElement('td');
    const masteryWrap = makeEl('div', 'cell-mastery');
    const bar = makeEl('div', 'mastery-bar');
    const fill = makeEl('div', 'mastery-bar__fill');
    if (mastery >= 80) fill.classList.add('mastery-bar__fill--high');
    fill.style.width = `${mastery}%`;
    bar.appendChild(fill);
    masteryWrap.appendChild(bar);
    masteryWrap.appendChild(makeEl('span', 'cell-mastery__value', `${mastery}%`));
    masteryTd.appendChild(masteryWrap);
    tr.appendChild(masteryTd);

    const due = formatDue(item.dueAt);
    tr.appendChild(makeEl('td', 'cell-due' + (due.now ? ' is-due' : ''), due.text));

    const actionTd = document.createElement('td');
    const actions = makeEl('div', 'row-actions');
    actions.appendChild(actionButton('编辑', 'btn btn--table', () => openWordEdit(item)));
    actions.appendChild(actionButton('重新学习', 'btn btn--table btn--table-relearn', () => openRelearnModal([item.word])));
    actions.appendChild(actionButton('删除', 'btn btn--table btn--table-danger', async () => {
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

// ===== 添加 / 编辑 / 删除单词 =====
btnAddWordOpen.addEventListener('click', () => {
  editingWord = null;
  wordModalTitle.textContent = '添加单词';
  btnAddWord.textContent = '添加';
  newWord.value = '';
  newPos.value = '';
  newAccepted.value = '';
  newDetail.value = '';
  openModal(wordModal);
  setTimeout(() => newWord.focus(), 30);
});

function openWordEdit(item) {
  editingWord = item.word;
  wordModalTitle.textContent = '编辑单词';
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
  const word = newWord.value.trim();
  const accepted = newAccepted.value.trim();
  if (!word) { newWord.focus(); showSettingsToast('请输入单词', 'error'); return; }
  if (!accepted) { newAccepted.focus(); showSettingsToast('请输入至少一个可接受释义', 'error'); return; }
  const originalWord = editingWord;
  try {
    if (originalWord !== null) {
      await backend.UpdateWord(originalWord, word, accepted, newPos.value.trim(), newDetail.value.trim());
      editingWord = null;
    } else {
      await backend.AddWord(word, accepted, newPos.value.trim(), newDetail.value.trim());
    }
    closeAllModals();
    selectedWords.clear();
    await refreshWordListSafely();
    await refreshReviewOverview();
    showSettingsToast(originalWord !== null ? `已保存：${word}` : `已添加：${word}`);
  } catch (err) {
    console.warn('保存单词失败', err);
    showSettingsToast((originalWord !== null ? '保存失败：' : '添加失败：') + errorText(err), 'error');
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
    await refreshReviewOverview();
    await refreshWordList();
  } catch (err) {
    console.warn('加载设置数据失败', err);
    showSettingsToast('读取设置失败：' + errorText(err), 'error');
  }
})();

console.log('PetVocab 设置页前端已就绪');
