package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"timer/internal/todo"
)

var fixedNow = time.Date(2026, 12, 24, 10, 0, 0, 0, time.Local)

// seen 记录假服务收到的请求，供断言。
type seen struct {
	mu  sync.Mutex
	req chatRequest
	hdr http.Header
}

// fakeLLM 起一个假的 /chat/completions 服务：回 status + canned 正文，并记下请求。
func fakeLLM(t *testing.T, status int, content string) (*httptest.Server, *seen) {
	t.Helper()
	got := &seen{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			t.Errorf("请求路径应以 /chat/completions 结尾，实际 %s", r.URL.Path)
		}
		got.mu.Lock()
		got.hdr = r.Header.Clone()
		_ = json.NewDecoder(r.Body).Decode(&got.req)
		got.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if status != http.StatusOK {
			_, _ = w.Write([]byte(`{"error":{"message":"boom"}}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": content}}},
		})
	}))
	return srv, got
}

func TestParseTodoRequestAndResponse(t *testing.T) {
	srv, got := fakeLLM(t, http.StatusOK, "```json\n{\"title\":\"写周报\",\"date\":\"2026-12-25\",\"time\":\"15:00\",\"tag\":\"工作\",\"slot\":\"\"}\n```")
	defer srv.Close()

	c := &Client{BaseURL: srv.URL + "/v1/", APIKey: "sk-test", Model: "test-model", HTTP: srv.Client()}
	d, err := c.ParseTodo(context.Background(), fixedNow, "明天下午3点写周报")
	if err != nil {
		t.Fatalf("ParseTodo: %v", err)
	}
	if d != (todo.Draft{Title: "写周报", Date: "2026-12-25", Time: "15:00", Slot: todo.SlotAfternoon, Tag: todo.TagWork}) {
		t.Errorf("解析结果不对: %+v", d)
	}

	got.mu.Lock()
	defer got.mu.Unlock()
	if got.req.Model != "test-model" || got.req.Temperature != 0 {
		t.Errorf("请求体不对: %+v", got.req)
	}
	if len(got.req.Messages) != 2 || got.req.Messages[0].Role != "system" || got.req.Messages[1].Role != "user" {
		t.Errorf("消息不对: %+v", got.req.Messages)
	}
	if !strings.Contains(got.req.Messages[1].Content, "2026-12-24 10:00 星期四") ||
		!strings.Contains(got.req.Messages[1].Content, "明天下午3点写周报") {
		t.Errorf("user 消息应带当前时间与原句: %q", got.req.Messages[1].Content)
	}
	if got.hdr.Get("Authorization") != "Bearer sk-test" || got.hdr.Get("Content-Type") != "application/json" {
		t.Errorf("请求头不对: %v", got.hdr)
	}
}

func TestParseTodoNoKeyNoAuthHeader(t *testing.T) {
	srv, got := fakeLLM(t, http.StatusOK, `{"title":"买菜","date":"","time":"","tag":"生活","slot":""}`)
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, Model: "m", HTTP: srv.Client()}
	d, err := c.ParseTodo(context.Background(), fixedNow, "买菜")
	if err != nil {
		t.Fatalf("ParseTodo: %v", err)
	}
	if d.Date != "2026-12-24" || d.Slot != todo.SlotAnytime || d.Tag != todo.TagLife {
		t.Errorf("空日期应补今天、空时段应为 anytime: %+v", d)
	}
	got.mu.Lock()
	defer got.mu.Unlock()
	if got.hdr.Get("Authorization") != "" {
		t.Errorf("没有 key 就不该带 Authorization 头，实际 %q", got.hdr.Get("Authorization"))
	}
}

func TestParseTodoSlotFollowsTime(t *testing.T) {
	// 模型说 slot 是 morning，但 time 是 15:00：以时刻为准
	srv, _ := fakeLLM(t, http.StatusOK, `{"title":"开会","date":"2026-12-24","time":"15:00","tag":"工作","slot":"morning"}`)
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, Model: "m", HTTP: srv.Client()}
	d, err := c.ParseTodo(context.Background(), fixedNow, "下午3点开会")
	if err != nil {
		t.Fatal(err)
	}
	if d.Slot != todo.SlotAfternoon {
		t.Errorf("时段应按时刻推导为 afternoon，实际 %q", d.Slot)
	}
}

func TestParseTodoErrors(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		content string
	}{
		{"服务端 500", http.StatusInternalServerError, ""},
		{"没内容", http.StatusOK, ""},
		{"坏日期", http.StatusOK, `{"title":"x","date":"2026-13-40","time":"","tag":"","slot":""}`},
		{"坏时间", http.StatusOK, `{"title":"x","date":"2026-12-25","time":"25:00","tag":"","slot":""}`},
		{"空标题", http.StatusOK, `{"title":"  ","date":"2026-12-25","time":"","tag":"","slot":""}`},
		{"不是 JSON", http.StatusOK, `我觉得应该明天做`},
	}
	for _, tc := range cases {
		srv, _ := fakeLLM(t, tc.status, tc.content)
		c := &Client{BaseURL: srv.URL, Model: "m", HTTP: srv.Client()}
		_, err := c.ParseTodo(context.Background(), fixedNow, "x")
		srv.Close()
		if err == nil {
			t.Errorf("%s: 应返回错误", tc.name)
		}
	}
}
