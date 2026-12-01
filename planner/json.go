package planner

import (
	"bytes"
	"encoding/json"
)

// MarshalResult 是库与命令行共用的唯一序列化入口，
// 保证 CLI 的输出与库函数序列化结果逐字节一致。
func MarshalResult(r Result) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(r); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// UnmarshalInput 解析规划输入。
func UnmarshalInput(data []byte) (Input, error) {
	var in Input
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&in); err != nil {
		return Input{}, err
	}
	return in, nil
}
