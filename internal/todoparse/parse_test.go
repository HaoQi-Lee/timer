package todoparse

import (
	"errors"
	"testing"
	"time"

	"timer/internal/todo"
)

// fixedNow 是 2026-12-24 星期四 10:00。
var fixedNow = time.Date(2026, 12, 24, 10, 0, 0, 0, time.Local)

func TestParseTable(t *testing.T) {
	cases := []struct {
		in                         string
		title, date, tm, slot, tag string
	}{
		{"明天下午3点写周报", "写周报", "2026-12-25", "15:00", todo.SlotAfternoon, todo.TagWork},
		{"今天晚上8点跑步", "跑步", "2026-12-24", "20:00", todo.SlotEvening, todo.TagHealth},
		{"后天交报销", "交报销", "2026-12-26", "", todo.SlotAnytime, todo.TagWork},
		{"大后天体检", "体检", "2026-12-27", "", todo.SlotAnytime, todo.TagHealth},
		{"周五开评审会", "开评审会", "2026-12-25", "", todo.SlotAnytime, todo.TagWork},
		{"周三买牛奶", "买牛奶", "2026-12-30", "", todo.SlotAnytime, todo.TagLife},
		{"这周三交报告", "交报告", "2026-12-23", "", todo.SlotAnytime, todo.TagWork},
		{"下周一线下面试", "线下面试", "2026-12-28", "", todo.SlotAnytime, todo.TagWork},
		{"12月25日买礼物", "买礼物", "2026-12-25", "", todo.SlotAnytime, todo.TagLife},
		{"1月1日团建", "团建", "2027-01-01", "", todo.SlotAnytime, todo.TagLife},
		{"2027年3月5日考试", "考试", "2027-03-05", "", todo.SlotAnytime, todo.TagStudy},
		{"12-30 复习英语", "复习英语", "2026-12-30", "", todo.SlotAnytime, todo.TagStudy},
		{"3/15 去医院复诊", "医院复诊", "2027-03-15", "", todo.SlotAnytime, todo.TagHealth},
		{"2026-12-25 开会", "开会", "2026-12-25", "", todo.SlotAnytime, todo.TagWork},
		{"下午3点半开会", "开会", "2026-12-24", "15:30", todo.SlotAfternoon, todo.TagWork},
		{"晚上八点半吃药", "吃药", "2026-12-24", "20:30", todo.SlotEvening, todo.TagHealth},
		{"15:00 站会", "站会", "2026-12-24", "15:00", todo.SlotAfternoon, todo.TagWork},
		{"明天下午３点写周报", "写周报", "2026-12-25", "15:00", todo.SlotAfternoon, todo.TagWork},
		{"买牛奶", "买牛奶", "2026-12-24", "", todo.SlotAnytime, todo.TagLife},
		{"记得要去买药", "买药", "2026-12-24", "", todo.SlotAnytime, todo.TagHealth},
		{"写周报。", "写周报", "2026-12-24", "", todo.SlotAnytime, todo.TagWork},
		{"明天下午 开会", "开会", "2026-12-25", "", todo.SlotAfternoon, todo.TagWork},
		{"明天周五交报告", "交报告", "2026-12-25", "", todo.SlotAnytime, todo.TagWork},
	}
	for _, tc := range cases {
		d, err := Parse(fixedNow, tc.in)
		if err != nil {
			t.Errorf("Parse(%q) 出错: %v", tc.in, err)
			continue
		}
		if d.Title != tc.title || d.Date != tc.date || d.Time != tc.tm || d.Slot != tc.slot || d.Tag != tc.tag {
			t.Errorf("Parse(%q) 应为 {%s %s %s %s %s}，实际 {%s %s %s %s %s}",
				tc.in, tc.title, tc.date, tc.tm, tc.slot, tc.tag, d.Title, d.Date, d.Time, d.Slot, d.Tag)
		}
	}
}

func TestParseEmpty(t *testing.T) {
	for _, in := range []string{"", "   ", "。"} {
		if _, err := Parse(fixedNow, in); !errors.Is(err, ErrEmpty) {
			t.Errorf("Parse(%q) 应返回 ErrEmpty，实际 %v", in, err)
		}
	}
}

func TestParsePastTimeGoesTomorrow(t *testing.T) {
	now := time.Date(2026, 12, 24, 21, 0, 0, 0, time.Local)
	d, err := Parse(now, "8点散步")
	if err != nil {
		t.Fatal(err)
	}
	if d.Date != "2026-12-25" {
		t.Errorf("没写日期且时刻已过应是明天，实际 %s", d.Date)
	}
	// 写了日期就不动：今晚 8 点哪怕已经过了也是今天
	d, _ = Parse(now, "今晚8点散步")
	if d.Date != "2026-12-24" {
		t.Errorf("写了今天的日期就该是今天，实际 %s", d.Date)
	}
}

func TestTakeDate(t *testing.T) {
	cases := map[string]string{
		"今天": "2026-12-24", "明天下午3点": "2026-12-25", "后天": "2026-12-26", "大后天": "2026-12-27",
		"12月25日": "2026-12-25", "1月1日": "2027-01-01", "2027年3月5日": "2027-03-05",
		"12-30": "2026-12-30", "3/15": "2027-03-15", "3.15": "2027-03-15", "2026-12-25": "2026-12-25",
		"买菜": "", "2月30日": "", "13月1日": "",
	}
	for in, want := range cases {
		d, rest := takeDate(fixedNow, in)
		got := ""
		if !d.IsZero() {
			got = todo.Today(d)
		}
		if got != want {
			t.Errorf("takeDate(%q) 应为 %q，实际 %q", in, want, got)
		}
		if want != "" && rest == in {
			t.Errorf("takeDate(%q) 应移除日期表达，实际 rest=%q", in, rest)
		}
	}
}

func TestResolveWeekday(t *testing.T) {
	cases := map[string]string{"": "2026-12-30", "这": "2026-12-23", "本": "2026-12-23", "下": "2026-12-30", "下下": "2027-01-06"}
	for prefix, want := range cases {
		if got := todo.Today(resolveWeekday(fixedNow, prefix, time.Wednesday)); got != want {
			t.Errorf("resolveWeekday(前缀 %q, 周三) 应为 %s，实际 %s", prefix, want, got)
		}
	}
	if got := todo.Today(resolveWeekday(fixedNow, "", time.Thursday)); got != "2026-12-24" {
		t.Errorf("没前缀的周四在当天应是今天，实际 %s", got)
	}
	if got := todo.Today(resolveWeekday(fixedNow, "", time.Sunday)); got != "2026-12-27" {
		t.Errorf("没前缀的周日应是 12-27，实际 %s", got)
	}
}

func TestTagOf(t *testing.T) {
	cases := map[string]string{
		"开会": todo.TagWork, "跑步": todo.TagHealth, "考试": todo.TagStudy, "买菜": todo.TagLife,
		"开会跑步": todo.TagWork, "复习跑步": todo.TagStudy, // 前面的分类优先
	}
	for in, want := range cases {
		if got := tagOf(in); got != want {
			t.Errorf("tagOf(%q) 应为 %s，实际 %s", in, want, got)
		}
	}
}

func TestCleanTitle(t *testing.T) {
	cases := map[string]string{
		"开 评审会": "开 评审会", "记得要": "", "记得": "", "去把杯子洗了": "杯子洗了",
		"，买牛奶，": "买牛奶", "  ": "",
	}
	for rest, want := range cases {
		raw := "原句"
		if want == "" {
			want = raw
		}
		if got := cleanTitle(rest, raw); got != want {
			t.Errorf("cleanTitle(%q) 应为 %q，实际 %q", rest, want, got)
		}
	}
}
