//go:build !js && !wasip1 && !plan9

package php

import (
	"bytes"
	"fmt"
	"time"

	bolt "go.etcd.io/bbolt"
)

type bboltStore struct{ db *bolt.DB }

func openBoltStore(path string) (boltStore, error) {
	db, err := bolt.Open(path, 0600, &bolt.Options{Timeout: time.Second})
	if err != nil {
		return nil, err
	}
	return &bboltStore{db}, nil
}
func (s *bboltStore) Close() error { return s.db.Close() }
func (s *bboltStore) Get(bucket, key string) (value string, found bool, err error) {
	err = s.db.View(func(tx *bolt.Tx) error {
		if b := tx.Bucket([]byte(bucket)); b != nil {
			if data := b.Get([]byte(key)); data != nil {
				value, found = string(data), true
			}
		}
		return nil
	})
	return
}
func (s *bboltStore) Update(operations []boltOperation) error {
	return s.db.Update(func(tx *bolt.Tx) error {
		for _, op := range operations {
			if op.bucket == "" {
				return fmt.Errorf("bucket must not be empty")
			}
			var err error
			switch op.action {
			case "put", "create_bucket":
				var b *bolt.Bucket
				b, err = tx.CreateBucketIfNotExists([]byte(op.bucket))
				if err == nil && op.action == "put" {
					err = b.Put([]byte(op.key), []byte(op.value))
				}
			case "delete":
				if b := tx.Bucket([]byte(op.bucket)); b != nil {
					err = b.Delete([]byte(op.key))
				}
			case "delete_bucket":
				err = tx.DeleteBucket([]byte(op.bucket))
				if err == bolt.ErrBucketNotFound {
					err = nil
				}
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}
func (s *bboltStore) Keys(bucket, prefix string, limit int) (keys []string, err error) {
	err = s.db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte(bucket))
		if b == nil {
			return nil
		}
		c := b.Cursor()
		size := 0
		for k, v := c.Seek([]byte(prefix)); k != nil && bytes.HasPrefix(k, []byte(prefix)) && len(keys) < limit; k, v = c.Next() {
			if v == nil {
				continue
			}
			size += len(k)
			if size > 8<<20 {
				return fmt.Errorf("key listing exceeds 8 MiB")
			}
			keys = append(keys, string(k))
		}
		return nil
	})
	return
}
func (s *bboltStore) Buckets() (names []string, err error) {
	err = s.db.View(func(tx *bolt.Tx) error {
		size := 0
		return tx.ForEach(func(name []byte, _ *bolt.Bucket) error {
			size += len(name)
			if len(names) >= 10000 || size > 8<<20 {
				return fmt.Errorf("bucket listing limit exceeded")
			}
			names = append(names, string(name))
			return nil
		})
	})
	return
}

func viewBucket(tx *bolt.Tx, path []string) (*bolt.Bucket, error) {
	if len(path) == 0 {
		return nil, fmt.Errorf("select a bucket first")
	}
	b := tx.Bucket([]byte(path[0]))
	for _, key := range path[1:] {
		if b == nil {
			break
		}
		b = b.Bucket([]byte(key))
	}
	if b == nil {
		return nil, fmt.Errorf("bucket no longer exists")
	}
	return b, nil
}

func (s *bboltStore) ViewList(path []string) (entries []DatabaseEntry, err error) {
	err = s.db.View(func(tx *bolt.Tx) error {
		size := 0
		add := func(k []byte, bucket bool) error {
			size += len(k)
			if len(entries) >= 10000 || size > 8<<20 {
				return fmt.Errorf("listing exceeds 10000 entries or 8 MiB")
			}
			entries = append(entries, DatabaseEntry{Key: string(k), Bucket: bucket})
			return nil
		}
		if len(path) == 0 {
			return tx.ForEach(func(k []byte, _ *bolt.Bucket) error { return add(k, true) })
		}
		b, err := viewBucket(tx, path)
		if err != nil {
			return err
		}
		return b.ForEach(func(k, v []byte) error { return add(k, v == nil) })
	})
	return
}

func (s *bboltStore) ViewRead(path []string, key string) (value []byte, err error) {
	err = s.db.View(func(tx *bolt.Tx) error {
		b, err := viewBucket(tx, path)
		if err != nil {
			return err
		}
		data := b.Get([]byte(key))
		if data == nil {
			return fmt.Errorf("item no longer exists or is a bucket")
		}
		if len(data) > 8<<20 {
			return fmt.Errorf("value exceeds editor limit of 8 MiB")
		}
		value = append([]byte{}, data...)
		return nil
	})
	return
}

func (s *bboltStore) ViewSave(path []string, key string, expected, value []byte) error {
	return s.db.Update(func(tx *bolt.Tx) error {
		b, err := viewBucket(tx, path)
		if err != nil {
			return err
		}
		previous := b.Get([]byte(key))
		if previous == nil || !bytes.Equal(previous, expected) {
			return fmt.Errorf("item changed since it was opened; keep your draft or discard it and reopen the item")
		}
		return b.Put([]byte(key), value)
	})
}
