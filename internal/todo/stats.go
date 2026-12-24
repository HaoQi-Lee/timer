package todo

import "time"

// HeatWeeks 是热力图与周统计覆盖的周数（含本周）。
const HeatWeeks = 18

// DayCount 是热力图的一格：某天完成了多少条。
type DayCount struct {
	Date  string `json:"date"`
	Count int    `json:"count"`
	Level int    `json:"level"`
}

// Week 是一周的计划与完成。
type Week struct {
	Start      string  `json:"start"` // 周一 YYYY-MM-DD
	Planned    int     `json:"planned"`
	Done       int     `json:"done"`
	Completion float64 `json:"completion"`
}

// Stats 是面板右侧的全部统计。
//
// 热力图按"完成日期"数（DoneAt 所在那天），周统计按"计划日期"数（Date 落在哪周）：
// 前者看节奏——每天都干了多少；后者看兑现——排给这周的事做完了没。
type Stats struct {
	Days            []DayCount `json:"days"`
	Weeks           []Week     `json:"weeks"`
	TotalDone       int        `json:"totalDone"`
	TotalPending    int        `json:"totalPending"`
	Overdue         int        `json:"overdue"`
	StreakDays      int        `json:"streakDays"`
	ThisWeekPlanned int        `json:"thisWeekPlanned"`
	ThisWeekDone    int        `json:"thisWeekDone"`
	CompletionRate  float64    `json:"completionRate"`
}

// MondayOf 返回 t 所在周的周一 0 点。
func MondayOf(t time.Time) time.Time {
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
	return d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7)) // 周一→0 … 周日→6
}

// Level 把一天的完成数映射成热力等级：0→0，1→1，2–3→2，≥4→3。
func Level(count int) int {
	switch {
	case count <= 0:
		return 0
	case count == 1:
		return 1
	case count <= 3:
		return 2
	default:
		return 3
	}
}

// Stats 统计最近 HeatWeeks 周（含本周）的热力图与周统计，以 now 为"今天"。
func (s *Store) Stats(now time.Time) Stats {
	all := s.All()
	today := Today(now)
	start := MondayOf(now).AddDate(0, 0, -7*(HeatWeeks-1))

	st := Stats{Days: make([]DayCount, 0, HeatWeeks*7), Weeks: make([]Week, 0, HeatWeeks)}

	doneByDay := map[string]int{}
	for _, t := range all {
		if t.Done && t.DoneAt != nil {
			doneByDay[Today(*t.DoneAt)]++
		}
	}

	for w := 0; w < HeatWeeks; w++ {
		ws := start.AddDate(0, 0, 7*w)
		weekStart, weekEnd := Today(ws), Today(ws.AddDate(0, 0, 6))
		week := Week{Start: weekStart}
		for _, t := range all {
			if t.Date >= weekStart && t.Date <= weekEnd {
				week.Planned++
				if t.Done {
					week.Done++
				}
			}
		}
		week.Completion = ratio(week.Done, week.Planned)
		st.Weeks = append(st.Weeks, week)
		if w == HeatWeeks-1 {
			st.ThisWeekPlanned, st.ThisWeekDone = week.Planned, week.Done
		}
		for d := 0; d < 7; d++ {
			key := Today(ws.AddDate(0, 0, d))
			st.Days = append(st.Days, DayCount{Date: key, Count: doneByDay[key], Level: Level(doneByDay[key])})
		}
	}

	for _, t := range all {
		if t.Done {
			st.TotalDone++
		} else {
			st.TotalPending++
			if t.Date < today {
				st.Overdue++
			}
		}
	}
	st.StreakDays = streak(doneByDay, now)
	st.CompletionRate = ratio(st.TotalDone, st.TotalDone+st.TotalPending)
	return st
}

// streak 从今天往回数连续有完成记录的天数；今天还没有记录就从昨天起数。
func streak(doneByDay map[string]int, now time.Time) int {
	day := now
	if doneByDay[Today(day)] == 0 {
		day = day.AddDate(0, 0, -1)
	}
	n := 0
	for doneByDay[Today(day)] > 0 {
		n++
		day = day.AddDate(0, 0, -1)
	}
	return n
}

// ratio 算 a/b，分母为 0 时返回 0。
func ratio(a, b int) float64 {
	if b <= 0 {
		return 0
	}
	return float64(a) / float64(b)
}
