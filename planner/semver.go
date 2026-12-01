package planner

import (
	"fmt"
	"strconv"
	"strings"
)

// Version 是语义化版本号。构建元数据被保留但不参与比较。
type Version struct {
	Major      int
	Minor      int
	Patch      int
	Prerelease []PreIdent // 预发布标识，按点分段；无预发布时为 nil
	Build      string     // 构建元数据，不参与比较
}

// PreIdent 是预发布段中的一个点分段。
type PreIdent struct {
	IsNum bool
	Num   int64
	Text  string
}

// String 输出不带前导 v 的版本号；规划器生成的版本不携带构建元数据。
func (v Version) String() string {
	core := fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
	if len(v.Prerelease) == 0 {
		return core
	}
	parts := make([]string, len(v.Prerelease))
	for i, id := range v.Prerelease {
		if id.IsNum {
			parts[i] = strconv.FormatInt(id.Num, 10)
		} else {
			parts[i] = id.Text
		}
	}
	return core + "-" + strings.Join(parts, ".")
}

// IsPrerelease 报告该版本是否带有预发布段。
func (v Version) IsPrerelease() bool { return len(v.Prerelease) > 0 }

// Core 去掉预发布段与构建元数据，返回核心版本（major.minor.patch）。
func (v Version) Core() Version {
	return Version{Major: v.Major, Minor: v.Minor, Patch: v.Patch}
}

// CompareVersion 遵循语义化版本规则：
//   - 核心版本按数值比较；
//   - 预发布版本低于同核心版本的正式版；
//   - 预发布标识按点分段比较：纯数字段按数值比较，数字段低于字母段，
//     前缀相同时段少的更低；
//   - 构建元数据不参与比较。
//
// 返回 -1、0、1，分别表示 a < b、a == b、a > b。
func CompareVersion(a, b Version) int {
	if c := cmpInt(a.Major, b.Major); c != 0 {
		return c
	}
	if c := cmpInt(a.Minor, b.Minor); c != 0 {
		return c
	}
	if c := cmpInt(a.Patch, b.Patch); c != 0 {
		return c
	}
	return comparePrerelease(a.Prerelease, b.Prerelease)
}

func comparePrerelease(a, b []PreIdent) int {
	// 无预发布段（正式版）高于有预发布段。
	if len(a) == 0 && len(b) == 0 {
		return 0
	}
	if len(a) == 0 {
		return 1
	}
	if len(b) == 0 {
		return -1
	}
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		if c := compareIdent(a[i], b[i]); c != 0 {
			return c
		}
	}
	return cmpInt(len(a), len(b))
}

func compareIdent(a, b PreIdent) int {
	switch {
	case a.IsNum && b.IsNum:
		return cmpInt64(a.Num, b.Num)
	case a.IsNum && !b.IsNum:
		return -1 // 数字段低于字母段
	case !a.IsNum && b.IsNum:
		return 1
	default:
		return strings.Compare(a.Text, b.Text)
	}
}

func cmpInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

func cmpInt64(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

// ParseVersion 解析不带前导 v 的语义化版本字符串。
func ParseVersion(s string) (Version, error) {
	build := ""
	if i := strings.IndexByte(s, '+'); i >= 0 {
		build = s[i+1:]
		s = s[:i]
		if build == "" {
			return Version{}, fmt.Errorf("empty build metadata")
		}
	}
	var preParts []string
	if i := strings.IndexByte(s, '-'); i >= 0 {
		pre := s[i+1:]
		s = s[:i]
		if pre == "" {
			return Version{}, fmt.Errorf("empty prerelease")
		}
		preParts = strings.Split(pre, ".")
	}
	core := strings.Split(s, ".")
	if len(core) != 3 {
		return Version{}, fmt.Errorf("core version must have major.minor.patch: %q", s)
	}
	nums := make([]int, 3)
	for i, p := range core {
		n, err := parseNumericIdent(p)
		if err != nil {
			return Version{}, err
		}
		nums[i] = n
	}
	v := Version{
		Major: nums[0],
		Minor: nums[1],
		Patch: nums[2],
		Build: build,
	}
	for _, p := range preParts {
		id, err := parsePreIdent(p)
		if err != nil {
			return Version{}, err
		}
		v.Prerelease = append(v.Prerelease, id)
	}
	return v, nil
}

func parseNumericIdent(s string) (int, error) {
	if s == "" {
		return 0, fmt.Errorf("empty numeric identifier")
	}
	if len(s) > 1 && s[0] == '0' {
		return 0, fmt.Errorf("leading zero in numeric identifier %q", s)
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("invalid numeric identifier %q", s)
	}
	return n, nil
}

func parsePreIdent(s string) (PreIdent, error) {
	if s == "" {
		return PreIdent{}, fmt.Errorf("empty prerelease identifier")
	}
	if isAllDigits(s) {
		if len(s) > 1 && s[0] == '0' {
			return PreIdent{}, fmt.Errorf("leading zero in numeric prerelease identifier %q", s)
		}
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return PreIdent{}, fmt.Errorf("invalid numeric prerelease identifier %q", s)
		}
		return PreIdent{IsNum: true, Num: n}, nil
	}
	// 字母段只允许 [0-9A-Za-z-]。
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c == '-') {
			return PreIdent{}, fmt.Errorf("invalid character in prerelease identifier %q", s)
		}
	}
	return PreIdent{IsNum: false, Text: s}, nil
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
