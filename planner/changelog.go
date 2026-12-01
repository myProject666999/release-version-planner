package planner

import "strings"

// 变更日志分组标题，顺序即规范要求的展示顺序。
var changelogGroups = []struct {
	title string
	match func(parsedCommit) bool
}{
	{"破坏性变更", func(pc parsedCommit) bool { return pc.breaking }},
	{"新功能", func(pc parsedCommit) bool { return !pc.breaking && pc.typ == "feat" }},
	{"问题修复", func(pc parsedCommit) bool { return !pc.breaking && pc.typ == "fix" }},
	{"性能优化", func(pc parsedCommit) bool { return !pc.breaking && pc.typ == "perf" }},
}

// renderChangelog 渲染单个版本的变更日志。
// 条目按提交先后排列；依赖更新固定放在最后一个分组。
func renderChangelog(version string, commits []parsedCommit, deps []depUpdate) string {
	var b strings.Builder
	b.WriteString("## ")
	b.WriteString(version)
	b.WriteByte('\n')

	for _, g := range changelogGroups {
		var lines []string
		for _, pc := range commits {
			if pc.level == levelNone {
				continue
			}
			if g.match(pc) {
				lines = append(lines, "- "+pc.description+"（"+shortID(pc.id)+"）")
			}
		}
		if len(lines) == 0 {
			continue
		}
		b.WriteByte('\n')
		b.WriteString("### ")
		b.WriteString(g.title)
		b.WriteByte('\n')
		for _, line := range lines {
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}

	if len(deps) > 0 {
		b.WriteByte('\n')
		b.WriteString("### 依赖更新\n")
		for _, d := range deps {
			b.WriteString("- 更新依赖")
			b.WriteString(d.depName)
			b.WriteString("到")
			b.WriteString(d.version.String())
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// shortID 取提交标识前 7 位；标识不足 7 位时原样返回。
func shortID(id string) string {
	r := []rune(id)
	if len(r) > 7 {
		return string(r[:7])
	}
	return id
}
