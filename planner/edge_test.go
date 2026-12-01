package planner

import (
	"strings"
	"testing"
)

func TestUnmarshalInputRoundTrip(t *testing.T) {
	raw := `{
  "prerelease_channel": "rc",
  "packages": [{"name": "p", "root": "p", "dependencies": []}],
  "tags": [{"name": "p@v1.0.0", "commit_index": 0}],
  "commits": [{"id": "abcd", "message": "feat: x", "files": ["p/a"]}]
}`
	in, err := UnmarshalInput([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if in.PrereleaseChannel != "rc" || len(in.Packages) != 1 ||
		len(in.Tags) != 1 || len(in.Commits) != 1 || in.Commits[0].ID != "abcd" {
		t.Fatalf("反序列化结果不符合预期: %+v", in)
	}

	if _, err := UnmarshalInput([]byte("{bad")); err == nil {
		t.Fatal("坏 JSON 应返回错误")
	}
}

func TestMarshalResultEmptyReleases(t *testing.T) {
	// 没有发布时 releases 必须序列化为 [] 而不是 null。
	out, err := MarshalResult(Result{Releases: []Release{}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `"releases": []`) {
		t.Fatalf("空 releases 应为 []: %s", out)
	}
}

func TestApplyBumpNoChange(t *testing.T) {
	v := Version{Major: 1, Minor: 2, Patch: 3}
	if got := applyBump(v, levelNone); CompareVersion(got, v) != 0 {
		t.Fatalf("levelNone 不应改变版本，got %s", got)
	}
}

func TestShortID(t *testing.T) {
	if got := shortID("abcdef1234567"); got != "abcdef1" {
		t.Fatalf("长标识应取前 7 位，got %q", got)
	}
	if got := shortID("ab"); got != "ab" {
		t.Fatalf("短标识应原样返回，got %q", got)
	}
}

func TestParseTagErrors(t *testing.T) {
	for _, name := range []string{"", "no-at-sign", "@1.0.0", "p@1.0.0", "p@v1.2", "p@v01.0.0"} {
		if _, _, err := ParseTag(name); err == nil {
			t.Errorf("标签 %q 应解析失败", name)
		}
	}
}

func TestVersionStringWithBuild(t *testing.T) {
	v, err := ParseVersion("1.2.3+build.7")
	if err != nil {
		t.Fatal(err)
	}
	if v.String() != "1.2.3" {
		t.Fatalf("规划器输出版本不应带构建元数据，got %s", v.String())
	}
}
