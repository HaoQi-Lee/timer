package todoparse

import (
	"testing"

	"timer/internal/todo"
)

func TestParseCN(t *testing.T) {
	cases := map[string]int{"0": 0, "15": 15, "三": 3, "两": 2, "十": 10, "十二": 12, "二十": 20, "二十三": 23}
	for in, want := range cases {
		got, ok := parseCN(in)
		if !ok || got != want {
			t.Errorf("parseCN(%q) 应为 %d，实际 %d ok=%v", in, want, got, ok)
		}
	}
	if _, ok := parseCN("两点半"); ok {
		t.Error("parseCN(\"两点半\") 不应成功")
	}
}

func TestApplyPeriod(t *testing.T) {
	cases := []struct {
		hour   int
		period string
		want   int
	}{
		{3, "下午", 15}, {8, "晚上", 20}, {12, "凌晨", 0}, {12, "晚上", 0}, {12, "中午", 12},
		{12, "下午", 12}, {2, "凌晨", 2}, {9, "上午", 9}, {5, "傍晚", 17}, {11, "夜里", 23},
		{14, "", 14}, {14, "下午", 14}, {0, "午夜", 0}, {7, "早上", 7},
	}
	for _, tc := range cases {
		if got := applyPeriod(tc.hour, tc.period); got != tc.want {
			t.Errorf("applyPeriod(%d, %q) 应为 %d，实际 %d", tc.hour, tc.period, tc.want, got)
		}
	}
}

func TestTakeTime(t *testing.T) {
	cases := []struct {
		in              string
		hm, period, out string
	}{
		{"下午3点开会", "15:00", "下午", "开会"},
		{"晚上八点半吃药", "20:30", "晚上", "吃药"},
		{"凌晨两点睡觉", "02:00", "凌晨", "睡觉"},
		{"中午十二点吃饭", "12:00", "中午", "吃饭"},
		{"15:00 站会", "15:00", "", " 站会"},
		{"九点一刻打卡", "09:15", "", "打卡"},
		{"3点20分开会", "03:20", "", "开会"},
		{"3点半 去买菜", "03:30", "", " 去买菜"},
		{"买菜", "", "", "买菜"},
		{"25点开会", "", "", "开会"},
		{"下午3点70分开会", "", "下午", "开会"},
		{"上午开会", "", "上午", "开会"},
		{"二十三点", "23:00", "", ""},
		{"下午12点", "12:00", "下午", ""},
		{"晚上12点", "00:00", "晚上", ""},
		{"3:5", "", "", "3:5"},
		{"周三下午3点", "15:00", "下午", "周三"},
	}
	for _, tc := range cases {
		hm, period, out := takeTime(tc.in)
		if hm != tc.hm || period != tc.period || out != tc.out {
			t.Errorf("takeTime(%q) 应为 (%q,%q,%q)，实际 (%q,%q,%q)", tc.in, tc.hm, tc.period, tc.out, hm, period, out)
		}
	}
}

func TestSlotOf(t *testing.T) {
	cases := []struct {
		hm, period, want string
	}{
		{"09:00", "", todo.SlotMorning}, {"15:00", "晚上", todo.SlotAfternoon}, {"20:00", "", todo.SlotEvening},
		{"", "上午", todo.SlotMorning}, {"", "中午", todo.SlotAfternoon}, {"", "下午", todo.SlotAfternoon},
		{"", "晚上", todo.SlotEvening}, {"", "", todo.SlotAnytime},
	}
	for _, tc := range cases {
		if got := slotOf(tc.hm, tc.period); got != tc.want {
			t.Errorf("slotOf(%q,%q) 应为 %s，实际 %s", tc.hm, tc.period, tc.want, got)
		}
	}
}

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"  写周报  ":    "写周报",
		"写周报。":      "写周报",
		"１５：００ 站会": "15:00 站会",
		"12．25 买礼物": "12.25 买礼物",
		"完成!":        "完成",
		"":            "",
		"   ":         "",
	}
	for in, want := range cases {
		if got := normalize(in); got != want {
			t.Errorf("normalize(%q) 应为 %q，实际 %q", in, want, got)
		}
	}
}
