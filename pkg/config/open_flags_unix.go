//go:build unix

package config

import "syscall"

const (
	noFollowFlag          = syscall.O_NOFOLLOW
	noFollowNonBlockFlags = syscall.O_NOFOLLOW | syscall.O_NONBLOCK
)
