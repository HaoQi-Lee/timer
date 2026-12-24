package todoparse

import (
	"regexp"
	"strconv"
	"time"

	"timer/internal/todo"
)

// 日期表达，takeDate 按这个顺序找。
var (
	reISO     = regexp.MustCompile(`\b(\d{4})[.-](\d{1,2})[.-](\d{1,2})\b`) // 2026-12-25
	reToday    = regexp.MustCompile(`今天|今晚`)
	reTomorrow = regexp.MustCompile(`明天|明晚|次日`)
	reDayAfter = regexp.MustCompile(`大后天|后天`)
	reWeekday  = regexp.MustCompile(`(下下|下|这|本)?(周|星期|礼拜)([一二三四五六日天])`)
	reYMD      = regexp.MustCompile(`(\d{4})年(\d{1,2})月(\d{1,2})[日号]`) // 2027年3月5日
	reMD       = regexp.MustCompile(`(\d{1,2})月(\d{1,2})[日号]`)          // 12月25日
	reNumDate  = regexp.MustCompile(`\b(\d{1,2})[/.-](\d{1,2})\b`)        // 12-25 / 12/25 / 12.25
)

var weekdayOf = map[rune]time.Weekday{
	'一': time.Monday, '二': time.Tuesday, '三': time.Wednesday, '四': time.Thursday,
	'五': time.Friday, '六': time.Saturday, '日': time.Sunday, '天': time.Sunday,
}

// takeDate 找到文本里的第一个日期表达，返回它对应的日期与去掉该表达后的文本。
// 没找到时返回零值时间与原文。
func takeDate(now time.Time, s string) (time.Time, string) {
	if m := reToday.FindStringIndex(s); m != nil {
		return dayStart(now), cut(s, m)
	}
	if m := reTomorrow.FindStringIndex(s); m != nil {
		return dayStart(now).AddDate(0, 0, 1), cut(s, m)
	}
	if m := reDayAfter.FindStringIndex(s); m != nil {
		n := 2
		if s[m[0]:m[1]] == "大后天" {
			n = 3
		}
		return dayStart(now).AddDate(0, 0, n), cut(s, m)
	}
	if m := reWeekday.FindStringSubmatchIndex(s); m != nil {
		prefix := ""
		if m[2] >= 0 { // "这/下/下下" 是可选组，没匹配到时索引为 -1
			prefix = s[m[2]:m[3]]
		}
		wd := weekdayOf[[]rune(s[m[6]:m[7]])[0]]
		return resolveWeekday(now, prefix, wd), cut(s, m[:2])
	}
	if m := reISO.FindStringSubmatchIndex(s); m != nil {
		if d, ok := ymd(s[m[2]:m[3]], s[m[4]:m[5]], s[m[6]:m[7]]); ok {
			return d, cut(s, m[:2])
		}
	}
	if m := reYMD.FindStringSubmatchIndex(s); m != nil {
		if d, ok := ymd(s[m[2]:m[3]], s[m[4]:m[5]], s[m[6]:m[7]]); ok {
			return d, cut(s, m[:2])
		}
	}
	if m := reMD.FindStringSubmatchIndex(s); m != nil {
		if d, ok := md(now, s[m[2]:m[3]], s[m[4]:m[5]]); ok {
			return d, cut(s, m[:2])
		}
	}
	if m := reNumDate.FindStringSubmatchIndex(s); m != nil {
		if d, ok := md(now, s[m[2]:m[3]], s[m[4]:m[5]]); ok {
			return d, cut(s, m[:2])
		}
	}
	return time.Time{}, s
}

// cut 从 s 里去掉 m[0]:m[1] 这一段。
func cut(s string, m []int) string {
	return s[:m[0]] + s[m[1]:]
}

// dayStart 返回 t 所在天的 0 点。
func dayStart(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// resolveWeekday 把"周X"解析成具体日期：
// 没前缀取最近的一个（含今天）；"这/本"取本周；"下"取下周；"下下"取下下周。
func resolveWeekday(now time.Time, prefix string, wd time.Weekday) time.Time {
	thisMonday := todo.MondayOf(now)
	var base time.Time
	switch prefix {
	case "下下":
		base = thisMonday.AddDate(0, 0, 14)
	case "下":
		base = thisMonday.AddDate(0, 0, 7)
	case "这", "本":
		base = thisMonday
	default:
		diff := (int(wd) - int(now.Weekday()) + 7) % 7
		return dayStart(now).AddDate(0, 0, diff)
	}
	return base.AddDate(0, 0, (int(wd)+6)%7)
}

// ymd 解析带年份的日期；2月30日之类返回 false。
func ymd(y, m, d string) (time.Time, bool) {
	yi, _ := strconv.Atoi(y)
	mi, _ := strconv.Atoi(m)
	di, _ := strconv.Atoi(d)
	return clamp(yi, mi, di)
}

// md 解析不带年份的日期：默认今年，已经过了就当明年。
func md(now time.Time, m, d string) (time.Time, bool) {
	mi, _ := strconv.Atoi(m)
	di, _ := strconv.Atoi(d)
	t, ok := clamp(now.Year(), mi, di)
	if !ok {
		return time.Time{}, false
	}
	if t.Before(dayStart(now)) {
		t, _ = clamp(now.Year()+1, mi, di)
	}
	return t, true
}

// clamp 组装日期并校验月份、日期合法（含 2 月 30 日这种）。
func clamp(y, m, d int) (time.Time, bool) {
	if m < 1 || m > 12 || d < 1 || d > 31 {
		return time.Time{}, false
	}
	t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.Local)
	if int(t.Month()) != m || t.Day() != d {
		return time.Time{}, false
	}
	return t, true
}
