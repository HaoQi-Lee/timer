package todoparse

import (
	"regexp"
	"strings"

	"timer/internal/todo"
)

// tagKeywords 按顺序匹配，首个命中的分类即标签。
var tagKeywords = []struct {
	tag   string
	words []string
}{
	{todo.TagWork, []string{
		"会议", "开会", "周会", "周报", "报告", "上线", "需求", "代码", "评审", "加班", "汇报", "排期",
		"客户", "邮件", "面试", "发版", "复盘", "站会", "例会", "答辩", "提案", "合同", "发票", "报销",
	}},
	{todo.TagStudy, []string{
		"学习", "看书", "课程", "刷题", "复习", "考试", "读书", "笔记", "公开课", "论文", "英语", "练习",
	}},
	{todo.TagHealth, []string{
		"健身", "跑步", "体检", "吃药", "买药", "喝水", "瑜伽", "散步", "医院", "复诊", "睡觉", "牙医", "疫苗", "冥想",
	}},
}

// reFiller 是标题开头那些"记得/帮我/去"之类的口头语。
var reFiller = regexp.MustCompile(`^(?:记得要|记得|需要|帮我|提醒我|别忘了|麻烦|请|去|把)+`)

// tagOf 按关键词猜标签；都不中归生活。
func tagOf(text string) string {
	for _, g := range tagKeywords {
		for _, w := range g.words {
			if strings.Contains(text, w) {
				return g.tag
			}
		}
	}
	return todo.TagLife
}

// cleanTitle 把剩下的文字整理成标题：去口头语、合并空白、去首尾标点；整理没了就用原句。
func cleanTitle(rest, raw string) string {
	s := reFiller.ReplaceAllString(strings.TrimSpace(rest), "")
	s = strings.Join(strings.Fields(s), " ")
	s = strings.Trim(s, "，,。.!！:：;；、-—~～…")
	if s == "" {
		return strings.TrimSpace(raw)
	}
	return s
}
