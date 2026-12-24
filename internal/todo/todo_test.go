package todo

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

var fixedNow = time.Date(2026, 12, 24, 10, 0, 0, 0, time.Local) // 2026-12-24 星期四

// openTemp 在临时目录开一个库，时钟固定在 fixedNow。
func openTemp(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "todos.json")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	s.SetNow(func() time.Time { return fixedNow })
	return s, path
}

func TestOpenMissingFileIsEmpty(t *testing.T) {
	s, _ := openTemp(t)
	if got := len(s.All()); got != 0 {
		t.Fatalf("空库应无待办，实际 %d 条", got)
	}
}

func TestAddPersistsAndReloads(t *testing.T) {
	s, path := openTemp(t)
	got, err := s.Add(Draft{Title: "写周报", Date: "2026-12-25", Time: "15:00", Tag: TagWork}, "明天下午3点写周报", ParsedByRules)
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if got.ID == "" {
		t.Error("应分配 ID")
	}
	if got.Slot != SlotAfternoon {
		t.Errorf("15:00 应为 afternoon，实际 %q", got.Slot)
	}
	if !got.CreatedAt.Equal(fixedNow) {
		t.Errorf("CreatedAt 应取注入的 now，实际 %v", got.CreatedAt)
	}
	if got.Done || got.DoneAt != nil {
		t.Error("新建待办应为未完成")
	}

	s2, err := Open(path)
	if err != nil {
		t.Fatalf("重新打开: %v", err)
	}
	all := s2.All()
	if len(all) != 1 || all[0].Title != "写周报" || all[0].ID != got.ID || all[0].Time != "15:00" {
		t.Fatalf("落盘后重读不一致: %+v", all)
	}
}

func TestAddValidation(t *testing.T) {
	s, _ := openTemp(t)
	cases := []struct {
		name string
		d    Draft
		want error
	}{
		{"空标题", Draft{Title: "  ", Date: "2026-12-25"}, ErrEmptyTitle},
		{"坏日期", Draft{Title: "a", Date: "2026-13-01"}, ErrInvalidDate},
		{"坏时刻", Draft{Title: "a", Date: "2026-12-25", Time: "25:00"}, ErrInvalidTime},
	}
	for _, tc := range cases {
		if _, err := s.Add(tc.d, "x", ParsedByRules); !errors.Is(err, tc.want) {
			t.Errorf("%s: 应为 %v，实际 %v", tc.name, tc.want, err)
		}
	}
	if got := len(s.All()); got != 0 {
		t.Errorf("非法待办不应入库，实际 %d 条", got)
	}
}

func TestAddNormalizesTagAndSlot(t *testing.T) {
	s, _ := openTemp(t)
	got, err := s.Add(Draft{Title: "a", Date: "2026-12-25", Tag: "奇怪", Slot: "morning"}, "a", ParsedByRules)
	if err != nil {
		t.Fatal(err)
	}
	if got.Tag != TagLife {
		t.Errorf("不认识的标签应归生活，实际 %q", got.Tag)
	}
	if got.Slot != SlotAnytime {
		t.Errorf("没有时刻应为 anytime（忽略传入的 slot），实际 %q", got.Slot)
	}
}

func TestOpenCorruptFileBacksUp(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "todos.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err == nil {
		t.Fatal("坏文件应返回错误")
	}
	if got := len(s.All()); got != 0 {
		t.Errorf("坏文件应按空库启动，实际 %d 条", got)
	}
	matches, _ := filepath.Glob(path + ".corrupt-*")
	if len(matches) != 1 {
		t.Fatalf("应生成一个备份文件，实际 %v", matches)
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Error("原坏文件应已被改名，不应留在原处")
	}
	if _, err := s.Add(Draft{Title: "a", Date: "2026-12-25"}, "a", ParsedByRules); err != nil {
		t.Errorf("备份后应能正常写入: %v", err)
	}
}

func TestToggle(t *testing.T) {
	s, _ := openTemp(t)
	got, _ := s.Add(Draft{Title: "a", Date: "2026-12-24"}, "a", ParsedByRules)

	done, err := s.Toggle(got.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !done.Done || done.DoneAt == nil || !done.DoneAt.Equal(fixedNow) {
		t.Errorf("勾完成后应 Done 且 DoneAt=now，实际 %+v", done)
	}
	if len(s.ForMonth("2026-12")) != 1 {
		t.Error("勾完成不应改变数量")
	}

	undone, err := s.Toggle(got.ID)
	if err != nil {
		t.Fatal(err)
	}
	if undone.Done || undone.DoneAt != nil {
		t.Errorf("再勾一次应取消完成，实际 %+v", undone)
	}
	if _, err := s.Toggle("nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("不存在的 ID 应返回 ErrNotFound，实际 %v", err)
	}
}

func TestDelete(t *testing.T) {
	s, _ := openTemp(t)
	got, _ := s.Add(Draft{Title: "a", Date: "2026-12-24"}, "a", ParsedByRules)
	if err := s.Delete(got.ID); err != nil {
		t.Fatal(err)
	}
	if len(s.All()) != 0 {
		t.Error("删除后应为空")
	}
	if err := s.Delete(got.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("重复删除应返回 ErrNotFound，实际 %v", err)
	}
}

func TestUpdate(t *testing.T) {
	s, _ := openTemp(t)
	got, _ := s.Add(Draft{Title: "a", Date: "2026-12-24", Time: "15:00", Tag: TagWork}, "a", ParsedByRules)

	// Done/Raw/CreatedAt 传入也会被忽略，只改标题/日期/时刻/标签
	err := s.Update(Todo{ID: got.ID, Title: "改过的", Date: "2026-12-26", Time: "09:00", Tag: TagHealth, Done: true, Raw: "hack"})
	if err != nil {
		t.Fatal(err)
	}
	all := s.All()
	if len(all) != 1 {
		t.Fatalf("更新不应增减数量，实际 %d", len(all))
	}
	u := all[0]
	if u.Title != "改过的" || u.Date != "2026-12-26" || u.Time != "09:00" || u.Tag != TagHealth {
		t.Errorf("字段未按预期更新: %+v", u)
	}
	if u.Slot != SlotMorning {
		t.Errorf("时段应由新时刻推导为 morning，实际 %q", u.Slot)
	}
	if u.Done || u.Raw != "a" || u.ParsedBy != ParsedByManual {
		t.Errorf("Done/Raw 应保持不变、来源应为 manual，实际 %+v", u)
	}

	if err := s.Update(Todo{ID: got.ID, Title: "a", Date: "bad"}); !errors.Is(err, ErrInvalidDate) {
		t.Errorf("坏日期应返回 ErrInvalidDate，实际 %v", err)
	}
	if err := s.Update(Todo{ID: "nope", Title: "a", Date: "2026-12-26"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("不存在的 ID 应返回 ErrNotFound，实际 %v", err)
	}
}

func TestAllSortsByDateTimeCreated(t *testing.T) {
	s, _ := openTemp(t)
	clock := fixedNow
	s.SetNow(func() time.Time { return clock })

	s.Add(Draft{Title: "25日无时刻-先建", Date: "2026-12-25"}, "x", ParsedByRules)
	clock = clock.Add(time.Minute)
	s.Add(Draft{Title: "25日15点", Date: "2026-12-25", Time: "15:00"}, "x", ParsedByRules)
	clock = clock.Add(time.Minute)
	s.Add(Draft{Title: "24日9点", Date: "2026-12-24", Time: "09:00"}, "x", ParsedByRules)
	clock = clock.Add(time.Minute)
	s.Add(Draft{Title: "25日无时刻-后建", Date: "2026-12-25"}, "x", ParsedByRules)

	want := []string{"24日9点", "25日15点", "25日无时刻-先建", "25日无时刻-后建"}
	all := s.All()
	for i, w := range want {
		if all[i].Title != w {
			t.Fatalf("排序不对，第 %d 个应为 %q，实际 %q（全部: %v）", i, w, all[i].Title, titles(all))
		}
	}
}

func titles(list []Todo) []string {
	out := make([]string, 0, len(list))
	for _, t := range list {
		out = append(out, t.Title)
	}
	return out
}

func TestForMonth(t *testing.T) {
	s, _ := openTemp(t)
	s.Add(Draft{Title: "a", Date: "2026-12-24"}, "a", ParsedByRules)
	s.Add(Draft{Title: "b", Date: "2026-12-31"}, "b", ParsedByRules)
	s.Add(Draft{Title: "c", Date: "2027-01-01"}, "c", ParsedByRules)
	if got := len(s.ForMonth("2026-12")); got != 2 {
		t.Errorf("12 月应有 2 条，实际 %d", got)
	}
	if got := len(s.ForMonth("2027-01")); got != 1 {
		t.Errorf("1 月应有 1 条，实际 %d", got)
	}
	if got := len(s.ForMonth("bad")); got != 0 {
		t.Errorf("非法月份应为空，实际 %d", got)
	}
}

func TestSlotFor(t *testing.T) {
	cases := map[string]string{"": SlotAnytime, "09:00": SlotMorning, "11:59": SlotMorning, "12:00": SlotAfternoon, "17:59": SlotAfternoon, "18:00": SlotEvening, "bad": SlotAnytime}
	for in, want := range cases {
		if got := SlotFor(in); got != want {
			t.Errorf("SlotFor(%q) 应为 %s，实际 %s", in, want, got)
		}
	}
}

func TestHelpers(t *testing.T) {
	if !ValidTag(TagWork) || ValidTag("奇怪") {
		t.Error("ValidTag 不对")
	}
	if NormalizeTag("奇怪") != TagLife || NormalizeTag(TagStudy) != TagStudy {
		t.Error("NormalizeTag 不对")
	}
	if !ValidSlot(SlotEvening) || ValidSlot("night") {
		t.Error("ValidSlot 不对")
	}
	if got := Today(fixedNow); got != "2026-12-24" {
		t.Errorf("Today 应为 2026-12-24，实际 %s", got)
	}
	if ValidateTime("") != nil {
		t.Error("空时刻应合法")
	}
}
