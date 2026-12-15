# GoPHPnik

An experimental PHP 5.3 language subset written in Go, with a CLI interpreter,
portable bytecode, and a compiler command that produces standalone executables.
The binaries need no PHP installation, Go installation, C library, or database server.
Go dependencies for WebSockets and BoltDB are vendored and embedded for offline builds.

**This is not a complete or drop-in replacement for PHP 5.3.** It implements a
useful procedural core; it cannot run arbitrary PHP 5.3 applications or frameworks.
Classes, references, includes, exceptions, and PHP extensions are not implemented.
See the compatibility section before selecting applications to run.

Call `about()` in PHP or the REPL for a project description:

```php
about();               // Print the GoPHPnik overview
$text = about(false);  // Return the description without printing
help("about");         // Function signature and usage
```

`help()` includes an **about** topic; `help("topic:about")` shows the overview.
The executable command remains `php53`.

## GMan REPL editor

Call `gman();` inside an interactive REPL to open the embedded GMan editor. The top pane contains all submitted PHP from the current session; the bottom horizontal panel runs commands in the same live environment. GMan is built into the executable and does not require the separate `gman` binary.

- **Ctrl+Q:** cycle session, file (when open), and command panes.
- **Tab:** insert four spaces at the cursor in the active code or command pane.
- **Enter in the command panel:** execute complete PHP, or continue an unfinished entry. `:help` and `:vars` also work on their own line during multiline input.
- **Ctrl+O in the session pane:** apply the edited source to the environment in memory.
- **Ctrl+O in a file pane:** save that file normally.
- **Esc:** open the menu. `n` creates a new file, `of` opens a file, `sp` shows the file split, `rm` removes it, `s` then Enter saves, `e` returns to the session pane, `d` discards file edits, and `q` closes GMan.
- **`gman();` in the bottom panel:** close GMan and return to the ordinary REPL. Unsaved editor drafts are retained for reopening during the same process.
- **Ctrl+C:** interrupt foreground PHP, or discard unfinished input at the prompt. Variables, functions, and background tasks survive. Use `exit;`, `die;`, or `:quit` to exit.

The current working directory is the default workspace. Relative file paths resolve there; opening GMan creates no project named `current` and no project registration or configuration. New-file actions refuse to overwrite existing files.

Use `gman("functionName");` to edit a function previously saved with `storeFunction()`. The top buffer contains its definition, namespace, and Go imports. **Ctrl+O** validates and saves the new definition to BoltDB, then reloads it in the current REPL. Variables, resources, other functions, and other running sessions are preserved. Save accepts exactly the same named function and optional namespace/import declarations; it does not execute PHP statements. Invalid edits or storage failures keep the draft and the previous live function. Call `gman();` from the bottom panel to close the editor. Unsaved function drafts are retained while this REPL remains open.

Newly stored functions retain editable source. Older records contain bytecode only: GMan tries to recover matching source from REPL history without executing it. If no match exists, redefine the function from its original PHP and run `storeFunction()` once. Saving recovered source upgrades that record automatically.

The command panel shows one `php >` prompt and grows from one to three rows for multiline or wrapped input. **Ctrl+Q** switches panels; **Tab** inserts indentation.

Saving the **session** recompiles and executes the edited source in a fresh environment, including the original preload. A successful save replaces the old environment and closes its workers/resources; a failed save keeps the old environment. Statements with external effects (files, databases, network calls, processes) may run again, and those effects cannot be rolled back after an error. Replayed `gman()` calls do not toggle the screen. No PHP file is written by a session save; use `:save filename.php` to explicitly export. Failed/cancelled PHP entries remain in the source history and may need editing before it can be applied.

Use `help("gman")` or `help("topic:gman")` for built-in help. `gman()` is unavailable in noninteractive scripts, HTTP requests, and worker goroutines. The terminal UI is unavailable on JS/Wasm, WASI, and Plan 9 builds.

## BoltDB viewer

In the terminal REPL, use `boltDbView();` for the default stored-function database (`~/.gophpnik/functions.db`, or `GOPHPNIK_FUNCTION_DB`). Use `boltDbView("./app.db");` to open another existing database. The viewer lists buckets, nested buckets, and items; **Enter** opens the selected entry and **Esc** returns to the parent list.

- **Ctrl+L:** load another database path. **Ctrl+R:** refresh. **Ctrl+Q:** close.
- **Ctrl+O:** save the edited value in a transaction. **Ctrl+D:** discard the draft.
- Text values open in a text editor. Binary values and bytecode records open with half the screen showing hexadecimal bytes and half showing their ASCII representation.
- **Tab** switches hex/ASCII input. Type hex digits or printable ASCII to overwrite bytes; **Insert** inserts a zero byte and **Delete** removes a byte. Arrows, Home/End, Ctrl+Home/End, and PageUp/PageDown navigate. **F4** switches text/hex for text-safe values.

The viewer reuses database handles already opened with `bolt_open()`. Other database operations release their lock after each read/save. A save rejects a value changed by another writer since it was opened, preserving the local draft. The editor supports values up to 8 MiB and listings up to 10,000 entries/8 MiB.

Database edits change raw record bytes. Stored-function records contain JSON source and bytecode fields; hex mode shows those JSON bytes. Raw edits do not recompile source or reload PHP functions. Use `gman("functionName")` for synchronized function editing and live reload.

## Syntax shortcuts

```php
clear;                            // clear(); as a standalone statement
function greet() { echo "hello"; }
greet;                            // greet();
$digit = 42;
"%s", $digit;                     // printf("%s", $digit);
"Hello\n";                        // prints a literal using printf rules
$a = ["a", "b", "c"];
echo $a select 1;                 // b; equivalent to $a[1]
echo $a select ($index + 1);       // parentheses group a computed index
```

Short array literals `[]` accept the same entries as `array()`. `select` uses PHP array-key/indexing rules and binds more tightly than arithmetic. Bare function calls apply to standalone name statements; names inside expressions keep their existing meaning. Functions still validate required arguments. These shortcuts are GoPHPnik extensions to PHP 5.3.

## Build and run

Go 1.26 or newer is required to build the CLI or compile PHP programs. Already
built executables do not need Go or PHP installed.

```sh
go build -trimpath -o dist/php53 ./cmd/php53
./dist/php53 examples/hello.php Alice
./dist/php53 examples/features.php
./dist/php53 -r 'echo "Hello from Go\n";'
./dist/php53 -l examples/features.php
```

The interpreter accepts a filename, `run filename`, `-r` followed by code without
PHP tags, or `-` to read a source file from stdin. Normal files use `<?php ... ?>`
tags; text outside tags is emitted as HTML. Short tags and `<?= ... ?>` are enabled.
Arguments after the filename become `$argv`; `$argc` is also available.
`--max-steps N` bounds the bytecode instruction count for interpreted programs.
This does not impose a wall-clock or memory limit on built-in functions.

## Interactive shell

```sh
./dist/php53 repl
./dist/php53 -a
./dist/php53 repl --preload startup.php
```

Enter PHP without `<?php` tags. End statements with a semicolon; open blocks,
parentheses, strings, and comments continue onto following lines. Use `echo`,
`print_r`, or `var_dump` to display values:

```php
$x = 40;
$x += 2;
echo $x, "\n";
import "go/strings";
echo strings::ToUpper("hello"), "\n";
```

Variables, functions, closures, constants, namespaces, and Go imports persist
between entries. Earlier statements are never replayed. A compile error leaves
the session unchanged; runtime side effects before an error remain visible.
`:help` lists commands and help topics. Enter it on its own line, including at the
multiline `... >` prompt: unfinished PHP stays intact and you can continue editing
afterward. Use `:help channels` for a topic or `:help strlen` for a function's
parameters (no quotes or semicolon). Help commands are excluded from PHP exports.
`:vars` lists all current top-level variables, including built-in variables, in
name order with their types and values. It works during multiline input without
executing pending PHP, and is excluded from exported PHP files.
`:cancel` discards an unfinished entry, `:reset` creates a
fresh session, and `:quit` exits. `exit(7);` exits with that status. Ctrl-D ends
input on an empty line. Ctrl+C interrupts the current command and returns to a usable prompt. Piped input suppresses prompts. There is
no line-editing/history dependency; arrow keys provide editing and history navigation.
Each entry is limited to 1 MiB of input. The REPL has no instruction or call-depth cap.

GoPHPnik automatically makes existing top-level variables available for reading
and writing inside functions, closures and struct methods. This is a custom
language extension, enabled in scripts and the REPL:

```php
$count = 10;
function increment_count() { $count++; return $count; }
echo increment_count(); // 11; top-level $count is also 11
```

Parameters and explicit `use(...)` captures take precedence over globals. A new
name first assigned inside a function stays local; `global $name;` can explicitly
create or select a global. Once resolved, a binding remains local or global for
that call, even through `unset`. Enclosing function locals still need `use(...)`
in closures. Goroutines access their own snapshot of globals, so worker changes
do not change the parent session. `:vars` shows completed session state, not locals
of a function that has returned or variables in unfinished input.

Save named functions across runs with `storeFunction()`:

```php
function greet($name = "world") { return "hello " . $name; }
storeFunction("greet");            // save or replace greet
storeFunction("hello", "greet");   // save greet's definition under hello
unstoreFunction("greet");          // true if removed; false if absent
```

The default database is `~/.gophpnik/functions.db`. Every new REPL session, script,
HTTP request and native compiled application loads its saved functions before
executing PHP, including before a REPL preload file. `:reset` reloads the store.
Local definitions take precedence over stored definitions. A saved function can
be redefined and saved again in the REPL. Saves replace the stored definition
atomically; existing sessions retain their current functions until reset or
restart. Saving under another name takes effect at the next initialization;
removing a saved function does not unload the current session's copy.

Names are case-insensitive; supply fully qualified names for namespaced functions.
Sources must be named PHP functions, and destinations cannot replace built-ins.
Defaults, nested anonymous functions and required Go imports are stored. Globals,
constants, struct definitions and other named functions must be supplied by the
new program; named helper functions can be saved separately. Direct recursive
calls follow a saved alias; string literals used as callback names are unchanged.
Autoload never executes top-level statements from the original program.

Set `GOPHPNIK_FUNCTION_DB` to another database path, or to `off` to disable storage
and autoload (including recovery from a corrupt store). Without a home directory,
autoload is skipped unless an explicit path is configured. New database files
use mode `0600`, and their new parent directories use `0700`. Each operation closes
the database immediately so other sessions/processes can access it. I/O and
invalid-definition errors are reported. Stored bytecode must match the runtime's
bytecode version; re-save definitions after an incompatible bytecode change.
Use `:help stored-functions` or `help("storeFunction")` for details.

Use `clear();` or `:clear` to clear the visible terminal screen and move the cursor
to the top left. Variables, functions, history, and the export transcript remain
available. This uses ANSI escape sequences, which also appear in redirected
output. `help("clear")` describes the function.

Pass `--preload startup.php` after `repl` or `-a` to execute a PHP file once before
the first prompt. For example, create `startup.php` containing:

```php
<?php
import "go/strings";
$name = "world";
function greet($name) { return strings::ToUpper("hello " . $name); }
```

Then run `./dist/php53 repl --preload startup.php` and enter `echo greet($name);`.
Startup variables, functions, constants, namespaces, and Go imports persist in
the session. Use normal PHP opening tags in the startup file. Relative paths
use the directory where you launched the REPL; `__DIR__` and `__FILE__` inside
the startup file refer to that file. Startup errors stop the launch, and
`exit()` exits with its supplied status.

Set `PHP53_REPL_PRELOAD=/absolute/path/startup.php` to use the same file on every
launch. An explicit `--preload` overrides it; `--preload=` disables it for one
launch. `:reset` clears the session without reloading the file. Startup code is
not added to command history or Ctrl+O exports; exported commands that depend
on it still need those definitions.

Press **Ctrl+O** to export all PHP input from this REPL invocation. At the filename
prompt, enter a path such as `session.php` and press Enter; a blank filename
cancels. `.php` is appended if needed. Existing files are never overwritten;
choose a new filename. You can also type `:save session.php` or `:save` to prompt.

The file starts with `<?php` and contains PHP input in order, without REPL
commands, prompts, filenames, or output. Saving does not execute any code or
clear the session, and a partially typed line remains editable afterward.
The export includes failed, unfinished, and cancelled entries, and survives
`:reset`; edit these entries before running the exported file if necessary.
Go imports still require this interpreter. Enter PHP without opening/closing tags.

Ctrl+O uses terminal support on Linux, macOS, the BSDs, and modern Windows
consoles. Other platforms or terminals that intercept the shortcut can use
`:save`. Up/Down recall command history; returning Down past the newest entry
restores your current draft and cursor position. Left/Right move the cursor;
typing inserts at that position. Backspace, Delete, Home/End, Ctrl-A/Ctrl-E,
Ctrl-U (clear line), and Ctrl-K (delete to end) are supported. Long input scrolls
horizontally. Ctrl+O preserves the line and cursor while prompting for a filename.
Terminal settings are restored when the REPL exits.

History is appended after each submitted line and loaded on the next interactive
launch. The default file is `php53/repl-history.jsonl` inside the user configuration
directory (`$XDG_CONFIG_HOME`, or `~/.config` on Linux; the corresponding system
configuration directory on macOS/Windows). Set `PHP53_HISTORY_FILE` to override
its location. New files use mode 0600 and new directories mode 0700 where supported.
PHP input and REPL commands are retained, except blank lines and `:quit`/`:exit`;
filename-prompt responses are excluded. Recalled commands execute when you press
Enter. Piped input does not write persistent history. Ctrl+O exports PHP input
from the current invocation; recalled commands join that export when submitted.

This runtime also supports `explode("", $text)` as an explicit extension:
an empty delimiter splits the string into UTF-8 characters (code points), for
example `explode("", "limbo")` returns `array("l", "i", "m", "b", "o")`.
An empty input returns an empty array. A positive limit keeps the remainder in
the last element, zero acts as one, and negative limits drop trailing characters.
Invalid UTF-8 bytes remain individual bytes. This behavior differs from PHP 5.3.

## Persistent inactivity timeout

No inactivity limit is enabled by default. Configure the interactive REPL with:

```php
timeoutProcess("sound", 60000);   // ring after each idle minute
timeoutProcess("exit", 300000);  // close after five idle minutes
timeoutProcess("poweroff", 300000); // close, then request Linux root poweroff
timeoutProcess("off", 0);        // disable and remember this choice
```

Each call replaces the previous setting and starts a fresh interval. Any type
with `0` milliseconds disables the timer. Keyboard activity in the prompt,
multiline input, save dialogs, GMan and BoltDB viewer resets it; PHP output and
background work do not. `sound` repeats while idle. `exit` closes with status
124 and cancels session workers; unsaved editor changes are not saved. Exit is
cooperative, so an already blocking host call may delay it. `poweroff` restores
the terminal before requesting shutdown, only on Linux as root; other platforms
or accounts exit GoPHPnik without shutting down the host. It never prompts for sudo.

The setting is JSON in bucket `gophpnik.settings.v1`, key `timeoutProcess`, in
`~/.gophpnik/functions.db` (or `GOPHPNIK_FUNCTION_DB`). It is loaded on each REPL
startup; absent settings impose no limit. Scripts, workers and web requests can
save this setting, but only interactive REPL sessions enforce inactivity. Other
already-running sessions retain their policy until configured or restarted.
Database errors leave the current policy unchanged. See `:help process-timeout`.

To disable a saved short timeout before entering the REPL:

```bash
php53 -r 'timeoutProcess("off", 0);'
```

## Built-in development server

```sh
./dist/php53 -S 127.0.0.1:8000 -t examples/public
# Equivalent:
./dist/php53 serve -addr 127.0.0.1:8000 -t examples/public

curl 'http://127.0.0.1:8000/?name=Go'
# {"message":"HELLO, GO","method":"GET","runtime":"cli-server"}

# Optional router, executed for every request:
./dist/php53 -S 127.0.0.1:8000 -t examples/public examples/router.php
```

`serve` defaults to `127.0.0.1:8000` and the current directory. The document root
and optional router path are resolved relative to the starting directory. Use
`-max-steps N` before the router filename to change the per-script instruction
limit (default one million; zero disables this limit). Stop the server with Ctrl-C.
The server needs a platform with TCP listeners; browser/WASM hosts do not provide
an ordinary listening socket.

The server executes `.php`, `.php5`, and `.phtml` files with a fresh VM per request,
including Go imports. Scripts are read and compiled for each request, so edits
are picked up without restarting the server. Directory requests use `index.php`, `index.html`, or
`index.htm`. `/script.php/extra` sets `PATH_INFO`; missing paths can use the closest
ancestor `index.php` as a front controller. A router returning exactly `false`
falls through to normal file handling; other returns finish the response. The
router's buffered output, headers, and PHP state are discarded on fallthrough.

- `$_GET`, URL-encoded `$_POST`, `$_COOKIE`, and common `$_SERVER` fields are
  populated. Bracketed form keys support nested arrays and `[]` append syntax;
  repeated scalar keys use the last value. `$_REQUEST` combines GET then POST.
- `file_get_contents("php://input")` returns the raw request body. Ordinary PHP
  filesystem built-ins resolve relative paths against the executing script's
  directory; direct Go APIs retain their normal process-directory semantics.
- `header`, `header_remove`, `headers_list`, `setcookie`, and `http_response_code`
  control responses. `http_response_code` is an added convenience beyond PHP 5.3.
  Final status codes are restricted to 200–599. `PHP_SAPI` and `php_sapi_name()`
  report `cli-server` during requests.
- Responses are buffered, so headers may be changed after `echo` and
  `headers_sent()` returns false. HEAD requests execute PHP but omit the body.
  Static files support HEAD and byte ranges. The HTTP server owns response framing.
- Compile/runtime failures return HTTP 500 and log details to stderr; PHP source
  and partial output are never sent as an error-page fallback. Static directory
  listings, dot paths, `.inc`/`.phps` files, traversal, and symlinks outside the
  document root are blocked.

This is a development server with the existing PHP language subset. It does not
implement sessions, multipart file uploads, CGI/FPM, TLS configuration, or streaming
output. Multipart POST requests return 415. Request and PHP-response bodies are
limited to 8 MiB; parsed forms to 1,000 fields and 16 levels of nesting. Script
execution has a ten-second context deadline, checked between VM instructions;
a blocking Go function cannot be forcibly interrupted. PHP globals are isolated
per request, while Go APIs that change process state (such as `os::Chdir`) affect
the process. The server is not a PHP sandbox or a hardened production host.

## Compile to an executable

```sh
./dist/php53 compile -o dist/hello examples/hello.php
./dist/hello Alice

./dist/php53 compile -target linux/arm64 -o dist/hello-arm64 examples/hello.php
./dist/php53 compile -target windows/amd64 -o dist/hello.exe examples/hello.php
./dist/php53 compile -emit-bytecode -o dist/features.phpbc examples/features.php
```

Put flags before the filename. Compilation parses PHP and emits stack-machine
bytecode, then invokes the local Go compiler to link that bytecode with the Go VM.
The resulting executable contains its program and runtime. It does **not** parse
PHP at startup and does **not** launch PHP as a subprocess. This is bytecode plus
a native VM, not direct PHP-to-machine-code optimization or a JIT.

The native builder embeds the runtime's Go source in the CLI, so a prebuilt CLI
can compile applications without this checkout, provided Go is available on PATH.
Compilation is offline and uses `CGO_ENABLED=0`. Source filenames in diagnostics
and `__FILE__` retain their compile-time paths. Runtime file accesses still refer
to the current machine; external assets are not automatically bundled.

The JSON bytecode output is an internal, versioned format, not Zend bytecode.
It can be loaded by `php.Decode` and executed by `php.Run` inside this Go module;
the CLI executes PHP source, not `.phpbc` files. Byte strings in bytecode constants
are base64 encoded to preserve non-UTF-8 data.

## Go standard library imports

The interpreter and compiled applications remain entirely Go: no Zend, PHP
installation or cgo is required. Vendored Go modules provide WebSocket and BoltDB
support; Go standard-library imports use explicit bindings. The
engine implements PHP semantics; Go libraries provide functionality through
explicit bindings. Importing a Go library does not implement missing PHP language
features or make its behavior identical to the corresponding PHP extension.

```php
<?php
import "go/strings";
import "go/strconv";
import "go/crypto/sha256" as sha;
import "go/encoding/hex";

echo strings::ToUpper("hello"), "\n";
$result = strconv::ParseInt("ff", 16, 64);
if ($result[1] === null) {
    echo $result[0], "\n"; // 255
}
echo hex::EncodeToString(sha::Sum256("abc")), "\n";
```

```sh
./dist/php53 examples/go-imports.php
./dist/php53 compile -o dist/go-example examples/go-imports.php
./dist/go-example
./dist/php53 go-packages
./dist/php53 go-packages go/strings
```

`import "go/package";` is a **GoPHPnik extension**, not PHP 5.3 syntax. Use concrete
paths, such as `go/encoding/json`; wildcard imports are not supported. The default
alias is the last path component, with optional `as alias`. Imports must be at
file top level, are scoped to the current PHP namespace, and are visible inside
functions and closures in that namespace. Aliases and Go export names are case
sensitive. `alias::Function(...)` calls a binding; `alias::Constant` reads a constant.

These 14 packages expose selected functions, constants, and types, not every Go API:

| Import path | Available operations include |
| --- | --- |
| `go/strings`, `go/bytes` | Searching, splitting, joining, replacement, case conversion |
| `go/strconv` | Parsing, formatting, quoting, append functions |
| `go/math` | Numeric functions and constants such as `Pi` |
| `go/fmt` | `Sprintf`, `Sprint`, `Sprintln` |
| `go/path`, `go/path/filepath` | Path manipulation and matching; filesystem paths follow the target OS |
| `go/encoding/hex` | Binary-to-hex conversion |
| `go/encoding/base64` | Standard and raw URL base64 conversion |
| `go/encoding/json` | `Valid`, `Marshal`, `MarshalIndent`, custom `Decode` adapter |
| `go/crypto/sha256` | `Sum256`, `Sum224`, size constants |
| `go/regexp` | `Match`, `MatchString`, `QuoteMeta`; Go regular-expression syntax |
| `go/os` | File reads/writes, directories, environment, process IDs |
| `go/image` | `Point`, `Rectangle` constructors, `Pt`, `Rect`, and supported methods |

`go-packages go/package` prints the exact supported exports and Go signatures.
The base64 binding's `EncodeToString`, `DecodeString`, `EncodedLen`, and
`DecodedLen` wrap `base64.StdEncoding` methods; `RawURLEncodeToString` and
`RawURLDecodeString` wrap `base64.RawURLEncoding`. JSON `Decode([]byte)` adapts
`json.Unmarshal` to return `(any, error)`, with JSON numbers represented as floats.

Calls follow Go behavior and explicit conversion rules:

- PHP booleans and strings match Go booleans and strings. Integers must fit the
  target Go integer type; a Go `int` follows the target architecture's width.
  Floats accept PHP integers or floats. Numeric strings are not implicitly cast.
- PHP binary strings represent `[]byte` and `[N]byte`. Other slices and arrays
  use PHP arrays with consecutive integer keys starting at zero, in that order.
  Go functions receive copies; mutations never silently alter PHP variables.
- Go maps with string keys map to PHP associative arrays. Returned map keys are
  sorted for deterministic ordering, then undergo PHP's normal key conversion.
- For Go `any`, scalars preserve their type; lists become `[]any`, associative
  arrays become `map[string]any`, and null becomes nil. Empty PHP arrays become
  empty lists. Null also represents nil slice/map inputs. Returned nil slices
  and maps become empty arrays (`[]byte` becomes an empty binary string).
- Zero return values become null; one becomes a PHP value; multiple become an
  indexed PHP array in declaration order. An `error` becomes null on success or
  its message string on failure. Check it explicitly; it is not a PHP exception.
- Unsupported types, wrong arguments, overflow, and Go panics produce runtime
  errors with the PHP source location. Data structs and their methods are supported
  as described below. Resource objects, other pointers, callbacks, and channels
  need custom adapters. PHP functions can run in goroutines
  using the built-in `go_spawn()` / `go_await()` API below.

The CLI and native applications statically include all registered bindings, so
autoloaded functions can use Go packages absent from the main script's imports.
There is no dynamic Go package loader or implicit download. Bytecode version 5
distinguishes function-name operands so persisted aliases preserve direct recursion;
versions 1 through 4 remain readable, but must be recompiled before saving functions.

### PHP-defined structs and methods

`struct` is an extension of this interpreter, not standard PHP 5.3 syntax.
Define types directly in a PHP script, REPL entry, or REPL startup file:

```php
struct Person {
    string $Name;
    int $Age = 20;

    function __construct($name) { $this->Name = $name; }
    function greet($prefix = "Hello ") { return $prefix . $this->Name; }
    function birthday() { return ++$this->Age; }
}

$p = new Person("Alice");
echo $p->greet();       // Hello Alice
echo $p->birthday();    // 21
help($p);              // fields and method signatures
help(array($p, "greet"));

$task = go_spawn(array($p, "birthday"));
echo go_await($task);   // 22
echo $p->Age;          // 21: the worker received a copy
```

Fields support `int`, `float`, `bool`, `string`, `array`, `mixed`, and named PHP
struct types. An untyped `$field` is `mixed`. Scalars default to zero, false, or
an empty string; arrays default to empty arrays; mixed fields and named struct
references default to null. A named reference accepts null or an object of that
type. Field defaults must be literals or literal arrays. Assignments enforce
types without string-to-number coercion; `float` fields also accept integers.
Unknown fields and methods produce runtime errors. Nested field and array
element updates work. Fields cannot be removed with `unset()`.

Definitions must be at file top level and are available before their declaration.
Namespaced types work, for example `new \Demo\Person()`. Type and method names
are case-insensitive; field names are case-sensitive. Definitions persist across
REPL entries until `:reset`. All fields and methods are public; the optional
`public` keyword is accepted. There is no inheritance, private/protected/static
member support, or dynamic field creation. Method parameters use ordinary PHP
function syntax, including default values; parameter/return type annotations
are not supported. `$this` refers to the receiver and cannot be reassigned.
Closures inside methods can explicitly capture it with `use ($this)`.

`new Type(...)` calls `__construct()` when present; otherwise it accepts zero
arguments. Method bodies can call PHP functions, other methods, and imported Go
bindings. `array($object, "method")` works with `call_user_func()`,
`call_user_func_array()`, `go_spawn()`, and `help()` for both PHP and Go structs.
Assignments and PHP function calls share object identity. Goroutines snapshot
objects, arrays, and closure captures, preserving PHP object aliases and cycles
within each snapshot. Each `go_await()` returns a fresh result snapshot.
`gettype()` returns `object`. Display functions handle cycles with a depth
limit; `json_encode()` returns false on cycles or nesting deeper than 64.

PHP-defined structs are VM objects, not newly generated Go types. They cannot
be passed directly to Go functions expecting a Go struct; pass a field array or
construct the matching Go struct instead. They work in standalone compiled PHP
executables without a PHP/Zend dependency. See `examples/php-structs.php`.

### Go structs

```php
import "go/image";
$p = image::Point(array("X" => 10, "Y" => 20));
$p->X = 30;
$q = $p->Add(image::Pt(5, 2));
echo $q->X, ":", $q->Y; // 35:22

$r = image::Rectangle(array("Min" => $p, "Max" => image::Pt(100, 100)));
$r->Min->X = 5;
echo $r->Dx(); // 95
help($p);
help("go/image::Rectangle");
```

Constructors accept zero arguments for the Go zero value, or one associative
array of fields. Omitted fields are zero-valued; unknown names, wrong types,
and integer overflow are rejected. Nested structs accept objects of the same
Go type or associative field arrays. Fields and methods use literal,
case-sensitive names: `$p->X`, `$p->X = 1`, `$p->X++`, `$p->Add($other)`.
Exported value and pointer receiver methods with supported signatures work;
pointer receiver mutations update the object. Go panics become runtime errors.
`unset()` on fields, dynamic property names, and PHP `new`/class declarations
are not supported.

Assignment and PHP function arguments share object identity: `$q = $p` refers
to the same object. Nested struct fields are live views; slice/map reads produce
PHP copies, while assignments such as `$s->Values["key"] = 3` write back to the
field. Methods on struct values extracted from slice/map copies affect those
copies; assign the result back when needed. Go value arguments and Go results
are deep snapshots. A Go `*Struct` argument accepts a matching object (or null)
and can mutate it; other pointer types need wrappers. Structs passed through
`any` are copied Go struct values.

`go_spawn()` copies structs, including nested slices/maps, into the worker;
each `go_await()` returns an independent result snapshot. Use a closure to call
a struct method in a worker. `gettype()` reports `object`; `print_r()`,
`var_dump()`, `json_encode()`, and `help()` recognize structs. JSON encoding
uses Go's exported fields and JSON tags. Object equality compares identity.

Supported structs contain only exported scalar fields, nested data structs,
arrays/slices, and maps with string keys. Private fields, pointer/interface/
function/channel fields, and recursive schemas require custom wrappers. This
excludes resource types and types such as `time.Time` with private state.
Custom Go types must be compiled into a binding; PHP cannot declare a Go type
at runtime. See `examples/structs.php` for a runnable example.

### Custom Go integration

Add `internal/php/gopkg_custom.go`, register supported function signatures in
`init`, and rebuild the CLI. For example:

```go
package php

import "strings"

func init() {
    RegisterGoPackage("go/custom", "gopkg_custom.go", map[string]any{
        "Slug": func(s string) string {
            return strings.Join(strings.Fields(strings.ToLower(s)), "-")
        },
    })
}
```

Then PHP can use `import "go/custom"; echo custom::Slug("Hello Go");`. The native
builder embeds and copies this file when imported. Keep adapter helpers in the
same file (or shared runtime files); independently selected `gopkg_*.go` files
must not depend on one another. For custom third-party dependencies, update go.mod/go.sum, run `go mod vendor`,
and rebuild the interpreter. The offline native builder embeds the module files,
vendor directory, and runtime source. Adapt resource APIs to
supported value signatures. The registration function validates signatures at startup.

To expose a custom struct, put its Go declaration, methods, and registration in
the same adapter file. Register a `reflect.Type` as its constructor:

```go
package php

import "reflect"

type Counter struct { Value int }
func (c *Counter) Add(n int) int { c.Value += n; return c.Value }

func init() {
    RegisterGoPackage("go/counter", "gopkg_counter.go", map[string]any{
        "Counter": reflect.TypeOf(Counter{}),
    })
}
```

After rebuilding, use `import "go/counter"; $c = counter::Counter();
echo $c->Add(5);`. `go/counter` is an example custom binding, not preinstalled.

The bindings run with the application's normal OS access. Instruction limits
and cancellation are checked between VM instructions; they do not interrupt a
Go function while it is running.

## Cross-platform binaries

```sh
python3 scripts/build_all.py
python3 scripts/build_all.py --targets linux/amd64,linux/arm64,windows/amd64
python3 scripts/build_all.py --resume --jobs 1
python3 scripts/build_all.py --source examples/features.php --out dist/features
python3 scripts/verify_release.py dist
python3 scripts/package_release.py dist
```

The script obtains the target matrix from `go tool dist list`, attempts each
OS/architecture combination, and writes:

- `dist/php53-OS-ARCH` (with `.exe` or `.wasm` where appropriate).
- `dist/manifest.json`, including target, build status, size, checksum, and log.
- `dist/SHA256SUMS` and per-target logs under `dist/logs/`.

`package_release.py` creates `php53-source.tar.gz`, `php53-all-targets.tar.gz`,
and `ARCHIVE_SHA256SUMS` after checking the source fingerprint and binary hashes.
The full archive includes source, binaries, the manifest, and available test reports.

`--source` builds the specified PHP application's executable for the same matrix.
Use a separate output directory for application builds. `--strict` fails if any
target is unavailable; ordinary mode fails on unexpected build errors while
reporting SDK-dependent targets separately.

“All architectures” means the CPU architectures supported by the installed Go
toolchain. It does not include CPUs that Go cannot target. Go's default CPU
feature levels are used; ARM generations and MIPS float ABIs are not separate
matrix entries. Android and iOS targets that require external linking need their
platform SDKs and a different build configuration; the script records these as
`sdk_required` instead of emitting a misleading artifact. WebAssembly outputs
require a compatible JavaScript or WASI host. Cross-compilation success does not
mean execution was tested on that operating system or CPU.

The script uses a private `.build-cache/` and prunes it between targets when it
exceeds its size limit. `--resume` checks the source fingerprint, toolchain, and
artifact checksums before reusing a build; `--jobs 1` reduces peak memory use. It never removes the user's global Go cache.

## Implemented language

- Null, booleans, signed 64-bit integers, floating-point numbers, byte strings,
  ordered associative arrays, and closures.
- Variables, nested array indexing and appends, assignment and compound
  assignment, prefix/postfix increment, `unset`, `isset`, and `empty`.
- Arithmetic, concatenation, comparisons, strict equality, bitwise operators,
  short-circuit boolean operators, casts, and ordinary/shorthand ternaries.
- PHP 5-style concatenation precedence, left-associative ternaries, and key
  examples of PHP 5 loose comparisons, including `0 == 'word'`.
- `echo`, `print`, `if`/`elseif`/`else`, `while`, `do`, `for`, `foreach` by value,
  `switch` fallthrough, and multi-level `break`/`continue`.
- Top-level functions, recursion, default arguments, returns, global variables,
  variable function calls, and anonymous functions with captures by value.
- Semicolon-style namespace declarations, namespaced functions/constants,
  `const`, and common magic constants.
- Single-quoted and double-quoted strings, common escapes including hex/octal,
  `$variable` and `{$variable}` interpolation, and mixed HTML/PHP templates.

Arrays are copied on assignment, argument passing, and closure capture. This
implementation uses eager copying rather than Zend's copy-on-write machinery.

Run `php53 builtins` for the function list. The built-in library includes common
string and array operations, formatting, scalar conversions, numeric functions,
JSON, MD5/SHA-1, base64, constants, callbacks, CLI argument introspection, date/time,
environment lookup, basic local file reads/writes, and directory listing.

`scandir($directory, $sorting_order = 0)` returns entry names including `.` and
`..`. Zero sorts ascending; any nonzero value sorts descending, matching PHP
5.3. Relative paths use the script working directory. Unreadable, missing, empty,
or non-directory paths return false. Stream contexts are not implemented.
Use `print_r(scandir("."));` to list the current directory.

## Compatibility limits

- No PHP classes, objects other than PHP/Go structs, closures and opaque GoTask handles, interfaces, inheritance, visibility,
  static members, traits, reflection, or autoloading.
- No references, reference parameters/captures, `foreach` by reference, variable
  variables, function-local static variables, or conditional/nested named functions.
- No `include`/`require`, `eval`, exceptions, `goto`, alternative control-structure
  syntax, heredoc/nowdoc, namespace imports, or bracketed namespaces.
- No PHP extension ABI, database drivers, networking extensions, sessions,
  PHP output-buffer functions, resources, PHP configuration files, or CGI/FPM.
  The built-in development server provides the limited HTTP integration above.
- Namespace resolution and string interpolation implement a restricted subset.
  Complex interpolated array/property expressions are not supported.
- Integers are 64-bit on every target, including 32-bit hosts. This differs from
  platform-dependent PHP 5.3 integer sizes. Not all overflow, comparison,
  numeric-string, string-increment, warning, or locale edge cases match Zend.
- Undefined variables/array keys evaluate to null without PHP notices. Undefined
  constants and division by zero are fatal errors here. Errors include source
  location but are not PHP's full error-reporting model.
- Function parameter type hints and references are not supported. Some syntax
  accepted by this parser is more permissive than PHP 5.3; it is not a strict
  PHP-version validator.
- Built-ins implement only the documented subset of arguments in the source.
  JSON decoding requires `json_decode($text, true)`; object decoding and JSON
  flags are rejected. Date format coverage and namespace resolution are partial.
  Mutating array built-ins that require reference arguments are absent.
- Scripts and HTTP requests default to 512 nested calls. The REPL has no
  interpreter-imposed call-depth or instruction cap (v0.10.1), including preload
  files and workers spawned from the REPL. Available memory and Go runtime stack
  capacity still bound recursion. Ctrl+C interrupts foreground execution and keeps the REPL session open.
  `range` is limited to 1,000,001 elements and `str_repeat` output to 64 MiB.
  Go embedders can set `Options.MaxCallDepth`: 0 uses 512, negative disables the
  cap, and positive values set a cap. These choices do not imply Zend behavior.

Unsupported constructs generally fail during compilation or at the call site.
The compatibility tests establish behavior for their fixtures, not full PHP 5.3
conformance. The project does not claim to pass the upstream PHP test suite.

## Goroutines, function discovery, and help

These are interpreter extensions, available in scripts, the REPL, the development
server, and standalone compiled applications. No Go import is required for them.

```php
$task = go_spawn(function($value) {
    return $value * 2;
}, 21);
echo go_await($task); // 42

function double_value($value) { return $value * 2; }
$other = go_spawn("double_value", 10);
echo go_await($other); // 20

print_r(get_all_functions());         // sorted implemented built-ins
print_r(get_all_functions("array"));  // case-insensitive substring filter
help("explode");                     // prints signature and description
$text = help("explode", false);       // returns text, prints nothing
help("double_value");                // declared parameter names/defaults
help(function($number) { return $number; });
help($task);                         // GoTask object documentation
```

`go_spawn($callable, ...$args)` accepts a function name, closure, or
`array($structObject, "method")`. It starts a real Go goroutine immediately and returns
an opaque task handle. It accepts a named PHP function, built-in, or closure.
Wrap imported Go calls in a PHP closure, for example:

```php
import "go/strings";
$task = go_spawn(function($value) {
    return strings::ToUpper($value);
}, "hello");
echo go_await($task);                  // HELLO
help("go/strings::ToUpper");           // imported Go type signature
```

Each worker receives a snapshot of the current functions, globals, constants,
closure captures, arguments, request body, working directory and response headers.
PHP arrays and closure captures are copied. Worker variable and header changes do
not modify the caller. Task handles retain their identity and can be passed to
other tasks. Files, process environment and custom Go adapter state are still
shared; adapters used concurrently must support concurrent calls. On native Go
platforms the scheduler can use multiple CPU cores; WebAssembly host constraints
still apply.

`go_await($task)` waits for completion and returns a copy of the result. Worker
stdout/stderr are buffered and delivered once to the first awaiter's streams.
Repeated awaits return copies without repeating output. A worker runtime error
or `exit()` becomes a caller runtime error on await. Nested spawn/await works.

Await every task whose result, output, or completion matters before its creating
script, parent task, or REPL session finishes. Unawaited tasks are cancelled at
that boundary and their buffered output is discarded. REPL tasks remain alive
between entries and after Ctrl+C; `:reset` and session exit cancel them. Cancellation is
cooperative at VM instruction checks and awaits; it cannot interrupt a blocking
Go adapter or filesystem call already in progress. The instruction limit applies
separately to each worker. Go embedders must call `Session.Close()` when finished.

### Tasks shared across HTTP requests

The built-in server keeps a shared task registry. A request can start a task,
return its ID, and finish while the task keeps running. Another request to the
same server can read that ID, including from another browser session.

```php
<?php
// start.php
$id = go_spawn_shared(function() {
    go_publish(array("progress" => 50));
    echo "Working...";
    // Do work here, then publish the latest state.
    go_publish(array("progress" => 100));
    return "Finished";
});
echo $id;
```

```php
<?php
// read.php
header("Content-Type: application/json");
echo json_encode(go_task_read($_GET["id"]));
```

`go_spawn_shared($callable, ...$args)` accepts the same callables and snapshots
as `go_spawn()`, including `array($struct, "method")`. It returns a random
48-character hexadecimal ID. The worker's lifetime belongs to the server;
request completion, disconnection, or the request's timeout does not cancel it.
The server's per-script instruction limit still applies separately to the worker.
Shutdown cancels workers cooperatively. A blocking Go adapter must return before
cancellation can complete.

`go_publish($data)` replaces the current worker's latest published data and
returns null. It is available inside a shared worker, including its called PHP
functions and methods. An ordinary nested `go_spawn()` does not inherit that
publication target; a nested `go_spawn_shared()` has its own ID and publication.

`go_task_read($id)` returns immediately with a snapshot:

| Key | Value |
| --- | --- |
| `id` | Task ID |
| `status` | `running`, `completed`, `failed`, or `cancelled` |
| `data` | Most recent `go_publish()` value, initially null |
| `output` | Captured stdout so far |
| `stderr` | Captured stderr so far |
| `result` | Return value after successful completion, otherwise null |
| `error` | Error text on failure/cancellation, otherwise null |

Unknown or expired IDs return `false`. Reads do not wait for completion or consume
output/results. Worker output never writes into its creating HTTP response.
Published values and results are independent data snapshots: scalars and arrays
are preserved, while PHP/Go structs become associative arrays of their fields.
Methods, closures, and task handles cannot be transferred as shared data. Cycles
and nesting beyond 64 levels are rejected. Each publication/result has a 1 MiB
storage budget including estimated container overhead. Each output stream is
limited to 1 MiB; overflowing it fails the worker and preserves the captured prefix.

Each server retains up to 128 tasks. Completed tasks expire after one hour;
expiration is checked on registry access. When full, starting a task evicts the
oldest completed task; if all 128 are running, spawning fails. Tasks and results
live in memory and disappear on process exit. Separate server processes, separate
CLI invocations, and separate REPL processes do not share a registry. IDs grant
read access to task contents; an HTTP application can enforce its own ownership
checks before calling `go_task_read()`.

CLI scripts and REPL sessions also support these functions, with a registry that
closes when the script/session ends (including REPL reset). Go embedders can share
one `php.NewSharedTasks()` through `php.Options.SharedTasks` across multiple
`Run` calls or sessions; the registry owner must call `Close()` when finished.
Closing an individual session does not close an externally supplied registry.

Try the runnable endpoints in `examples/shared-tasks/`:

```sh
./dist/php53 serve -t examples/shared-tasks
curl http://127.0.0.1:8000/start.php
curl 'http://127.0.0.1:8000/read.php?id=ID_FROM_START'
```

`get_all_functions([$filter])` returns a sorted array of implemented built-in names,
including these extensions. An omitted or empty filter returns all names;
matching ignores case. User-defined functions and imported Go exports are not
included. Unsupported PHP built-ins are not advertised.

`help($subject = null, $print = true)` prints help and returns null, or returns a string
when the second argument is false (zero is also accepted). Built-ins include
parameter names, types, optional arguments, and behavior. Named PHP functions and
closures show declared parameters and captures; their behavior cannot be inferred
from source documentation, which this parser does not retain. Default expressions
are never executed for help; nonliteral defaults display `<expression>`.

Pass a function name as a string, a closure value, a task handle, or the runtime
type names `"Closure"` / `"GoTask"`. Imported Go exports use the full spelling
`"go/package::Export"`; reflection supplies Go types, without original parameter
names or source comments. Ordinary PHP classes/objects are still unsupported;
unknown names and unsupported inputs produce a clear runtime error.

See [examples/goroutines.php](examples/goroutines.php) for a runnable example.

## Tests and structure

```sh
go test ./...
go vet ./...
# Unix PTY test, after building dist/php53:
python3 scripts/test_repl_export.py
python3 scripts/test_repl_editor.py
python3 scripts/test_runtime_extensions.py
go test ./internal/php -run '^$' -fuzz FuzzCompile -fuzztime=15s
PHP53_REFERENCE=/path/to/php-5.3.29 go test ./internal/php -run TestAgainstPHP53 -v
```

The native integration test compiles and launches a program with an empty PATH,
checks its output and exit status, and therefore verifies execution independently
of installed Go/PHP tools. Differential tests require an actual PHP 5.3 executable;
they deliberately reject newer PHP versions as a compatibility reference.

The development reference was built from the official PHP 5.3.29 release archive
(`https://museum.php.net/php5/php-5.3.29.tar.gz`, SHA-256
`57cf097de3d6c3152dda342f62b1b2e9c988f4cfe300ccfe3c11f3c207a0e317`).
With GCC and Make available, the following configuration builds the optional test
reference, outside this project:

```sh
CFLAGS='-O1 -fcommon' ./configure --disable-all --disable-cgi --without-pear --enable-cli --enable-json
make -j2
# sapi/cli/php is the resulting reference executable.
```

The reference is only a testing tool; it is not embedded in or required by any
Go interpreter or compiled application binary.

- `internal/php/lexer.go`, `parser.go`: source frontend.
- `internal/php/compiler.go`: bytecode generation and function metadata.
- `internal/php/value.go`, `vm.go`, `builtins.go`: dynamic values and execution.
- `build.go`: self-contained native builder.
- `cmd/php53/main.go`: CLI.
- `scripts/build_all.py`: cross-build matrix and release manifests.

Language references: [PHP 5.3 release features](https://www.php.net/releases/5_3_0.php),
[PHP operator precedence and its historical changes](https://www.php.net/manual/en/language.operators.precedence.php),
and the [PHP 5.3.29 source release](https://www.php.net/releases/5_3_29.php).


## Help topics

`help()` prints an alphabetized topic list. `help("topics", false)` or
`help(null, false)` returns that list. Topics include the supported PHP language,
variables, arrays, strings, control flow, functions, namespaces, math, JSON,
files, HTTP, REPL/history/preloads, compilation, Go imports, structs, goroutines,
shared tasks, channels, WebSockets, BoltDB, and function discovery.

```php
help();
help("php");
help("channels");
help("websockets");
help("boltdb");
$text = help("bolt_put", false);
```

Existing function, closure, struct, method, and imported-Go help remains available.
When a PHP function shadows a topic name, use `help("topic:channels")` to choose
the topic explicitly. Topics describe implemented behavior and its limitations.

## Go channels

Channels use native Go channels, with a shared handle and copied message payloads.
A zero capacity is unbuffered; positive capacities allow queued messages.

```php
$channel = go_channel();
$worker = go_spawn(function($channel) {
    go_channel_send($channel, array("message" => "hello"));
    go_channel_close($channel);
}, $channel);
$received = go_channel_receive($channel, 5000);
if ($received["ok"]) {
    echo $received["value"]["message"];
}
go_await($worker);
```

`go_channel_receive()` always returns `value`, `ok`, `closed`, and `timeout`.
This distinguishes a null/false message from closure or timeout. Closing drains
buffered messages before `closed` becomes true. Repeated closes are harmless;
sending to a closed channel raises an error. `go_channel_send()` returns true
on success and false on timeout. Send/receive accept a final timeout in milliseconds:
`-1` waits until cancellation (default), `0` polls, and positive values wait up to
that duration, capped at 86400000. `go_channel_len()` returns the queued count.

For separate HTTP requests in one server, both can open the same named channel:

```php
$queue = go_channel(32, "jobs");
go_channel_send($queue, "work", 1000); // producer request
// A different request: $queue = go_channel(32, "jobs");
// $message = go_channel_receive($queue, 1000);
```

The same name must use the same capacity. A registry supports 128 channels,
each with capacity 0..65536. Named channels remain registered after closing until
server/session shutdown; they do not reopen implicitly. Channels disappear on
restart. Registry shutdown closes channels and wakes blocked operations. Ordinary
request cancellation stops that request's waits without closing named channels.
Payloads follow shared-task data rules: scalars and arrays are copied, structs
become field arrays, and closures/live handles/cycles are rejected. Each message
has a 1 MiB storage budget and depth limit 64. Passing the channel handle itself
as a goroutine argument shares the channel; it does not copy its queue.

## WebSockets

Server endpoint, executed by the built-in server before any PHP output:

```php
<?php
$socket = websocket_accept();
while (($message = websocket_receive($socket)) !== false) {
    websocket_send($socket, $message["data"], $message["type"] == "binary");
}
websocket_close($socket);
```

Client code, usable from CLI, REPL, or HTTP scripts:

```php
$socket = websocket_connect("ws://127.0.0.1:8000/echo.php");
websocket_send($socket, "hello");
print_r(websocket_receive($socket, 5000));
websocket_close($socket);
```

`websocket_connect($url, $headers = array(), $timeout_ms = 10000)` supports `ws`
and `wss`; TLS certificate verification stays enabled. Request headers are an
associative array of strings. `websocket_send($socket, $data, $binary = false,
$timeout_ms = 30000)` returns true or raises an error. Text must be valid UTF-8;
binary messages preserve arbitrary bytes. `websocket_receive($socket,
$timeout_ms = -1)` returns `array("type" => "text"|"binary", "data" => string)`
or false after a normal peer close. Ping/pong and fragmentation are handled while
reading. Timeout/cancellation or a protocol/network error closes the connection
and raises an error. A receive timeout is not a polling mechanism.

Messages are capped at 1 MiB; each registry allows 128 open connections. Handles
retain identity across goroutines; access is synchronized for concurrent readers
and writers. An accepted connection lasts until its HTTP handler ends, and cannot
be detached into a shared task after that handler returns. Outbound sockets remain
open until explicitly closed or their registry shuts down. Close shared handles
only when their users are finished. Server shutdown closes accepted/outbound sockets
and cancels active WebSocket handlers.

Accepted upgrades bypass the ordinary 10-second HTTP execution timeout. The
instruction budget still applies; configure `serve -max-steps N` for long-lived
handlers (`0` disables that budget). Failed handshakes send an HTTP error; scripts
cannot upgrade after echo/print output. `headers_sent()` becomes true after an
upgrade. `websocket_accept()` is available only to the originating request, including
when a router handles it. Browsers must supply a matching Origin/Host; an absent
Origin is allowed for non-browser clients. There is no permissive-origin override.

The implementation uses vendored [Gorilla WebSocket 1.5.3](https://github.com/gorilla/websocket/tree/v1.5.3).
Try `php53 serve -t examples/services` and open `http://127.0.0.1:8000/` for an echo client.

## Embedded BoltDB

Bolt is a persistent file-backed key/value database with buckets. This runtime
embeds [bbolt 1.3.11](https://github.com/etcd-io/bbolt/tree/v1.3.11), retained from earlier releases. It uses Go code and OS file operations, without a
separate database process or C library.

```php
$db = bolt_open("app.db");
bolt_put($db, "users", "alice", json_encode(array("name" => "Alice")));
$user = json_decode(bolt_get($db, "users", "alice"), true);
print_r($user);
print_r(bolt_keys($db, "users"));
bolt_close($db);
```

Keys and values are byte strings; encode structured values explicitly. `bolt_get()`
returns false for a missing key/bucket, preserving an existing empty string.
`bolt_put()` creates the bucket if needed. `bolt_delete()` deletes a key;
`bolt_delete_bucket()` deletes a bucket and all its contents. `bolt_buckets()` lists
top-level buckets. `bolt_keys($db, $bucket, $prefix = "", $limit = 1000)` returns
byte-sorted keys matching the prefix. Limit is 1..10000. Listings are limited to
8 MiB, and bucket listings to 10000 names. Nested buckets are not exposed by this API.

Each operation runs in a transaction. Use `bolt_batch()` for multiple atomic writes:

```php
bolt_batch($db, array(
    array("op" => "put", "bucket" => "users", "key" => "a", "value" => "Alice"),
    array("op" => "delete", "bucket" => "users", "key" => "old")
));
```

Batch operations are `put`, `delete`, `create_bucket`, and `delete_bucket`; every
operation needs a string `bucket`. Put also needs string `key` and `value`; delete
needs a string `key`. An error rolls back the whole transaction. Batches allow
10000 operations and 8 MiB of combined input; individual values are limited to 8 MiB.

Same-path opens in a server/session registry reuse a shared handle. Goroutines and
HTTP requests can use it concurrently. Closing it waits for ongoing transactions
and closes it for every alias; a subsequent open returns a new handle. Remaining
handles close on server/session shutdown. Use explicit close when appropriate,
and avoid closing a handle still used by other requests. Up to 64 database files
can be open per registry. Files are created with mode 0600, subject to platform
semantics. OS file-lock acquisition waits at most one second. A different process
holding the file can cause an open timeout. Relative paths use the script working
directory. Keep database files outside the HTTP document root.

Bolt files persist across process restarts. Named channels and shared task state
do not. BoltDB is unavailable on js, wasip1, and plan9; other runtime features remain
available there. Native builds embed the vendor tree and license files and need no
module downloads. To update dependencies, run `go mod tidy` and `go mod vendor`
before rebuilding the interpreter and its release artifacts.

### Reading large files (v0.8.2)

`fopen`, `fgets`, `feof`, and `fclose` provide buffered reading of local regular
files without loading the whole file into memory:

```php
$f = fopen("large.txt", "rb");
if ($f === false) { die("Cannot open file\n"); }
while (($line = fgets($f)) !== false) {
    // Process this line. Avoid accumulating all lines in an array.
}
fclose($f);
```

`fgets` preserves LF/CRLF and returns the final line even without a newline.
There is no 64 KiB line limit. Memory usage follows the current line and a 32 KiB
read buffer. For bounded chunks, `fgets($f, 65537)` returns at most 65536 bytes;
this may split a long line or a UTF-8 character. Lengths of 1 or less return false.
`feof` becomes true only when a read encounters EOF. Prefer the strict false check
above so empty-looking lines and `"0"` are processed correctly.

Supported modes are `r`, `rb`, and `rt`; all preserve raw bytes. Write modes,
remote URLs, PHP stream wrappers, and non-regular files are unsupported by
`fopen`. Open failures, invalid handles, and repeated closes return false;
read I/O errors stop execution with a diagnostic. Paths use the VM working
directory, as other file functions do. Use `help("files")` or `help("fgets")`.

Handles persist across REPL entries and share one synchronized cursor when passed
to goroutines. Close them explicitly to release descriptors early. Remaining
handles close when their opening script, worker, or REPL session ends (including
reset). A detached worker should open its own file rather than keep a handle from
a completed HTTP request. Handles cannot be published as shared-task data or sent
through channels.

For lengthy jobs, use CLI execution, which defaults to unlimited instructions:

```sh
./php53-linux-386 run --max-steps 0 examples/read-lines.php large.txt
```

The REPL has no instruction or call-depth cap (v0.10.1). HTTP request limits still apply.

### Default Ctrl+O export location (v0.8.3)

The REPL reads optional configuration from `~/.gophpnik.json` at startup. For
immediate Ctrl+O exports, create that file with:

```json
{
  "repl": {
    "save_directory": "~/GoPHPnik/repl",
    "save_filename": "session-{timestamp}.php",
    "auto_save": true
  }
}
```

Ctrl+O now saves the transcript and current input without prompting. The current
line and cursor remain editable. `:save` uses the same settings; `:save /path/file.php`
always uses the explicit path. Missing configured directories are created with
mode 0700, and exports use mode 0600. Existing files are never overwritten.

Filename substitutions use the local time at each save:

| Placeholder | Example |
| --- | --- |
| `{date}` | `2026-11-27` |
| `{time}` | `15-04-05` |
| `{timestamp}` | `2026-11-27_15-04-05.123456789` |

Use `{timestamp}` for successive saves. A fixed name or a same-second `{date}` /
`{time}` name reports an error on collision, leaving the existing file intact.
The filename must not contain directory separators or unknown placeholders.
A `.php` suffix is added if omitted. `~` expands to the home directory; relative
`save_directory` values are also resolved against the home directory, independently
of the working directory.

Set `auto_save` to `false` to show the default path and prompt: Enter accepts it,
`:cancel` cancels, and typing another path overrides it. EOF cancels. If a `repl`
object is present, omitted fields default to `~/GoPHPnik/repl`,
`repl-{timestamp}.php`, and `auto_save: false`. With no configuration or no `repl`
object, the existing filename prompt remains, and blank input cancels.
Invalid JSON or unknown settings produce a startup error that names the config
file. Other commands do not read this REPL configuration. Restart the REPL after
editing the file. See `examples/gophpnik.json` for a ready-to-copy configuration.

The v0.8.3 release also includes `php53-darwin-arm64`, a standalone macOS Apple
Silicon executable. Run `chmod +x php53-darwin-arm64` and then
`./php53-darwin-arm64 repl`. It is cross-compiled on Linux; macOS execution has not
been tested in this environment.

### Network clients and Go imports (v0.9.0)

HTTP/HTTPS, TCP/UDP/Unix sockets, TLS, SSH and SFTP are built into the standalone
runtime. No external curl, ssh or sftp executable is needed. The networking Go
imports below are **GoPHPnik adapters**: they use PHP arrays, opaque handles and
millisecond options, rather than exposing the raw Go types and signatures.

| Import | Exports | Equivalent built-ins |
| --- | --- | --- |
| `go/net/http` | `Get`, `Request`, `Download` | `http_get`, `http_request`, `http_download` |
| `go/net` | `Dial`, `Listen`, `Accept`, `Read`, `Write`, `ReceiveFrom`, `SendTo`, `Address`, `Close` | `socket_connect`, `socket_listen`, `socket_accept`, `socket_read`, `socket_write`, `socket_receive_from`, `socket_send_to`, `socket_address`, `socket_close` |
| `go/crypto/tls` | `Dial`, `Listen` | `tls_connect`, `tls_listen` |
| `go/golang.org/x/crypto/ssh` | `Dial`, `Exec`, `Close` | `ssh_connect`, `ssh_exec`, `ssh_close` |
| `go/github.com/pkg/sftp` | `NewClient`, `ReadFile`, `WriteFile`, `Download`, `Upload`, `ReadDir`, `Stat`, `Mkdir`, `Remove`, `RemoveDirectory`, `Rename`, `Close` | `sftp_connect`, `sftp_read`, `sftp_write`, `sftp_download`, `sftp_upload`, `sftp_list`, `sftp_stat`, `sftp_mkdir`, `sftp_remove`, `sftp_rmdir`, `sftp_rename`, `sftp_close` |

Use `help("http-client")`, `help("sockets")`, `help("tls")`, `help("ssh")`,
`help("sftp")` or help on an individual builtin. After importing a package,
`help("go/net/http::Get")` describes its adapter. `get_all_functions("ssh")`
finds the SSH builtins. PHP `curl_*` and remote `file_get_contents()` wrappers
are not implemented; use the HTTP APIs below.

```php
import "go/net/http";
$r = http::Get("https://example.com/", array("timeout_ms" => 10000));
echo $r["status"], "\n", $r["body"];

$r = http::Request("POST", "https://your-api.example/items", array(
    "headers" => array("Content-Type" => "application/json"),
    "body" => json_encode(array("name" => "example"))
));
// Large response bodies can go directly to disk:
// $r = http::Download("https://your-server.example/data.bin", "data.bin");
```

HTTP responses have `status`, `headers`, `body` and `url`; header names are
lowercase and each header value is an array. Downloads return `bytes` instead
of `body`. HTTP 4xx/5xx remain ordinary responses; downloads require 2xx.
Headers accept strings or arrays of strings. Requests support a raw `body`,
`timeout_ms` (default 30000), `follow_redirects` (true), `max_redirects` (10),
and `max_bytes` (8 MiB for buffered responses, maximum 64 MiB). Downloads default
to a 1 GiB limit and allow up to 1 TiB. Failed downloads leave the original local
file intact; successful ones replace it using a temporary file with mode 0600.
Parent directories must exist. No persistent cookie jar is provided.
`proxy` overrides environment proxy configuration; an empty string disables it.
Authorization and Cookie headers are removed on cross-origin redirects.

TLS clients use verified system roots. `ca_file` adds trusted PEM certificates,
`server_name` overrides the expected certificate name, and `cert_file` plus
`key_file` enable a client certificate. Verification cannot be disabled. TLS
listeners require `cert_file` and `key_file`, negotiate TLS 1.2 or newer, and do
not require client certificates. Accepting a connection includes its TLS handshake.

```php
import "go/net";
$c = net::Dial("tcp", "127.0.0.1:9000");
net::Write($c, "hello\n");
echo net::Read($c, 4096);
net::Close($c);
```

Use `tcp`, `tcp4`, `tcp6`, `udp`, `udp4`, `udp6`, `unix`, `unixgram`, or
`unixpacket` where the OS supports them. Stream listeners use `socket_accept()`;
UDP/Unix datagram listeners use `socket_receive_from()` and `socket_send_to()`.
`socket_address()` returns `local` and `remote`, including dynamically allocated
ports. Stream reads can be short; an empty string means EOF. Datagram reads
return one message, may truncate it to the requested buffer size, and may validly
return empty data. Read/write buffers are limited to 64 MiB; OS datagram limits
also apply. See `examples/socket-echo.php` for a complete local example.

```php
import "go/golang.org/x/crypto/ssh";
import "go/github.com/pkg/sftp";
$c = ssh::Dial("server.example:22", "alice", array(
    "private_key_file" => "~/.ssh/id_ed25519"
));
$r = ssh::Exec($c, "uname -a");
echo $r["stdout"], $r["stderr"], $r["exit_status"];
$s = sftp::NewClient($c);
print_r(sftp::ReadDir($s, "."));
// sftp::Download($s, "remote.bin", "local.bin");
// sftp::Upload($s, "local.bin", "remote-copy.bin");
sftp::Close($s);
ssh::Close($c);
```

SSH authenticates using `password`, `private_key` (PEM text), or `private_key_file`;
encrypted keys also accept `passphrase`. Server keys must match `known_hosts`
(default `~/.ssh/known_hosts`) or an explicit `host_key_sha256` OpenSSH fingerprint
obtained independently from the server administrator. Unknown or changed keys fail.
SSH commands support `stdin`, `env` (if allowed by the server), `timeout_ms` and
`max_bytes` (8 MiB per output stream, at most 64 MiB). Results contain `stdout`,
`stderr`, and `exit_status`; nonzero remote exits are normal results. Commands
run using remote shell syntax without an interactive PTY. Shell terminals, SSH
agents, forwarding, and SSH server authentication callbacks are not exposed.

SFTP supports buffered reads/writes up to 64 MiB and streamed uploads/downloads
whose memory use does not grow with file size. Remote paths use SFTP semantics,
with no shell or tilde expansion. Upload/write creates or truncates remote files;
failure may leave a partial remote file. Use a temporary remote name followed by
rename when appropriate. Download replaces a local destination only after success.
Directory/stat results include `name`, `size`, `mode` (permission bits), `is_dir`
and `mtime` (Unix seconds). Directory listings return at most 10000 entries.

Close network handles explicitly. They retain identity across ordinary goroutine
snapshots and count toward a 128-handle registry limit. CLI runs and REPL sessions
own their registry; the built-in HTTP server shares a registry until shutdown.
Request handlers should close their connections. Handles cannot be published as
shared task data or sent through channels. Socket reads and writes serialize per
direction; SSH commands and SFTP operations serialize per SSH connection. Use
separate connections for independently executing workers.

Socket/SSH connection setup defaults to 10 seconds and operations to 30 seconds.
HTTP has its own overall request timeout; Go transport dial/handshake limits also
apply. Network timeouts accept positive milliseconds or `-1` for no operation deadline (maximum
86400000 milliseconds); cancellation of the VM still applies. Socket timeouts
close the socket/listener. SSH/SFTP operation cancellation or timeouts close the
SSH transport and all its SFTP channels, preventing reuse of a partial operation.
An SSH output limit breach also closes that transport. Ordinary HTTP request
execution limits and PHP VM instruction limits still apply independently.

The release vendors [Go SSH v0.59.0](https://pkg.go.dev/golang.org/x/crypto/ssh)
and [pkg/sftp v1.13.13](https://pkg.go.dev/github.com/pkg/sftp), with Go 1.26.11 as
the build toolchain. Building the CLI or compiling PHP to native code now requires
Go 1.26 or newer. The native builder uses the installed build toolchain when
available, otherwise Go on PATH; its dependencies remain vendored for offline
compilation. Executing a built binary requires neither Go nor PHP.

### LLM prompts, Bash and timestamped SSH results (v0.10.0)

All three calls return an ordered associative array whose first two fields are
`response` (a string) and `updated_at` (a 64-bit Unix timestamp in milliseconds,
measured locally when the call completes). Use the field names, or
`array_values($result)[0]` / `[1]` for positional access. These are completed
snapshots; they do not update in place or stream tokens/output.

```php
$r = llm_prompt("Explain goroutines in two sentences", array(
    "base_url" => "http://127.0.0.1:1234/v1",
    "model" => "your-model-identifier",
    "system" => "Be concise",
    "temperature" => 0.7,
    "max_tokens" => 256,
    "timeout_ms" => 120000
));
echo $r["response"], "\n", $r["updated_at"], "\n";

$local = bash_exec("printf hello; printf warning >&2; exit 7");
echo $local["response"];       // hello
print_r($local);               // also stderr, exit_status, stdout alias

$c = ssh_connect("host:22", "user", array(
    "private_key_file" => "~/.ssh/id_ed25519"
));
$remote = ssh_exec($c, "uname -a");
echo $remote["response"], "\n", $remote["updated_at"];
ssh_close($c);
```

`llm_prompt($prompt, $options)` uses the
[LM Studio-compatible chat-completions endpoint](https://lmstudio.ai/docs/developer/openai-compat):
POST `/v1/chat/completions`, `stream=false`, with optional system instructions and
one user message. `model` must identify a model served by your endpoint. The
base URL defaults to `http://127.0.0.1:1234/v1`; a bare server URL adds `/v1`.
Custom API prefixes are accepted as base URLs (omit `/chat/completions`).
Optional `api_key` sends a Bearer token. The returned text comes from
`choices[0].message.content`; server creation timestamps are not used.

Other options: `temperature` (0..2), `max_tokens` (positive integer),
`timeout_ms` (default 120000), `max_bytes` (default 8 MiB; maximum 64 MiB), and
HTTP transport options `ca_file`, `server_name`, `cert_file`, `key_file`, `proxy`.
TLS certificates are verified, redirects are rejected, and non-2xx/error/malformed
responses raise VM errors. An empty text answer is valid. There is no chat history,
SSE streaming, automatic model discovery, or tool execution in this helper.

`bash_exec($command, $options=array())` invokes installed Bash with
`--noprofile --norc -c`. Options: `stdin`, `env` (string map overriding inherited
variables), `cwd` (defaults to the VM working directory), `bash_path` (defaults
to `bash` found on PATH), `timeout_ms` (30000), and `max_bytes` (8 MiB per output
stream; maximum 64 MiB). Relative `cwd` paths resolve against the VM working
directory; `~/` expands to the host home directory. No PTY is allocated.
Host environment settings such as `BASH_ENV` still apply. Use single-quoted PHP
strings when a command contains Bash variables, so PHP does not expand them:

```php
$r = bash_exec('printf "%s" "$MESSAGE"', array(
    "env" => array("MESSAGE" => "hello from an environment variable")
));
```

Bash and `ssh_exec` (including `ssh::Exec`) both return five fields, in order:
`response`, `updated_at`, `stdout`, `stderr`, `exit_status`. `response` and
`stdout` contain the same standard output; diagnostics stay in `stderr`.
Nonzero command exit status is returned normally (Bash signal termination: -1).
Existing SSH options and host-key verification are unchanged. SSH clients that
expect exactly three result fields must account for the two new fields.

Timeouts use milliseconds; `-1` disables the operation timeout but still obeys
VM cancellation. Start/transport errors, timeout and output overflow raise VM
errors rather than returning partial success. Linux, macOS and BSD cancellation
kills Bash's process group, including ordinary pipelines; other systems stop
Bash directly. Children that deliberately detach into a new group are not
managed. SSH cancellation closes its connection and dependent SFTP sessions.
Bash commands run with the host user's permissions; use `stdin` or `env` to pass
untrusted data instead of inserting it into command syntax. Bash must be installed
separately; HTTP/LLM and SSH connections need no external curl or ssh executable.

Calls block until complete. To work in parallel:

```php
$task = go_spawn("bash_exec", "uname -a");
$result = go_await($task);

function ask_model($prompt, $options) {
    $result = llm_prompt($prompt, $options);
    go_publish($result);
    return $result;
}
$id = go_spawn_shared("ask_model", "Explain Go channels", array(
    "model" => "your-model-identifier"
));
// Another HTTP request to this same running server can read go_task_read($id).
```

Shared tasks/channels retain their existing 1 MiB serialized-data limits, even
if a command/LLM call allows a larger response. HTTP request timeouts also apply
to synchronous calls; use shared background tasks for slow model inference.
Use `help("llm")`, `help("bash")`, or `help("ssh_exec")` for built-in details.

Development note: the vendored Bubble Tea startup color probe is disabled so importing GMan does not read terminal input before the REPL starts. After `go mod vendor`, run `python3 scripts/patch_vendor.py`. Build and test using the vendored dependencies; see `vendor/README.gophpnik-patches.md`.
