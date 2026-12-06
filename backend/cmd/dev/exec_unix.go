//go:build unix

package main

import (
	"context"
	"os"
	"syscall"
)

// execReplace 直接替换当前进程，避免父进程拦截 SIGHUP/SIGTERM 导致重启时遗留端口占用。
func execReplace(_ context.Context, bin string, args []string) error {
	return syscall.Exec(bin, append([]string{bin}, args...), os.Environ())
}
