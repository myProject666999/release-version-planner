package planner

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

// findRelease 在结果中取指定包的发布，找不到返回 nil。
func findRelease(r Result, pkg string) *Release {
	for i := range r.Releases {
		if r.Releases[i].Package == pkg {
			return &r.Releases[i]
		}
	}
	return nil
}

func mustPlan(t *testing.T, in Input) Result {
	t.Helper()
	res, err := Plan(in)
	if err != nil {
		t.Fatalf("Plan 返回错误: %v", err)
	}
	return res
}

func assertVersion(t *testing.T, r Result, pkg, want string) {
	t.Helper()
	rel := findRelease(r, pkg)
	if rel == nil {
		t.Fatalf("期望包 %q 发布 %s，但结果中没有发布: %+v", pkg, want, r.Releases)
	}
	if rel.Version != want {
		t.Fatalf("包 %q 版本 = %s, 期望 %s", pkg, rel.Version, want)
	}
}

func assertNoRelease(t *testing.T, r Result, pkg string) {
	t.Helper()
	if rel := findRelease(r, pkg); rel != nil {
		t.Fatalf("包 %q 不应发布，却得到 %s", pkg, rel.Version)
	}
}

// 场景 1：core 最高正式版 1.4.2，之后 fix、feat、docs，规划为 1.5.0。
func TestSpec_CoreMinorFromFixFeatDocs(t *testing.T) {
	in := Input{
		Packages: []Package{{Name: "core", Root: "core"}},
		Tags:     []Tag{{Name: "core@v1.4.2", CommitIndex: 0}},
		Commits: []Commit{
			{ID: "00000001", Message: "chore: baseline before tag", Files: []string{"core/old.go"}},
			{ID: "00000002", Message: "fix: a bug", Files: []string{"core/a.go"}},
			{ID: "00000003", Message: "feat: new thing", Files: []string{"core/b.go"}},
			{ID: "00000004", Message: "docs: readme", Files: []string{"core/README.md"}},
		},
	}
	res := mustPlan(t, in)
	assertVersion(t, res, "core", "1.5.0")
	if res.SkippedCommits != 0 {
		t.Fatalf("跳过数应为 0，got %d", res.SkippedCommits)
	}
	rel := findRelease(res, "core")
	// docs 不进日志；fix 与 feat 按提交先后、分组展示。
	if !strings.Contains(rel.Changelog, "### 新功能") ||
		!strings.Contains(rel.Changelog, "- new thing（0000000）") ||
		!strings.Contains(rel.Changelog, "### 问题修复") ||
		!strings.Contains(rel.Changelog, "- a bug（0000000）") {
		t.Fatalf("变更日志不符合预期:\n%s", rel.Changelog)
	}
	if strings.Contains(rel.Changelog, "readme") {
		t.Fatalf("docs 提交不应进入变更日志:\n%s", rel.Changelog)
	}
}

// 场景 2：rc.1 打在 feat 之后，其后一个 fix，rc 通道下得到 rc.2；
// 再来一个破坏性 feat，得到 2.0.0-rc.1（序号回到 1）。
func TestSpec_RCSequenceAndReset(t *testing.T) {
	in := Input{
		PrereleaseChannel: "rc",
		Packages:          []Package{{Name: "core", Root: "core"}},
		Tags: []Tag{
			{Name: "core@v1.4.2", CommitIndex: 0},
			{Name: "core@v1.5.0-rc.1", CommitIndex: 2},
		},
		Commits: []Commit{
			{ID: "10000001", Message: "chore: baseline", Files: []string{"core/old.go"}},
			{ID: "10000002", Message: "fix: first fix", Files: []string{"core/a.go"}},
			{ID: "10000003", Message: "feat: first feature", Files: []string{"core/b.go"}},
			{ID: "10000004", Message: "fix: second fix", Files: []string{"core/c.go"}},
		},
	}
	res := mustPlan(t, in)
	assertVersion(t, res, "core", "1.5.0-rc.2")
	rel := findRelease(res, "core")
	// 预发布日志只含 T(rc.1, index 2) 之后的提交：只有 second fix。
	if strings.Contains(rel.Changelog, "first feature") || strings.Contains(rel.Changelog, "first fix") {
		t.Fatalf("预发布日志越界，应只含 T 之后的提交:\n%s", rel.Changelog)
	}
	if !strings.Contains(rel.Changelog, "- second fix（1000000）") {
		t.Fatalf("预发布日志缺少 T 之后的 fix:\n%s", rel.Changelog)
	}

	// 追加一个破坏性 feat。
	in.Commits = append(in.Commits, Commit{
		ID:      "10000005",
		Message: "feat!: redesign api\n\nBREAKING CHANGE: api removed",
		Files:   []string{"core/d.go"},
	})
	res = mustPlan(t, in)
	assertVersion(t, res, "core", "2.0.0-rc.1")
}

// 场景 3：通道关闭、最高标签 1.5.0-rc.2 且其后没有新提交，毕业为正式版 1.5.0。
func TestSpec_GraduateRCToStable(t *testing.T) {
	in := Input{
		Packages: []Package{{Name: "core", Root: "core"}},
		Tags: []Tag{
			{Name: "core@v1.5.0-rc.2", CommitIndex: 2},
		},
		Commits: []Commit{
			{ID: "20000001", Message: "feat: f1", Files: []string{"core/a.go"}},
			{ID: "20000002", Message: "fix: f2", Files: []string{"core/b.go"}},
			{ID: "20000003", Message: "feat: f3", Files: []string{"core/c.go"}},
		},
	}
	// 标签指向最后一个提交，T 之后没有任何提交，满足毕业条件。
	in.Tags[0].CommitIndex = 2
	res := mustPlan(t, in)
	assertVersion(t, res, "core", "1.5.0")
}

// 毕业的边界：rc 之后只有非触发提交（docs）时，毕业条件只看“是否有触发发布的
// 新提交”，docs 不阻止毕业——与规格中“S 之后没有新提交（触发发布的）”一致。
func TestGraduateWithOnlyNonTriggerCommitsAfterT(t *testing.T) {
	in := Input{
		Packages: []Package{{Name: "core", Root: "core"}},
		Tags: []Tag{
			{Name: "core@v1.5.0-rc.1", CommitIndex: 1},
		},
		Commits: []Commit{
			{ID: "21000001", Message: "feat: f1", Files: []string{"core/a.go"}},
			{ID: "21000002", Message: "docs: tweak", Files: []string{"core/b.go"}},
		},
	}
	// T 之后只有 docs（非触发），仍可毕业为正式版。
	res := mustPlan(t, in)
	assertVersion(t, res, "core", "1.5.0")
}

// 毕业的真正反面：rc 之后出现触发提交（fix），不能毕业，要在 T 核心上升修订号。
func TestGraduateBlockedByTriggerCommit(t *testing.T) {
	in := Input{
		Packages: []Package{{Name: "core", Root: "core"}},
		Tags: []Tag{
			// rc.1 只吸收 index 0 的 feat；index 1 的 fix 在 T 之后。
			{Name: "core@v1.5.0-rc.1", CommitIndex: 0},
		},
		Commits: []Commit{
			{ID: "22000001", Message: "feat: f1", Files: []string{"core/a.go"}},
			{ID: "22000002", Message: "fix: real change", Files: []string{"core/b.go"}},
		},
	}
	res := mustPlan(t, in)
	assertVersion(t, res, "core", "1.5.1")
	// 正式版日志汇总窗口内的触发提交，fix 必须出现。
	if !strings.Contains(findRelease(res, "core").Changelog, "real change") {
		t.Fatalf("正式版日志应包含 T 之后的 fix:\n%s", findRelease(res, "core").Changelog)
	}
}

// 场景 4：0.x 规则收缩。0.9.3 + feat => 0.9.4；破坏性 => 0.10.0。
func TestSpec_ZeroMajorRules(t *testing.T) {
	base := Input{
		Packages: []Package{{Name: "p", Root: "p"}},
		Tags:     []Tag{{Name: "p@v0.9.3", CommitIndex: 0}},
		Commits: []Commit{
			{ID: "30000001", Message: "chore: base", Files: []string{"p/old.go"}},
		},
	}
	featIn := base
	featIn.Commits = append(featIn.Commits, Commit{ID: "30000002", Message: "feat: x", Files: []string{"p/a.go"}})
	assertVersion(t, mustPlan(t, featIn), "p", "0.9.4")

	fixIn := base
	fixIn.Commits = append(fixIn.Commits, Commit{ID: "30000003", Message: "fix: x", Files: []string{"p/a.go"}})
	assertVersion(t, mustPlan(t, fixIn), "p", "0.9.4")

	breakIn := base
	breakIn.Commits = append(breakIn.Commits, Commit{ID: "30000004", Message: "refactor!: x", Files: []string{"p/a.go"}})
	assertVersion(t, mustPlan(t, breakIn), "p", "0.10.0")

	// 0.x 的破坏性走 footer 形式也一样。
	breakIn2 := base
	breakIn2.Commits = append(breakIn2.Commits, Commit{
		ID:      "30000005",
		Message: "refactor: x\n\nBREAKING CHANGE: gone",
		Files:   []string{"p/a.go"},
	})
	assertVersion(t, mustPlan(t, breakIn2), "p", "0.10.0")
}

// 场景 5：services/api 与 services/apiclient，只改 apiclient/x.go 时只有 apiclient 发布。
func TestSpec_SiblingRootsNoPrefixMatch(t *testing.T) {
	in := Input{
		Packages: []Package{
			{Name: "api", Root: "services/api"},
			{Name: "apiclient", Root: "services/apiclient"},
		},
		Commits: []Commit{
			{ID: "40000001", Message: "feat: client", Files: []string{"services/apiclient/x.go"}},
		},
	}
	res := mustPlan(t, in)
	assertVersion(t, res, "apiclient", "0.1.0")
	assertNoRelease(t, res, "api")
}

// 场景 6：嵌套根目录 lib 与 lib/sub，改 lib/sub/a.go 只归 sub。
func TestSpec_NestedRootsLongestPrefix(t *testing.T) {
	in := Input{
		Packages: []Package{
			{Name: "lib", Root: "lib"},
			{Name: "sub", Root: "lib/sub"},
		},
		Commits: []Commit{
			{ID: "50000001", Message: "feat: sub only", Files: []string{"lib/sub/a.go"}},
		},
	}
	res := mustPlan(t, in)
	assertVersion(t, res, "sub", "0.1.0")
	assertNoRelease(t, res, "lib")

	// 改 lib 自身文件则两个包都不属于，只有 lib 发布。
	in2 := in
	in2.Commits[0].Files = []string{"lib/a.go"}
	res2 := mustPlan(t, in2)
	assertVersion(t, res2, "lib", "0.1.0")
	assertNoRelease(t, res2, "sub")
}

// 场景 7：依赖传播——web 依赖 api，自身无提交，api 因 feat 发次版本，web 发 2.0.2。
func TestSpec_DependencyPropagationPatch(t *testing.T) {
	in := Input{
		Packages: []Package{
			{Name: "api", Root: "api"},
			{Name: "web", Root: "web", Dependencies: []string{"api"}},
		},
		Tags: []Tag{
			{Name: "api@v1.0.0", CommitIndex: 0},
			{Name: "web@v2.0.1", CommitIndex: 0},
		},
		Commits: []Commit{
			{ID: "60000001", Message: "chore: base", Files: []string{"base"}},
			{ID: "60000002", Message: "feat: api feature", Files: []string{"api/x.go"}},
		},
	}
	res := mustPlan(t, in)
	assertVersion(t, res, "api", "1.1.0")
	assertVersion(t, res, "web", "2.0.2")
	rel := findRelease(res, "web")
	if !strings.Contains(rel.Changelog, "### 依赖更新") ||
		!strings.Contains(rel.Changelog, "- 更新依赖api到1.1.0") {
		t.Fatalf("web 日志应只有依赖更新条目:\n%s", rel.Changelog)
	}
	if strings.Contains(rel.Changelog, "### 新功能") {
		t.Fatalf("web 自身无提交，不应有新功能分组:\n%s", rel.Changelog)
	}
}

// 场景 8：web 自己也有 feat，取更高的次版本 2.1.0，两类条目都在。
func TestSpec_DependencyPropagationOwnCommitWins(t *testing.T) {
	in := Input{
		Packages: []Package{
			{Name: "api", Root: "api"},
			{Name: "web", Root: "web", Dependencies: []string{"api"}},
		},
		Tags: []Tag{
			{Name: "api@v1.0.0", CommitIndex: 0},
			{Name: "web@v2.0.1", CommitIndex: 0},
		},
		Commits: []Commit{
			{ID: "70000001", Message: "chore: base", Files: []string{"base"}},
			{ID: "70000002", Message: "feat: api feature", Files: []string{"api/x.go"}},
			{ID: "70000003", Message: "feat: web feature", Files: []string{"web/y.go"}},
		},
	}
	res := mustPlan(t, in)
	assertVersion(t, res, "web", "2.1.0")
	rel := findRelease(res, "web")
	if !strings.Contains(rel.Changelog, "- web feature（7000000）") ||
		!strings.Contains(rel.Changelog, "- 更新依赖api到1.1.0") {
		t.Fatalf("web 日志应同时包含自身 feat 与依赖更新:\n%s", rel.Changelog)
	}
}

// 依赖链传递：a -> b -> c，c 发布时 b、a 都发布。
func TestDependencyChainTransitive(t *testing.T) {
	in := Input{
		Packages: []Package{
			{Name: "c", Root: "c"},
			{Name: "b", Root: "b", Dependencies: []string{"c"}},
			{Name: "a", Root: "a", Dependencies: []string{"b"}},
		},
		Tags: []Tag{
			{Name: "c@v1.0.0", CommitIndex: 0},
			{Name: "b@v1.0.0", CommitIndex: 0},
			{Name: "a@v1.0.0", CommitIndex: 0},
		},
		Commits: []Commit{
			{ID: "80000001", Message: "chore: base", Files: []string{"base"}},
			{ID: "80000002", Message: "fix: c fix", Files: []string{"c/x.go"}},
		},
	}
	res := mustPlan(t, in)
	assertVersion(t, res, "c", "1.0.1")
	assertVersion(t, res, "b", "1.0.1")
	assertVersion(t, res, "a", "1.0.1")
}

// 依赖成环返回 ErrDependencyCycle，且带环上的包名。
func TestSpec_DependencyCycle(t *testing.T) {
	in := Input{
		Packages: []Package{
			{Name: "a", Root: "a", Dependencies: []string{"b"}},
			{Name: "b", Root: "b", Dependencies: []string{"a"}},
		},
		Commits: []Commit{{ID: "90000001", Message: "feat: x", Files: []string{"a/x"}}},
	}
	_, err := Plan(in)
	if !errors.Is(err, ErrDependencyCycle) {
		t.Fatalf("期望 ErrDependencyCycle，got %v", err)
	}
	msg := err.Error()
	if !strings.Contains(msg, "a") || !strings.Contains(msg, "b") {
		t.Fatalf("错误应带环上的包名: %v", err)
	}
}

// rc 通道下依赖者同样得到预发布版本。
func TestPropagationUnderRC(t *testing.T) {
	in := Input{
		PrereleaseChannel: "rc",
		Packages: []Package{
			{Name: "api", Root: "api"},
			{Name: "web", Root: "web", Dependencies: []string{"api"}},
		},
		Tags: []Tag{
			{Name: "api@v1.0.0", CommitIndex: 0},
			{Name: "web@v2.0.1", CommitIndex: 0},
		},
		Commits: []Commit{
			{ID: "a1000001", Message: "chore: base", Files: []string{"base"}},
			{ID: "a1000002", Message: "fix: api fix", Files: []string{"api/x.go"}},
		},
	}
	res := mustPlan(t, in)
	assertVersion(t, res, "api", "1.0.1-rc.1")
	assertVersion(t, res, "web", "2.0.2-rc.1")
}

// revert：不触发发布，也不计入跳过数；不抵消被撤销提交。
func TestRevertHandling(t *testing.T) {
	in := Input{
		Packages: []Package{{Name: "core", Root: "core"}},
		Tags:     []Tag{{Name: "core@v1.0.0", CommitIndex: 0}},
		Commits: []Commit{
			{ID: "b1000001", Message: "chore: base", Files: []string{"core/base"}},
			{ID: "b1000002", Message: "feat: good feature", Files: []string{"core/a.go"}},
			{ID: "b1000003", Message: "revert: 撤销上一个功能", Files: []string{"core/a.go"}},
		},
	}
	res := mustPlan(t, in)
	// feat 不被抵消，仍然发次版本；revert 不额外触发。
	assertVersion(t, res, "core", "1.1.0")
	if res.SkippedCommits != 0 {
		t.Fatalf("revert 不应计入跳过数，got %d", res.SkippedCommits)
	}
	if strings.Contains(findRelease(res, "core").Changelog, "撤销") {
		t.Fatalf("revert 不应进入变更日志")
	}

	// 只有 revert 时不发布。
	in2 := Input{
		Packages: []Package{{Name: "core", Root: "core"}},
		Tags:     []Tag{{Name: "core@v1.0.0", CommitIndex: 0}},
		Commits: []Commit{
			{ID: "b2000001", Message: "chore: base", Files: []string{"core/base"}},
			{ID: "b2000002", Message: "revert: nope", Files: []string{"core/a.go"}},
		},
	}
	assertNoRelease(t, mustPlan(t, in2), "core")
}

// 不符合格式的提交被忽略并计入跳过数；大写类型同样不识别。
func TestMalformedAndSkipped(t *testing.T) {
	in := Input{
		Packages: []Package{{Name: "core", Root: "core"}},
		Tags:     []Tag{{Name: "core@v1.0.0", CommitIndex: 0}},
		Commits: []Commit{
			{ID: "c1000001", Message: "chore: base", Files: []string{"core/base"}},
			{ID: "c1000002", Message: "random freeform message", Files: []string{"core/a.go"}},
			{ID: "c1000003", Message: "Fix: capitalized type", Files: []string{"core/b.go"}},
			{ID: "c1000004", Message: "fix: real fix", Files: []string{"core/c.go"}},
		},
	}
	res := mustPlan(t, in)
	assertVersion(t, res, "core", "1.0.1")
	if res.SkippedCommits != 2 {
		t.Fatalf("跳过数应为 2，got %d", res.SkippedCommits)
	}
}

// 破坏性词出现在正文句子中间不算破坏性变更。
func TestBreakingWordMidSentenceNotBreaking(t *testing.T) {
	in := Input{
		Packages: []Package{{Name: "core", Root: "core"}},
		Tags:     []Tag{{Name: "core@v1.0.0", CommitIndex: 0}},
		Commits: []Commit{
			{ID: "d1000001", Message: "chore: base", Files: []string{"core/base"}},
			{ID: "d1000002",
				Message: "feat: add thing\n\nnote that BREAKING CHANGE: appears inside prose here",
				Files:   []string{"core/a.go"}},
		},
	}
	res := mustPlan(t, in)
	assertVersion(t, res, "core", "1.1.0") // 仍是次版本而非主版本
}

// BREAKING-CHANGE（连字符）也识别。
func TestBreakingChangeHyphenFooter(t *testing.T) {
	in := Input{
		Packages: []Package{{Name: "core", Root: "core"}},
		Tags:     []Tag{{Name: "core@v1.0.0", CommitIndex: 0}},
		Commits: []Commit{
			{ID: "e1000001", Message: "chore: base", Files: []string{"core/base"}},
			{ID: "e1000002",
				Message: "chore: cleanup\n\nBREAKING-CHANGE: old entrypoint removed",
				Files:   []string{"core/a.go"}},
		},
	}
	assertVersion(t, mustPlan(t, in), "core", "2.0.0")
}

// 无标签包的首个发布统一为 0.1.0（即使有破坏性提交）。
func TestFirstReleaseIsZeroOneZero(t *testing.T) {
	cases := []string{
		"fix: x",
		"feat: x",
		"feat!: x",
	}
	for _, msg := range cases {
		in := Input{
			Packages: []Package{{Name: "p", Root: "p"}},
			Commits:  []Commit{{ID: "f1000001", Message: msg, Files: []string{"p/a.go"}}},
		}
		assertVersion(t, mustPlan(t, in), "p", "0.1.0")
	}
}

// 纯函数：同样输入逐字节相同；打乱包定义顺序输出仍一致。
func TestDeterministic(t *testing.T) {
	mk := func() Input {
		return Input{
			Packages: []Package{
				{Name: "api", Root: "api"},
				{Name: "web", Root: "web", Dependencies: []string{"api"}},
			},
			Tags: []Tag{
				{Name: "api@v1.0.0", CommitIndex: 0},
				{Name: "web@v2.0.0", CommitIndex: 0},
			},
			Commits: []Commit{
				{ID: "1000000001", Message: "chore: base", Files: []string{"base"}},
				{ID: "1000000002", Message: "feat: api", Files: []string{"api/x.go"}},
			},
		}
	}
	b1, err := MarshalResult(mustPlan(t, mk()))
	if err != nil {
		t.Fatal(err)
	}
	b2, err := MarshalResult(mustPlan(t, mk()))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b1, b2) {
		t.Fatalf("相同输入输出不一致")
	}
	in := mk()
	in.Packages[0], in.Packages[1] = in.Packages[1], in.Packages[0]
	b3, err := MarshalResult(mustPlan(t, in))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b1, b3) {
		t.Fatalf("包定义顺序影响了输出:\n%s\nvs\n%s", b1, b3)
	}
}

func TestErrorCases(t *testing.T) {
	t.Run("empty commit list", func(t *testing.T) {
		_, err := Plan(Input{Packages: []Package{{Name: "p", Root: "p"}}})
		if !errors.Is(err, ErrEmptyCommitList) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("tag index out of range", func(t *testing.T) {
		_, err := Plan(Input{
			Packages: []Package{{Name: "p", Root: "p"}},
			Tags:     []Tag{{Name: "p@v1.0.0", CommitIndex: 9}},
			Commits:  []Commit{{ID: "x", Message: "feat: secret message body", Files: []string{"p/a"}}},
		})
		if !errors.Is(err, ErrTagIndexOutOfRange) {
			t.Fatalf("got %v", err)
		}
		if strings.Contains(err.Error(), "secret message body") {
			t.Fatalf("错误不得包含提交完整消息: %v", err)
		}
		if !strings.Contains(err.Error(), "p@v1.0.0") {
			t.Fatalf("错误应包含标签名: %v", err)
		}
	})
	t.Run("duplicate tag", func(t *testing.T) {
		_, err := Plan(Input{
			Packages: []Package{{Name: "p", Root: "p"}},
			Tags: []Tag{
				{Name: "p@v1.0.0", CommitIndex: 0},
				{Name: "p@v1.0.0", CommitIndex: 0},
			},
			Commits: []Commit{{ID: "x", Message: "feat: x", Files: []string{"p/a"}}},
		})
		if !errors.Is(err, ErrDuplicateTag) || !strings.Contains(err.Error(), "p") {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("invalid tag", func(t *testing.T) {
		_, err := Plan(Input{
			Packages: []Package{{Name: "p", Root: "p"}},
			Tags:     []Tag{{Name: "p@1.0.0", CommitIndex: 0}}, // 缺少 v 前缀
			Commits:  []Commit{{ID: "x", Message: "feat: x", Files: []string{"p/a"}}},
		})
		if !errors.Is(err, ErrInvalidTag) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("unknown dependency", func(t *testing.T) {
		_, err := Plan(Input{
			Packages: []Package{{Name: "p", Root: "p", Dependencies: []string{"ghost"}}},
			Commits:  []Commit{{ID: "x", Message: "feat: x", Files: []string{"p/a"}}},
		})
		if !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("got %v", err)
		}
	})
}

// 正式版日志汇总 S 之后的全部触发提交，即使最新标签 T 是预发布。
func TestStableChangelogIncludesAllAfterS(t *testing.T) {
	in := Input{
		Packages: []Package{{Name: "core", Root: "core"}},
		Tags: []Tag{
			{Name: "core@v1.0.0", CommitIndex: 0},
			{Name: "core@v1.1.0-rc.1", CommitIndex: 1},
		},
		Commits: []Commit{
			{ID: "ab000001", Message: "chore: base", Files: []string{"core/base"}},
			{ID: "ab000002", Message: "feat: early", Files: []string{"core/a.go"}},
			{ID: "ab000003", Message: "fix: late", Files: []string{"core/b.go"}},
		},
	}
	// 通道关闭：rc.1 之后有 fix，不毕业；fix 使目标核心为 1.0.1，
	// 但 T 是 1.1.0-rc.1，目标核心 1.0.1 低于 T 的核心，取较高者发 1.1.0。
	res := mustPlan(t, in)
	rel := findRelease(res, "core")
	if rel == nil || rel.Version != "1.1.0" {
		t.Fatalf("期望正式版 1.1.0，got %+v", rel)
	}
	if !strings.Contains(rel.Changelog, "early") || !strings.Contains(rel.Changelog, "late") {
		t.Fatalf("正式版日志应汇总 S 之后全部提交:\n%s", rel.Changelog)
	}
}

// perf 触发修订号并进入性能优化分组。
func TestPerfBumpAndGroup(t *testing.T) {
	in := Input{
		Packages: []Package{{Name: "core", Root: "core"}},
		Tags:     []Tag{{Name: "core@v1.2.3", CommitIndex: 0}},
		Commits: []Commit{
			{ID: "ac000001", Message: "chore: base", Files: []string{"core/base"}},
			{ID: "ac000002", Message: "perf: speedup", Files: []string{"core/a.go"}},
		},
	}
	res := mustPlan(t, in)
	assertVersion(t, res, "core", "1.2.4")
	if !strings.Contains(findRelease(res, "core").Changelog, "### 性能优化") {
		t.Fatalf("缺少性能优化分组:\n%s", findRelease(res, "core").Changelog)
	}
}

// 多包归属：一个提交同时改两个包的文件时，两个包各自规划。
func TestCommitBelongsToMultiplePackages(t *testing.T) {
	in := Input{
		Packages: []Package{
			{Name: "a", Root: "a"},
			{Name: "b", Root: "b"},
		},
		Commits: []Commit{
			{ID: "ad000001", Message: "feat: shared change", Files: []string{"a/x.go", "b/y.go"}},
		},
	}
	res := mustPlan(t, in)
	assertVersion(t, res, "a", "0.1.0")
	assertVersion(t, res, "b", "0.1.0")
}

// 同核心不同通道：T 是 beta 时 rc 通道从 rc.1 重新开始。
func TestRCAfterBetaRestartsAtOne(t *testing.T) {
	in := Input{
		PrereleaseChannel: "rc",
		Packages:          []Package{{Name: "core", Root: "core"}},
		Tags: []Tag{
			{Name: "core@v1.0.0", CommitIndex: 0},
			{Name: "core@v1.1.0-beta.2", CommitIndex: 1},
		},
		Commits: []Commit{
			{ID: "ae000001", Message: "chore: base", Files: []string{"core/base"}},
			{ID: "ae000002", Message: "feat: beta work", Files: []string{"core/a.go"}},
			{ID: "ae000003", Message: "fix: more work", Files: []string{"core/b.go"}},
		},
	}
	assertVersion(t, mustPlan(t, in), "core", "1.1.0-rc.1")
}

// 三节点环 a -> b -> c -> a，错误带完整环上的包名。
func TestThreeNodeCycle(t *testing.T) {
	in := Input{
		Packages: []Package{
			{Name: "a", Root: "a", Dependencies: []string{"b"}},
			{Name: "b", Root: "b", Dependencies: []string{"c"}},
			{Name: "c", Root: "c", Dependencies: []string{"a"}},
		},
		Commits: []Commit{{ID: "91000001", Message: "feat: x", Files: []string{"a/x"}}},
	}
	_, err := Plan(in)
	if !errors.Is(err, ErrDependencyCycle) {
		t.Fatalf("got %v", err)
	}
	for _, name := range []string{"a", "b", "c"} {
		if !strings.Contains(err.Error(), name) {
			t.Fatalf("环错误缺少包 %q: %v", name, err)
		}
	}
}

// 无 S、只有预发布标签时，正式版日志不能重复 T 之前已被预发布吸收的提交。
func TestStableChangelogWindowWithPrereleaseOnly(t *testing.T) {
	in := Input{
		Packages: []Package{{Name: "core", Root: "core"}},
		Tags:     []Tag{{Name: "core@v1.5.0-rc.1", CommitIndex: 0}},
		Commits: []Commit{
			{ID: "af000001", Message: "feat: absorbed by rc", Files: []string{"core/a.go"}},
			{ID: "af000002", Message: "fix: after rc", Files: []string{"core/b.go"}},
		},
	}
	res := mustPlan(t, in)
	assertVersion(t, res, "core", "1.5.1")
	cl := findRelease(res, "core").Changelog
	if strings.Contains(cl, "absorbed by rc") {
		t.Fatalf("T 之前的提交已被预发布吸收，不应进入正式版日志:\n%s", cl)
	}
	if !strings.Contains(cl, "after rc") {
		t.Fatalf("正式版日志应包含 T 之后的 fix:\n%s", cl)
	}
}

// 依赖者自己没有触发提交、被依赖者发布，且依赖者处于 rc 通道：得到 rc.1。
func TestForcedPrereleaseWhenNoOwnCommit(t *testing.T) {
	in := Input{
		PrereleaseChannel: "rc",
		Packages: []Package{
			{Name: "lib", Root: "lib"},
			{Name: "app", Root: "app", Dependencies: []string{"lib"}},
		},
		Tags: []Tag{
			{Name: "lib@v1.0.0", CommitIndex: 0},
			{Name: "app@v3.0.0", CommitIndex: 0},
		},
		Commits: []Commit{
			{ID: "b3000001", Message: "chore: base", Files: []string{"base"}},
			{ID: "b3000002", Message: "fix: lib fix", Files: []string{"lib/x.go"}},
		},
	}
	res := mustPlan(t, in)
	assertVersion(t, res, "lib", "1.0.1-rc.1")
	assertVersion(t, res, "app", "3.0.1-rc.1")
}
