package php

const aboutText = `GoPHPnik

GoPHPnik is an experimental PHP 5.3 language subset written in Go, with a
command-line interpreter, portable bytecode, and compilation to standalone
executables. It runs without PHP, Zend, or cgo; native compilation needs Go.

Features:
  - PHP variables, arrays, functions, closures, namespaces, and control flow.
  - An interactive REPL with persistent history, cursor editing, Ctrl+O PHP
    export, screen clearing, and startup preload files.
  - A built-in HTTP server and WebSocket server/client connections.
  - HTTP/HTTPS clients, TCP/UDP/Unix sockets, verified TLS, SSH commands,
    and SFTP transfers, also available through Go-style package adapters.
  - LM Studio-compatible LLM prompts and local Bash commands, with consistent
    response/update timestamps shared by SSH command results. Bash needs Bash installed.
  - Selected Go standard-library imports, Go structs, and PHP-defined structs
    with fields, constructors, and methods.
  - Goroutines, shared background tasks, progress reporting, and Go channels,
    including named channels shared across HTTP requests in one server.
  - Embedded BoltDB storage with persistent buckets and atomic transactions.
  - Function discovery and topic-based help.

GoPHPnik implements a subset, not full PHP 5.3 compatibility. Ordinary PHP
classes, inheritance, references, exceptions, include/require, and Zend
extensions are not implemented. Shared tasks and channels are in memory;
BoltDB data persists across restarts. Available features depend on the platform.

Use help() to list topics, help("channels") to explore a feature, and
get_all_functions() to list implemented built-ins. The CLI command is php53.
`
