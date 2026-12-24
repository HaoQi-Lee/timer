(function () {
  'use strict';

  const $ = (id) => document.getElementById(id);
  const api = () => window.go.main.App;

  const PANEL_SIZE = [760, 700];
  const WEEKDAYS = ['日', '一', '二', '三', '四', '五', '六'];

  // 面板状态
  let open = false;
  let viewMonth = '';    // 'YYYY-MM'，月历正在看的月份
  let selectedDate = ''; // 'YYYY-MM-DD'，月历里选中的那天
  let statusTimer = null;

  // ---------- 小工具 ----------
  const pad2 = (n) => (n < 10 ? '0' : '') + n;
  const ymd = (d) => d.getFullYear() + '-' + pad2(d.getMonth() + 1) + '-' + pad2(d.getDate());
  const todayStr = () => ymd(new Date());
  const parseDate = (s) => { const p = s.split('-').map(Number); return new Date(p[0], p[1] - 1, p[2]); };

  function setSize(size) {
    try {
      window.runtime.WindowSetSize(size[0], size[1]);
    } catch (e) {
      console.error('调整窗口大小失败', e);
    }
  }

  // 面板里的状态行：解析结果 / 错误提示
  function setStatus(text, tone) {
    const box = $('todoStatus');
    box.textContent = text || '';
    box.className = 'todo-status' + (tone ? ' ' + tone : '');
    clearTimeout(statusTimer);
    if (tone === 'ok') {
      statusTimer = setTimeout(() => { box.textContent = ''; box.className = 'todo-status'; }, 4000);
    }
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
  }

  function closePanel(resize) {
    $('todoOverlay').classList.remove('show');
    open = false;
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
      setStatus('已放到 ' + describe(t) + ' · ' + parsedByLabel(t.parsedBy), 'ok');
    } catch (e) {
      setStatus('添加失败：' + e, 'err');
    } finally {
      input.disabled = false;
      $('btnAddTodo').disabled = false;
      input.focus();
    }
  }

  // ---------- 事件 ----------
  $('btnCloseTodo').addEventListener('click', () => closePanel());
  $('btnAddTodo').addEventListener('click', addTodo);
  $('todoInput').addEventListener('keydown', (e) => { if (e.key === 'Enter') addTodo(); });

  window.TodoPanel = { open: openPanel, close: closePanel, isOpen };
})();
