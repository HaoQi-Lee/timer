(function () {
  'use strict';

  const $ = (id) => document.getElementById(id);
  const api = () => window.go.main.App;

  const PANEL_SIZE = [760, 700];
  const HEAT_WEEKS = 18;
  const WEEKDAYS = ['日', '一', '二', '三', '四', '五', '六'];
  const SLOT_LABEL = { morning: '上午', afternoon: '下午', evening: '晚上' };
  const TAG_CLASS = { '工作': 'work', '学习': 'study', '健康': 'health', '生活': 'life' };

  // 面板状态
  let open = false;
  let viewMonth = '';    // 'YYYY-MM'，月历正在看的月份
  let selectedDate = ''; // 'YYYY-MM-DD'，月历里选中的那天
  let statusFilter = 'all';
  let tagFilter = '';
  let monthTodos = [];   // viewMonth 里的待办
  let stats = { days: [], weeks: [] };
  let tags = [];         // 当月出现过的标签
  let editingId = null;  // 正在行内编辑的那条
  let statusTimer = null;

  // ---------- 小工具 ----------
  const pad2 = (n) => (n < 10 ? '0' : '') + n;
  const ymd = (d) => d.getFullYear() + '-' + pad2(d.getMonth() + 1) + '-' + pad2(d.getDate());
  const todayStr = () => ymd(new Date());
  const parseDate = (s) => { const p = s.split('-').map(Number); return new Date(p[0], p[1] - 1, p[2]); };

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

  // ---------- 数据 ----------
  async function refresh() {
    if (!open) return;
    try {
      const [list, st] = await Promise.all([api().TodosForMonth(viewMonth), api().TodoStats()]);
      monthTodos = list || [];
      stats = st || { days: [], weeks: [] };
    } catch (e) {
      console.error('读取待办失败', e);
      monthTodos = [];
      stats = { days: [], weeks: [] };
    }
    tags = Array.from(new Set(monthTodos.map((t) => t.tag))).filter(Boolean);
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
    if (!viewMonth) {
      viewMonth = todayStr().slice(0, 7);
      selectedDate = todayStr();
    }
    $('todoInput').focus();
    refresh();
  }

  function closePanel(resize) {
    $('todoOverlay').classList.remove('show');
    open = false;
    editingId = null;
    if (resize !== false) setSize(window.WIDGET_SIZE || [340, 540]);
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
    const p = viewMonth.split('-').map(Number);
    const d = new Date(p[0], p[1] - 1 + delta, 1);
    viewMonth = d.getFullYear() + '-' + pad2(d.getMonth() + 1);
    if (selectedDate.slice(0, 7) !== viewMonth) selectedDate = '';
    refresh();
  }

  function goToday() {
    viewMonth = todayStr().slice(0, 7);
    selectedDate = todayStr();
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
    const t = monthTodos.find((x) => x.id === id);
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
    renderDayList();
    renderHeat();
    renderWeeks();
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

  function renderCalendar() {
    const p = viewMonth.split('-').map(Number);
    $('calTitle').textContent = p[0] + '年' + p[1] + '月';
    const grid = $('calGrid');
    grid.innerHTML = '';
    const lead = (new Date(p[0], p[1] - 1, 1).getDay() + 6) % 7; // 周一 = 0
    const days = new Date(p[0], p[1], 0).getDate();
    const today = todayStr();

    for (let i = 0; i < lead; i++) grid.appendChild(el('div', 'cal-cell blank'));
    for (let d = 1; d <= days; d++) {
      const date = viewMonth + '-' + pad2(d);
      const list = monthTodos.filter((t) => t.date === date && matchesFilter(t));
      const cell = el('div', 'cal-cell' + (date === today ? ' today' : '') + (date === selectedDate ? ' selected' : ''));
      cell.title = list.length ? list.length + ' 项' : '';
      if (list.some((t) => !t.done && date < today)) cell.classList.add('has-overdue');
      cell.appendChild(el('span', 'cal-num', String(d)));

      // 最多三个彩点：颜色 = 标签，空心 = 已完成；再多的显示 +N
      const dots = el('div', 'cal-dots');
      list.slice(0, 3).forEach((t) => {
        const dot = el('i', 'dot ' + (TAG_CLASS[t.tag] || 'life') + (t.done ? ' done' : ''));
        dot.title = (t.time ? t.time + ' ' : '') + t.title;
        dots.appendChild(dot);
      });
      cell.appendChild(dots);
      if (list.length > 3) cell.appendChild(el('span', 'cal-more', '+' + (list.length - 3)));

      cell.addEventListener('click', () => { selectedDate = date; renderCalendar(); renderDayList(); });
      grid.appendChild(cell);
    }
    const trailing = (7 - ((lead + days) % 7)) % 7;
    for (let i = 0; i < trailing; i++) grid.appendChild(el('div', 'cal-cell blank'));
  }

  function renderDayList() {
    const box = $('dayList');
    box.innerHTML = '';
    if (!selectedDate) {
      $('dayTitle').textContent = '';
      box.appendChild(el('p', 'empty', '点一个日期看那天的待办'));
      return;
    }
    const d = parseDate(selectedDate);
    const today = todayStr();
    $('dayTitle').textContent =
      (d.getMonth() + 1) + '月' + d.getDate() + '日 周' + WEEKDAYS[d.getDay()] + (selectedDate === today ? ' · 今天' : '');
    const onDay = monthTodos.filter((t) => t.date === selectedDate);
    const list = onDay.filter(matchesFilter);
    if (!list.length) {
      box.appendChild(el('p', 'empty', onDay.length ? '这一天的待办都被筛选掉了' : '这一天没有待办'));
      return;
    }
    list.forEach((t) => box.appendChild(editingId === t.id ? editRow(t) : todoRow(t, selectedDate < today)));
  }

  // todoRow 一行待办：圆圈、时刻、标题、标签、编辑、删除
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

  // editRow 把一行换成四个输入框 + 保存 / 取消；Enter 保存，Esc 取消（不冒泡到关闭面板）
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

  // ---------- 热力图与周统计 ----------
  // renderHeat 18 列 × 7 行（周一起），每格颜色深浅 = 当天完成数；未来的格子压暗，今天描边
  function renderHeat() {
    const grid = $('heatGrid');
    grid.innerHTML = '';
    const labels = ['一', '二', '三', '四', '五', '六', '日'];
    const today = todayStr();
    for (let r = 0; r < 7; r++) {
      grid.appendChild(el('span', 'heat-label', labels[r]));
      for (let w = 0; w < HEAT_WEEKS; w++) {
        const d = stats.days[w * 7 + r];
        const cell = el('i', 'heat-cell');
        if (d) {
          if (d.level > 0) cell.classList.add('l' + d.level);
          cell.title = d.date + ' · 完成 ' + d.count;
          if (d.date === today) cell.classList.add('today');
          if (d.date > today) cell.classList.add('future');
        }
        grid.appendChild(cell);
      }
    }
  }

  // renderWeeks 18 根柱子 = 每周完成数（相对 18 周里的最大值），上面四个数字是汇总
  function renderWeeks() {
    const weeks = stats.weeks || [];
    const max = weeks.reduce((m, w) => Math.max(m, w.done), 0);
    const box = $('weekBars');
    box.innerHTML = '';
    weeks.forEach((w) => {
      const col = el('div', 'bar-col');
      col.title = w.start + ' 这周 · 计划 ' + w.planned + ' · 完成 ' + w.done;
      const bar = el('div', 'bar-fill');
      bar.style.height = (w.done > 0 ? Math.max(0.12, w.done / max) * 100 : 3) + '%';
      col.appendChild(bar);
      box.appendChild(col);
    });

    const sum = $('statSum');
    sum.innerHTML = '';
    addStat(sum, stats.thisWeekDone + '/' + stats.thisWeekPlanned, '本周');
    addStat(sum, (stats.streakDays || 0) + ' 天', '连续完成');
    addStat(sum, Math.round((stats.completionRate || 0) * 100) + '%', '完成率');
    addStat(sum, String(stats.overdue || 0), '逾期', (stats.overdue || 0) > 0);
  }

  function addStat(box, value, label, warn) {
    const s = el('span', 'stat' + (warn ? ' warn' : ''));
    s.appendChild(el('b', null, value));
    s.appendChild(el('small', null, label));
    box.appendChild(s);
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

  window.TodoPanel = { open: openPanel, close: closePanel, isOpen };
})();
