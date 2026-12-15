package php

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func executeTest(t *testing.T, source string) (string, Result, error) {
	t.Helper()
	p, err := Compile(source, "test.php", true)
	if err != nil {
		return "", Result{}, err
	}
	data, err := p.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	p, err = Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	r, err := Run(p, Options{Stdout: &out, Args: []string{"test.php", "hello"}, MaxSteps: 100000})
	return out.String(), r, err
}

var languageCases = []struct{ name, source, want string }{
	{"casts", `echo json_encode((array)2), ':', gettype((unset)3), ':', (int)'12';`, "[2]:NULL:12"},
	{"byte_strings", `echo "\xFF\000\101\x42", ':', strlen("\xFF");`, "\xff\x00AB:1"},
	{"range_large", `echo count(range(9007199254740992,9007199254740994,1));`, "3"},
	{"numeric_types", `var_dump("3.0"+2,+"3",+"3.0","3e0"+2," 3 "+2,is_numeric("3 "),is_numeric(" 3"),"0x10"+2,"3.0x"+2);`, "float(5)\nint(3)\nfloat(3)\nfloat(5)\nint(5)\nbool(false)\nbool(true)\nint(18)\nfloat(5)\n"},
	{"arithmetic", `echo 2 + 3 * 4, ':', 9 / 3, ':', 5 / 2, ':', 7 % 3;`, "14:3:2.5:1"},
	{"integer_precision", `echo 9007199254740993 + 2;`, "9007199254740995"},
	{"overflow", `echo gettype(9223372036854775807 + 1);`, "double"},
	{"precedence53", `echo '10' . 2 + 3, ':', (true ? 0 : true ? 2 : 3);`, "105:3"},
	{"comparison53", `echo (0 == 'word'), ':', (42 == '42'), ':', (42 === '42'), ':', (null == ''), ':', ('10' < '2');`, "1:1::1:"},
	{"boolstrings", `$zero='0';echo (bool)'0', ':', (bool)'00', ':', empty($zero), ':', isset($missing);`, ":1:1:"},
	{"assign", `$a=$b=2; $a*=3; $a.='!'; echo $a, ':', $b;`, "6!:2"},
	{"shortcircuit", `$x=0; false && ++$x; true || ++$x; $a=true and false; $b=false or true; echo $x,':',$a,':',$b;`, "0:1:"},
	{"ternary", `$x=0; echo $x ?: 'fallback', ':', ++$x ?: 99, ':', $x;`, "fallback:1:1"},
	{"if", `$a=2;if($a==1){echo 'a';}elseif($a==2){echo 'b';}else{echo 'c';}`, "b"},
	{"while", `$i=0;while($i<4){$i++;if($i==2)continue;echo $i;}`, "134"},
	{"do", `$i=0;do{$i++;if($i<3)continue;echo $i;}while($i<4);`, "34"},
	{"for", `for($i=0,$j=3;$i<4;$i++,$j--){if($i==2)break;echo $i,$j;}`, "0312"},
	{"nested_break", `for($i=0;$i<3;$i++){for($j=0;$j<3;$j++){echo $i,$j;if($j==1)break 2;}}`, "0001"},
	{"switch", `switch(2){case 1:echo 'a';break;case 2:echo 'b';default:echo 'c';case 3:echo 'd';}`, "bcd"},
	{"switch_default", `switch(8){case 1:echo 'a';break;default:echo 'd';break;case 3:echo 'c';}`, "d"},
	{"array_keys", `$a=array('2'=>'x','02'=>'y',true=>'z',null=>'n');$a[]='last';echo json_encode($a);`, "{\"2\":\"x\",\"02\":\"y\",\"1\":\"z\",\"\":\"n\",\"3\":\"last\"}"},
	{"nested_arrays", `$a=array('x'=>array(1,2));$b=$a;$b['x'][]=3;$a['x'][0]=9;echo json_encode($a),':',json_encode($b);`, "{\"x\":[9,2]}:{\"x\":[1,2,3]}"},
	{"append", `$a[][]=2;$a[0][]=4;echo json_encode($a);`, "[[2,4]]"},
	{"unset", `$a=array(10,20,30);unset($a[1]);$a[]=40;echo json_encode($a);unset($a);echo isset($a);`, "{\"0\":10,\"2\":30,\"3\":40}"},
	{"foreach", `$a=array('a'=>2,'b'=>3);foreach($a as $k=>$v){$a['c']=9;echo $k,$v;}echo count($a);`, "a2b33"},
	{"recursive_function", `echo fact(6);function fact($n){return $n<2?1:$n*fact($n-1);}`, "720"},
	{"default_params", `function f($x,$y=array(2)){ $y[]=3; return $x+array_sum($y);}echo f(1),f(2);`, "67"},
	{"function_args", `function f($x){return func_num_args().':'.implode(',',func_get_args()).':'.func_get_arg(1);}echo f(1,2);`, "2:1,2:2"},
	{"array_argument_copy", `function f($a){$a[0]=99;return $a;}$a=array(1);echo json_encode(f($a)),json_encode($a);`, "[99][1]"},
	{"global", `$x=2;function f(){global $x;$x+=3;}f();echo $x;`, "5"},
	{"closure", `$n=3;$f=function($x)use($n){return $x*$n;};$n=9;echo $f(4),':',json_encode(array_map($f,array(1,2)));`, "12:[3,6]"},
	{"nested_closure", `$f=function($x){return function($y)use($x){return $x+$y;};};$g=$f(4);echo $g(5);`, "9"},
	{"namespace", `namespace A;const X=7;function f(){return __NAMESPACE__.':'.X;}echo f(),':',strlen('hi');`, "A:7:2"},
	{"constants", `define('X',42);echo defined('X'),':',constant('X'),':',PHP_MAJOR_VERSION;`, "1:42:5"},
	{"interpolation", `$name='Joe';echo "Hi $name {$name}\n\$name",'\n';`, "Hi Joe Joe\n$name\\n"},
	{"increment", `$a='z';echo $a++,':',$a,':',++$a;$b=4;echo ':',$b--,':',--$b;`, "z:aa:ab:4:2"},
	{"string_functions", `echo substr('abcdef',-4,2),':',strpos('abcabc','bc',2),':',implode('-',explode(',','a,b,c')),':',str_replace('a','x','banana');`, "cd:4:a-b-c:bxnxnx"},
	{"format", `printf('%04d %.2f %s %%',3,2.5,'ok');`, "0003 2.50 ok %"},
	{"json_order", `$a=json_decode('{"b":1,"a":2}',true);echo json_encode($a);`, "{\"b\":1,\"a\":2}"},
	{"argv", `echo $argc,':',$argv[1],':',$_SERVER['argc'];`, "2:hello:2"},
	{"bitwise", `echo 5&3,':',1<<4,':',~0;`, "1:16:-1"},
	{"array_union", `echo json_encode(array(1,2)+array(3,4,5));`, "[1,2,5]"},
	{"array_filter", `echo json_encode(array_filter(array(0,1,2),function($x){return $x>1;}));`, "{\"2\":2}"},
	{"hashes", `echo md5('hello'),':',base64_decode(base64_encode('hello'));`, "5d41402abc4b2a76b9719d911017c592:hello"},
	{"date", `echo gmdate('Y-m-d H:i:s',0);`, "1970-01-01 00:00:00"},
}

func TestLanguage(t *testing.T) {
	for _, tt := range languageCases {
		t.Run(tt.name, func(t *testing.T) {
			got, r, err := executeTest(t, tt.source)
			if err != nil {
				t.Fatal(err)
			}
			if r.ExitCode != 0 || got != tt.want {
				t.Fatalf("got %q (exit %d), want %q", got, r.ExitCode, tt.want)
			}
		})
	}
}
func TestTemplate(t *testing.T) {
	p, err := Compile("Hello <?php echo 'world'; ?>\n! <?= 2+3 ?>", "template.php", false)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	_, err = Run(p, Options{Stdout: &b})
	if err != nil || b.String() != "Hello world! 5" {
		t.Fatalf("%q %v", b.String(), err)
	}
}
func TestExitAndErrors(t *testing.T) {
	for _, tt := range []struct {
		source, want string
		exit         int
		errorText    string
	}{
		{`echo 'ok';exit(7);echo 'no';`, "ok", 7, ""},
		{`die('bye');`, "bye", 0, ""},
		{`echo 1/0;`, "", 255, "division by zero"},
		{`missing();`, "", 255, "undefined function"},
		{`$x=1;$x[]=2;`, "", 255, "as an array"},
		{`function f(){f();}f();`, "", 255, "maximum call depth"},
		{`while(true){}`, "", 255, "instruction limit"},
	} {
		out, r, err := executeTest(t, tt.source)
		if out != tt.want || r.ExitCode != tt.exit {
			t.Errorf("%s: %q exit %d", tt.source, out, r.ExitCode)
		}
		if tt.errorText == "" {
			if err != nil {
				t.Error(err)
			}
		} else if err == nil || !strings.Contains(err.Error(), tt.errorText) {
			t.Errorf("%s: error %v, want %s", tt.source, err, tt.errorText)
		}
	}
}
func TestCompileErrors(t *testing.T) {
	for _, source := range []string{`$a=;`, `/* unclosed`, `echo 'oops;`, `break;`, `class A {}`, `$a = [1,,2];`, `include 'x.php';`, `$x =& $y;`, `function f(&$x){}`, `function f(){} function f(){}`, `1=2;`, `empty('0');`, `isset(1);`} {
		if _, err := Compile(source, "bad.php", true); err == nil {
			t.Errorf("accepted unsupported or invalid source: %s", source)
		}
	}
}
func TestCancellation(t *testing.T) {
	p, err := Compile(`while(true){}`, "cancel.php", true)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = Run(p, Options{Context: ctx})
	if err == nil || !strings.Contains(err.Error(), "cancelled") {
		t.Fatalf("%v", err)
	}
}
func FuzzCompile(f *testing.F) {
	f.Add(`struct Person { string $Name="Alice"; function greet(){return $this->Name;} } $p=new Person(); echo $p->greet();`)
	f.Add(`struct Node { Node $next; array $values=array(1,-2); }`)
	for _, s := range []string{"echo 1;", "$a=array('x'=>1);", "function f($n){return $n+1;}", "/*x*/", `"$a"`, `import "go/strings"; echo strings::ToUpper("x");`, `namespace A; import "go/math" as m; function f($x=m::Pi){return m::Sqrt($x);}`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 4096 {
			t.Skip()
		}
		_, _ = Compile(s, "fuzz.php", true)
	})
}

// Opt-in differential tests against an actual PHP 5.3 executable, never a newer PHP.
func TestAgainstPHP53(t *testing.T) {
	reference := os.Getenv("PHP53_REFERENCE")
	if reference == "" {
		t.Skip("set PHP53_REFERENCE to a PHP 5.3 CLI executable")
	}
	version, err := exec.Command(reference, "-n", "-r", "echo PHP_VERSION;").Output()
	if err != nil || !strings.HasPrefix(string(version), "5.3.") {
		t.Fatalf("expected PHP 5.3 reference, got %q: %v", version, err)
	}
	for _, tt := range languageCases {
		if tt.name == "range_large" {
			continue
		} // Resource-limit regression, not a compatibility assertion.
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, reference, "-n", "-d", "short_open_tag=1", "-d", "date.timezone=UTC", "-r", tt.source, "--", "hello")
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			want, err := cmd.Output()
			if err != nil {
				t.Fatalf("reference error: %v; stdout=%s stderr=%s", err, want, stderr.String())
			}
			got, _, err := executeTest(t, tt.source)
			if err != nil || got != string(want) {
				t.Fatalf("Go output %q, PHP 5.3 output %q, error %v", got, want, err)
			}
		})
	}
}

// Deliberately separate from PHP 5.3 differential fixtures: this is an extension.
func TestExplodeEmptyDelimiterExtension(t *testing.T) {
	for _, tc := range []struct{ name, source, want string }{
		{"ascii", `echo json_encode(explode('', 'limbo'));`, `["l","i","m","b","o"]`},
		{"empty", `echo json_encode(explode('', ''));`, `[]`},
		{"unicode", `echo implode('|',explode('', 'é界🙂'));`, "é|界|🙂"},
		{"limit", `echo json_encode(explode('', 'abcd',2));`, `["a","bcd"]`},
		{"zero", `echo json_encode(explode('', 'abcd',0));`, `["abcd"]`},
		{"one", `echo json_encode(explode('', 'abcd',1));`, `["abcd"]`},
		{"negative", `echo json_encode(explode('', 'abcd',-1));`, `["a","b","c"]`},
		{"negative_all", `echo json_encode(explode('', 'abcd',-99));`, `[]`},
		{"binary", `echo implode('|',explode('', "\xFF\xFE"));`, "\xff|\xfe"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, result, err := executeTest(t, tc.source)
			if err != nil || result.ExitCode != 0 || got != tc.want {
				t.Fatalf("got %q, exit %d, err %v; want %q", got, result.ExitCode, err, tc.want)
			}
		})
	}
}
