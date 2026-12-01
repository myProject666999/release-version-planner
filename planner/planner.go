package planner

import (
	"fmt"
	"sort"
	"strings"
)

// depUpdate 是变更日志中的一条依赖更新。
type depUpdate struct {
	depName string
	version Version
}

// pkgState 是单个包在一次规划中的内部状态。
type pkgState struct {
	pkg Package

	// 属于该包的提交（按下标升序）与标签。
	commits []parsedCommit
	tags    []ParsedTag

	s *ParsedTag // 最高正式版标签，可能为 nil
	t *ParsedTag // 所有标签中的最高者，可能为 nil

	targetCore Version // 在 S 上应用升级后的目标核心版本
	ownRelease bool    // 不考虑依赖传播时是否发布

	finalVersion Version
	release      bool
	depUpdates   []depUpdate
}

// Plan 执行规划。它是纯函数：同样的输入得到同样的结果，
// 与提交列表以外的任何状态无关。
func Plan(in Input) (Result, error) {
	if err := validate(in); err != nil {
		return Result{}, err
	}

	parsed := make([]parsedCommit, len(in.Commits))
	skipped := 0
	for i, c := range in.Commits {
		pc := parseCommit(i, c)
		parsed[i] = pc
		if !pc.conforming && !pc.isRevert {
			skipped++
		}
	}

	// 包名 -> 状态，保持输入顺序。
	states := make(map[string]*pkgState, len(in.Packages))
	order := make([]string, 0, len(in.Packages))
	for _, p := range in.Packages {
		states[p.Name] = &pkgState{pkg: p}
		order = append(order, p.Name)
	}

	// 根目录由长到短排序，保证嵌套根目录走最长前缀归属。
	roots := make([]Package, len(in.Packages))
	copy(roots, in.Packages)
	sort.SliceStable(roots, func(i, j int) bool {
		return len(roots[i].Root) > len(roots[j].Root)
	})
	owner := func(file string) *pkgState {
		for _, p := range roots {
			if file == p.Root || strings.HasPrefix(file, p.Root+"/") {
				return states[p.Name]
			}
		}
		return nil
	}

	// 提交归属：一个提交可同时属于多个包。
	for i := range parsed {
		hit := map[string]bool{}
		for _, f := range in.Commits[i].Files {
			if st := owner(f); st != nil {
				hit[st.pkg.Name] = true
			}
		}
		for name := range hit {
			states[name].commits = append(states[name].commits, parsed[i])
		}
	}

	// 标签归属与 S/T 选取。
	for _, tg := range in.Tags {
		pkgName, ver, err := ParseTag(tg.Name)
		if err != nil {
			return Result{}, err // validate 已保证不会发生
		}
		pt := ParsedTag{Package: pkgName, Version: ver, Index: tg.CommitIndex}
		st := states[pkgName]
		st.tags = append(st.tags, pt)
	}
	for _, st := range states {
		for i := range st.tags {
			tg := &st.tags[i]
			if st.s == nil || (!tg.Version.IsPrerelease() && CompareVersion(tg.Version, st.s.Version) > 0) {
				st.s = tg
			}
			if st.t == nil || CompareVersion(tg.Version, st.t.Version) > 0 {
				st.t = tg
			}
		}
	}

	// 依赖图环检测（同时得到后序处理顺序）。
	postorder, err := dependencyOrder(states, order)
	if err != nil {
		return Result{}, err
	}

	// 第一阶段：每个包只看自己的提交做决策。
	for _, name := range order {
		planOwn(states[name], in.PrereleaseChannel)
	}

	// 第二阶段：按依赖后序传播，被依赖包发布则依赖者至少升一个修订号。
	for _, name := range postorder {
		propagate(states[name], states, in.PrereleaseChannel)
	}

	res := Result{SkippedCommits: skipped, Releases: []Release{}}
	names := append([]string(nil), order...)
	sort.Strings(names) // 输出按包名字典序，保证确定性
	for _, name := range names {
		st := states[name]
		if !st.release {
			continue
		}
		window := st.changelogWindow()
		res.Releases = append(res.Releases, Release{
			Package:   name,
			Version:   st.finalVersion.String(),
			Changelog: renderChangelog(st.finalVersion.String(), window, st.depUpdates),
		})
	}
	return res, nil
}

// planOwn 计算不考虑依赖传播时的发布决策。
func planOwn(st *pkgState, channel string) {
	hasTags := len(st.tags) > 0

	sIdx, tIdx := -1, -1
	if st.s != nil {
		sIdx = st.s.Index
	}
	if st.t != nil {
		tIdx = st.t.Index
	}

	// 升级级别的统计窗口：S 之后的提交。没有正式版 S 但存在预发布 T 时，
	// T 之前的提交已经被预发布吸收，窗口取 T 之后，否则 T 之前的 feat 会被
	// 重复计入，把“rc 之后一个 fix”误判成 feat 级别甚至错误毕业。
	windowIdx := sIdx
	if st.s == nil && st.t != nil {
		windowIdx = tIdx
	}
	level := levelNone
	for _, pc := range st.commits {
		if pc.index > windowIdx && pc.level > level {
			level = pc.level
		}
	}

	// 升级基线：
	//   - 有正式版 S：在 S 上升级（规格的主路径）；
	//   - 无 S 但有预发布 T：在 T 的核心版本上继续升级，
	//     否则 fix 会从 0.0.0 起算得到 0.1.0，与已存在的 1.5.0-rc.x 矛盾；
	//   - 完全没有标签：0.0.0，首个发布再收敛为 0.1.0。
	base := Version{}
	if st.s != nil {
		base = st.s.Version
	} else if st.t != nil && level != levelNone {
		base = st.t.Version.Core()
	}

	if level != levelNone {
		st.targetCore = applyBump(base, level).Core()
		if !hasTags {
			// 没有任何标签的首个发布统一为 0.1.0。
			st.targetCore = firstRelease(st.targetCore)
		}
	} else if st.t != nil {
		// 无触发提交：目标核心对齐到已有标签的最高核心（毕业场景即 T 的核心）。
		st.targetCore = st.t.Version.Core()
	} else {
		st.targetCore = base
	}
	// 兜底保护：无触发提交或基线为 0.0.0 的边角情形下，目标核心不得低于
	// 已有标签的最高核心。有触发提交时基线已正确选取（S 或 T 核心），
	// applyBump 只会产生更高版本，不会被这里改写。
	if st.t != nil && CompareVersion(st.t.Version.Core(), st.targetCore.Core()) > 0 {
		st.targetCore = st.t.Version.Core()
	}

	channelRC := channel == "rc"
	graduate := !channelRC && canGraduate(st, tIdx)

	switch {
	case channelRC:
		if v, ok := decideRC(st, level, tIdx); ok {
			st.ownRelease = true
			st.finalVersion = v
		}
	case level != levelNone:
		st.ownRelease = true
		st.finalVersion = st.targetCore
	case graduate:
		// 通道关闭、T 是同核心预发布且 T 之后没有任何提交：毕业为正式版。
		st.ownRelease = true
		st.finalVersion = st.targetCore
	}
	st.release = st.ownRelease
}

// canGraduate 判断预发布毕业条件：T 是与目标核心同核心的预发布，
// 且 T 之后没有会触发发布的提交（docs/chore 等非触发提交不阻止毕业，
// 因为它们本身不改变任何发布决策）。
func canGraduate(st *pkgState, tIdx int) bool {
	if st.t == nil || !st.t.Version.IsPrerelease() {
		return false
	}
	if CompareVersion(st.t.Version.Core(), st.targetCore.Core()) != 0 {
		return false
	}
	for _, pc := range st.commits {
		if pc.index > tIdx && pc.level != levelNone {
			return false
		}
	}
	return true
}

// decideRC 计算 rc 通道下的版本；ok 为 false 表示不发布。
func decideRC(st *pkgState, level bumpLevel, tIdx int) (Version, bool) {
	hasCommitsAfterT := false
	if st.t != nil {
		for _, pc := range st.commits {
			if pc.index > tIdx {
				hasCommitsAfterT = true
				break
			}
		}
	}

	// T 已是同一核心版本的 rc 预发布：序号加 1。要求 T 之后至少有一个提交，
	// 否则会在没有任何变化时无限切出 rc。
	if st.t != nil && st.t.Version.IsPrerelease() &&
		CompareVersion(st.t.Version.Core(), st.targetCore.Core()) == 0 {
		if n, ok := rcNumber(st.t.Version); ok && (level != levelNone || hasCommitsAfterT) {
			return withRC(st.targetCore, n+1), true
		}
		// 同一核心但属于别的通道（如 beta），或 rc 序号无法解析：从 rc.1 开始。
		if level != levelNone {
			return withRC(st.targetCore, 1), true
		}
		return Version{}, false
	}

	// T 不存在、T 是正式版，或目标核心高于 T 的核心：从 rc.1 开始，
	// 前提是存在触发发布的提交。
	if level != levelNone {
		return withRC(st.targetCore, 1), true
	}
	return Version{}, false
}

// rcNumber 取出版本 rc.N 中的 N；非 rc 通道或序号非纯数字时 ok 为 false。
func rcNumber(v Version) (int64, bool) {
	pre := v.Prerelease
	if len(pre) < 2 || pre[0].IsNum || pre[0].Text != "rc" || !pre[1].IsNum {
		return 0, false
	}
	return pre[1].Num, true
}

func withRC(core Version, n int64) Version {
	return Version{
		Major:      core.Major,
		Minor:      core.Minor,
		Patch:      core.Patch,
		Prerelease: []PreIdent{{Text: "rc"}, {IsNum: true, Num: n}},
	}
}

// propagate 处理直接依赖的发布对当前包的影响。
// 调用顺序保证所有依赖已先于本包处理完毕。
func propagate(st *pkgState, states map[string]*pkgState, channel string) {
	for _, depName := range st.pkg.Dependencies {
		dep := states[depName]
		if dep.release {
			st.depUpdates = append(st.depUpdates, depUpdate{depName: depName, version: dep.finalVersion})
		}
	}
	if len(st.depUpdates) == 0 {
		return
	}

	// 依赖传播始终取修订号，不跟随被依赖包的升级级别。
	base := Version{}
	hasTags := len(st.tags) > 0
	if st.s != nil {
		base = st.s.Version
	}
	forcedCore := applyBump(base, levelPatch).Core()
	if !hasTags {
		forcedCore = firstRelease(forcedCore)
	}
	finalCore := forcedCore
	if st.ownRelease && CompareVersion(st.targetCore.Core(), finalCore.Core()) > 0 {
		finalCore = st.targetCore
	}

	if channel == "rc" {
		// 预发布通道开启时，依赖者同样得到预发布版本。
		n := int64(1)
		if st.ownRelease {
			if cur, ok := rcNumber(st.finalVersion); ok &&
				CompareVersion(st.finalVersion.Core(), finalCore.Core()) == 0 {
				n = cur // 保留自身决策得到的 rc 序号
			}
		}
		st.release = true
		st.finalVersion = withRC(finalCore, n)
		return
	}

	st.release = true
	st.finalVersion = finalCore
}

// changelogWindow 返回最终发布对应窗口内、会进入变更日志的提交。
func (st *pkgState) changelogWindow() []parsedCommit {
	// cutoff 为窗口下界（不含）；-1 表示从头开始。
	cutoff := -1
	switch {
	case st.finalVersion.IsPrerelease() && st.t != nil && st.t.Version.IsPrerelease():
		// 预发布版的日志只含 T 之后的提交。
		cutoff = st.t.Index
	case st.s != nil:
		// 正式版的日志汇总 S 之后的全部提交。
		cutoff = st.s.Index
	case st.t != nil:
		// 无正式版 S 但有预发布 T 的正式发布：T 之前的提交已被预发布吸收，
		// 窗口同样从 T 之后开始，避免同一条目在 rc 与正式版日志中重复出现。
		cutoff = st.t.Index
	}
	var out []parsedCommit
	for _, pc := range st.commits {
		if pc.index > cutoff && pc.level != levelNone {
			out = append(out, pc)
		}
	}
	return out
}

// applyBump 在核心版本上应用一次升级。主版本为 0 时规则收缩：
// 破坏性变更只升次版本并清零修订号；feat 与 fix（及其他级别）都只升修订号。
func applyBump(base Version, level bumpLevel) Version {
	if base.Major == 0 {
		switch level {
		case levelMajor:
			return Version{Major: 0, Minor: base.Minor + 1, Patch: 0}
		case levelMinor, levelPatch:
			return Version{Major: 0, Minor: base.Minor, Patch: base.Patch + 1}
		default:
			return base
		}
	}
	switch level {
	case levelMajor:
		return Version{Major: base.Major + 1, Minor: 0, Patch: 0}
	case levelMinor:
		return Version{Major: base.Major, Minor: base.Minor + 1, Patch: 0}
	case levelPatch:
		return Version{Major: base.Major, Minor: base.Minor, Patch: base.Patch + 1}
	default:
		return base
	}
}

// firstRelease 把无标签包的首个发布收敛为 0.1.0。
func firstRelease(v Version) Version {
	if v.Major == 0 && v.Minor == 0 {
		return Version{Major: 0, Minor: 1, Patch: 0}
	}
	return v
}

// dependencyOrder 做环检测并返回依赖后序的包名序列（确定性的输入序遍历）。
func dependencyOrder(states map[string]*pkgState, order []string) ([]string, error) {
	const (
		white = 0
		gray  = 1
		black = 2
	)
	color := map[string]int{}
	var post []string
	var stack []string

	var visit func(name string) error
	visit = func(name string) error {
		if color[name] == black {
			return nil
		}
		if color[name] == gray {
			// 找到环：从栈中该包的位置开始截取。
			start := 0
			for i, n := range stack {
				if n == name {
					start = i
					break
				}
			}
			cycle := append(append([]string{}, stack[start:]...), name)
			return fmt.Errorf("%w: %s", ErrDependencyCycle, strings.Join(cycle, " -> "))
		}
		color[name] = gray
		stack = append(stack, name)
		for _, dep := range states[name].pkg.Dependencies {
			if err := visit(dep); err != nil {
				return err
			}
		}
		stack = stack[:len(stack)-1]
		color[name] = black
		post = append(post, name)
		return nil
	}

	for _, name := range order {
		if err := visit(name); err != nil {
			return nil, err
		}
	}
	return post, nil
}
