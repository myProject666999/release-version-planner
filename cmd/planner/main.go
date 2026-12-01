// Command planner 读取 JSON 输入、打印 JSON 结果。
//
// 用法：
//
//	planner [input.json]
//
// 省略文件参数时从标准输入读取。输出与 planner.MarshalResult
// 序列化库结果的字节完全一致；错误以 JSON 写到标准错误并以非零码退出。
package main

import (
	"errors"
	"io"
	"os"

	"release-version-planner/planner"
)

func main() {
	os.Exit(run(os.Args, os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	var data []byte
	var err error
	if len(args) > 1 {
		data, err = os.ReadFile(args[1])
	} else {
		data, err = io.ReadAll(stdin)
	}
	if err != nil {
		return fail(stderr, err)
	}

	in, err := planner.UnmarshalInput(data)
	if err != nil {
		return fail(stderr, err)
	}
	res, err := planner.Plan(in)
	if err != nil {
		return fail(stderr, err)
	}
	out, err := planner.MarshalResult(res)
	if err != nil {
		return fail(stderr, err)
	}
	if _, err := stdout.Write(out); err != nil {
		return fail(stderr, err)
	}
	return 0
}

// fail 把错误以 {"error": "..."} 写到 stderr，不泄露提交完整消息。
func fail(stderr io.Writer, err error) int {
	kind := "error"
	switch {
	case errors.Is(err, planner.ErrEmptyCommitList):
		kind = "empty_commit_list"
	case errors.Is(err, planner.ErrTagIndexOutOfRange):
		kind = "tag_index_out_of_range"
	case errors.Is(err, planner.ErrDuplicateTag):
		kind = "duplicate_tag"
	case errors.Is(err, planner.ErrInvalidTag):
		kind = "invalid_tag"
	case errors.Is(err, planner.ErrDependencyCycle):
		kind = "dependency_cycle"
	case errors.Is(err, planner.ErrInvalidInput):
		kind = "invalid_input"
	}
	payload := []byte(`{"error":"` + jsonEscape(err.Error()) + `","kind":"` + kind + `"}` + "\n")
	_, _ = stderr.Write(payload)
	return 1
}

// jsonEscape 做最小化的 JSON 字符串转义，避免为错误输出再引入编码状态。
func jsonEscape(s string) string {
	var b []byte
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '"':
			b = append(b, '\\', '"')
		case '\\':
			b = append(b, '\\', '\\')
		case '\n':
			b = append(b, '\\', 'n')
		case '\r':
			b = append(b, '\\', 'r')
		case '\t':
			b = append(b, '\\', 't')
		default:
			if c < 0x20 {
				b = append(b, []byte("\\u00")...)
				const hex = "0123456789abcdef"
				b = append(b, hex[c>>4], hex[c&0xf])
				continue
			}
			b = append(b, c)
		}
	}
	return string(b)
}
