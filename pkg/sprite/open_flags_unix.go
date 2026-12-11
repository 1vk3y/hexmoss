//go:build unix

package sprite

import "syscall"

const nonBlockOpenFlag = syscall.O_NONBLOCK
