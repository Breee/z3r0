package hostfiles

import "github.com/Breee/z3r0/internal/core"

// Provider resolves workspace guidance from the host filesystem.
type Provider struct{}

var _ core.InstructionsProvider = Provider{}
var _ core.SkillProvider = Provider{}

func (Provider) Name() string { return "hostfiles" }

func (Provider) Instructions(refs []string) ([]core.File, error) {
	paths, _, err := Resolve(refs, nil)
	if err != nil {
		return nil, err
	}
	files := make([]core.File, 0, len(paths))
	for _, path := range paths {
		files = append(files, core.File{Path: path})
	}
	return files, nil
}

func (Provider) Skills(refs []string) ([]core.Dir, error) {
	_, paths, err := Resolve(nil, refs)
	if err != nil {
		return nil, err
	}
	dirs := make([]core.Dir, 0, len(paths))
	for _, path := range paths {
		dirs = append(dirs, core.Dir{Path: path})
	}
	return dirs, nil
}
