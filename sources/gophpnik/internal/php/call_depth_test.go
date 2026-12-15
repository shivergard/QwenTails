package php

import (
	"fmt"
	"io"
	"strings"
	"testing"
)

func TestCallDepthOptions(t *testing.T) {
	for _, tc := range []struct {
		name          string
		limit, depth  int
		worker, fails bool
	}{
		{"default", 0, 600, false, true},
		{"configured", 16, 20, false, true},
		{"unlimited", -1, 2048, false, false},
		{"worker_configured", 16, 20, true, true},
		{"worker_unlimited", -1, 2048, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := NewSession(Options{MaxCallDepth: tc.limit, Stdout: io.Discard, Stderr: io.Discard})
			defer s.Close()
			call := fmt.Sprintf("descend(%d)", tc.depth)
			if tc.worker {
				call = fmt.Sprintf(`go_await(go_spawn("descend",%d))`, tc.depth)
			}
			r, err := s.Eval(`function descend($n){return $n>0 ? 1+descend($n-1) : 0;} return ` + call + `;`)
			if tc.fails {
				if err == nil || !strings.Contains(err.Error(), "maximum call depth") {
					t.Fatalf("expected depth error, got %v", err)
				}
			} else if err != nil || r.Value.I != int64(tc.depth) {
				t.Fatalf("result %+v, error %v", r, err)
			}
			// A failed call must unwind its frames and leave the session usable.
			r, err = s.Eval(`return descend(5);`)
			if err != nil || r.Value.I != 5 {
				t.Fatalf("session recovery: %+v %v", r, err)
			}
		})
	}
}
