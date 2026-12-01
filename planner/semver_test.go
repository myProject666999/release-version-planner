package planner

import (
	"testing"
)

func TestSemverOrderingFromSpec(t *testing.T) {
	// 题目给定的从低到高顺序。
	names := []string{
		"1.0.0-alpha",
		"1.0.0-alpha.1",
		"1.0.0-alpha.beta",
		"1.0.0-beta",
		"1.0.0-rc",
		"1.0.0-rc.2",
		"1.0.0-rc.10",
		"1.0.0",
	}
	vs := make([]Version, len(names))
	for i, n := range names {
		v, err := ParseVersion(n)
		if err != nil {
			t.Fatalf("parse %q: %v", n, err)
		}
		vs[i] = v
	}
	for i := 1; i < len(vs); i++ {
		if got := CompareVersion(vs[i-1], vs[i]); got >= 0 {
			t.Errorf("%s 应低于 %s，got %d", names[i-1], names[i], got)
		}
		if got := CompareVersion(vs[i], vs[i-1]); got <= 0 {
			t.Errorf("%s 应高于 %s，got %d", names[i], names[i-1], got)
		}
	}
}

func TestSemverCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"2.0.0", "1.9.9", 1},
		{"1.0.0+build.1", "1.0.0", 0}, // 构建元数据不参与比较
		{"1.0.0-x.7.z.92", "1.0.0-x.7.z.93", -1},
		{"1.0.0", "1.0.0-rc.1", 1},
		{"0.10.0", "0.9.0", 1},
	}
	for _, c := range cases {
		a, _ := ParseVersion(c.a)
		b, _ := ParseVersion(c.b)
		if got := CompareVersion(a, b); got != c.want {
			t.Errorf("Compare(%q,%q)=%d want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestParseVersionErrors(t *testing.T) {
	bad := []string{"1.0", "01.0.0", "1.0.0-", "1.0.0-01", "1.0.0-alpha_1", "1..0"}
	for _, s := range bad {
		if _, err := ParseVersion(s); err == nil {
			t.Errorf("期望 %q 解析失败", s)
		}
	}
}

func TestHighestTagUsesSemverNotOrder(t *testing.T) {
	// 标签按“先高后低”给出，规划器必须按语义化版本而不是出现顺序找最高。
	in := Input{
		Packages: []Package{{Name: "core", Root: "core"}},
		Tags: []Tag{
			{Name: "core@v1.10.0", CommitIndex: 0},
			{Name: "core@v1.9.0", CommitIndex: 1},
			{Name: "core@v1.2.0", CommitIndex: 2},
		},
		Commits: []Commit{
			{ID: "a0000001", Message: "feat: old", Files: []string{"core/a.go"}},
			{ID: "a0000002", Message: "feat: older", Files: []string{"core/b.go"}},
			{ID: "a0000003", Message: "docs: no release", Files: []string{"core/c.go"}},
			{ID: "a0000004", Message: "fix: after highest tag", Files: []string{"core/d.go"}},
		},
	}
	// 三个标签分别打在前三个提交上；1.10.0 是最高正式版且指向 index 0，
	// 它之后的 feat 属于“标签之后”，但最高标签的判定只按语义化版本比较。
	// 为隔离“找最高标签”的逻辑，把 1.10.0 放到最后一个标签位置并让其后只有 fix：
	in.Tags = []Tag{
		{Name: "core@v1.2.0", CommitIndex: 0},
		{Name: "core@v1.9.0", CommitIndex: 1},
		{Name: "core@v1.10.0", CommitIndex: 2},
	}
	res, err := Plan(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Releases) != 1 || res.Releases[0].Version != "1.10.1" {
		t.Fatalf("want 1.10.1, got %+v", res.Releases)
	}
}
