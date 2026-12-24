package todo

import "time"

// Summary 是主窗口小条需要的数据：今天的完成情况与下一项待办。
type Summary struct {
	TodayDue  int    `json:"todayDue"`
	TodayDone int    `json:"todayDone"`
	Overdue   int    `json:"overdue"`
	Next      string `json:"next"`
}

// Summary 统计 now 这一天的情况，并挑出下一项未完成的待办。
//
// Next 的文案：逾期的标"逾期 · MM/DD"，今天只显时刻，明天标"明天"，其它标"MM/DD"。
func (s *Store) Summary(now time.Time) Summary {
	all := s.All()
	today := Today(now)
	var sum Summary
	for _, t := range all {
		if t.Date == today {
			sum.TodayDue++
			if t.Done {
				sum.TodayDone++
			}
		}
		if !t.Done && t.Date < today {
			sum.Overdue++
		}
	}
	// All 已按日期/时刻排好，第一条未完成的就是下一项
	for _, t := range all {
		if !t.Done {
			sum.Next = nextLabel(now, t)
			break
		}
	}
	return sum
}

// nextLabel 把下一项待办说成一句话。
func nextLabel(now time.Time, t Todo) string {
	title := t.Title
	if t.Time != "" {
		title = t.Time + " " + t.Title
	}
	today := Today(now)
	switch {
	case t.Date < today:
		return "逾期 · " + mmdd(t.Date) + " " + title
	case t.Date == today:
		return title
	case t.Date == Today(now.AddDate(0, 0, 1)):
		return "明天 · " + title
	default:
		return mmdd(t.Date) + " · " + title
	}
}

// mmdd 把 YYYY-MM-DD 说成 MM/DD。
func mmdd(date string) string {
	if len(date) != len(dateLayout) {
		return date
	}
	return date[5:7] + "/" + date[8:10]
}
