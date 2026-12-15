package main

import "syscall"

const replGetTermios = syscall.TCGETS
const replSetTermios = syscall.TCSETS
