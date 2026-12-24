package todoparse

import (
	"errors"
	"regexp"
	"time"

	"timer/internal/todo"
)

// ErrEmpty 输入里没有任何内容。
var ErrEmpty = errors.New("待办内容不能为空")

// Parse 用内置规则把一句话解析成待办草稿。
//
// 先抠日期、再抠时刻（先抠日期是为了不让"周三点"里的"三点"被当成时刻）；
// 没写日期默认今天，但没写日期而时刻已经过了，多半是指明天。
// 标签按关键词猜，标题是去掉这些表达之后剩下的部分。
func Parse(now time.Time, text string) (todo.Draft, error) {
	cleaned := normalize(text)
	if cleaned == "" {
		return todo.Draft{}, ErrEmpty
	}
	day, rest := takeDate(now, cleaned)
	hm, period, rest := takeTime(rest)

	date := todo.Today(now)
	switch {
	case !day.IsZero():
		date = todo.Today(day)
	case hm != "" && hm < now.Format("15:04"):
		date = todo.Today(now.AddDate(0, 0, 1))
	}
	return todo.Draft{
		Title: cleanTitle(stripWhen(rest), cleaned),
		Date:  date,
		Time:  hm,
		Slot:  slotOf(hm, period),
		Tag:   tagOf(cleaned),
	}, nil
}

// stripWhen 把残留的日期、时刻表达从标题里去掉（"明天周五交"这种同时写了两个的）。
func stripWhen(s string) string {
	for _, re := range []*regexp.Regexp{reISO, reYMD, reMD, reNumDate, reWeekday, reToday, reTomorrow, reDayAfter, reClock, reCNTime, rePeriod} {
		s = re.ReplaceAllString(s, " ")
	}
	return s
}
