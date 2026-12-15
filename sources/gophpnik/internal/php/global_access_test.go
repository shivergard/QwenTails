package php

import "testing"

func TestAutomaticGlobalAccess(t *testing.T) {
	for _, tc := range []struct{ name, source, want string }{
		{"read_write", `$n=3;function read(){return $n;}function add(){$n+=2;return read();}echo add(),":",$n;`, "5:5"},
		{"parameters", `$n=9;$_n=8;function f($n,$_n=null){$n++;$_n=4;return $n;}echo f(1),":",$n,":",$_n;`, "2:9:8"},
		{"default_parameter", `$n=9;function f($n=null){echo isset($n);$n=2;return $n;}echo f(),":",$n;`, "2:9"},
		{"captures", `$n=3;$f=function()use($n){return ++$n;};$g=function(){return ++$n;};$n=10;echo $f(),":",$g(),":",$n;`, "4:11:11"},
		{"new_local", `function f(){$local=7;return $local;}echo f(),":",isset($local);`, "7:"},
		{"explicit_global", `function f($n){global $n;$n=8;}f(1);echo $n;`, "8"},
		{"null_global", `$n=null;function f(){echo isset($n),":",empty($n),":";$n=4;}f();echo $n;`, ":1:4"},
		{"array_mutation", `$items=array(1,2);function f(){$items[]=3;unset($items[0]);$items[1]+=5;}f();echo json_encode($items);`, `{"1":7,"2":3}`},
		{"unset_global", `$n=7;function f(){unset($n);echo isset($n);$n=9;}f();echo $n;`, "9"},
		{"unset_parameter", `$n=7;function f($n){unset($n);echo isset($n);$n=9;return $n;}echo f(1),":",$n;`, "9:7"},
		{"unset_capture", `$n=7;$f=function()use($n){unset($n);echo isset($n);$n=9;return $n;};echo $f(),":",$n;`, "9:7"},
		{"late_global", `function make(){global $n;$n=5;}function read(){echo isset($n);make();return $n;}echo read(),":",$n;`, "5:5"},
		{"local_stays_local", `function make(){global $n;$n=5;}function f(){$n=1;make();return ++$n;}echo f(),":",$n;`, "2:5"},
		{"recursive_parameter", `$n=99;function f($n){return $n<1?0:1+f($n-1);}echo f(12),":",$n;`, "12:99"},
		{"method", `$n=5;struct Counter { function add(){return ++$n;} } $c=new Counter();echo $c->add(),":",$n;`, "6:6"},
		{"worker_snapshot", `$n=10;$t=go_spawn(function(){return ++$n;});$n=30;echo go_await($t),":",$n;`, "11:30"},
		{"switch_temporary", `function f(){switch(2){case 2:break;}return 0;}switch(1){case f():echo "wrong";break;case 1:echo "ok";break;default:echo "corrupted";}`, "ok"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, result, err := executeTest(t, tc.source)
			if err != nil || result.Exited || out != tc.want {
				t.Fatalf("output %q, want %q; result %+v; error %v", out, tc.want, result, err)
			}
		})
	}
}
