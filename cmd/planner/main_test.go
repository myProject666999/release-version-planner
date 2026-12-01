package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"release-version-planner/planner"
)

// CLI 输出必须与库函数 planner.MarshalResult 的结果逐字节一致。
func TestCLIMatchesLibrarySerialization(t *testing.T) {
	input := `{
  "prerelease_channel": "",
  "packages": [
    {"name": "api", "root": "api", "dependencies": []},
    {"name": "web", "root": "web", "dependencies": ["api"]}
  ],
  "tags": [
    {"name": "api@v1.0.0", "commit_index": 0},
    {"name": "web@v2.0.1", "commit_index": 0}
  ],
  "commits": [
    {"id": "60000001", "message": "chore: base", "files": ["base"]},
    {"id": "60000002", "message": "feat: api feature", "files": ["api/x.go"]}
  ]
}`
	in, err := planner.UnmarshalInput([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	libOut, err := planner.MarshalResult(mustPlanLib(t, in))
	if err != nil {
		t.Fatal(err)
	}

	// 经 stdin。
	var stdout, stderr bytes.Buffer
	code := run([]string{"planner"}, strings.NewReader(input), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("stdin 路径退出码 %d, stderr=%s", code, stderr.String())
	}
	if !bytes.Equal(stdout.Bytes(), libOut) {
		t.Fatalf("CLI 与库输出不一致\nCLI:\n%s\nLIB:\n%s", stdout.Bytes(), libOut)
	}

	// 经文件参数。
	dir := t.TempDir()
	p := filepath.Join(dir, "in.json")
	if err := os.WriteFile(p, []byte(input), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	code = run([]string{"planner", p}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("文件路径退出码 %d, stderr=%s", code, stderr.String())
	}
	if !bytes.Equal(stdout.Bytes(), libOut) {
		t.Fatalf("文件路径 CLI 与库输出不一致")
	}
}

func TestCLIErrorGoesToStderrWithNonZeroExit(t *testing.T) {
	// 标签序号越界：错误不得包含提交完整消息。
	input := `{
  "packages": [{"name": "p", "root": "p"}],
  "tags": [{"name": "p@v1.0.0", "commit_index": 42}],
  "commits": [{"id": "abc", "message": "feat: TOP SECRET body", "files": ["p/a"]}]
}`
	var stdout, stderr bytes.Buffer
	code := run([]string{"planner"}, strings.NewReader(input), &stdout, &stderr)
	if code == 0 {
		t.Fatal("错误输入应返回非零退出码")
	}
	if stdout.Len() != 0 {
		t.Fatalf("错误时 stdout 应为空，got %s", stdout.Bytes())
	}
	errText := stderr.String()
	if !strings.Contains(errText, "tag_index_out_of_range") ||
		!strings.Contains(errText, "p@v1.0.0") {
		t.Fatalf("错误 JSON 不符合预期: %s", errText)
	}
	if strings.Contains(errText, "TOP SECRET") {
		t.Fatalf("错误输出不得包含提交完整消息: %s", errText)
	}
}

func TestCLIBadJSON(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"planner"}, strings.NewReader("{not json"), &stdout, &stderr)
	if code == 0 || stderr.Len() == 0 {
		t.Fatalf("坏 JSON 应失败，code=%d stderr=%q", code, stderr.String())
	}
}

func mustPlanLib(t *testing.T, in planner.Input) planner.Result {
	t.Helper()
	r, err := planner.Plan(in)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
