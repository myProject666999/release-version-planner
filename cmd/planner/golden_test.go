package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"release-version-planner/planner"
)

// 黄金文件测试：CLI 输出、库序列化结果、testdata 中的黄金文件三者逐字节一致。
func TestGoldenFileByteEquivalence(t *testing.T) {
	root := repoRoot(t)
	inputPath := filepath.Join(root, "testdata", "spec_demo.json")
	goldenPath := filepath.Join(root, "testdata", "spec_demo.expected.json")

	input, err := os.ReadFile(inputPath)
	if err != nil {
		t.Fatal(err)
	}
	golden, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatal(err)
	}

	in, err := planner.UnmarshalInput(input)
	if err != nil {
		t.Fatal(err)
	}
	libOut, err := planner.MarshalResult(mustPlanLib(t, in))
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(libOut, golden) {
		t.Fatalf("库序列化与黄金文件不一致\n库:\n%s\n黄金:\n%s", libOut, golden)
	}

	var stdout, stderr bytes.Buffer
	if code := run([]string{"planner", inputPath}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("CLI 退出码 %d: %s", code, stderr.String())
	}
	if !bytes.Equal(stdout.Bytes(), golden) {
		t.Fatalf("CLI 输出与黄金文件不一致\nCLI:\n%s\n黄金:\n%s", stdout.Bytes(), golden)
	}

	// stdin 路径同样一致。
	stdout.Reset()
	if code := run([]string{"planner"}, bytes.NewReader(input), &stdout, &stderr); code != 0 {
		t.Fatalf("stdin CLI 退出码 %d: %s", code, stderr.String())
	}
	if !bytes.Equal(stdout.Bytes(), golden) {
		t.Fatalf("stdin CLI 输出与黄金文件不一致")
	}
}

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	// cmd/planner -> 上两级到模块根。
	return filepath.Clean(filepath.Join(dir, "..", ".."))
}
