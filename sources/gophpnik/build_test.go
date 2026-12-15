package php53

import (
	"bytes"
	"context"
	"github.com/gorilla/websocket"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"php53/internal/php"
)

func TestNativeExecutable(t *testing.T) {
	if testing.Short() {
		t.Skip("native compilation integration")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("Go unavailable")
	}
	source := `function f($n){return $n<2?1:$n*f($n-1);}echo f(6),':',$argv[1];exit(7);`
	p, err := php.Compile(source, "native-test.php", true)
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "program")
	if runtime.GOOS == "windows" {
		output += ".exe"
	}
	var log bytes.Buffer
	if err = Build(context.Background(), p, BuildOptions{Output: output, Log: &log}); err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	cmd := exec.Command(output, "argument")
	cmd.Env = []string{"PATH=" + t.TempDir()}
	got, err := cmd.CombinedOutput()
	exit, ok := err.(*exec.ExitError)
	if !ok || exit.ExitCode() != 7 || string(got) != "720:argument" {
		t.Fatalf("output %q, error %v", got, err)
	}
	if st, err := os.Stat(output); err != nil || st.Size() == 0 {
		t.Fatal("missing executable")
	}
}

// Exercise Go imports through the embedded source builder, then run without any
// PHP or Go tools on PATH. The imported code, conversions and errors survive
// bytecode serialization and native linking.
func TestGoNativeExecutable(t *testing.T) {
	if testing.Short() {
		t.Skip("native compilation integration")
	}
	source := `import "go/strings";
 import "go/strconv";
 import "go/encoding/hex";
 import "go/crypto/sha256";
 import "go/fmt";
 $parsed=strconv::Atoi("42");
 $invalid=strconv::Atoi("nope");
 echo fmt::Sprintf("%s:%d:%t:%t:",strings::ToUpper($argv[1]),$parsed[0],is_null($parsed[1]),is_string($invalid[1]));
 echo hex::EncodeToString(sha256::Sum256("abc"));`
	p, err := php.Compile(source, "native-go.php", true)
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "go-app")
	if runtime.GOOS == "windows" {
		output += ".exe"
	}
	var log bytes.Buffer
	if err = Build(context.Background(), p, BuildOptions{Output: output, Log: &log}); err != nil {
		t.Fatalf("%v\n%s", err, &log)
	}
	cmd := exec.Command(output, "hello")
	cmd.Env = []string{"PATH=" + t.TempDir()}
	got, err := cmd.CombinedOutput()
	want := "HELLO:42:true:true:ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if err != nil || string(got) != want {
		t.Fatalf("got %q, %v; want %q", got, err, want)
	}
}

func TestEmbeddedGoBindings(t *testing.T) {
	for _, path := range php.GoPackages() {
		p := &php.Program{Version: php.BytecodeVersion, GoImports: []string{path}}
		files, err := php.GoBindingFiles(p)
		if err != nil {
			t.Fatal(err)
		}
		for name := range files {
			if _, err := sources.ReadFile("internal/php/" + name); err != nil {
				t.Fatalf("%s: %v", path, err)
			}
		}
	}
}

func TestGoStructNativeExecutable(t *testing.T) {
	if testing.Short() {
		t.Skip("native compilation integration")
	}
	p, err := php.Compile(`import "go/image";
$p=image::Point(array("X"=>10,"Y"=>20));
$task=go_spawn(function($v){$v->X=99;return $v->Add(image::Pt(1,2));},$p);
$q=go_await($task);
echo $p->X,":",$q->X,":",$q->Y,":",strpos(help($p,false),"X int")!==false;
`, "native-structs.php", true)
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "structs")
	if runtime.GOOS == "windows" {
		output += ".exe"
	}
	var log bytes.Buffer
	if err := Build(context.Background(), p, BuildOptions{Output: output, Log: &log}); err != nil {
		t.Fatalf("%v\n%s", err, &log)
	}
	cmd := exec.Command(output)
	cmd.Env = []string{"PATH=" + t.TempDir()}
	got, err := cmd.CombinedOutput()
	if err != nil || string(got) != "10:100:22:1" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestPHPStructNativeExecutable(t *testing.T) {
	if testing.Short() {
		t.Skip("native compilation integration")
	}
	p, err := php.Compile(`import "go/strings";
struct Person {
    string $Name;
    int $Age=20;
    function __construct($name){$this->Name=$name;}
    function birthday(){++$this->Age;return strings::ToUpper($this->Name).":".$this->Age;}
}
$p=new Person("Alice");
$t=go_spawn(array($p,"birthday"));
echo go_await($t),":",$p->Age,":",strpos(help($p,false),"birthday")!==false;
`, "native-php-struct.php", true)
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "php-struct")
	if runtime.GOOS == "windows" {
		output += ".exe"
	}
	var log bytes.Buffer
	if err = Build(context.Background(), p, BuildOptions{Output: output, Log: &log}); err != nil {
		t.Fatalf("%v\n%s", err, &log)
	}
	cmd := exec.Command(output)
	cmd.Env = []string{"PATH=" + t.TempDir()}
	got, err := cmd.CombinedOutput()
	if err != nil || string(got) != "ALICE:21:20:1" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestGoroutineNativeExecutable(t *testing.T) {
	if testing.Short() {
		t.Skip("native compilation integration")
	}
	source := `import "go/strings";
function twice($x){return $x*2;}
$a=go_spawn("twice",21);
$b=go_spawn(function($s){echo "child:";return strings::ToUpper($s);},"hello");
echo go_await($a),":",go_await($b),":",go_await($b),":";
echo implode(",",get_all_functions("go_")),":";
echo strpos(help("twice",false),'$x')!==false,":";
echo strpos(help($a,false),"GoTask")!==false;
$id=go_spawn_shared(function(){go_publish(array("progress"=>100));echo "background";return 42;});
$deadline=microtime(true)+5;
do {$state=go_task_read($id);} while($state["status"]=="running" && microtime(true)<$deadline);
echo ":",$state["status"],":",$state["data"]["progress"],":",$state["output"],":",$state["result"];`
	p, err := php.Compile(source, "native-goroutines.php", true)
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "goroutines")
	if runtime.GOOS == "windows" {
		output += ".exe"
	}
	var log bytes.Buffer
	if err := Build(context.Background(), p, BuildOptions{Output: output, Log: &log}); err != nil {
		t.Fatalf("%v\n%s", err, &log)
	}
	cmd := exec.Command(output)
	cmd.Env = []string{"PATH=" + t.TempDir()}
	got, err := cmd.CombinedOutput()
	want := "42:child:HELLO:HELLO:go_await,go_channel,go_channel_close,go_channel_len,go_channel_receive,go_channel_send,go_publish,go_spawn,go_spawn_shared,go_task_read:1:1:completed:100:background:42"
	if err != nil || string(got) != want {
		t.Fatalf("got %q, %v; want %q", got, err, want)
	}
}

func TestRuntimeServicesNativeExecutable(t *testing.T) {
	if testing.Short() {
		t.Skip("native compilation integration")
	}
	// Vendored source must build with no module cache and no network module access.
	t.Setenv("GOMODCACHE", t.TempDir())
	source := `$db=bolt_open($argv[1]);
 $c=go_channel();$t=go_spawn(function($db,$c){bolt_put($db,"test","value","saved");go_channel_send($c,bolt_get($db,"test","value"));},$db,$c);
 $message=go_channel_receive($c,3000);echo $message["value"],":";go_await($t);
 bolt_close($db);go_channel_close($c);
 $ws=websocket_connect($argv[2]);websocket_send($ws,"hello");$r=websocket_receive($ws,3000);echo $r["data"],":";websocket_close($ws);
 echo strpos(help(null,false),"websockets")!==false,":",strpos(help("bolt_put",false),'$bucket')!==false;`
	p, err := php.Compile(source, "native-services.php", true)
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "services")
	if runtime.GOOS == "windows" {
		output += ".exe"
	}
	var log bytes.Buffer
	if err = Build(context.Background(), p, BuildOptions{Output: output, Log: &log}); err != nil {
		t.Fatalf("%v\n%s", err, &log)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := websocket.Upgrader{}
		c, err := u.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		kind, data, err := c.ReadMessage()
		if err == nil {
			_ = c.WriteMessage(kind, data)
		}
	}))
	defer server.Close()
	database := filepath.Join(t.TempDir(), "native.db")
	cmd := exec.Command(output, database, "ws"+strings.TrimPrefix(server.URL, "http"))
	cmd.Env = []string{"PATH=" + t.TempDir()}
	got, err := cmd.CombinedOutput()
	if err != nil || string(got) != "saved:hello:1:1" {
		t.Fatalf("%q %v", got, err)
	}
	if info, err := os.Stat(database); err != nil || info.Size() == 0 {
		t.Fatalf("database missing: %v", err)
	}
}

func TestFileStreamingNativeExecutable(t *testing.T) {
	if testing.Short() {
		t.Skip("native compilation integration")
	}
	p, err := php.Compile(`$f=fopen($argv[1],"rb");if($f===false){exit(2);}$n=0;while(($line=fgets($f))!==false){$n+=strlen($line);}echo $n,":",feof($f),":",fclose($f);`, "stream.php", true)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	output := filepath.Join(dir, "program")
	if runtime.GOOS == "windows" {
		output += ".exe"
	}
	var log bytes.Buffer
	if err = Build(context.Background(), p, BuildOptions{Output: output, Log: &log}); err != nil {
		t.Fatalf("%v\n%s", err, &log)
	}
	path := filepath.Join(dir, "data")
	if err = os.WriteFile(path, []byte("one\r\n\nlast"), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(output, path)
	cmd.Env = []string{"PATH="}
	got, err := cmd.CombinedOutput()
	if err != nil || string(got) != "10:1:1" {
		t.Fatalf("%q %v", got, err)
	}
}
