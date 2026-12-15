package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/gorilla/websocket"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"php53/internal/php"
)

const requestLimit = 8 << 20

type devServer struct {
	socketContext context.Context
	cancelSockets context.CancelFunc
	tasks         *php.SharedTasks
	root, router  string
	maxSteps      uint64
	logger        *log.Logger
}

func serverCLI(ctx context.Context, args []string, phpStyle bool) int {
	address := "127.0.0.1:8000"
	if phpStyle {
		if len(args) == 0 {
			return cliError("-S requires host:port")
		}
		address = args[0]
		args = args[1:]
	}
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	addr := flags.String("addr", address, "HTTP listen address")
	root := flags.String("t", ".", "document root")
	max := flags.Uint64("max-steps", 1000000, "maximum VM instructions per script (0 = unlimited)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() > 1 {
		return cliError("usage: php53 serve [-addr host:port] [-t directory] [router.php]")
	}
	router := ""
	if flags.NArg() == 1 {
		router = flags.Arg(0)
	}
	handler, err := newDevServer(*root, router, *max, os.Stderr)
	if err != nil {
		return cliError(err)
	}
	defer handler.Close()
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		return cliError(err)
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 20}
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			handler.Close()
			shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			if err := server.Shutdown(shutdown); err != nil {
				_ = server.Close()
			}
		case <-done:
		}
	}()
	fmt.Fprintf(os.Stderr, "php53 development server: http://%s\nDocument root: %s\n", listener.Addr(), handler.root)
	err = server.Serve(listener)
	close(done)
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return cliError(err)
	}
	return 0
}
func newDevServer(root, router string, max uint64, logOut io.Writer) (*devServer, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		return nil, fmt.Errorf("document root is not a directory")
	}
	if router != "" {
		router, err = filepath.Abs(router)
		if err != nil {
			return nil, err
		}
		st, err = os.Stat(router)
		if err != nil {
			return nil, err
		}
		if !st.Mode().IsRegular() {
			return nil, fmt.Errorf("router must be a regular file")
		}
	}
	if logOut == nil {
		logOut = io.Discard
	}
	socketContext, cancelSockets := context.WithCancel(context.Background())
	return &devServer{socketContext: socketContext, cancelSockets: cancelSockets, tasks: php.NewSharedTasks(), root: root, router: router, maxSteps: max, logger: log.New(logOut, "php53: ", log.LstdFlags)}, nil
}
func (s *devServer) Close() { s.cancelSockets(); s.tasks.Close() }

func isPHP(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".php", ".php5", ".phtml":
		return true
	}
	return false
}
func (s *devServer) safeFile(relative string) (string, error) {
	name, err := filepath.EvalSymlinks(filepath.Join(s.root, filepath.FromSlash(relative)))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(s.root, name)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", os.ErrPermission
	}
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if strings.HasPrefix(part, ".") && part != "." {
			return "", os.ErrPermission
		}
	}
	return name, nil
}
func validURLPath(path string) bool {
	if strings.ContainsAny(path, "\x00\\:") {
		return false
	}
	for _, part := range strings.Split(path, "/") {
		if strings.HasPrefix(part, ".") {
			return false
		}
	}
	return true
}

// Resolve real scripts, directory indexes and /script.php/path-info. Missing
// routes may fall back to the closest ancestor index.php, like a front controller.
func (s *devServer) resolve(path string) (file, scriptName, pathInfo string, err error) {
	relative := strings.TrimPrefix(path, "/")
	file, err = s.safeFile(relative)
	if err == nil {
		var st os.FileInfo
		st, err = os.Stat(file)
		if err != nil {
			return
		}
		if st.IsDir() {
			for _, index := range []string{"index.php", "index.html", "index.htm"} {
				var candidate string
				candidate, err = s.safeFile(strings.TrimSuffix(relative, "/") + "/" + index)
				if err == nil {
					st, err = os.Stat(candidate)
					if err == nil && st.Mode().IsRegular() {
						return candidate, strings.TrimSuffix(path, "/") + "/" + index, "", nil
					}
				}
				if errors.Is(err, os.ErrPermission) {
					return "", "", "", err
				}
			}
			return "", "", "", os.ErrNotExist
		}
		if !st.Mode().IsRegular() {
			return "", "", "", os.ErrPermission
		}
		return file, path, "", nil
	}
	if errors.Is(err, os.ErrPermission) {
		return
	}
	parts := strings.Split(strings.Trim(relative, "/"), "/")
	for n := len(parts) - 1; n >= 0; n-- {
		prefix := strings.Join(parts[:n], "/")
		if n > 0 {
			candidate, e := s.safeFile(prefix)
			if errors.Is(e, os.ErrPermission) {
				return "", "", "", e
			}
			if e == nil && (isPHP(candidate) || isPHP(prefix)) {
				st, e := os.Stat(candidate)
				if e == nil && st.Mode().IsRegular() {
					return candidate, "/" + prefix, "/" + strings.Join(parts[n:], "/"), nil
				}
			}
		}
		candidate, e := s.safeFile(strings.TrimSuffix(prefix, "/") + "/index.php")
		if errors.Is(e, os.ErrPermission) {
			return "", "", "", e
		}
		if e == nil {
			st, e := os.Stat(candidate)
			if e == nil && st.Mode().IsRegular() {
				return candidate, "/" + strings.TrimPrefix(prefix+"/index.php", "/"), "/" + strings.Join(parts[n:], "/"), nil
			}
		}
	}
	return "", "", "", os.ErrNotExist
}
func (s *devServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if v := recover(); v != nil {
			s.logger.Printf("%s %s: panic: %v", r.Method, r.URL.Path, v)
			http.Error(w, "Internal Server Error", 500)
		}
	}()
	if !validURLPath(r.URL.Path) {
		http.Error(w, "Forbidden", 403)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, requestLimit)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "Request body too large", 413)
		} else {
			http.Error(w, "Bad Request", 400)
		}
		return
	}
	get, err := formValues(r.URL.RawQuery)
	if err != nil {
		http.Error(w, "Invalid query string", 400)
		return
	}
	post := php.NewArray()
	contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if r.Method == "POST" {
		if contentType == "multipart/form-data" {
			http.Error(w, "Multipart uploads are not implemented", 415)
			return
		}
		if contentType == "application/x-www-form-urlencoded" {
			post, err = formValues(string(body))
			if err != nil {
				http.Error(w, "Invalid form", 400)
				return
			}
		}
	}
	cookies := php.NewArray()
	for _, c := range r.Cookies() {
		value, e := url.QueryUnescape(c.Value)
		if e != nil {
			value = c.Value
		}
		cookies.A.Set(php.String(c.Name), php.String(value), false)
	}
	request := get.Clone()
	for _, entry := range post.A.Entries {
		request.A.Set(entry.Key, entry.Value.Clone(), false)
	}
	file, scriptName, pathInfo, pathErr := s.resolve(r.URL.Path)
	if pathErr != nil && !errors.Is(pathErr, os.ErrNotExist) {
		http.Error(w, "Forbidden", 403)
		return
	}
	globals := map[string]php.Value{"_GET": get, "_POST": post, "_COOKIE": cookies, "_REQUEST": request}
	if s.router != "" {
		target := file
		if target == "" {
			target = s.router
			scriptName = r.URL.Path
		}
		globals["_SERVER"] = s.serverValues(r, target, scriptName, pathInfo)
		result, response, output, err := s.execute(w, r, s.router, globals, string(body))
		if response != nil && response.Handled {
			if err != nil {
				s.logger.Printf("WebSocket: %v", err)
			}
			return
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if result.Exited || result.Value.Kind != "bool" || result.Value.Truth() {
			sendPHP(w, r, response, output)
			return
		}
	}
	if pathErr != nil {
		http.NotFound(w, r)
		return
	}
	if pathInfo == "" && !strings.HasSuffix(r.URL.Path, "/") {
		for _, index := range []string{"index.php", "index.html", "index.htm"} {
			if scriptName == r.URL.Path+"/"+index {
				target := *r.URL
				target.Path += "/"
				target.RawPath = ""
				http.Redirect(w, r, target.RequestURI(), http.StatusPermanentRedirect)
				return
			}
		}
	}
	if isPHP(file) || isPHP(scriptName) {
		globals["_SERVER"] = s.serverValues(r, file, scriptName, pathInfo)
		_, response, output, err := s.execute(w, r, file, globals, string(body))
		if response != nil && response.Handled {
			if err != nil {
				s.logger.Printf("WebSocket: %v", err)
			}
			return
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		sendPHP(w, r, response, output)
		return
	}
	if strings.EqualFold(filepath.Ext(file), ".inc") || strings.EqualFold(filepath.Ext(file), ".phps") {
		http.Error(w, "Forbidden", 403)
		return
	}
	// No automatic directory listing, and no raw PHP fallback after compile errors.
	f, err := os.Open(file)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Method Not Allowed", 405)
		return
	}
	http.ServeContent(w, r, filepath.Base(file), st.ModTime(), f)
}

type responseBuffer struct{ bytes.Buffer }

func (b *responseBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > requestLimit {
		return 0, fmt.Errorf("response exceeds 8 MiB")
	}
	return b.Buffer.Write(p)
}

// io.WriteString must also enforce the buffer limit.
func (b *responseBuffer) WriteString(s string) (int, error) {
	if b.Len()+len(s) > requestLimit {
		return 0, fmt.Errorf("response exceeds 8 MiB")
	}
	return b.Buffer.WriteString(s)
}
func (s *devServer) execute(w http.ResponseWriter, r *http.Request, file string, globals map[string]php.Value, body string) (php.Result, *php.HTTPResponse, []byte, error) {
	p, err := readProgram(file)
	if err != nil {
		return php.Result{}, nil, nil, err
	}
	var out responseBuffer
	response := php.NewHTTPResponse()
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	if websocket.IsWebSocketUpgrade(r) {
		cancel()
		ctx, cancel = context.WithCancel(r.Context())
		stop := context.AfterFunc(s.socketContext, cancel)
		defer stop()
	}
	defer cancel()
	upgrade := func() (*websocket.Conn, error) {
		if response.Handled {
			return nil, fmt.Errorf("request already handled")
		}
		if out.Len() != 0 {
			return nil, fmt.Errorf("cannot upgrade after PHP output; accept the WebSocket before echo/print")
		}
		response.Handled = true
		headers := make(http.Header)
		for name, values := range response.Headers {
			switch strings.ToLower(name) {
			case "content-length", "transfer-encoding", "connection", "upgrade", "sec-websocket-accept", "sec-websocket-extensions", "sec-websocket-protocol":
				continue
			}
			headers[name] = append([]string(nil), values...)
		}
		upgrader := websocket.Upgrader{HandshakeTimeout: 5 * time.Second}
		return upgrader.Upgrade(w, r, headers)
	}
	result, err := php.Run(p, php.Options{WebSocketUpgrade: upgrade, SharedTasks: s.tasks, Stdout: &out, Stderr: s.logger.Writer(), Context: ctx, MaxSteps: s.maxSteps, Globals: globals, Response: response, Input: body, WorkDir: filepath.Dir(file)})
	return result, response, out.Bytes(), err
}
func (s *devServer) fail(w http.ResponseWriter, r *http.Request, err error) {
	s.logger.Printf("%s %s: %v", r.Method, r.URL.Path, err)
	http.Error(w, "Internal Server Error", 500)
}
func sendPHP(w http.ResponseWriter, r *http.Request, response *php.HTTPResponse, body []byte) {
	for name, values := range response.Headers {
		w.Header()[name] = append([]string(nil), values...)
	}
	// net/http owns framing; script-supplied lengths must not truncate output.
	for _, name := range []string{"Content-Length", "Transfer-Encoding", "Connection", "Trailer", "Upgrade"} {
		w.Header().Del(name)
	}
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "text/html; charset=UTF-8")
	}
	w.WriteHeader(response.Status)
	if r.Method != "HEAD" {
		_, _ = w.Write(body)
	}
}
func (s *devServer) serverValues(r *http.Request, file, scriptName, pathInfo string) php.Value {
	values := map[string]string{"REQUEST_METHOD": r.Method, "REQUEST_URI": r.URL.RequestURI(), "QUERY_STRING": r.URL.RawQuery, "DOCUMENT_ROOT": s.root, "SCRIPT_FILENAME": file, "SCRIPT_NAME": scriptName, "PHP_SELF": scriptName + pathInfo, "SERVER_PROTOCOL": r.Proto, "SERVER_SOFTWARE": "GoPHPnik/" + version, "CONTENT_TYPE": r.Header.Get("Content-Type")}
	if r.ContentLength >= 0 {
		values["CONTENT_LENGTH"] = strconv.FormatInt(r.ContentLength, 10)
	}
	if pathInfo != "" {
		values["PATH_INFO"] = pathInfo
	}
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
		port = "80"
	}
	values["SERVER_NAME"], values["SERVER_PORT"] = host, port
	host, port, _ = net.SplitHostPort(r.RemoteAddr)
	values["REMOTE_ADDR"], values["REMOTE_PORT"] = host, port
	if r.TLS != nil {
		values["HTTPS"] = "on"
	}
	for name, entries := range r.Header {
		if name != "Content-Type" && name != "Content-Length" {
			values["HTTP_"+strings.ToUpper(strings.ReplaceAll(name, "-", "_"))] = strings.Join(entries, ", ")
		}
	}
	values["HTTP_HOST"] = r.Host
	out := php.NewArray()
	for name, value := range values {
		out.A.Set(php.String(name), php.String(value), false)
	}
	out.A.Set(php.String("REQUEST_TIME"), php.Int(time.Now().Unix()), false)
	return out
}
