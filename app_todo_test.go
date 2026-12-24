package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"timer/internal/salary"
	"timer/internal/settings"
	"timer/internal/todo"
	"timer/internal/todoparse"
)

// newTodoApp 造一个带临时待办库、时钟固定的 App。
func newTodoApp(t *testing.T, now time.Time) (*App, *todo.Store) {
	t.Helper()
	store, err := todo.Open(filepath.Join(t.TempDir(), "todos.json"))
	if err != nil {
		t.Fatal(err)
	}
	store.SetNow(func() time.Time { return now })
	a := &App{cfg: settings.Default(), todos: store, now: func() time.Time { return now }}
	return a, store
}

func TestAddTodoUsesRulesWhenLLMNotConfigured(t *testing.T) {
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.Local)
	a, _ := newTodoApp(t, now)
	got, err := a.AddTodo("  明天下午3点写周报  ")
	if err != nil {
		t.Fatal(err)
	}
	if got.ParsedBy != todo.ParsedByRules || got.Date != "2026-12-25" || got.Time != "15:00" || got.Raw != "明天下午3点写周报" {
		t.Errorf("应走规则解析并去掉首尾空白: %+v", got)
	}
}

func TestAddTodoUsesLLMWhenConfigured(t *testing.T) {
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.Local)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if len(req.Messages) != 2 || !strings.Contains(req.Messages[1].Content, "下周复盘") {
			t.Errorf("请求应带原句: %+v", req.Messages)
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"title\":\"复盘\",\"date\":\"2026-12-28\",\"time\":\"\",\"tag\":\"工作\",\"slot\":\"\"}"}}]}`))
	}))
	defer srv.Close()
	a, _ := newTodoApp(t, now)
	a.cfg.LLMBaseURL, a.cfg.LLMModel = srv.URL, "fake"
	a.llmHTTP = srv.Client()

	got, err := a.AddTodo("下周复盘")
	if err != nil {
		t.Fatal(err)
	}
	if got.ParsedBy != todo.ParsedByLLM || got.Title != "复盘" || got.Date != "2026-12-28" || got.Tag != todo.TagWork {
		t.Errorf("应采用 LLM 结果: %+v", got)
	}
}

func TestAddTodoFallsBackWhenLLMFails(t *testing.T) {
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.Local)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	a, _ := newTodoApp(t, now)
	a.cfg.LLMBaseURL, a.cfg.LLMModel = srv.URL, "fake"
	a.llmHTTP = srv.Client()

	got, err := a.AddTodo("明天下午3点写周报")
	if err != nil {
		t.Fatal(err)
	}
	if got.ParsedBy != todo.ParsedByRules || got.Date != "2026-12-25" {
		t.Errorf("LLM 失败应回退规则: %+v", got)
	}
}

func TestAddTodoEmpty(t *testing.T) {
	a, _ := newTodoApp(t, time.Now())
	if _, err := a.AddTodo("   "); !errors.Is(err, todoparse.ErrEmpty) {
		t.Errorf("空输入应返回 ErrEmpty，实际 %v", err)
	}
}

func TestTodoBindings(t *testing.T) {
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.Local)
	a, _ := newTodoApp(t, now)
	a.AddTodo("明天写周报")   // 12-25
	b, _ := a.AddTodo("后天体检") // 12-26

	if list, _ := a.TodosForMonth("2026-12"); len(list) != 2 {
		t.Errorf("12 月应有 2 条，实际 %d", len(list))
	}
	if list, _ := a.TodosForMonth("bad"); len(list) != 2 {
		t.Errorf("非法月份应按当月算，实际 %d 条", len(list))
	}
	if st := a.TodoStats(); st.ThisWeekPlanned != 2 || len(st.Days) != todo.HeatWeeks*7 {
		t.Errorf("统计不对: 本周计划 %d，热力格 %d", st.ThisWeekPlanned, len(st.Days))
	}

	if _, err := a.ToggleTodo(b.ID); err != nil {
		t.Fatal(err)
	}
	if st := a.TodoStats(); st.ThisWeekDone != 1 {
		t.Errorf("勾完一条后本周应完成 1，实际 %d", st.ThisWeekDone)
	}
	if err := a.UpdateTodo(todo.Todo{ID: b.ID, Title: "体检复查", Date: "2026-12-27", Tag: todo.TagHealth}); err != nil {
		t.Fatal(err)
	}
	if err := a.DeleteTodo(b.ID); err != nil {
		t.Fatal(err)
	}
	if err := a.DeleteTodo(b.ID); !errors.Is(err, todo.ErrNotFound) {
		t.Errorf("重复删除应返回 ErrNotFound，实际 %v", err)
	}
	if list, _ := a.TodosForMonth("2026-12"); len(list) != 1 {
		t.Errorf("删除后应剩 1 条，实际 %d", len(list))
	}
}

func TestSnapshotTodoStrip(t *testing.T) {
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.Local)
	a, _ := newTodoApp(t, now)
	a.AddTodo("15:00 写周报")
	it, _ := a.AddTodo("买菜")
	a.ToggleTodo(it.ID)
	a.AddTodo("2026-12-20 交报销")

	s := a.snapshot(now, salary.Rates{}, 0, 0)
	if s.TodoTotal != 2 || s.TodoDone != 1 || s.TodoOverdue != 1 || s.TodoNext != "逾期 · 12/20 交报销" {
		t.Errorf("快照小条字段不对: done=%d total=%d overdue=%d next=%q", s.TodoDone, s.TodoTotal, s.TodoOverdue, s.TodoNext)
	}
}
