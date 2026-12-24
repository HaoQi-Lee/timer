// Package todoparse 用内置规则把一句话解析成待办草稿，纯离线、可单测。
//
// 它是 LLM 解析的兜底：没配置模型、模型超时或返回不合法时都走这里。
// 覆盖常见中文表达：今天/明天/后天/周X/下周X/12月25日/12-25，
// 3点/下午3点半/晚上8点/凌晨2点/15:00/中文数字。
package todoparse

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"timer/internal/todo"
)

// 时段词。按出现位置取第一个。
var rePeriod = regexp.MustCompile(`凌晨|早上|早晨|上午|中午|下午|傍晚|晚上|夜里|午夜`)

// 15:00 / 15:05
var reClock = regexp.MustCompile(`(\d{1,2}):(\d{2})`)

// 3点 / 三点半 / 十二点20分 / 九点一刻。小时与分钟各允许阿拉伯或中文数字，但不混着写（"三3点"不算）。
var reCNTime = regexp.MustCompile(`(\d{1,2}|[零一二两三四五六七八九十]{1,3})\s*(点|时)\s*(半|一刻|三刻|(\d{1,2}|[零一二两三四五六七八九十]{1,3})分?)?`)

// normalize 去首尾空白、全角数字/冒号/句点转半角、去句尾标点。
func normalize(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		switch {
		case r >= '０' && r <= '９':
			r = r - '０' + '0'
		case r == '：':
			r = ':'
		case r == '．':
			r = '.'
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(strings.TrimRight(b.String(), "。.!！?？,，;；~～…"))
}

// parseCN 把阿拉伯数字或中文数字（到二十几）解析成整数。
func parseCN(s string) (int, bool) {
	if n, err := strconv.Atoi(s); err == nil {
		return n, true
	}
	digits := map[rune]int{'零': 0, '一': 1, '二': 2, '两': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9}
	r := []rune(s)
	switch {
	case len(r) == 1 && r[0] == '十':
		return 10, true
	case len(r) == 1:
		d, ok := digits[r[0]]
		return d, ok
	case len(r) == 2 && r[0] == '十':
		d, ok := digits[r[1]]
		return 10 + d, ok
	case len(r) == 2 && r[1] == '十':
		d, ok := digits[r[0]]
		return d * 10, ok
	case len(r) == 3 && r[1] == '十':
		a, ok1 := digits[r[0]]
		b, ok2 := digits[r[2]]
		if ok1 && ok2 {
			return a*10 + b, true
		}
	}
	return 0, false
}

// applyPeriod 按时段词把小时换算成 24 小时制。
func applyPeriod(hour int, period string) int {
	switch period {
	case "凌晨":
		if hour == 12 {
			return 0
		}
	case "下午", "傍晚":
		if hour < 12 {
			return hour + 12
		}
	case "晚上", "夜里":
		switch {
		case hour < 12:
			return hour + 12
		case hour == 12:
			return 0
		}
	case "午夜":
		return 0
	}
	return hour
}

// takeTime 从文本里抠出时刻与时段词。
//
// 返回 "HH:MM"（没解析到或非法则为空）、时段词（没有则为空）、去掉这些表达后的文本。
// "25点" / "下午3点70分" 这种非法时刻整个不要，但表达本身照样从文本里去掉，免得混进标题。
func takeTime(s string) (hm, period, rest string) {
	rest = s
	if m := rePeriod.FindStringIndex(rest); m != nil {
		period = rest[m[0]:m[1]]
		rest = rest[:m[0]] + rest[m[1]:]
	}

	// H:MM 与中文写法都找，取位置更靠前的
	type cand struct {
		start, end int
		hm         string
	}
	best := cand{start: -1}
	if m := reClock.FindStringSubmatchIndex(rest); m != nil {
		best = cand{m[0], m[1], clockHM(rest[m[2]:m[3]], rest[m[4]:m[5]])}
	}
	if m := reCNTime.FindStringSubmatchIndex(rest); m != nil && (best.start < 0 || m[0] < best.start) {
		if v, ok := cnHM(rest, m, period); ok {
			best = cand{m[0], m[1], v}
		} else {
			best = cand{m[0], m[1], ""} // 匹配到了但非法：整个时刻作废，但表达本身从标题里去掉
		}
	}
	if best.start < 0 {
		return "", period, rest
	}
	return best.hm, period, rest[:best.start] + rest[best.end:]
}

// clockHM 把 reClock 的两组数字拼成 HH:MM，超出范围返回空。
func clockHM(h, m string) string {
	hi, _ := strconv.Atoi(h)
	mi, _ := strconv.Atoi(m)
	if hi > 23 || mi > 59 {
		return ""
	}
	return fmt.Sprintf("%02d:%02d", hi, mi)
}

// cnHM 从 reCNTime 的匹配里取小时与分钟，再按时段词换算。
func cnHM(s string, m []int, period string) (string, bool) {
	hour, ok := parseCN(s[m[2]:m[3]])
	if !ok {
		return "", false
	}
	minute := 0
	if m[6] >= 0 { // 第 3 组：半 / 一刻 / 三刻 / N分
		suffix := s[m[6]:m[7]]
		switch suffix {
		case "半":
			minute = 30
		case "一刻":
			minute = 15
		case "三刻":
			minute = 45
		default:
			v, ok := parseCN(strings.TrimSuffix(suffix, "分"))
			if !ok || v > 59 {
				return "", false
			}
			minute = v
		}
	}
	hour = applyPeriod(hour, period)
	if hour > 23 || hour < 0 {
		return "", false
	}
	return fmt.Sprintf("%02d:%02d", hour, minute), true
}

// slotOf 有时刻按时刻推导时段；只有时段词就按词；都没有为 anytime。
func slotOf(hm, period string) string {
	if hm != "" {
		return todo.SlotFor(hm)
	}
	switch period {
	case "凌晨", "早上", "早晨", "上午":
		return todo.SlotMorning
	case "中午", "下午":
		return todo.SlotAfternoon
	case "傍晚", "晚上", "夜里", "午夜":
		return todo.SlotEvening
	}
	return todo.SlotAnytime
}
