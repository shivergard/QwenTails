package php

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/pkg/sftp"
)

type sftpConnection struct {
	client *sftp.Client
	parent *networkResource
}

func (s *sftpConnection) Close() error { return s.client.Close() }
func sftpFileInfo(info os.FileInfo) Value {
	return fields(field("name", String(info.Name())), field("size", Int(info.Size())), field("mode", Int(int64(info.Mode().Perm()))), field("is_dir", Bool(info.IsDir())), field("mtime", Int(info.ModTime().Unix())))
}
func (vm *VM) sftpBuiltin(name string, args []Value) (Value, error) {
	if name == "sftp_connect" {
		parent, err := requireNetwork(args[0], "SSH")
		if err != nil {
			return Value{}, err
		}
		ctx, cancel, err := networkContext(vm.ctx, args, 1, 10000)
		if err != nil {
			return Value{}, err
		}
		defer cancel()
		stop := closeOnCancel(ctx, parent)
		defer stop()
		parent.operation.Lock()
		defer parent.operation.Unlock()
		client, err := sftp.NewClient(parent.value.(*sshConnection).client)
		if err != nil {
			return Value{}, contextError(ctx, err)
		}
		if err = ctx.Err(); err != nil {
			client.Close()
			return Value{}, err
		}
		connection := &sftpConnection{client: client, parent: parent}
		return vm.networkHandle("SFTP", connection, connection)
	}
	if name == "sftp_close" {
		if args[0].Kind != "network" || args[0].network == nil || args[0].network.kind != "SFTP" {
			return Value{}, fmt.Errorf("expected SFTP handle")
		}
		r := args[0].network
		ctx, cancel, err := networkContext(vm.ctx, nil, 0, 30000)
		if err != nil {
			return Value{}, err
		}
		defer cancel()
		stop := closeOnCancel(ctx, r.value.(*sftpConnection).parent)
		defer stop()
		return Value{}, contextError(ctx, r.Close())
	}
	r, err := requireNetwork(args[0], "SFTP")
	if err != nil {
		return Value{}, err
	}
	s := r.value.(*sftpConnection)
	if s.parent.closed.Load() {
		return Value{}, fmt.Errorf("parent SSH connection is closed")
	}
	path, err := requireText(args[1], "path")
	if err != nil {
		return Value{}, err
	}
	timeoutIndex := 2
	switch name {
	case "sftp_read", "sftp_write", "sftp_download", "sftp_upload", "sftp_rename":
		timeoutIndex = 3
	}
	ctx, cancel, err := networkContext(vm.ctx, args, timeoutIndex, 30000)
	if err != nil {
		return Value{}, err
	}
	defer cancel()
	// SFTP channels share the SSH transport: cancellation closes that transport
	// so blocked subsystem requests and file transfers cannot escape the deadline.
	stop := closeOnCancel(ctx, s.parent)
	defer stop()
	s.parent.operation.Lock()
	defer s.parent.operation.Unlock()
	if r.closed.Load() || s.parent.closed.Load() {
		return Value{}, fmt.Errorf("SFTP connection is closed")
	}
	client := s.client
	switch name {
	case "sftp_list":
		entries, err := client.ReadDirContext(ctx, path)
		if err != nil {
			return Value{}, contextError(ctx, err)
		}
		if len(entries) > 10000 {
			return Value{}, fmt.Errorf("directory listing exceeds 10000 entries")
		}
		result := NewArray()
		for _, entry := range entries {
			result.A.Set(Value{}, sftpFileInfo(entry), true)
		}
		return result, nil
	case "sftp_stat":
		info, err := client.Stat(path)
		if err != nil {
			return Value{}, contextError(ctx, err)
		}
		return sftpFileInfo(info), nil
	case "sftp_mkdir":
		err = client.Mkdir(path)
	case "sftp_remove":
		err = client.Remove(path)
	case "sftp_rmdir":
		err = client.RemoveDirectory(path)
	case "sftp_rename":
		to, e := requireText(args[2], "destination")
		if e != nil {
			return Value{}, e
		}
		err = client.Rename(path, to)
	case "sftp_read":
		max := int64(8 << 20)
		if len(args) > 2 {
			if args[2].Kind != "int" {
				return Value{}, fmt.Errorf("max_bytes must be an integer")
			}
			max = args[2].I
		}
		if max < 1 || max > networkBufferLimit {
			return Value{}, fmt.Errorf("max_bytes must be between 1 and 67108864")
		}
		f, e := client.Open(path)
		if e != nil {
			return Value{}, contextError(ctx, e)
		}
		defer f.Close()
		data, e := io.ReadAll(io.LimitReader(f, max+1))
		if e != nil {
			return Value{}, contextError(ctx, e)
		}
		if int64(len(data)) > max {
			return Value{}, fmt.Errorf("file exceeds max_bytes; use sftp_download for large files")
		}
		return String(string(data)), ctx.Err()
	case "sftp_write", "sftp_upload":
		var reader io.Reader
		if name == "sftp_write" {
			data, e := requireText(args[2], "data")
			if e != nil {
				return Value{}, e
			}
			if len(data) > networkBufferLimit {
				return Value{}, fmt.Errorf("write exceeds 64 MiB; use sftp_upload")
			}
			reader = strings.NewReader(data)
		} else {
			// upload(local_path, remote_path): path is the local path in this branch.
			local, e := vm.networkPath(path)
			if e != nil {
				return Value{}, e
			}
			file, e := os.Open(local)
			if e != nil {
				return Value{}, e
			}
			defer file.Close()
			info, e := file.Stat()
			if e != nil {
				return Value{}, e
			}
			if !info.Mode().IsRegular() {
				return Value{}, fmt.Errorf("upload requires a local regular file")
			}
			reader = file
			path, e = requireText(args[2], "remote path")
			if e != nil {
				return Value{}, e
			}
		}
		f, e := client.Create(path)
		if e != nil {
			return Value{}, contextError(ctx, e)
		}
		defer f.Close()
		n, e := io.Copy(f, reader)
		if e != nil {
			return Value{}, contextError(ctx, e)
		}
		if e = f.Close(); e != nil {
			return Value{}, contextError(ctx, e)
		}
		return Int(n), ctx.Err()
	case "sftp_download":
		local, e := requireText(args[2], "local path")
		if e != nil {
			return Value{}, e
		}
		local, e = vm.networkPath(local)
		if e != nil {
			return Value{}, e
		}
		remote, e := client.Open(path)
		if e != nil {
			return Value{}, contextError(ctx, e)
		}
		defer remote.Close()
		file, e := os.CreateTemp(filepath.Dir(local), ".gophpnik-sftp-*")
		if e != nil {
			return Value{}, e
		}
		defer file.Close()
		defer os.Remove(file.Name())
		n, e := io.Copy(file, remote)
		if e != nil {
			return Value{}, contextError(ctx, e)
		}
		if e = file.Close(); e != nil {
			return Value{}, e
		}
		if e = ctx.Err(); e != nil {
			return Value{}, e
		}
		if e = os.Rename(file.Name(), local); e != nil {
			return Value{}, e
		}
		return Int(n), nil
	default:
		return Value{}, fmt.Errorf("unknown SFTP operation")
	}
	if err != nil {
		return Value{}, contextError(ctx, err)
	}
	return Bool(true), ctx.Err()
}
