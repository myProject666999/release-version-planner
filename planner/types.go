// Package planner 是只读的发布版本规划器。
//
// 规划器只消费三样输入：包定义、已有发布标签、按时间从旧到新排列的提交。
// 它计算每个包的下一个版本号与变更日志文本，不打标签、不写文件、不访问真实版本库。
// 同样的输入必然得到逐字节相同的输出（见 Plan 与 MarshalResult）。
package planner

// Input 是规划器的完整输入。
type Input struct {
	// PrereleaseChannel 为预发布通道名：空字符串表示关闭通道；"rc" 表示开启 rc 通道。
	PrereleaseChannel string `json:"prerelease_channel"`

	// Packages 为包定义，顺序不影响输出（输出按包名排序）。
	Packages []Package `json:"packages"`

	// Tags 为已有发布标签，形如 包名@v1.5.0。
	Tags []Tag `json:"tags"`

	// Commits 按时间从旧到新排列，切片下标即提交序号（从 0 开始）。
	Commits []Commit `json:"commits"`
}

// Package 由名称、根目录和内部依赖列表定义。
type Package struct {
	Name         string   `json:"name"`
	Root         string   `json:"root"`
	Dependencies []string `json:"dependencies"`
}

// Tag 记录标签名及其指向的提交序号。
type Tag struct {
	// Name 形如 core@v1.5.0 或 core@v1.5.0-rc.1。
	Name string `json:"name"`
	// CommitIndex 是 Commits 切片的下标，从 0 开始。
	CommitIndex int `json:"commit_index"`
}

// Commit 带有标识、完整消息和改动的文件路径。
type Commit struct {
	ID      string   `json:"id"`
	Message string   `json:"message"`
	Files   []string `json:"files"`
}

// Result 是规划结果。
type Result struct {
	// Releases 按包名字典序排列；没有发布时为空切片（JSON 中为 []）。
	Releases []Release `json:"releases"`
	// SkippedCommits 是不符合约定式提交格式而被忽略的提交数。
	SkippedCommits int `json:"skipped_commits"`
}

// Release 是单个包的一次发布规划。
type Release struct {
	// Package 为包名。
	Package string `json:"package"`
	// Version 为不带前导 v 的语义化版本号，例如 1.5.0 或 2.0.0-rc.1。
	Version string `json:"version"`
	// Changelog 为渲染好的变更日志文本。
	Changelog string `json:"changelog"`
}
