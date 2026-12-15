//go:build js || wasip1 || plan9

package php

import "fmt"

func openBoltStore(path string) (boltStore, error) {
	return nil, fmt.Errorf("BoltDB is unavailable on this platform")
}
