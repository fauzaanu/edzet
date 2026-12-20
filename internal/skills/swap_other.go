//go:build !linux && !darwin

package skills

import "errors"

func swapSkillDirs(_ int, _, _ string) error { return errors.ErrUnsupported }
