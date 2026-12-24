(function () {
  'use strict';

  const $ = (id) => document.getElementById(id);
  const api = () => window.go.main.App;

  const PANEL_SIZE = [920, 700];
  const WEEKDAYS = ['日', '一', '二', '三', '四', '五', '六'];
  const TAG_CLASS = { '工作': 'work', '学习': 'study', '健康': 'health', '生活': 'life' };
  const SLOT_LABEL = { morning: '上午', afternoon: '下午', evening: '晚上' };
  const MIN_ROWS = 5; // 月历至少 5 行：2 月那种 4 周就排满的月份也多露一周下月
  const LINE_H = 17;  // 格子里一行待办的高度，和 todo.css 的 .cal-todo / .cal-more 保持一致

  // 面板状态
  let open = false;
  let viewMonth = '';    // 'YYYY-MM'，月历正在看的月份
  let selectedDate = ''; // 'YYYY-MM-DD'，当天弹窗正在看的那天
  let statusFilter = 'all';
  let tagFilter = '';
  let gridTodos = [];    // 月历可见范围里的待办（含前后月补齐的那几天）
  let tags = [];         // 可见范围里出现过的标签
  let editingId = null;  // 正在行内编辑的那条
  let statusTimer = null;

  // ---------- 小工具 ----------
  const pad2 = (n) => (n < 10 ? '0' : '') + n;
  const ymd = (d) => d.getFullYear() + '-' + pad2(d.getMonth() + 1) + '-' + pad2(d.getDate());
  const todayStr = () => ymd(new Date());
  const parseDate = (s) => { const p = s.split('-').map(Number); return new Date(p[0], p[1] - 1, p[2]); };
  // monthShift 把 'YYYY-MM' 往前 / 往后挪几个月
  const monthShift = (m, delta) => {
    const p = m.split('-').map(Number);
    const d = new Date(p[0], p[1] - 1 + delta, 1);
    return d.getFullYear() + '-' + pad2(d.getMonth() + 1);
  };

  function el(tag, cls, text) {
    const n = document.createElement(tag);
    if (cls) n.className = cls;
    if (text !== undefined) n.textContent = text;
    return n;
  }

  function makeInput(cls, type, value, placeholder) {
    const i = document.createElement('input');
    i.type = type;
    i.className = cls;
    i.value = value || '';
    if (placeholder) i.placeholder = placeholder;
    return i;
  }

  function setSize(size) {
    try {
      window.runtime.WindowSetSize(size[0], size[1]);
    } catch (e) {
      console.error('调整窗口大小失败', e);
    }
  }

  // 输入行右侧的状态文字：解析结果 / 错误提示。单行省略，完整内容放 title 里
  function setStatus(text, tone) {
    const box = $('todoStatus');
    box.textContent = text || '';
    box.title = text || '';
    box.className = 'todo-status' + (tone ? ' ' + tone : '');
    clearTimeout(statusTimer);
    if (tone === 'ok') {
      statusTimer = setTimeout(() => { box.textContent = ''; box.title = ''; box.className = 'todo-status'; }, 4000);
    }
  }

  // matchesFilter 一条待办在当前筛选下要不要显示
  function matchesFilter(t) {
    const statusOk = statusFilter === 'all' || (statusFilter === 'done') === !!t.done;
    return statusOk && (!tagFilter || t.tag === tagFilter);
  }

  const dayOpen = () => $('dayOverlay').classList.contains('show');

  // ---------- 数据 ----------
  // refresh 拉当前月和前后两个月：月历首尾用前后月的日期补齐，那几天也要有待办
  async function refresh() {
    if (!open) return;
    try {
      const lists = await Promise.all([-1, 0, 1].map((d) => api().TodosForMonth(monthShift(viewMonth, d))));
      gridTodos = lists.flat();
    } catch (e) {
      console.error('读取待办失败', e);
      gridTodos = [];
    }
    tags = Array.from(new Set(gridTodos.map((t) => t.tag))).filter(Boolean);
    if (tagFilter && tags.indexOf(tagFilter) < 0) tagFilter = '';
    renderAll();
  }

  // ---------- 开合 ----------
  function isOpen() { return open; }

  function openPanel() {
    $('overlay').classList.remove('show'); // 与设置面板互斥
    $('todoOverlay').classList.add('show');
    setSize(PANEL_SIZE);
    open = true;
    if (!viewMonth) viewMonth = todayStr().slice(0, 7);
    $('todoInput').focus();
    refresh();
  }

  function closePanel(resize) {
    closeDay();
    $('todoOverlay').classList.remove('show');
    open = false;
    editingId = null;
    if (resize !== false) setSize(window.WIDGET_SIZE || [340, 540]);
  }

  // escape 给 app.js 的全局 Esc 用：当天弹窗开着先关弹窗，否则关面板
  function escape() {
    if (dayOpen()) closeDay();
    else closePanel();
  }

  // ---------- 当天弹窗 ----------
  function openDay(date) {
    selectedDate = date;
    editingId = null;
    const prev = document.querySelector('#calGrid .cal-cell.selected');
    if (prev) prev.classList.remove('selected');
    const cur = document.querySelector('#calGrid .cal-cell[data-date="' + date + '"]');
    if (cur) cur.classList.add('selected');
    renderDayList();
    $('dayOverlay').classList.add('show');
  }

  function closeDay() {
    $('dayOverlay').classList.remove('show');
    editingId = null;
  }

  // ---------- 录入 ----------
  // describe 把落点说成人话：12月25日 周五 15:00
  function describe(t) {
    const d = parseDate(t.date);
    return (d.getMonth() + 1) + '月' + d.getDate() + '日 周' + WEEKDAYS[d.getDay()] + (t.time ? ' ' + t.time : '');
  }

  function parsedByLabel(by) {
    if (by === 'llm') return 'AI 解析';
    if (by === 'rules') return '规则解析';
    return '手动';
  }

  async function addTodo() {
    const input = $('todoInput');
    const text = input.value.trim();
    if (!text) {
      input.focus();
      return;
    }
    input.disabled = true;
    $('btnAddTodo').disabled = true;
    setStatus('解析中…', 'muted');
    try {
      const t = await api().AddTodo(text);
      input.value = '';
      viewMonth = t.date.slice(0, 7);
      selectedDate = t.date;
      statusFilter = 'all';
      tagFilter = '';
      setStatus('已放到 ' + describe(t) + ' · ' + parsedByLabel(t.parsedBy), 'ok');
      await refresh();
    } catch (e) {
      setStatus('添加失败：' + e, 'err');
    } finally {
      input.disabled = false;
      $('btnAddTodo').disabled = false;
      input.focus();
    }
  }

  // ---------- 操作 ----------
  async function toggle(id) {
    try {
      await api().ToggleTodo(id);
      await refresh();
    } catch (e) {
      setStatus('操作失败：' + e, 'err');
    }
  }

  async function remove(id) {
    try {
      await api().DeleteTodo(id);
      if (editingId === id) editingId = null;
      await refresh();
    } catch (e) {
      setStatus('删除失败：' + e, 'err');
    }
  }

  function shiftMonth(delta) {
    viewMonth = monthShift(viewMonth, delta);
    refresh();
  }

  function goToday() {
    viewMonth = todayStr().slice(0, 7);
    refresh();
  }

  // ---------- 行内编辑 ----------
  function startEdit(id) {
    editingId = id;
    renderDayList();
  }

  function cancelEdit() {
    editingId = null;
    renderDayList();
  }

  async function saveEdit(id) {
    const row = $('dayList').querySelector('.todo-row[data-id="' + id + '"]');
    const t = gridTodos.find((x) => x.id === id);
    if (!row || !t) return;
    t.title = row.querySelector('.edit-title').value.trim();
    t.date = row.querySelector('.edit-date').value;
    t.time = row.querySelector('.edit-time').value;
    t.tag = row.querySelector('.edit-tag').value;
    if (!t.title || !t.date) {
      setStatus('标题和日期不能为空', 'err');
      return;
    }
    try {
      await api().UpdateTodo(t);
      editingId = null;
      setStatus('已更新', 'ok');
      viewMonth = t.date.slice(0, 7);
      selectedDate = t.date;
      await refresh();
    } catch (e) {
      setStatus('保存失败：' + e, 'err');
    }
  }

  // ---------- 渲染 ----------
  function renderAll() {
    renderFilters();
    renderCalendar();
    if (dayOpen()) renderDayList();
  }

  function renderFilters() {
    document.querySelectorAll('#statusFilter button').forEach((b) => {
      b.classList.toggle('on', b.dataset.status === statusFilter);
    });
    const chips = $('tagFilter');
    chips.innerHTML = '';
    const all = el('button', 'chip' + (tagFilter === '' ? ' on' : ''), '全部');
    all.addEventListener('click', () => { tagFilter = ''; renderAll(); });
    chips.appendChild(all);
    tags.forEach((tag) => {
      const c = el('button', 'chip ' + (TAG_CLASS[tag] || 'life') + (tagFilter === tag ? ' on' : ''), tag);
      c.addEventListener('click', () => { tagFilter = tagFilter === tag ? '' : tag; renderAll(); });
      chips.appendChild(c);
    });
    $('calToday').style.visibility = viewMonth === todayStr().slice(0, 7) ? 'hidden' : 'visible';
  }

  // renderCalendar 5 或 6 行 × 7 列，从本月 1 号所在那周的周一起，首尾用前后月日期补齐
  function renderCalendar() {
    const p = viewMonth.split('-').map(Number);
    $('calTitle').textContent = p[0] + '年' + p[1] + '月';
    const grid = $('calGrid');
    grid.innerHTML = '';
    const first = new Date(p[0], p[1] - 1, 1);
    const lead = (first.getDay() + 6) % 7; // 周一 = 0
    const days = new Date(p[0], p[1], 0).getDate();
    const rows = Math.max(MIN_ROWS, Math.ceil((lead + days) / 7));
    const start = new Date(first);
    start.setDate(start.getDate() - lead);
    const today = todayStr();

    for (let i = 0; i < rows * 7; i++) {
      const d = new Date(start);
      d.setDate(start.getDate() + i);
      grid.appendChild(dayCell(d, d.getMonth() + 1 !== p[1], today));
    }
    fitCells();
  }

  // dayCell 一格：左上日期，下面按行列出当天待办，放不下的由 fitCells 折成 +N
  function dayCell(d, out, today) {
    const date = ymd(d);
    const list = gridTodos.filter((t) => t.date === date && matchesFilter(t));
    const cell = el('div', 'cal-cell' + (out ? ' out' : '') + (date === today ? ' today' : '') + (date === selectedDate ? ' selected' : ''));
    cell.dataset.date = date;
    if (list.some((t) => !t.done && date < today)) cell.classList.add('has-overdue');
    cell.appendChild(el('span', 'cal-num', out ? (d.getMonth() + 1) + '/' + d.getDate() : String(d.getDate())));

    const box = el('div', 'cal-todos');
    list.forEach((t) => box.appendChild(cellTodo(t, date < today)));
    const more = el('div', 'cal-more');
    more.style.display = 'none';
    box.appendChild(more);
    cell.appendChild(box);

    cell.addEventListener('click', () => openDay(date));
    return cell;
  }

  // cellTodo 格子里的一行：圆点（颜色 = 标签）、时刻、标题。点圆点完成，点其余地方打开当天弹窗
  function cellTodo(t, overdueDay) {
    const overdue = !t.done && overdueDay;
    const line = el('div', 'cal-todo ' + (TAG_CLASS[t.tag] || 'life') + (t.done ? ' done' : '') + (overdue ? ' overdue' : ''));
    line.title = (t.time ? t.time + ' ' : '') + t.title + (t.raw && t.raw !== t.title ? '（原句：' + t.raw + '）' : '');

    const check = el('button', 'cal-check', t.done ? '●' : '○');
    check.title = t.done ? '标记为未完成' : '标记为完成';
    check.addEventListener('click', (e) => { e.stopPropagation(); toggle(t.id); });
    line.appendChild(check);

    if (overdue) line.appendChild(el('span', 'cal-time', '逾期'));
    else if (t.time) line.appendChild(el('span', 'cal-time', t.time));
    line.appendChild(el('span', 'cal-text', t.title));
    return line;
  }

  // fitCells 量一格能放几行，超出的隐藏并折成 +N（+N 自己占一行）
  function fitCells() {
    if (!open) return;
    const first = $('calGrid').querySelector('.cal-cell .cal-todos');
    if (!first) return;
    const fit = Math.max(1, Math.floor(first.clientHeight / LINE_H));
    document.querySelectorAll('#calGrid .cal-cell').forEach((cell) => {
      const items = cell.querySelectorAll('.cal-todo');
      const more = cell.querySelector('.cal-more');
      const total = items.length;
      const show = total > fit ? Math.max(0, fit - 1) : total;
      items.forEach((it, i) => { it.style.display = i < show ? '' : 'none'; });
      if (more) {
        const overflow = total > fit;
        more.style.display = overflow ? '' : 'none';
        if (overflow) more.textContent = '+' + (total - show);
      }
    });
  }

  function renderDayList() {
    if (!selectedDate) return;
    const box = $('dayList');
    box.innerHTML = '';
    const d = parseDate(selectedDate);
    const today = todayStr();
    $('dayTitle').textContent =
      (d.getMonth() + 1) + '月' + d.getDate() + '日 周' + WEEKDAYS[d.getDay()] + (selectedDate === today ? ' · 今天' : '');
    const onDay = gridTodos.filter((t) => t.date === selectedDate);
    const list = onDay.filter(matchesFilter);
    if (!list.length) {
      box.appendChild(el('p', 'empty', onDay.length ? '这一天的待办都被筛选掉了' : '这一天没有待办'));
      return;
    }
    list.forEach((t) => box.appendChild(editingId === t.id ? editRow(t) : todoRow(t, selectedDate < today)));
  }

  // todoRow 弹窗里的一行待办：圆圈、时刻、标题、标签、编辑、删除
  function todoRow(t, overdueDay) {
    const overdue = !t.done && overdueDay;
    const row = el('div', 'todo-row' + (t.done ? ' done' : '') + (overdue ? ' overdue' : ''));
    row.dataset.id = t.id;

    const check = el('button', 'todo-check', t.done ? '●' : '○');
    check.title = t.done ? '标记为未完成' : '标记为完成';
    check.addEventListener('click', () => toggle(t.id));

    const time = el('span', 'todo-time', overdue ? '逾期' : (t.time || SLOT_LABEL[t.slot] || ''));
    if (overdue && t.time) time.title = t.time;
    const title = el('span', 'todo-title', t.title);
    if (t.raw && t.raw !== t.title) title.title = '原句：' + t.raw;
    const tag = el('span', 'tag ' + (TAG_CLASS[t.tag] || 'life'), t.tag);

    const edit = el('button', 'row-btn', '✎');
    edit.title = '编辑';
    edit.addEventListener('click', () => startEdit(t.id));
    const del = el('button', 'row-btn danger', '✕');
    del.title = '删除';
    del.addEventListener('click', () => remove(t.id));

    row.appendChild(check);
    row.appendChild(time);
    row.appendChild(title);
    row.appendChild(tag);
    row.appendChild(edit);
    row.appendChild(del);
    return row;
  }

  // editRow 把一行换成四个输入框 + 保存 / 取消；Enter 保存，Esc 取消（不冒泡到关弹窗）
  function editRow(t) {
    const row = el('div', 'todo-row editing');
    row.dataset.id = t.id;
    row.appendChild(makeInput('edit-title', 'text', t.title, '标题'));
    row.appendChild(makeInput('edit-date', 'date', t.date));
    row.appendChild(makeInput('edit-time', 'time', t.time));

    const sel = document.createElement('select');
    sel.className = 'edit-tag';
    Object.keys(TAG_CLASS).forEach((tag) => {
      const o = el('option', null, tag);
      o.value = tag;
      if (tag === t.tag) o.selected = true;
      sel.appendChild(o);
    });
    row.appendChild(sel);

    const save = el('button', 'row-btn', '✓');
    save.title = '保存';
    save.addEventListener('click', () => saveEdit(t.id));
    const cancel = el('button', 'row-btn danger', '✕');
    cancel.title = '取消';
    cancel.addEventListener('click', cancelEdit);
    row.appendChild(save);
    row.appendChild(cancel);

    row.addEventListener('keydown', (e) => {
      if (e.key === 'Enter') {
        e.preventDefault();
        saveEdit(t.id);
      }
      if (e.key === 'Escape') {
        e.stopPropagation();
        cancelEdit();
      }
    });
    return row;
  }

  // ---------- 事件 ----------
  $('btnCloseTodo').addEventListener('click', () => closePanel());
  $('btnAddTodo').addEventListener('click', addTodo);
  $('todoInput').addEventListener('keydown', (e) => { if (e.key === 'Enter') addTodo(); });
  $('calPrev').addEventListener('click', () => shiftMonth(-1));
  $('calNext').addEventListener('click', () => shiftMonth(1));
  $('calToday').addEventListener('click', goToday);
  document.querySelectorAll('#statusFilter button').forEach((b) => {
    b.addEventListener('click', () => { statusFilter = b.dataset.status; renderAll(); });
  });
  $('btnCloseDay').addEventListener('click', closeDay);
  $('dayOverlay').addEventListener('click', (e) => { if (e.target === $('dayOverlay')) closeDay(); });
  // 窗口尺寸变了（打开面板时撑大）格子高度跟着变，重新算每格能放几行
  window.addEventListener('resize', fitCells);

  window.TodoPanel = { open: openPanel, close: closePanel, escape, isOpen };
})();
