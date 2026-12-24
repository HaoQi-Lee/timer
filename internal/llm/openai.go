// Package llm 是最小的 OpenAI 兼容协议客户端，只干一件事：把一句话解析成待办草稿。
//
// 走标准的 POST {BaseURL}/chat/completions，DeepSeek / 智谱 / Kimi / 通义 / Ollama /
// OpenAI 以及 Claude 的兼容端点都能用。不依赖任何第三方 SDK。
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"timer/internal/todo"
)

// DefaultTimeout 单次请求的超时；调用方也可以用自己的 http.Client。
const DefaultTimeout = 20 * time.Second

const systemPrompt = `你是一个待办事项解析器。把用户输入的一句话解析成待办，只输出一个 JSON 对象，不要输出任何其它文字。
字段：
- title：待办标题，去掉日期、时间等表达，只保留事情本身，简短。
- date：日期，格式 YYYY-MM-DD。相对日期（今天/明天/下周三等）按给定时间推算；没提到日期默认今天。
- time：时刻，格式 HH:MM；没提到时刻输出空字符串。
- tag：分类，只能是 工作、学习、健康、生活 之一。
- slot：时段，只能是 morning、afternoon、evening、anytime 之一；有 time 时按 time 推导（12 点前 morning，18 点前 afternoon，否则 evening），没有 time 也没有时段信息时为 anytime。`

// Client 调 OpenAI 兼容的 /chat/completions。
type Client struct {
	BaseURL string // 如 https://api.deepseek.com/v1，末尾有没有 / 都行
	APIKey  string // 本地模型可以留空
	Model   string // 如 deepseek-chat
	HTTP    *http.Client
}

type chatRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	Temperature float64       `json:"temperature"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatResponse struct {
	Choices []struct {
		Message chatMessage `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// ParseTodo 调模型解析一句话。任何失败都返回错误，由调用方决定回退。
func (c *Client) ParseTodo(ctx context.Context, now time.Time, text string) (todo.Draft, error) {
	httpClient := c.HTTP
	if httpClient == nil {
		httpClient = &http.Client{Timeout: DefaultTimeout}
	}
	body, err := json.Marshal(chatRequest{
		Model: c.Model,
		Messages: []chatMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: fmt.Sprintf("当前时间：%s\n待办：%s", now.Format("2006-01-02 15:04")+" "+weekdayCN(now), text)},
		},
		Temperature: 0,
	})
	if err != nil {
		return todo.Draft{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimRight(c.BaseURL, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return todo.Draft{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return todo.Draft{}, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return todo.Draft{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return todo.Draft{}, fmt.Errorf("LLM 返回 %d: %s", resp.StatusCode, extractError(data))
	}
	var cr chatResponse
	if err := json.Unmarshal(data, &cr); err != nil {
		return todo.Draft{}, fmt.Errorf("LLM 响应不是 JSON: %w", err)
	}
	if len(cr.Choices) == 0 || strings.TrimSpace(cr.Choices[0].Message.Content) == "" {
		return todo.Draft{}, errors.New("LLM 响应里没有内容")
	}
	return parseDraft(cr.Choices[0].Message.Content, now)
}

// parseDraft 从模型输出里抠出 JSON 并逐字段校验。
func parseDraft(content string, now time.Time) (todo.Draft, error) {
	var raw struct {
		Title string `json:"title"`
		Date  string `json:"date"`
		Time  string `json:"time"`
		Tag   string `json:"tag"`
		Slot  string `json:"slot"`
	}
	if err := json.Unmarshal([]byte(extractJSON(content)), &raw); err != nil {
		return todo.Draft{}, fmt.Errorf("LLM 输出不是合法 JSON: %w", err)
	}
	raw.Title = strings.TrimSpace(raw.Title)
	raw.Date = strings.TrimSpace(raw.Date)
	raw.Time = strings.TrimSpace(raw.Time)
	raw.Slot = strings.TrimSpace(raw.Slot)
	if raw.Title == "" {
		return todo.Draft{}, errors.New("LLM 没给出标题")
	}
	if raw.Date == "" {
		raw.Date = todo.Today(now)
	}
	if err := todo.ValidateDate(raw.Date); err != nil {
		return todo.Draft{}, fmt.Errorf("LLM 给的日期 %q 不合法", raw.Date)
	}
	if err := todo.ValidateTime(raw.Time); err != nil {
		return todo.Draft{}, fmt.Errorf("LLM 给的时间 %q 不合法", raw.Time)
	}
	slot := raw.Slot
	switch {
	case raw.Time != "":
		slot = todo.SlotFor(raw.Time) // 有时刻一律按时刻算，比模型自己说的可靠
	case !todo.ValidSlot(slot):
		slot = todo.SlotAnytime
	}
	return todo.Draft{Title: raw.Title, Date: raw.Date, Time: raw.Time, Slot: slot, Tag: todo.NormalizeTag(raw.Tag)}, nil
}

// extractJSON 剥掉 ``` 围栏，截取首个 { 到最后一个 }。
func extractJSON(s string) string {
	i, j := strings.Index(s, "{"), strings.LastIndex(s, "}")
	if i >= 0 && j > i {
		return s[i : j+1]
	}
	return s
}

// extractError 从错误响应里尽量抠出人话。
func extractError(data []byte) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &e) == nil && e.Error.Message != "" {
		return e.Error.Message
	}
	if len(data) > 200 {
		data = data[:200]
	}
	return string(data)
}

func weekdayCN(t time.Time) string {
	names := [...]string{"星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"}
	return names[int(t.Weekday())]
}
