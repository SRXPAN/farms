//go:build !windows

package toolchain

import "runtime"

func fillPC(pc *PC) { pc.Windows = runtime.GOOS }
