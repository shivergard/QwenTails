package php

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestChannels(t *testing.T) {
	for _, c := range []struct{ name, source, want string }{
		{"rendezvous", `$c=go_channel();$t=go_spawn(function($c){go_channel_send($c,42);go_channel_close($c);},$c);$r=go_channel_receive($c,1000);echo $r["value"],":",$r["ok"],":",go_channel_receive($c)["closed"];go_await($t);`, "42:1:1"},
		{"buffered", `$c=go_channel(2);go_channel_send($c,null);go_channel_send($c,false);echo go_channel_len($c),":",go_channel_send($c,3,0);go_channel_close($c);go_channel_close($c);echo ":",json_encode(go_channel_receive($c)),":",json_encode(go_channel_receive($c)),":",json_encode(go_channel_receive($c));`, `2::{"value":null,"ok":true,"closed":false,"timeout":false}:{"value":false,"ok":true,"closed":false,"timeout":false}:{"value":null,"ok":false,"closed":true,"timeout":false}`},
		{"timeout", `$c=go_channel();echo json_encode(go_channel_receive($c,0)),":",go_channel_send($c,1,1),":",go_channel_receive($c,1)["timeout"];`, `{"value":null,"ok":false,"closed":false,"timeout":true}::1`},
		{"snapshot", `struct S {int $n=1;} $c=go_channel(1);$s=new S();go_channel_send($c,array($s));$s->n=9;$r=go_channel_receive($c);echo $r["value"][0]["n"],":",gettype($c),":",$c===$c,":",$c===go_channel();`, "1:object:1:"},
		{"named", `$a=go_channel(2,"queue");$b=go_channel(2,"queue");echo $a===$b;go_channel_close($a);echo ":",go_channel_receive($b)["closed"];`, "1:1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, _, err := executeTest(t, c.source)
			if err != nil || got != c.want {
				t.Fatalf("got %q, %v; want %q", got, err, c.want)
			}
		})
	}
	for _, source := range []string{`go_channel(-1);`, `go_channel("2");`, `go_channel(1,3);`, `go_channel(1,"a");go_channel(2,"a");`, `go_channel_send(1,2);`, `$c=go_channel();go_channel_close($c);go_channel_send($c,1);`, `go_channel_receive(go_channel(),-2);`, `go_channel_send(go_channel(1),function(){},0);`} {
		if _, _, err := executeTest(t, source); err == nil {
			t.Errorf("accepted %s", source)
		}
	}
}

func TestChannelCrossSessionAndShutdown(t *testing.T) {
	r := NewSharedTasks()
	defer r.Close()
	sharedEval(t, r, `$c=go_channel(1,"queue");go_channel_send($c,"persist");`, 0)
	value := sharedEval(t, r, `return go_channel_receive(go_channel(1,"queue"),0);`, 0).Value
	if sharedField(value, "value").S != "persist" {
		t.Fatal(printR(value, 0))
	}
	id := sharedEval(t, r, `return go_spawn_shared(function(){go_publish("waiting");return go_channel_receive(go_channel(0,"waiting"));});`, 0).Value.S
	r.Close()
	if sharedField(awaitShared(t, r, id), "status").S != "cancelled" {
		t.Fatal("worker not cancelled")
	}
}

func TestChannelConcurrentClose(t *testing.T) {
	r := NewSharedTasks()
	defer r.Close()
	vm := newVM(&Program{}, Options{SharedTasks: r, Stdout: io.Discard})
	defer vm.cancel()
	v, err := vm.channelBuiltin("go_channel", []Value{Int(1)})
	if err != nil {
		t.Fatal(err)
	}
	var workers sync.WaitGroup
	for i := 0; i < 40; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for n := 0; n < 100; n++ {
				_, err := vm.channelBuiltin("go_channel_send", []Value{v, Int(1), Int(10)})
				if err != nil {
					return
				}
			}
		}()
	}
	for i := 0; i < 4; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for {
				value, err := vm.channelBuiltin("go_channel_receive", []Value{v, Int(100)})
				if err != nil || sharedField(value, "closed").Truth() {
					return
				}
			}
		}()
	}
	v.channel.close()
	workers.Wait()
}

func TestChannelWaitCancellation(t *testing.T) {
	for _, call := range []string{`go_channel_send($c,1);`, `go_channel_receive($c);`} {
		p, err := Compile(`$c=go_channel();`+call, "cancel-channel.php", true)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
		_, err = Run(p, Options{Context: ctx, Stdout: io.Discard})
		cancel()
		if err == nil || !strings.Contains(err.Error(), "deadline exceeded") {
			t.Fatal(fmt.Sprint(err))
		}
	}
}
