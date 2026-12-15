//go:build darwin || freebsd || netbsd || openbsd || dragonfly

package main

import "syscall"

const replGetTermios = syscall.TIOCGETA
const replSetTermios = syscall.TIOCSETA
