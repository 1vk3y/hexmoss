//go:build unix

package forge

import "syscall"

const (
	noFollowFlag          = syscall.O_NOFOLLOW
	noFollowNonBlockFlags = syscall.O_NOFOLLOW | syscall.O_NONBLOCK
)
