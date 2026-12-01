package planner

import (
	"regexp"
	"strings"
)

// 升级级别，从低到高。levelNone 表示该提交不触发发布。
type bumpLevel int

const (
	levelNone bumpLevel = iota
	levelPatch
	levelMinor
	levelMajor
)

// 标题约定式格式：小写类型、可选括号作用域、可选感叹号、冒号、空格、描述。
// 类型只认小写，因此首字母大写的标题（例如 Git 默认的 Revert "..."）无法匹配。
var titlePattern = regexp.MustCompile(`^([a-z]+)(?:\(([^)]+)\))?(!)?: (.+)$`)

// breakingFooterPattern 匹配页脚中一整行的破坏性变更声明。
// 仅行首前缀算数，词出现在正文句子中间不算。
var breakingFooterPattern = regexp.MustCompile(`^BREAKING[ -]CHANGE:`)

// parsedCommit 是单个提交的解析结果。
type parsedCommit struct {
	index       int
	id          string
	description string
	typ         string
	breaking    bool
	level       bumpLevel
	conforming  bool // 是否符合约定式提交格式（不符合的计入跳过数）
	isRevert    bool
}

// parseCommit 解析一个提交。
func parseCommit(index int, c Commit) parsedCommit {
	pc := parsedCommit{index: index, id: c.ID}

	title := strings.SplitN(c.Message, "\n", 2)[0]
	title = strings.TrimSuffix(title, "\r")

	// 以 revert 开头的标题按不触发发布处理，即使它同时不符合约定式格式，
	// 也不计入跳过数——它是被显式豁免的提交，而不是格式错误的提交。
	pc.isRevert = strings.HasPrefix(title, "revert")

	m := titlePattern.FindStringSubmatch(title)
	if m == nil {
		return pc // conforming 保持 false，由调用方计入跳过数
	}
	pc.conforming = true
	pc.typ = m[1]
	pc.description = m[4]

	bang := m[3] == "!"
	footerBreaking := false
	lines := strings.Split(c.Message, "\n")
	for _, line := range lines[1:] { // 标题行之外逐行检查
		line = strings.TrimSuffix(line, "\r")
		if breakingFooterPattern.MatchString(line) {
			footerBreaking = true
			break
		}
	}
	pc.breaking = bang || footerBreaking

	switch {
	case pc.breaking:
		pc.level = levelMajor
	case pc.typ == "feat":
		pc.level = levelMinor
	case pc.typ == "fix" || pc.typ == "perf":
		pc.level = levelPatch
	default:
		// docs、chore、refactor、test、build、ci、style 等不触发发布。
		pc.level = levelNone
	}
	if pc.isRevert {
		// revert 一律不触发发布；是否抵消被撤销提交列入待确认，本实现倾向不抵消。
		pc.level = levelNone
	}
	return pc
}
