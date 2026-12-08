//go:build !darwin

package updater

import "errors"

func exchangePaths(string, string) error { return errors.ErrUnsupported }
