package skills

import "golang.org/x/sys/unix"

func swapSkillDirs(fd int, stage, name string) error {
	return unix.Renameat2(fd, stage, fd, name, unix.RENAME_EXCHANGE)
}
