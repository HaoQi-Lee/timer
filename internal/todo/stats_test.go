package todo

import (
	"testing"
	"time"
)

func TestMondayOf(t *testing.T) {
	cases := map[string]string{
		"2026-12-24": "2026-12-21", // 周四
		"2026-12-27": "2026-12-21", // 周日
		"2026-12-21": "2026-12-21", // 周一
		"2026-12-28": "2026-12-28", // 下周一
		"2027-01-01": "2026-12-28", // 跨年
	}
	for in, want := range cases {
		d, err := time.ParseInLocation(dateLayout, in, time.Local)
		if err != nil {
			t.Fatal(err)
		}
		if got := Today(MondayOf(d.Add(15*time.Hour + 30*time.Minute))); got != want {
			t.Errorf("MondayOf(%s) 应为 %s，实际 %s", in, want, got)
		}
	}
}

func TestLevel(t *testing.T) {
	cases := map[int]int{0: 0, 1: 1, 2: 2, 3: 2, 4: 3, 9: 3, -1: 0}
	for in, want := range cases {
		if got := Level(in); got != want {
			t.Errorf("Level(%d) 应为 %d，实际 %d", in, want, got)
		}
	}
}

func TestStatsWindow(t *testing.T) {
	s, _ := openTemp(t)
	st := s.Stats(fixedNow) // 2026-12-24 周四
	if len(st.Days) != HeatWeeks*7 {
		t.Fatalf("热力图应有 %d 格，实际 %d", HeatWeeks*7, len(st.Days))
	}
	if st.Days[0].Date != "2026-08-24" { // 本周一往前推 17 周
		t.Errorf("第一格应为 2026-08-24（周一），实际 %s", st.Days[0].Date)
	}
	if last := st.Days[len(st.Days)-1].Date; last != "2026-12-27" {
		t.Errorf("最后一格应为本周日 2026-12-27，实际 %s", last)
	}
	if len(st.Weeks) != HeatWeeks {
		t.Fatalf("周统计应有 %d 周，实际 %d", HeatWeeks, len(st.Weeks))
	}
	if st.Weeks[0].Start != "2026-08-24" || st.Weeks[HeatWeeks-1].Start != "2026-12-21" {
		t.Errorf("周起点不对: %s … %s", st.Weeks[0].Start, st.Weeks[HeatWeeks-1].Start)
	}
}

// doneOn 在库里放一条 date 当天的待办，并在 doneAt 那一刻勾完成。
func doneOn(t *testing.T, s *Store, clock *time.Time, date string, doneAt time.Time) {
	t.Helper()
	it, err := s.Add(Draft{Title: date, Date: date}, date, ParsedByRules)
	if err != nil {
		t.Fatal(err)
	}
	*clock = doneAt
	s.SetNow(func() time.Time { return *clock })
	if _, err := s.Toggle(it.ID); err != nil {
		t.Fatal(err)
	}
}

func TestStatsCounts(t *testing.T) {
	s, _ := openTemp(t)
	clock := fixedNow
	s.SetNow(func() time.Time { return clock })

	doneOn(t, s, &clock, "2026-12-23", time.Date(2026, 12, 23, 18, 0, 0, 0, time.Local)) // 本周，当天完成
	s.Add(Draft{Title: "b", Date: "2026-12-24"}, "b", ParsedByRules)                        // 本周，未完成
	doneOn(t, s, &clock, "2026-12-15", time.Date(2026, 12, 16, 9, 0, 0, 0, time.Local))    // 上周计划，隔天才完成

	st := s.Stats(fixedNow)
	this, last := st.Weeks[HeatWeeks-1], st.Weeks[HeatWeeks-2]
	if this.Planned != 2 || this.Done != 1 || this.Completion != 0.5 {
		t.Errorf("本周应计划 2 完成 1，实际 %+v", this)
	}
	if last.Planned != 1 || last.Done != 1 || last.Completion != 1 {
		t.Errorf("上周应计划 1 完成 1，实际 %+v", last)
	}
	if st.ThisWeekPlanned != 2 || st.ThisWeekDone != 1 {
		t.Errorf("本周汇总不对: %d/%d", st.ThisWeekDone, st.ThisWeekPlanned)
	}
	if st.TotalDone != 2 || st.TotalPending != 1 || st.Overdue != 0 {
		t.Errorf("总计数不对: done=%d pending=%d overdue=%d", st.TotalDone, st.TotalPending, st.Overdue)
	}
	if st.CompletionRate != 2.0/3 {
		t.Errorf("总完成率应为 2/3，实际 %v", st.CompletionRate)
	}

	// 热力图按 DoneAt 所在天数，不按计划日期
	counts := map[string]int{}
	for _, d := range st.Days {
		counts[d.Date] = d.Count
	}
	if counts["2026-12-23"] != 1 || counts["2026-12-16"] != 1 || counts["2026-12-15"] != 0 {
		t.Errorf("热力图应按完成日期计数，实际 %v", counts)
	}
}

func TestStatsOverdue(t *testing.T) {
	s, _ := openTemp(t)
	s.Add(Draft{Title: "a", Date: "2026-12-20"}, "a", ParsedByRules)
	s.Add(Draft{Title: "b", Date: "2026-12-20"}, "b", ParsedByRules)
	if got := s.Stats(fixedNow).Overdue; got != 2 {
		t.Errorf("应逾期 2 条，实际 %d", got)
	}
}

func TestStreak(t *testing.T) {
	cases := []struct {
		name string
		days []string
		want int
	}{
		{"今天有完成，连着三天", []string{"2026-12-24", "2026-12-23", "2026-12-22"}, 3},
		{"今天没有，从昨天起", []string{"2026-12-23", "2026-12-22"}, 2},
		{"中间断掉", []string{"2026-12-24", "2026-12-22"}, 1},
		{"一天都没有", nil, 0},
	}
	for _, tc := range cases {
		s, _ := openTemp(t)
		clock := fixedNow
		for _, d := range tc.days {
			doneOn(t, s, &clock, d, time.Date(2026, 12, atoi2(d[8:]), 12, 0, 0, 0, time.Local))
		}
		if got := s.Stats(fixedNow).StreakDays; got != tc.want {
			t.Errorf("%s: 连续天数应为 %d，实际 %d", tc.name, tc.want, got)
		}
	}
}

func atoi2(s string) int {
	n := 0
	for _, r := range s {
		n = n*10 + int(r-'0')
	}
	return n
}

func TestStatsDayLevels(t *testing.T) {
	s, _ := openTemp(t)
	clock := fixedNow
	for i := 0; i < 4; i++ {
		doneOn(t, s, &clock, "2026-12-24", fixedNow)
	}
	st := s.Stats(fixedNow)
	today := st.Days[len(st.Days)-1-3] // 2026-12-24 是本周第 4 格（周一=0）
	if today.Date != "2026-12-24" || today.Count != 4 || today.Level != 3 {
		t.Errorf("今天应有 4 条、等级 3，实际 %+v", today)
	}
}
