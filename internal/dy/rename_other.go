//go:build !windows

package dy

func isTransientRenameErr(error) bool { return false }
