package main

// 待办相关的 App 绑定：一句话录入（LLM 优先、规则兜底）、按月列表、勾完成、统计。

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"timer/internal/llm"
	"timer/internal/settings"
	"timer/internal/todo"
	"timer/internal/todoparse"
)

// llmTimeout 一次 LLM 解析最多等多久；超时就退回规则解析，录入不能被网络卡死。
const llmTimeout = 20 * time.Second

// errNoStore 待办库没初始化。只有单测里直接构造 App 才会碰到。
var errNoStore = errors.New("待办库未初始化")

// todoPath 待办文件与配置文件同目录。
func todoPath() string {
	p, err := settings.Path()
	if err != nil {
		return "todos.json"
	}
	return filepath.Join(filepath.Dir(p), "todos.json")
}

// AddTodo 一句话录入：配置了 LLM 先问模型，失败回退内置规则。
func (a *App) AddTodo(text string) (todo.Todo, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return todo.Todo{}, todoparse.ErrEmpty
	}
	if a.todos == nil {
		return todo.Todo{}, errNoStore
	}
	now := a.nowOrTime()
	draft, by := a.parseDraft(text, now)
	return a.todos.Add(draft, text, by)
}

// parseDraft 配置了 LLM 就先问它，任何失败都回退规则解析。
func (a *App) parseDraft(text string, now time.Time) (todo.Draft, string) {
	a.mu.RLock()
	cfg := a.cfg
	a.mu.RUnlock()
	if cfg.LLMConfigured() {
		base := a.ctx
		if base == nil {
			base = context.Background()
		}
		ctx, cancel := context.WithTimeout(base, llmTimeout)
		defer cancel()
		client := &llm.Client{BaseURL: cfg.LLMBaseURL, APIKey: cfg.LLMApiKey, Model: cfg.LLMModel, HTTP: a.llmHTTP}
		d, err := client.ParseTodo(ctx, now, text)
		if err == nil {
			return d, todo.ParsedByLLM
		}
		fmt.Println("LLM 解析失败，回退规则解析:", err)
	}
	d, _ := todoparse.Parse(now, text)
	return d, todo.ParsedByRules
}

// TodosForMonth 返回某月（"YYYY-MM"）的待办；月份非法按当月。
func (a *App) TodosForMonth(month string) ([]todo.Todo, error) {
	if a.todos == nil {
		return []todo.Todo{}, nil
	}
	if _, err := time.Parse("2006-01", month); err != nil {
		month = a.nowOrTime().Format("2006-01")
	}
	return a.todos.ForMonth(month), nil
}

// TodoStats 返回热力图与周统计。
func (a *App) TodoStats() todo.Stats {
	if a.todos == nil {
		return todo.Stats{Days: []todo.DayCount{}, Weeks: []todo.Week{}}
	}
	return a.todos.Stats(a.nowOrTime())
}

// ToggleTodo 勾完成 / 取消完成。
func (a *App) ToggleTodo(id string) (todo.Todo, error) {
	if a.todos == nil {
		return todo.Todo{}, errNoStore
	}
	return a.todos.Toggle(strings.TrimSpace(id))
}

// DeleteTodo 删除一条待办。
func (a *App) DeleteTodo(id string) error {
	if a.todos == nil {
		return errNoStore
	}
	return a.todos.Delete(strings.TrimSpace(id))
}

// UpdateTodo 手动改标题 / 日期 / 时刻 / 标签。
func (a *App) UpdateTodo(t todo.Todo) error {
	if a.todos == nil {
		return errNoStore
	}
	return a.todos.Update(t)
}

// nowOrTime 返回注入的时钟，没有就用系统时间。
func (a *App) nowOrTime() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}
