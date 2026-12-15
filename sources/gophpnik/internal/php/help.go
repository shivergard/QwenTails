package php

import (
	"fmt"
	"strconv"
	"strings"
)

// Signatures describe the implemented subset, not unsupported PHP overloads.
// Square brackets mark optional parameters; ... marks additional arguments.
var builtinHelp = map[string]string{
	"storefunction":   "(string $name, [string $source = null]) -> bool\nPersist a named PHP function in ~/.gophpnik/functions.db. With one argument save that function; with two save source under name. Replace an existing saved definition atomically. Return true on success; report storage errors. New sessions, scripts, server requests and native executables autoload saved definitions; local definitions take precedence. Saves default parameters, nested closures and Go imports, not globals, constants, structs or other named functions. Renamed direct recursion follows the saved name; literal strings are unchanged. Existing sessions keep their loaded definitions. GOPHPNIK_FUNCTION_DB overrides the database path; off disables storage/autoload.",
	"unstorefunction": "(string $name) -> bool\nRemove a saved function from ~/.gophpnik/functions.db. Return true if removed, false if absent; report storage errors. Already-loaded functions remain callable in existing sessions. New sessions and requests will not autoload the removed definition. Names are case-insensitive; use fully qualified names for namespaced functions.",
	"llm_prompt":      "(string $prompt, [array $options = array()]) -> array\nSend one text prompt to an LM Studio/OpenAI-compatible chat-completions API. Return response (assistant text), updated_at (local Unix milliseconds when the complete response is received). Required option: model (server model identifier). Optional: base_url (http://127.0.0.1:1234/v1; a server root automatically adds /v1), system, api_key (Bearer token), temperature (0..2), max_tokens (positive int), timeout_ms (120000), max_bytes (8388608; maximum 64 MiB), ca_file, server_name, cert_file, key_file, proxy. TLS is verified; redirects are rejected. Non-2xx, malformed responses, missing text, timeouts and size limits raise errors. One complete response, no streaming or automatic tool execution. Works in go_spawn/go_spawn_shared.",
	"bash_exec":       "(string $command, [array $options = array()]) -> array\nExecute Bash --noprofile --norc -c command on the local host. Bash must be installed. Return response (stdout), updated_at (local Unix milliseconds at completion), stdout (alias), stderr, exit_status. Nonzero exit codes are normal results; a signal termination returns -1. Options: stdin, env (string map merged with host environment), cwd (defaults to VM working directory), bash_path (defaults to bash on PATH), timeout_ms (30000), max_bytes (8388608 per output stream, maximum 64 MiB). No PTY. Timeout -1 waits until VM cancellation. Linux/macOS/BSD cancellation kills the process group; other platforms kill Bash only. Detached children that leave the process group are not managed. Failures to start, timeouts and output overflow raise errors. Commands run with the current OS account permissions; do not concatenate untrusted text into shell commands. Works in go_spawn/go_spawn_shared.",

	"http_get":            "(string $url, [array $options = array()]) -> array\nGET an HTTP(S) URL. Return status, lowercase headers (arrays of values), body and final url. 4xx/5xx are returned normally. Options: headers, timeout_ms (30000), max_bytes (8388608, maximum 64 MiB), follow_redirects (true), max_redirects (10), proxy (HTTP(S) URL; empty disables environmental proxies), ca_file, server_name, cert_file, key_file. TLS certificates are verified. Network failures and limits raise errors. Responses are buffered; use http_download for large bodies.",
	"http_request":        "(string $method, string $url, [array $options = array()]) -> array\nHTTP client request; same response/options as http_get plus body (raw string, up to 64 MiB). Supply Content-Type through headers for JSON/forms. Response bodies are closed automatically. Headers may contain strings or arrays of strings. No persistent cookie jar. Redirects strip Authorization and Cookie on origin changes.",
	"http_download":       "(string $url, string $local_path, [array $options = array()]) -> array\nStream a GET response to a temporary local file, then replace local_path on success. Return status, headers, url, bytes. Require 2xx. Same options as http_get; max_bytes defaults to 1 GiB and may be up to 1 TiB. Failed downloads leave the original destination intact. Parent directory must exist; resulting file mode is 0600.",
	"socket_connect":      "(string $network, string $address, [array $options = array()]) -> Socket\nConnect using tcp/tcp4/tcp6, udp/udp4/udp6, unix, unixgram or unixpacket (where supported by the OS). TCP/UDP addresses are host:port; Unix addresses are filesystem paths. Options: timeout_ms (10000). Use socket_read/write and socket_close. Handles share identity between goroutines and live until close or registry shutdown.",
	"socket_listen":       "(string $network, string $address, [array $options = array()]) -> Socket\nListen for TCP/Unix stream connections or bind a UDP/Unix datagram socket. Options: timeout_ms (10000). Stream listeners use socket_accept; packet listeners use socket_receive_from/send_to. Use socket_address to obtain a dynamically allocated port. Unix socket support depends on the OS.",
	"socket_accept":       "(Socket $listener, [int $timeout_ms = 30000]) -> Socket\nAccept one stream connection. TLS listeners complete the handshake before returning. A timeout or cancellation closes the listener. -1 disables the operation deadline; VM cancellation still applies.",
	"socket_read":         "(Socket $socket, [int $length = 65536], [int $timeout_ms = 30000]) -> string\nRead up to length bytes (1..67108864). Stream reads may be short; empty string means stream EOF. Connected UDP reads one datagram; empty datagrams are valid and oversize datagrams are truncated to length. Read loops must implement their application framing. Timeout/cancellation closes the socket; -1 waits without an operation deadline.",
	"socket_write":        "(Socket $socket, string $data, [int $timeout_ms = 30000]) -> int\nWrite all stream bytes or one connected datagram (up to 64 MiB; OS packet limits also apply). Return bytes sent. Concurrent readers and writers are supported; each direction is serialized. Timeout/cancellation closes the socket. -1 waits without an operation deadline.",
	"socket_receive_from": "(Socket $socket, [int $length = 65536], [int $timeout_ms = 30000]) -> array\nReceive a datagram on a packet listener. Return data and address. A datagram larger than length is truncated; empty datagrams are valid. Use socket_send_to for replies. Timeout/cancellation closes the socket.",
	"socket_send_to":      "(Socket $socket, string $data, string $address, [int $timeout_ms = 30000]) -> int\nSend one datagram from a packet listener to address. Return bytes sent. Timeout/cancellation closes the socket. Connected datagram sockets use socket_write instead.",
	"socket_address":      "(Socket $socket) -> array\nReturn local and remote address strings. Listeners have an empty remote address. Useful with a bind address ending in :0.",
	"socket_close":        "(Socket $socket) -> null\nClose a connected socket or listener and wake blocked operations. Repeated closes are harmless. Closes affect every alias of the handle.",
	"tls_connect":         "(string $address, [array $options = array()]) -> Socket\nConnect to host:port over TCP with verified TLS (minimum TLS 1.2). Options: timeout_ms (10000), ca_file (additional trusted PEM roots), server_name (certificate name), cert_file and key_file (client certificate pair). Use socket_read/write/close. Certificate verification cannot be disabled.",
	"tls_listen":          "(string $address, [array $options = array()]) -> Socket\nListen on a TCP address using TLS 1.2 or newer. Options require cert_file and key_file; timeout_ms defaults to 10000. socket_accept performs each TLS handshake using its timeout. This listener does not require client certificates.",
	"ssh_connect":         "(string $address, string $username, [array $options = array()]) -> SSH\nConnect and authenticate to host:port. Options: password, private_key (PEM string), private_key_file, passphrase, timeout_ms (10000), known_hosts or host_key_sha256. Provide password and/or a private key. Verify host keys against ~/.ssh/known_hosts by default, an explicit known_hosts file, or an independently verified OpenSSH SHA256 fingerprint. Unknown/changed keys fail. SSH handles persist until close or registry shutdown.",
	"ssh_exec":            "(SSH $connection, string $command, [array $options = array()]) -> array\nRun a command without a PTY. Return response (stdout), updated_at (local Unix milliseconds at completion), stdout (compatibility alias), stderr, exit_status; nonzero remote exit status is returned normally. Options: stdin (string), env (string map; server must permit requested variables), timeout_ms (30000), max_bytes (8388608 per output stream, maximum 64 MiB). Commands use remote shell syntax. Operations on one SSH connection are serialized. Timeout, cancellation or output overflow closes the SSH connection and all SFTP channels; use separate SSH connections for independent parallel operations.",
	"ssh_close":           "(SSH $connection) -> null\nClose the SSH connection and its sessions/SFTP channels. Repeated closes are harmless.",
	"sftp_connect":        "(SSH $connection, [int $timeout_ms = 10000]) -> SFTP\nStart an SFTP subsystem over an authenticated SSH connection. Shares its host verification and authentication. Requires an SFTP-capable server. Timeout/cancellation closes the parent SSH connection.",
	"sftp_read":           "(SFTP $connection, string $remote_path, [int $max_bytes = 8388608], [int $timeout_ms = 30000]) -> string\nRead a remote file into memory; max_bytes must be 1..67108864. Use sftp_download for large files. Paths use remote SFTP semantics; no shell or tilde expansion.",
	"sftp_write":          "(SFTP $connection, string $remote_path, string $data, [int $timeout_ms = 30000]) -> int\nCreate/truncate a remote file and write data (up to 64 MiB). Return bytes written. Failure may leave a partial remote file; use a temporary remote name and sftp_rename when needed.",
	"sftp_download":       "(SFTP $connection, string $remote_path, string $local_path, [int $timeout_ms = 30000]) -> int\nStream a remote file to a local temporary file and replace local_path only after success. Return byte count. Parent directory must exist. Memory does not grow with file size. Timeout/cancellation closes the parent SSH connection.",
	"sftp_upload":         "(SFTP $connection, string $local_path, string $remote_path, [int $timeout_ms = 30000]) -> int\nStream a local file into a newly created/truncated remote file. Return byte count. Failure may leave a partial remote file. Memory does not grow with file size. Timeout/cancellation closes the parent SSH connection.",
	"sftp_list":           "(SFTP $connection, string $remote_path, [int $timeout_ms = 30000]) -> array\nList a directory (maximum 10000 returned entries). Each entry has name, size, mode (permission bits), is_dir and mtime (Unix seconds).",
	"sftp_stat":           "(SFTP $connection, string $remote_path, [int $timeout_ms = 30000]) -> array\nReturn name, size, mode (permission bits), is_dir and mtime for a remote path.",
	"sftp_mkdir":          "(SFTP $connection, string $remote_path, [int $timeout_ms = 30000]) -> bool\nCreate one remote directory; parent must exist. Return true or raise an error.",
	"sftp_remove":         "(SFTP $connection, string $remote_path, [int $timeout_ms = 30000]) -> bool\nRemove a remote file. Return true or raise an error.",
	"sftp_rmdir":          "(SFTP $connection, string $remote_path, [int $timeout_ms = 30000]) -> bool\nRemove an empty remote directory. Return true or raise an error.",
	"sftp_rename":         "(SFTP $connection, string $old_path, string $new_path, [int $timeout_ms = 30000]) -> bool\nRename a remote path using standard SFTP semantics; destination replacement depends on the server. Return true or raise an error.",
	"sftp_close":          "(SFTP $connection) -> null\nClose this SFTP client while leaving its parent SSH connection open. Repeated closes are harmless. All SFTP operations serialize with commands and other SFTP clients on the same SSH connection. Timeout/cancellation closes the parent SSH transport.",

	"fopen":  "(string $filename, string $mode) -> resource|bool\nOpen a local regular file for buffered reading. Modes r, rb and rt are supported; all preserve bytes. Return false on open failure or unsupported mode/wrapper. No write modes or stream wrappers. Close explicitly or at the end of the opening script, worker or REPL session. Aliases and goroutines share one synchronized cursor; detached workers should open their own files.",
	"fgets":  "(resource $stream, [int $length]) -> string|bool\nRead through the next newline, EOF, or at most length-1 bytes. Preserve newline/CRLF and return the final unterminated line. Return false at EOF, for invalid/closed handles or length <= 1; I/O errors raise an error. Omitted length reads the entire line, including lines over 64 KiB. A length bound may split a line or UTF-8 character. Memory follows the buffer and returned chunk, not the file size.",
	"feof":   "(resource $stream) -> bool\nTrue after a read has encountered EOF. Opening a file does not test EOF; reading a newline or exactly length-1 bytes may require another read to discover EOF. Invalid or closed handles return false. Prefer while (($line=fgets($f))!==false).",
	"fclose": "(resource $stream) -> bool\nClose a file opened by fopen. Return true on success, false for invalid/already closed handles or a close error. All aliases share the closed state.",

	"about":              "([bool $print = true]) -> string|null\nDescribe GoPHPnik, its supported PHP subset, Go extensions, REPL, compiler, HTTP/WebSockets, concurrency, and BoltDB. Print by default and return null; pass false to return the description as a string.",
	"go_channel":         "([int $capacity = 0], [string $name = \"\"]) -> GoChannel\nCreate an unbuffered channel (capacity=0) or a buffered channel, up to 65536 messages. A nonempty name reuses a channel in this server/session registry and must use the same capacity. Up to 128 channels per registry. Closed named channels remain closed until registry shutdown. Handles retain identity across goroutines.",
	"go_channel_send":    "(GoChannel $channel, mixed $value, [int $timeout_ms = -1]) -> bool\nSend an independent data snapshot. Block by default (-1), poll with 0, or wait up to timeout_ms. Return true on send, false on timeout; sending to a closed channel is an error. Scalars/arrays are preserved; structs become field arrays. Payloads follow go_publish data limits; live handles and closures cannot be sent.",
	"go_channel_receive": "(GoChannel $channel, [int $timeout_ms = -1]) -> array\nReceive one message: value, ok, closed, timeout. ok=true can accompany a null/false payload. A drained closed channel returns closed=true; a timeout returns timeout=true. -1 waits, 0 polls, positive values wait milliseconds. Receive drains buffered messages after close. Context cancellation raises an error.",
	"go_channel_close":   "(GoChannel $channel) -> null\nClose a channel once; repeated closes are harmless. Wake blocked senders and receivers; buffered messages remain available. Sending after close is an error.",
	"go_channel_len":     "(GoChannel $channel) -> int\nReturn the current buffered message count. This is only a snapshot, not a reservation.",
	"websocket_accept":   "() -> WebSocket\nUpgrade the current HTTP request before echo/print output. Default origin policy accepts absent Origin or matching Host; cross-origin browser requests are rejected. Available only in the originating request, not its goroutines. Accepted sockets close when the handler ends. Upgraded requests are not subject to the ordinary 10-second request timeout; the instruction limit still applies.",
	"websocket_connect":  "(string $url, [array $headers = array()], [int $timeout_ms = 10000]) -> WebSocket\nConnect to ws:// or wss://, optionally with string-valued headers. TLS uses certificate verification. Return a socket handle usable by goroutines; explicitly close it when done. Registry shutdown closes remaining sockets. Connection limit: 128 per registry.",
	"websocket_send":     "(WebSocket $socket, string $data, [bool $binary = false], [int $timeout_ms = 30000]) -> bool\nSend a text frame (valid UTF-8) or binary bytes, up to 1 MiB per message. Return true or raise an error. Concurrent writers are serialized. A network timeout/error closes the connection. timeout_ms=-1 waits until cancellation.",
	"websocket_receive":  "(WebSocket $socket, [int $timeout_ms = -1]) -> array|false\nRead a complete message as array(type=>text|binary, data=>string). Return false on a normal peer close. Ping/pong and fragmented frames are handled while reading. Messages are limited to 1 MiB. Concurrent readers are serialized. Timeout/cancellation or malformed input closes the connection and raises an error; timeouts cannot be used for polling.",
	"websocket_close":    "(WebSocket $socket) -> null\nSend a normal close control frame and release the connection. Repeated closes are harmless; closing a shared handle affects all holders.",
	"bolt_open":          "(string $path) -> BoltDB\nOpen/create a bbolt database file with mode 0600 and a one-second file-lock timeout. Relative paths use the script working directory. Same canonical path reuses the same handle within this server/session registry. Up to 64 open databases. No external database service or C library is needed. Not available on js, wasip1 or plan9.",
	"bolt_close":         "(BoltDB $database) -> null\nClose the database after ongoing transactions finish. All aliases of this pooled handle become closed; reopening creates a new handle. Repeated closes are harmless. Registry shutdown closes remaining databases.",
	"bolt_put":           "(BoltDB $database, string $bucket, string $key, string $value) -> bool\nAtomically create the bucket if needed and store raw string bytes. Return true or raise an error. Values are limited to 8 MiB. Use json_encode() for structured values.",
	"bolt_get":           "(BoltDB $database, string $bucket, string $key) -> string|false\nRead copied value bytes from a read transaction; return false if the bucket/key is absent. Empty stored strings remain empty strings. Use json_decode(value,true) for JSON data.",
	"bolt_delete":        "(BoltDB $database, string $bucket, string $key) -> bool\nAtomically delete a key. Missing keys/buckets are harmless; return true or raise an error.",
	"bolt_keys":          "(BoltDB $database, string $bucket, [string $prefix = \"\"], [int $limit = 1000]) -> array\nList keys in byte-sorted order, optionally matching a prefix. limit must be 1..10000. Missing buckets return an empty array; nested buckets are excluded. Listing data is limited to 8 MiB.",
	"bolt_buckets":       "(BoltDB $database) -> array\nList top-level bucket names in byte-sorted order. Up to 10000 names and 8 MiB of listing data.",
	"bolt_delete_bucket": "(BoltDB $database, string $bucket) -> bool\nAtomically delete a bucket and its contents. A missing bucket is harmless.",
	"bolt_batch":         "(BoltDB $database, array $operations) -> bool\nApply all operations in one write transaction; any failure rolls back the entire batch. Each operation has op and bucket; put also requires key and value, delete requires key. create_bucket and delete_bucket need only bucket. String fields only. Up to 10000 operations and 8 MiB of input data. Return true or raise an error.",

	"go_spawn_shared":      "(callable $function, mixed ...$args) -> string\nStart a background goroutine and return a random task ID. Accept a function name, closure, or array(struct object, method name). The built-in server owns shared tasks across requests; shutdown cancels them. CLI/REPL tasks last until that run/session closes. Snapshot PHP state; capture output separately. Keep up to 128 tasks, evicting oldest completed tasks under pressure; completed tasks expire after one hour.",
	"go_publish":           "(mixed $data) -> null\nInside a shared worker, replace its latest published data. Copy scalars and arrays; convert PHP/Go structs to field arrays. Closures, task handles and cycles are unsupported. Data has a 1 MiB storage budget and depth limit 64. Ordinary go_spawn workers do not inherit the publication target.",
	"go_task_read":         "(string $id) -> array|false\nRead a nonblocking snapshot: id, status (running/completed/failed/cancelled), data (latest publication), output, stderr, result and error. Unknown/expired IDs return false. Reads do not consume output or results. Output is capped at 1 MiB per stream; exceeding it fails the worker. Results use the same data rules as go_publish(). A task ID grants access; separate server processes do not share tasks.",
	"timeoutprocess":       "(string $type, int $timeMs) -> bool\nPersist an interactive REPL inactivity policy in the default BoltDB and apply it immediately in this REPL (including its workers). Types: sound/s (repeat terminal bell), exit/e (close REPL with status 124), poweroff/p (close REPL, then request Linux root poweroff; otherwise exit only), off/none/disabled. Time is milliseconds; 0 disables any type. No timeout by default. Keyboard input in the REPL, GMan and BoltDB viewer resets the timer; PHP output/background work does not. Configuration starts a fresh interval and is loaded on REPL restart. Scripts/server calls save the setting for future interactive sessions without timing out the script/server. GOPHPNIK_FUNCTION_DB overrides ~/.gophpnik/functions.db; off disables storage. Persistence errors leave the live policy unchanged. Return true after saving.\n",
	"boltdbview":           "([string $path]) -> bool\nOpen the interactive BoltDB browser. Defaults to ~/.gophpnik/functions.db (GOPHPNIK_FUNCTION_DB override); an explicit path opens another existing database. Enter opens buckets/items, Esc goes back, Ctrl+L loads a path, Ctrl+R refreshes, Ctrl+Q closes. Text values use a text editor; binary and bytecode records use split HEX/ASCII panes. Tab switches HEX/ASCII input, F4 toggles text/hex for text-safe values, Insert/Delete add/remove bytes, Ctrl+O saves, Ctrl+D discards. Saves reject concurrent changes. Raw record edits do not recompile source or reload PHP functions; use gman(name) for synchronized function editing. Stored-function bytecode records are JSON: hex mode edits their raw JSON bytes. Supports nested buckets and reuses bolt_open handles. Values up to 8 MiB; listings up to 10000 entries/8 MiB. Available only in a terminal REPL.",
	"gman":                 "([string $functionName]) -> bool\nWithout an argument toggle the embedded GMan session editor. With a name open that stored function from BoltDB. Ctrl+O saves its edited definition and reloads it in this session without replaying other PHP or resetting variables/resources. The function name must stay the same; executable top-level statements are rejected. Older bytecode-only entries can recover matching source from REPL history; otherwise redefine and store the original PHP once. Ctrl+Q switches between the session/file editors and the bottom command panel. Tab inserts four spaces at the cursor. Ctrl+O on the session buffer rebuilds the live environment from edited PHP without saving a file; statements and external effects run again. Esc opens file/session menus. Call gman() from the command panel to close it. Unavailable in scripts, HTTP requests and workers.",
	"clear":                "() -> null\nClear the visible terminal screen and move the cursor to the top left using ANSI escape sequences. Preserve session variables and command history. Redirected output contains the escape sequences too; goroutine output is buffered until go_await().",
	"scandir":              "(string $directory, [int $sorting_order = 0]) -> array|bool\nReturn directory entry names, including . and .., sorted ascending by default. Any nonzero sorting_order sorts descending, as in PHP 5.3. Relative paths use the script working directory. Return false if the directory cannot be read. Stream contexts are not supported.",
	"go_spawn":             "(callable $function, mixed ...$args) -> GoTask\nRun a function name, closure, or array(struct object, method name) in a real Go goroutine with copied PHP state and arguments. Output is buffered until go_await(); await tasks before the script or session ends. Go adapters and external resources remain shared.",
	"go_await":             "(GoTask $task) -> mixed\nWait for a task and return a copy of its result. Print buffered output once, on the first await. Repeated awaits return the same result. Task errors and exit() become runtime errors in the caller.",
	"get_all_functions":    "([string $filter = \"\"]) -> array\nReturn sorted implemented built-in function names. The optional filter matches a substring of the name, ignoring case. User-defined functions and Go exports are not included.",
	"help":                 "([mixed $subject = null], [bool $print = true]) -> string|null\nWith no subject (or null), list help topics. Accept a topic name, function name, closure, struct/type, method callback, Go export, or resource handle. Use topic:name to explicitly choose a topic. Print by default; pass false to return text. Topics document this runtime's supported PHP subset and custom extensions.",
	"header":               "(string $header, [bool $replace = true], [int $status = 0]) -> null\nSet an HTTP response header; replace controls replacement of existing values and a nonzero status changes the response code.",
	"header_remove":        "([string $name]) -> null\nRemove the named response header, or all headers when no name is supplied.",
	"headers_list":         "() -> array\nReturn buffered HTTP response headers as strings.",
	"headers_sent":         "() -> bool\nReport whether response headers have been sent; the development server buffers responses.",
	"http_response_code":   "([int $status]) -> int|bool\nRead the current HTTP status, or set a status from 200 through 599 and return the previous status. Return false outside an HTTP request.",
	"setcookie":            "(string $name, [string $value = \"\"], [int $expires = 0], [string $path = \"\"], [string $domain = \"\"], [bool $secure = false], [bool $httponly = false]) -> bool\nAdd a cookie response header. Expires is a Unix timestamp; path and domain limit the cookie's scope.",
	"strlen":               "(string $string) -> int\nReturn the length of the string in bytes.",
	"strtolower":           "(string $string) -> string\nConvert ASCII uppercase letters to lowercase.",
	"strtoupper":           "(string $string) -> string\nConvert ASCII lowercase letters to uppercase.",
	"ucfirst":              "(string $string) -> string\nUppercase the first byte if it is an ASCII letter.",
	"lcfirst":              "(string $string) -> string\nLowercase the first byte if it is an ASCII letter.",
	"trim":                 "(string $string, [string $characters]) -> string\nRemove characters from both ends. The default character set is whitespace; custom sets are literal characters, without PHP range expansion.",
	"ltrim":                "(string $string, [string $characters]) -> string\nRemove leading characters in the supplied set, or whitespace by default. Custom sets are literal characters.",
	"rtrim":                "(string $string, [string $characters]) -> string\nRemove trailing characters in the supplied set, or whitespace by default. Custom sets are literal characters.",
	"substr":               "(string $string, int $offset, [int $length]) -> string|bool\nExtract bytes starting at offset. Negative offsets count from the end; a negative length excludes bytes from the end.",
	"strpos":               "(string $haystack, string $needle, [int $offset = 0]) -> int|bool\nFind the first byte position of needle, starting at offset; return false if absent.",
	"strrpos":              "(string $haystack, string $needle, [int $offset = 0]) -> int|bool\nFind the last byte position of needle starting at the nonnegative offset; return false if absent or if offset is negative.",
	"str_replace":          "(string|array $search, string|array $replace, string|array $subject) -> string|array\nReplace literal search strings with replacement strings in the subject.",
	"str_repeat":           "(string $string, int $times) -> string\nRepeat the string the specified nonnegative number of times.",
	"strcmp":               "(string $left, string $right) -> int\nCompare strings byte by byte; return a negative number, zero, or a positive number.",
	"strcasecmp":           "(string $left, string $right) -> int\nCompare strings while ignoring ASCII letter case.",
	"explode":              "(string $delimiter, string $string, [int $limit]) -> array\nSplit a string by a delimiter. This runtime extends PHP 5.3: an empty delimiter splits UTF-8 characters. A positive limit caps parts; a negative limit drops trailing parts; zero acts as one.",
	"implode":              "(string|array $glue_or_pieces, [array|string $pieces_or_glue]) -> string\nJoin array values with glue. A single array uses empty glue; either two-argument order is accepted.",
	"sprintf":              "(string $format, mixed ...$values) -> string\nFormat values using the implemented percent specifiers: s, d, u, x, X, o, b, c, f, F, e, E, g, G and literal percent.",
	"printf":               "(string $format, mixed ...$values) -> int\nPrint formatted values using sprintf rules and return the number of output bytes.",
	"ord":                  "(string $string) -> int\nReturn the numeric value of the first byte.",
	"chr":                  "(int $code) -> string\nReturn one byte using the low eight bits of code.",
	"count":                "(mixed $value, [int $mode = COUNT_NORMAL]) -> int\nCount array entries; COUNT_RECURSIVE also counts nested array entries. Null counts as zero and other scalars as one.",
	"array_keys":           "(array $array) -> array\nReturn array keys in iteration order.",
	"array_values":         "(array $array) -> array\nReturn array values with consecutive integer keys.",
	"array_key_exists":     "(int|string $key, array $array) -> bool\nTest whether a key exists, including keys whose value is null.",
	"in_array":             "(mixed $needle, array $haystack, [bool $strict = false]) -> bool\nTest whether a value occurs in the array. Strict comparison also requires matching types.",
	"array_search":         "(mixed $needle, array $haystack, [bool $strict = false]) -> int|string|bool\nReturn the first matching key or false. Strict comparison also requires matching types.",
	"array_merge":          "(array $array, array ...$arrays) -> array\nMerge arrays, renumber numeric keys and replace duplicate string keys with later values.",
	"array_reverse":        "(array $array, [bool $preserve_keys = false]) -> array\nReverse entry order, optionally retaining numeric keys.",
	"array_slice":          "(array $array, int $offset, [int $length], [bool $preserve_keys = false]) -> array\nExtract entries by position. Negative offset and length count from the end; preserve_keys retains numeric keys.",
	"array_sum":            "(array $array) -> int|float\nAdd the numeric values of array entries.",
	"range":                "(int|float|string $start, int|float|string $end, [int|float $step = 1]) -> array\nGenerate an inclusive ascending or descending sequence with the specified positive step.",
	"array_map":            "(callable|null $callback, array $array) -> array\nCall the callback for each value and retain keys. A null callback copies values. Only one input array is supported.",
	"array_filter":         "(array $array, [callable $callback]) -> array\nKeep entries whose callback result is true, retaining keys. With no callback, keep truthy values.",
	"is_array":             "(mixed $value) -> bool\nTest whether value is an array.",
	"is_string":            "(mixed $value) -> bool\nTest whether value is a string.",
	"is_int":               "(mixed $value) -> bool\nTest whether value is an integer.",
	"is_float":             "(mixed $value) -> bool\nTest whether value is a floating-point number.",
	"is_bool":              "(mixed $value) -> bool\nTest whether value is a boolean.",
	"is_null":              "(mixed $value) -> bool\nTest whether value is null.",
	"is_numeric":           "(mixed $value) -> bool\nTest whether value is a number or a fully numeric string. Leading whitespace is accepted; trailing nonnumeric characters are rejected.",
	"is_scalar":            "(mixed $value) -> bool\nTest whether value is a string, integer, float or boolean.",
	"gettype":              "(mixed $value) -> string\nReturn the PHP type name. Closures, goroutine task handles, and PHP/Go structs have type object.",
	"intval":               "(mixed $value, [int $base = 10]) -> int\nConvert to an integer; base applies to string parsing and may be zero or 2 through 36.",
	"floatval":             "(mixed $value) -> float\nConvert a value to a floating-point number.",
	"strval":               "(mixed $value) -> string\nConvert a value to its string representation.",
	"abs":                  "(int|float $number) -> int|float\nReturn the absolute value.",
	"ceil":                 "(int|float $number) -> float\nRound upward to the nearest integer value.",
	"floor":                "(int|float $number) -> float\nRound downward to the nearest integer value.",
	"round":                "(int|float $number, [int $precision = 0]) -> float\nRound to the specified decimal precision, with half values rounded away from zero.",
	"sqrt":                 "(int|float $number) -> float\nReturn the square root.",
	"pow":                  "(int|float $base, int|float $exponent) -> int|float\nRaise base to the exponent.",
	"min":                  "(mixed $value_or_array, mixed ...$values) -> mixed\nReturn the smallest array entry or the smallest supplied value.",
	"max":                  "(mixed $value_or_array, mixed ...$values) -> mixed\nReturn the largest array entry or the largest supplied value.",
	"dechex":               "(int $number) -> string\nConvert an integer to lowercase hexadecimal.",
	"hexdec":               "(string $hexadecimal) -> int\nParse a hexadecimal integer.",
	"var_dump":             "(mixed $value, mixed ...$values) -> null\nPrint values with type and array structure information.",
	"print_r":              "(mixed $value, [bool $return = false]) -> string|bool\nPrint a readable value representation, or return it as a string when return is true.",
	"json_encode":          "(mixed $value, [int $options = 0]) -> string|bool\nEncode a PHP value as JSON; return false for unsupported values. This subset accepts only options = 0.",
	"json_decode":          "(string $json, [bool $assoc = false]) -> mixed\nDecode JSON. This subset always requires assoc = true because ordinary PHP objects are not implemented.",
	"md5":                  "(string $string, [bool $raw_output = false]) -> string\nCompute the MD5 digest as hexadecimal, or raw bytes when requested.",
	"sha1":                 "(string $string, [bool $raw_output = false]) -> string\nCompute the SHA-1 digest as hexadecimal, or raw bytes when requested.",
	"base64_encode":        "(string $string) -> string\nEncode bytes as standard base64.",
	"base64_decode":        "(string $string, [bool $strict = false]) -> string|bool\nDecode standard base64. Strict mode rejects invalid characters instead of discarding them.",
	"htmlspecialchars":     "(string $string, [int $flags = ENT_COMPAT], [string $encoding = \"UTF-8\"]) -> string\nEscape ampersands, angle brackets and quotes according to flags. UTF-8 and ISO-8859-1 encoding names are accepted.",
	"define":               "(string $name, mixed $value) -> bool\nDefine a case-sensitive runtime constant; return false if the name already exists.",
	"defined":              "(string $name) -> bool\nTest whether a runtime constant is defined.",
	"constant":             "(string $name) -> mixed\nRead a runtime constant by name; an undefined name is an error.",
	"function_exists":      "(string $name) -> bool\nTest whether a built-in or compiled PHP function exists, ignoring letter case.",
	"call_user_func":       "(callable $callback, mixed ...$args) -> mixed\nCall a PHP function name, closure, or array(struct object, method name) with the supplied arguments.",
	"call_user_func_array": "(callable $callback, array $args) -> mixed\nCall a PHP function name, closure, or array(struct object, method name) using array values as positional arguments.",
	"func_num_args":        "() -> int\nReturn the number of arguments supplied to the current PHP function.",
	"func_get_args":        "() -> array\nReturn the supplied arguments of the current PHP function.",
	"func_get_arg":         "(int $index) -> mixed\nRead a supplied argument by zero-based index; return false for an out-of-range index.",
	"time":                 "() -> int\nReturn the current Unix timestamp in seconds.",
	"microtime":            "([bool $as_float = false]) -> string|float\nReturn current Unix time as a fractional-seconds string or, when requested, a floating-point number.",
	"date":                 "(string $format, [int $timestamp]) -> string\nFormat a Unix timestamp in local time, defaulting to now. Unsupported format letters produce an error.",
	"gmdate":               "(string $format, [int $timestamp]) -> string\nFormat a Unix timestamp in UTC, defaulting to now. Unsupported format letters produce an error.",
	"getenv":               "(string $name) -> string|bool\nRead a process environment variable; return false when absent.",
	"getcwd":               "() -> string|bool\nReturn the script working directory.",
	"file_get_contents":    "(string $filename) -> string|bool\nRead a local file, or php://input for request body data. Remote URL wrappers are not supported.",
	"file_put_contents":    "(string $filename, mixed $data, [int $flags = 0]) -> int|bool\nWrite data to a local file; FILE_APPEND appends. LOCK_EX and other flags are not supported. Return bytes written or false.",
	"file_exists":          "(string $filename) -> bool\nTest whether a filesystem path exists.",
	"is_file":              "(string $filename) -> bool\nTest whether a filesystem path is a regular file.",
	"is_dir":               "(string $filename) -> bool\nTest whether a filesystem path is a directory.",
	"basename":             "(string $path, [string $suffix]) -> string\nReturn the last path component and optionally remove a matching suffix.",
	"dirname":              "(string $path) -> string\nReturn the parent directory of a path.",
	"phpversion":           "() -> string\nReturn this interpreter's PHP compatibility version string.",
	"php_sapi_name":        "() -> string\nReturn cli or cli-server for the current execution mode.",
}

var helpAliases = map[string]string{
	"join": "implode", "sizeof": "count", "is_integer": "is_int", "is_long": "is_int",
	"is_double": "is_float", "doubleval": "floatval",
}

func (vm *VM) help(subject Value) (string, error) {
	name := subject.Text()
	if subject.Kind == "" {
		return helpTopicList(), nil
	}
	if subject.Kind == "string" && (strings.EqualFold(name, "topics") || strings.HasPrefix(strings.ToLower(name), "topic:")) {
		return topicHelp(strings.TrimPrefix(strings.ToLower(name), "topic:"))
	}
	switch subject.Kind {
	case "closure":
		if subject.closure == nil {
			return "", fmt.Errorf("invalid closure")
		}
		name = subject.closure.name
	case "channel":
		return topicHelp("channels")
	case "websocket":
		return topicHelp("websockets")
	case "network":
		topic := map[string]string{"Socket": "sockets", "SSH": "ssh", "SFTP": "sftp"}[subject.network.kind]
		return topicHelp(topic)
	case "file":
		return topicHelp("files")
	case "boltdb":
		return topicHelp("boltdb")
	case "task":
		return taskHelp, nil
	case "gostruct":
		return goStructHelp(subject.object.value.Type()), nil
	case "phpstruct":
		return vm.phpStructHelp(*subject.record.definition), nil
	case "array":
		if receiver, method, ok := methodCallback(subject); ok {
			if err := validateStructMethod(receiver, method); err != nil {
				return "", err
			}
			if receiver.Kind == "phpstruct" {
				return vm.help(String(receiver.record.definition.Methods[strings.ToLower(method)]))
			}
			return fmt.Sprintf("%s::%s %s\nGo struct method.\n", receiver.Text(), method, receiver.object.value.Addr().MethodByName(method).Type()), nil
		}
		return "", fmt.Errorf("expected a function/type name, struct object, or array(struct object, method name)")
	case "string":
	default:
		return "", fmt.Errorf("expected a function/type name, closure, task object, or Go struct; ordinary PHP classes and objects are not implemented")
	}
	key := strings.ToLower(strings.TrimPrefix(name, "\\"))
	if d, ok := vm.program.Structs[key]; ok {
		return vm.phpStructHelp(d), nil
	}
	if function, ok := vm.program.Functions[key]; ok {
		var params []string
		for _, parameter := range function.Params {
			param := "$" + parameter.Name
			if parameter.Default != nil {
				param = "[" + param + " = " + defaultHelp(parameter.Default) + "]"
			}
			params = append(params, param)
		}
		label := function.Name
		if subject.Kind == "closure" {
			label = "Closure"
		}
		text := label + "(" + strings.Join(params, ", ") + ")\nUser-defined PHP function; parameter and return types are dynamic.\n"
		if len(function.Captures) > 0 {
			text += "Captured by value: $" + strings.Join(function.Captures, ", $") + ".\n"
		}
		return text, nil
	}
	lookup := key
	if alias, ok := helpAliases[key]; ok {
		lookup = alias
	}
	if description, ok := builtinHelp[lookup]; ok {
		return key + description + "\n", nil
	}
	if _, ok := helpTopics[key]; ok {
		return topicHelp(key)
	}
	if key == "gochannel" {
		return topicHelp("channels")
	}
	if key == "websocket" {
		return topicHelp("websockets")
	}
	if key == "boltdb" {
		return topicHelp("boltdb")
	}
	if key == "closure" {
		return "Closure\nA PHP anonymous function with parameters and values captured by use (...). Pass a closure object to help() to see its parameters; invoke it with $function(...), call_user_func(), or go_spawn().\n", nil
	}
	if key == "gotask" {
		return taskHelp, nil
	}
	if path, export, ok := strings.Cut(name, "::"); ok && strings.HasPrefix(path, "go/") {
		for _, imported := range vm.program.GoImports {
			if imported != path {
				continue
			}
			if pkg, ok := lookupGoPackage(path); ok {
				if builtin, exists := pkg.builtins[export]; exists {
					return name + builtinHelp[builtin] + "\nGoPHPnik resource adapter; parameters and results follow the builtin above, not the raw Go API.\n", nil
				}
				if typ, ok := pkg.types[export]; ok {
					return name + "([array fields])\n" + goStructHelp(typ), nil
				}
				if value, ok := pkg.exports[export]; ok {
					return fmt.Sprintf("%s::%s %s\nImported Go export. Function inputs and outputs are listed in order using Go types; ... marks variadic arguments. Parameter names and source documentation are not available through Go reflection.\n", path, export, value.Type()), nil
				}
			}
		}
		return "", fmt.Errorf("unknown or unimported Go export %q", name)
	}
	return "", fmt.Errorf("unknown function or type %q; ordinary PHP classes and objects are not implemented", name)
}

const taskHelp = "GoTask\nAn opaque handle returned by go_spawn(callable $function, mixed ...$args). Use go_await(GoTask $task) to wait, print buffered output once, and retrieve the result. PHP variables, arrays, constants, closure captures and response headers are isolated. Await tasks before their creating script, parent task, or REPL session ends; session reset/close cancels outstanding tasks. There are no public properties or methods.\n"

func defaultHelp(code []Instruction) string {
	// Never evaluate a default expression merely to generate documentation.
	if len(code) > 0 && code[0].Op == "push" && (len(code) == 1 || len(code) == 2 && code[1].Op == "return") {
		value := code[0].V
		switch value.Kind {
		case "":
			return "null"
		case "string":
			return strconv.Quote(value.S)
		case "bool":
			return strconv.FormatBool(value.Truth())
		case "int", "float":
			return value.Text()
		}
	}
	return "<expression>"
}
