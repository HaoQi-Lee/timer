package todo

import (
	"testing"
	"time"
)

func TestSummaryCountsAndNext(t *testing.T) {
	s, _ := openTemp(t)
	s.Add(Draft{Title: "写周报", Date: "2026-12-24", Time: "15:00"}, "x", ParsedByRules) // 今天，未完成
	s.Add(Draft{Title: "买菜", Date: "2026-12-24"}, "x", ParsedByRules)                  // 今天
	s.Add(Draft{Title: "交报销", Date: "2026-12-20"}, "x", ParsedByRules)                // 逾期
	s.Add(Draft{Title: "后天的事", Date: "2026-12-26"}, "x", ParsedByRules)              // 未来

	got := s.Summary(fixedNow)
	if got.TodayDue != 2 || got.TodayDone != 0 {
		t.Errorf("今天应 2 条未完成，实际 due=%d done=%d", got.TodayDue, got.TodayDone)
	}
	if got.Overdue != 1 {
		t.Errorf("应逾期 1 条，实际 %d", got.Overdue)
	}
	if got.Next != "逾期 · 12/20 交报销" {
		t.Errorf("下一项应是逾期那条，实际 %q", got.Next)
	}

	// 勾掉逾期的那条后，下一项轮到今天 15:00 的那条
	for _, it := range s.All() {
		if it.Title == "交报销" {
			if _, err := s.Toggle(it.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	got = s.Summary(fixedNow)
	if got.Overdue != 0 {
		t.Errorf("完成后不应再算逾期，实际 %d", got.Overdue)
	}
	if got.Next != "15:00 写周报" {
		t.Errorf("下一项应是今天 15:00 写周报，实际 %q", got.Next)
	}
}

func TestSummaryNextLabels(t *testing.T) {
	cases := []struct {
		name string
		d    Draft
		want string
	}{
		{"今天无时刻", Draft{Title: "买菜", Date: "2026-12-24"}, "买菜"},
		{"明天", Draft{Title: "写周报", Date: "2026-12-25", Time: "15:00"}, "明天 · 15:00 写周报"},
		{"其它日期", Draft{Title: "提交", Date: "2027-01-05", Time: "09:30"}, "01/05 · 09:30 提交"},
	}
	for _, tc := range cases {
		s, _ := openTemp(t)
		s.Add(tc.d, "x", ParsedByRules)
		if got := s.Summary(fixedNow).Next; got != tc.want {
			t.Errorf("%s: 应为 %q，实际 %q", tc.name, tc.want, got)
		}
	}
}

func TestSummaryDoneNotCountedAsNext(t *testing.T) {
	s, _ := openTemp(t)
	it, _ := s.Add(Draft{Title: "买菜", Date: "2026-12-24"}, "x", ParsedByRules)
	s.Toggle(it.ID)
	got := s.Summary(fixedNow)
	if got.TodayDue != 1 || got.TodayDone != 1 {
		t.Errorf("今天应 1/1，实际 due=%d done=%d", got.TodayDue, got.TodayDone)
	}
	if got.Next != "" {
		t.Errorf("没有未完成时 Next 应为空，实际 %q", got.Next)
	}
}

func TestSummaryUsesGivenNow(t *testing.T) {
	// Summary 只依赖传入的 now，不碰 Store 的时钟
	s, _ := openTemp(t)
	s.Add(Draft{Title: "买菜", Date: "2026-12-31"}, "x", ParsedByRules)
	got := s.Summary(time.Date(2026, 12, 31, 8, 0, 0, 0, time.Local))
	if got.TodayDue != 1 || got.Next != "买菜" {
		t.Errorf("按传入的 now 算今天，实际 %+v", got)
	}
}
