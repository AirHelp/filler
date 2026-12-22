//go:build !windows

package templates

import "syscall"

const openNoFollow = syscall.O_NOFOLLOW
