package planner

import "errors"

// 规划器返回的可识别错误。调用方应使用 errors.Is 判断具体种类。
// 所有错误消息只包含包名与标签名等输入元数据，绝不包含提交的完整消息。
var (
	// ErrEmptyCommitList：提交列表为空。
	ErrEmptyCommitList = errors.New("empty commit list")

	// ErrTagIndexOutOfRange：标签指向的提交序号超出提交列表范围。
	ErrTagIndexOutOfRange = errors.New("tag commit index out of range")

	// ErrDuplicateTag：同一个包出现两个相同版本的标签。
	ErrDuplicateTag = errors.New("duplicate tag")

	// ErrInvalidTag：标签名无法解析（包名未知、缺少 @、版本号非法等）。
	ErrInvalidTag = errors.New("invalid tag")

	// ErrDependencyCycle：内部依赖成环，错误中带环上的包名。
	ErrDependencyCycle = errors.New("dependency cycle")

	// ErrInvalidInput：其他输入结构错误（重复包名、未知依赖等）。
	ErrInvalidInput = errors.New("invalid input")
)
