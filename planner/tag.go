package planner

import (
	"fmt"
	"strings"
)

// ParsedTag 是解析后的标签。
type ParsedTag struct {
	Package string
	Version Version
	Index   int // 指向的提交序号
}

// ParseTag 解析形如 包名@v1.5.0 的标签名。
// 版本部分必须以 v 开头，其后是合法的语义化版本。
func ParseTag(name string) (pkg string, v Version, err error) {
	at := strings.IndexByte(name, '@')
	if at <= 0 || at == len(name)-1 {
		return "", Version{}, fmt.Errorf("%w: %q", ErrInvalidTag, name)
	}
	pkg = name[:at]
	rest := name[at+1:]
	if !strings.HasPrefix(rest, "v") {
		return "", Version{}, fmt.Errorf("%w: %q (version must start with v)", ErrInvalidTag, name)
	}
	v, err = ParseVersion(rest[1:])
	if err != nil {
		return "", Version{}, fmt.Errorf("%w: %q: %v", ErrInvalidTag, name, err)
	}
	return pkg, v, nil
}
