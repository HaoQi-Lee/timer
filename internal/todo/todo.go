// Package todo 负责待办的模型、持久化与查询统计。
//
// 一条待办就是"某天某个时刻要做什么"：Date 是它落到的那个时间格，
// Time 可选；Done / DoneAt 记录完成情况，热力图与连续天数都按 DoneAt 算。
// 存储是一个 JSON 数组文件，写入走"临时文件 + 原子替换"。
package todo

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// 合法标签。解析器与前端都只认这几个，其它一律归到生活。
const (
	TagWork   = "工作"
	TagStudy  = "学习"
	TagHealth = "健康"
	TagLife   = "生活"
)

// Tags 是全部合法标签，顺序即关键词匹配的优先级。
var Tags = []string{TagWork, TagStudy, TagHealth, TagLife}

// 时段。
const (
	SlotMorning   = "morning"
	SlotAfternoon = "afternoon"
	SlotEvening   = "evening"
	SlotAnytime   = "anytime"
)

// 解析来源。
const (
	ParsedByLLM    = "llm"
	ParsedByRules  = "rules"
	ParsedByManual = "manual"
)

const (
	dateLayout = "2006-01-02"
	timeLayout = "15:04"
)

// 错误。
var (
	ErrNotFound    = errors.New("找不到这条待办")
	ErrEmptyTitle  = errors.New("待办内容不能为空")
	ErrInvalidDate = errors.New("日期格式应为 YYYY-MM-DD")
	ErrInvalidTime = errors.New("时间格式应为 HH:MM")
)

// Todo 是一条待办。
type Todo struct {
	ID        string     `json:"id"`
	Title     string     `json:"title"`
	Date      string     `json:"date"`
	Time      string     `json:"time"`
	Slot      string     `json:"slot"`
	Tag       string     `json:"tag"`
	Raw       string     `json:"raw"`
	Done      bool       `json:"done"`
	CreatedAt time.Time  `json:"createdAt"`
	DoneAt    *time.Time `json:"doneAt,omitempty"`
	ParsedBy  string     `json:"parsedBy"`
}

// Draft 是解析器吐出来的草稿：还没分配 ID、没落库。
type Draft struct {
	Title string
	Date  string
	Time  string
	Slot  string
	Tag   string
}

// ValidTag 判断是不是合法标签。
func ValidTag(tag string) bool {
	for _, t := range Tags {
		if t == tag {
			return true
		}
	}
	return false
}

// NormalizeTag 不认识的标签归"生活"。
func NormalizeTag(tag string) string {
	if ValidTag(tag) {
		return tag
	}
	return TagLife
}

// ValidSlot 判断是不是合法时段。
func ValidSlot(s string) bool {
	switch s {
	case SlotMorning, SlotAfternoon, SlotEvening, SlotAnytime:
		return true
	}
	return false
}

// SlotFor 按时刻推导时段：12 点前 morning，18 点前 afternoon，其余 evening；
// 没有时刻或格式不对返回 anytime。
func SlotFor(hm string) string {
	if hm == "" {
		return SlotAnytime
	}
	t, err := time.Parse(timeLayout, hm)
	if err != nil {
		return SlotAnytime
	}
	switch h := t.Hour(); {
	case h < 12:
		return SlotMorning
	case h < 18:
		return SlotAfternoon
	default:
		return SlotEvening
	}
}

// Today 返回 now 所在日的 YYYY-MM-DD。
func Today(now time.Time) string {
	return now.Format(dateLayout)
}

// ValidateDate 检查 YYYY-MM-DD（必须补零）。
func ValidateDate(s string) error {
	if _, err := time.Parse(dateLayout, s); err != nil {
		return ErrInvalidDate
	}
	return nil
}

// ValidateTime 检查 HH:MM；空串合法，表示没有时刻。
func ValidateTime(s string) error {
	if s == "" {
		return nil
	}
	if _, err := time.Parse(timeLayout, s); err != nil {
		return ErrInvalidTime
	}
	return nil
}

// Store 是待办库：内存里一份，改动即落盘。
type Store struct {
	mu    sync.Mutex
	path  string
	items []Todo
	now   func() time.Time
}

// Open 打开（或新建）待办库。文件不存在按空库处理；
// 解析失败时把坏文件改名备份再以空库启动，并返回该错误供调用方记录。
// 返回的 Store 任何情况下都可用。
func Open(path string) (*Store, error) {
	s := &Store{path: path, now: time.Now}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return s, err
	}
	// 容错 UTF-8 BOM，和 settings 一样
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	var items []Todo
	if err := json.Unmarshal(data, &items); err != nil {
		backup := fmt.Sprintf("%s.corrupt-%s", path, time.Now().Format("20060102-150405"))
		_ = os.Rename(path, backup)
		return s, fmt.Errorf("待办文件解析失败，已备份到 %s: %w", backup, err)
	}
	s.items = tidy(items)
	return s, nil
}

// tidy 把从磁盘读回来的待办修正一遍：标签合法、时段与时刻一致、标题不为空。
func tidy(items []Todo) []Todo {
	for i := range items {
		items[i].Title = strings.TrimSpace(items[i].Title)
		if items[i].Title == "" {
			items[i].Title = strings.TrimSpace(items[i].Raw)
		}
		items[i].Tag = NormalizeTag(items[i].Tag)
		items[i].Slot = SlotFor(items[i].Time)
	}
	return items
}

// SetNow 注入时钟，测试用。
func (s *Store) SetNow(f func() time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now = f
}

// Add 新增一条待办并落盘。
func (s *Store) Add(d Draft, raw, parsedBy string) (Todo, error) {
	title := strings.TrimSpace(d.Title)
	if title == "" {
		return Todo{}, ErrEmptyTitle
	}
	if err := ValidateDate(d.Date); err != nil {
		return Todo{}, err
	}
	if err := ValidateTime(d.Time); err != nil {
		return Todo{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	t := Todo{
		ID:        s.unusedIDLocked(),
		Title:     title,
		Date:      d.Date,
		Time:      d.Time,
		Slot:      SlotFor(d.Time),
		Tag:       NormalizeTag(d.Tag),
		Raw:       raw,
		CreatedAt: s.now(),
		ParsedBy:  parsedBy,
	}
	s.items = append(s.items, t)
	if err := s.saveLocked(); err != nil {
		s.items = s.items[:len(s.items)-1]
		return Todo{}, err
	}
	return t, nil
}

// Toggle 勾完成 / 取消完成。
func (s *Store) Toggle(id string) (Todo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.indexOfLocked(id)
	if i < 0 {
		return Todo{}, ErrNotFound
	}
	before := s.items[i]
	now := s.now()
	if s.items[i].Done {
		s.items[i].Done = false
		s.items[i].DoneAt = nil
	} else {
		s.items[i].Done = true
		s.items[i].DoneAt = &now
	}
	if err := s.saveLocked(); err != nil {
		s.items[i] = before
		return Todo{}, err
	}
	return s.items[i], nil
}

// Delete 删除一条待办。
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.indexOfLocked(id)
	if i < 0 {
		return ErrNotFound
	}
	old := s.items
	next := make([]Todo, 0, len(old)-1)
	next = append(next, old[:i]...)
	next = append(next, old[i+1:]...)
	s.items = next
	if err := s.saveLocked(); err != nil {
		s.items = old
		return err
	}
	return nil
}

// Update 只允许改标题、日期、时刻、标签；ID、原句、创建时间、完成状态保持不变，
// 时段按新时刻重算，来源改为 manual。
func (s *Store) Update(t Todo) error {
	title := strings.TrimSpace(t.Title)
	if title == "" {
		return ErrEmptyTitle
	}
	if err := ValidateDate(t.Date); err != nil {
		return err
	}
	if err := ValidateTime(t.Time); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.indexOfLocked(t.ID)
	if i < 0 {
		return ErrNotFound
	}
	before := s.items[i]
	updated := before
	updated.Title = title
	updated.Date = t.Date
	updated.Time = t.Time
	updated.Slot = SlotFor(t.Time)
	updated.Tag = NormalizeTag(t.Tag)
	updated.ParsedBy = ParsedByManual
	s.items[i] = updated
	if err := s.saveLocked(); err != nil {
		s.items[i] = before
		return err
	}
	return nil
}

// All 返回全部待办的副本，按日期、时刻（没时刻的排最后）、创建时间排序。
func (s *Store) All() []Todo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]Todo(nil), s.items...)
	sort.SliceStable(out, func(i, j int) bool { return less(out[i], out[j]) })
	return out
}

// ForMonth 返回日期落在 month（"YYYY-MM"）里的待办，排序规则同 All；月份非法返回空。
func (s *Store) ForMonth(month string) []Todo {
	all := s.All()
	out := make([]Todo, 0)
	for _, t := range all {
		if strings.HasPrefix(t.Date, month+"-") {
			out = append(out, t)
		}
	}
	return out
}

// less 是排序规则：日期 → 时刻（空排最后）→ 创建时间。
func less(a, b Todo) bool {
	if a.Date != b.Date {
		return a.Date < b.Date
	}
	if a.Time != b.Time {
		if a.Time == "" {
			return false
		}
		if b.Time == "" {
			return true
		}
		return a.Time < b.Time
	}
	return a.CreatedAt.Before(b.CreatedAt)
}

func (s *Store) indexOfLocked(id string) int {
	for i := range s.items {
		if s.items[i].ID == id {
			return i
		}
	}
	return -1
}

// unusedIDLocked 生成一个库里没用的 8 位 hex ID。
func (s *Store) unusedIDLocked() string {
	for {
		id := randomID()
		if s.indexOfLocked(id) < 0 {
			return id
		}
	}
}

func randomID() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand 失败极罕见，退回时间戳低 32 位
		return fmt.Sprintf("%08x", time.Now().UnixNano()&0xffffffff)
	}
	return hex.EncodeToString(b[:])
}

// saveLocked 写盘：临时文件 + 原子替换。调用方必须已持锁。
func (s *Store) saveLocked() error {
	data, err := json.MarshalIndent(s.items, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
