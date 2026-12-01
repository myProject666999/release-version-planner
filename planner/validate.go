package planner

import "fmt"

// validate 做与规划算法无关的输入结构校验。
// 错误消息只包含包名、标签名等元数据，绝不包含提交的完整消息。
func validate(in Input) error {
	if len(in.Commits) == 0 {
		return fmt.Errorf("%w: no commits supplied", ErrEmptyCommitList)
	}

	seenPkg := map[string]bool{}
	for _, p := range in.Packages {
		if p.Name == "" {
			return fmt.Errorf("%w: package with empty name", ErrInvalidInput)
		}
		if seenPkg[p.Name] {
			return fmt.Errorf("%w: duplicate package %q", ErrInvalidInput, p.Name)
		}
		seenPkg[p.Name] = true
		if p.Root == "" {
			return fmt.Errorf("%w: package %q has empty root", ErrInvalidInput, p.Name)
		}
	}

	for _, p := range in.Packages {
		seenDep := map[string]bool{}
		for _, dep := range p.Dependencies {
			if !seenPkg[dep] {
				return fmt.Errorf("%w: package %q depends on unknown package %q",
					ErrInvalidInput, p.Name, dep)
			}
			if seenDep[dep] {
				return fmt.Errorf("%w: package %q lists dependency %q more than once",
					ErrInvalidInput, p.Name, dep)
			}
			seenDep[dep] = true
		}
	}

	seenTag := map[string]map[string]bool{} // 包名 -> 版本字符串 -> 是否出现
	for _, tg := range in.Tags {
		if tg.Name == "" {
			return fmt.Errorf("%w: empty tag name", ErrInvalidTag)
		}
		pkgName, ver, err := ParseTag(tg.Name)
		if err != nil {
			return err
		}
		if !seenPkg[pkgName] {
			return fmt.Errorf("%w: tag %q references unknown package %q",
				ErrInvalidTag, tg.Name, pkgName)
		}
		if tg.CommitIndex < 0 || tg.CommitIndex >= len(in.Commits) {
			return fmt.Errorf("%w: tag %q of package %q points to commit index %d (list has %d commits)",
				ErrTagIndexOutOfRange, tg.Name, pkgName, tg.CommitIndex, len(in.Commits))
		}
		key := ver.String()
		if seenTag[pkgName] == nil {
			seenTag[pkgName] = map[string]bool{}
		}
		if seenTag[pkgName][key] {
			return fmt.Errorf("%w: package %q has two tags with version %s",
				ErrDuplicateTag, pkgName, key)
		}
		seenTag[pkgName][key] = true
	}
	return nil
}
