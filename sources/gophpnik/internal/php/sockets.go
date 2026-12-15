package php

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"strings"
)

type socketConnection struct {
	network  string
	conn     net.Conn
	packet   net.PacketConn
	listener net.Listener
}

func (s *socketConnection) Close() error {
	if s.conn != nil {
		return s.conn.Close()
	}
	if s.packet != nil {
		return s.packet.Close()
	}
	return s.listener.Close()
}
func socketKind(v Value) (*networkResource, *socketConnection, error) {
	r, err := requireNetwork(v, "Socket")
	if err != nil {
		return nil, nil, err
	}
	return r, r.value.(*socketConnection), nil
}
func (vm *VM) socketBuiltin(name string, args []Value) (Value, error) {
	if name == "socket_connect" || name == "socket_listen" || name == "tls_connect" || name == "tls_listen" {
		network, addressIndex, optionsIndex := "tcp", 0, 1
		encrypted := name == "tls_connect" || name == "tls_listen"
		if !encrypted {
			var err error
			network, err = requireText(args[0], "network")
			if err != nil {
				return Value{}, err
			}
			addressIndex, optionsIndex = 1, 2
		}
		switch network {
		case "tcp", "tcp4", "tcp6", "udp", "udp4", "udp6", "unix", "unixgram", "unixpacket":
		default:
			return Value{}, fmt.Errorf("unsupported network %q", network)
		}
		address, err := requireText(args[addressIndex], "address")
		if err != nil {
			return Value{}, err
		}
		allowed := []string{"timeout_ms"}
		if encrypted {
			allowed = append(allowed, "cert_file", "key_file")
			if name == "tls_connect" {
				allowed = append(allowed, "ca_file", "server_name")
			}
		}
		opts, err := readNetworkOptions(args, optionsIndex, allowed...)
		if err != nil {
			return Value{}, err
		}
		ctx, cancel, err := opts.context(vm.ctx, 10000)
		if err != nil {
			return Value{}, err
		}
		defer cancel()
		s := &socketConnection{network: network}
		listen := name == "socket_listen" || name == "tls_listen"
		if listen {
			var config *tls.Config
			if encrypted {
				config, err = vm.tlsOptions(opts, true)
				if err != nil {
					return Value{}, err
				}
			}
			lc := net.ListenConfig{}
			if network == "udp" || network == "udp4" || network == "udp6" || network == "unixgram" {
				s.packet, err = lc.ListenPacket(ctx, network, address)
			} else {
				s.listener, err = lc.Listen(ctx, network, address)
				if err == nil && encrypted {
					s.listener = tls.NewListener(s.listener, config)
				}
			}
		} else if encrypted {
			config, e := vm.tlsOptions(opts, false)
			if e != nil {
				return Value{}, e
			}
			d := tls.Dialer{Config: config}
			s.conn, err = d.DialContext(ctx, network, address)
		} else {
			d := net.Dialer{}
			s.conn, err = d.DialContext(ctx, network, address)
		}
		if err != nil {
			return Value{}, err
		}
		return vm.networkHandle("Socket", s, s)
	}
	if name == "socket_close" {
		if args[0].Kind != "network" || args[0].network == nil || args[0].network.kind != "Socket" {
			return Value{}, fmt.Errorf("expected Socket")
		}
		return Value{}, args[0].network.Close()
	}
	r, s, err := socketKind(args[0])
	if err != nil {
		return Value{}, err
	}
	if name == "socket_address" {
		local, remote := "", ""
		if s.conn != nil {
			local = s.conn.LocalAddr().String()
			remote = s.conn.RemoteAddr().String()
		} else if s.listener != nil {
			local = s.listener.Addr().String()
		} else {
			local = s.packet.LocalAddr().String()
		}
		return fields(field("local", String(local)), field("remote", String(remote))), nil
	}
	timeoutIndex := 2
	if name == "socket_accept" {
		timeoutIndex = 1
	}
	if name == "socket_send_to" {
		timeoutIndex = 3
	}
	ctx, cancel, err := networkContext(vm.ctx, args, timeoutIndex, 30000)
	if err != nil {
		return Value{}, err
	}
	defer cancel()
	stop := closeOnCancel(ctx, r)
	defer stop()
	if name == "socket_accept" {
		if s.listener == nil {
			return Value{}, fmt.Errorf("socket is not a stream listener")
		}
		r.reader.Lock()
		defer r.reader.Unlock()
		conn, err := s.listener.Accept()
		if err != nil {
			return Value{}, contextError(ctx, err)
		}
		if secure, ok := conn.(*tls.Conn); ok {
			if err = secure.HandshakeContext(ctx); err != nil {
				conn.Close()
				return Value{}, err
			}
		}
		if err = ctx.Err(); err != nil {
			conn.Close()
			return Value{}, err
		}
		next := &socketConnection{conn: conn}
		return vm.networkHandle("Socket", next, next)
	}
	if name == "socket_read" || name == "socket_receive_from" {
		size := int64(65536)
		if len(args) > 1 {
			if args[1].Kind != "int" {
				return Value{}, fmt.Errorf("length must be an integer")
			}
			size = args[1].I
		}
		if size < 1 || size > networkBufferLimit {
			return Value{}, fmt.Errorf("length must be between 1 and 67108864")
		}
		r.reader.Lock()
		defer r.reader.Unlock()
		data := make([]byte, int(size))
		var n int
		if name == "socket_receive_from" {
			if s.packet == nil {
				return Value{}, fmt.Errorf("receive_from requires a packet listener")
			}
			var addr net.Addr
			n, addr, err = s.packet.ReadFrom(data)
			if err != nil {
				return Value{}, contextError(ctx, err)
			}
			return fields(field("data", String(string(data[:n]))), field("address", String(addr.String()))), nil
		}
		if s.conn == nil {
			return Value{}, fmt.Errorf("read requires a connected socket")
		}
		n, err = s.conn.Read(data)
		if err != nil && err != io.EOF {
			return Value{}, contextError(ctx, err)
		}
		return String(string(data[:n])), ctx.Err()
	}
	data, err := requireText(args[1], "data")
	if err != nil {
		return Value{}, err
	}
	if len(data) > networkBufferLimit {
		return Value{}, fmt.Errorf("write exceeds 64 MiB")
	}
	r.writer.Lock()
	defer r.writer.Unlock()
	if name == "socket_send_to" {
		if s.packet == nil {
			return Value{}, fmt.Errorf("send_to requires a packet listener")
		}
		address, e := requireText(args[2], "address")
		if e != nil {
			return Value{}, e
		}
		var addr net.Addr
		switch s.packet.(type) {
		case *net.UDPConn:
			family := "ip"
			if s.network == "udp4" || s.packet.LocalAddr().(*net.UDPAddr).IP.To4() != nil {
				family = "ip4"
			} else if s.network == "udp6" || !s.packet.LocalAddr().(*net.UDPAddr).IP.IsUnspecified() {
				family = "ip6"
			}
			addr, err = resolvePacketAddress(ctx, address, family)
		case *net.UnixConn:
			addr, err = net.ResolveUnixAddr("unixgram", address)
		default:
			err = fmt.Errorf("unsupported packet socket")
		}
		if err != nil {
			return Value{}, err
		}
		n, err := s.packet.WriteTo([]byte(data), addr)
		return Int(int64(n)), contextError(ctx, err)
	}
	if s.conn == nil {
		return Value{}, fmt.Errorf("write requires a connected socket")
	}
	n := 0
	if _, ok := s.conn.(*net.UDPConn); ok {
		n, err = s.conn.Write([]byte(data))
	} else if s.conn.LocalAddr().Network() == "unixgram" {
		n, err = s.conn.Write([]byte(data))
	} else {
		for n < len(data) {
			var written int
			written, err = s.conn.Write([]byte(data[n:]))
			n += written
			if err != nil {
				break
			}
			if written == 0 {
				err = io.ErrShortWrite
				break
			}
		}
	}
	return Int(int64(n)), contextError(ctx, err)
}

// Resolve packet destinations with the operation context, including DNS.
func resolvePacketAddress(ctx context.Context, address string, family string) (net.Addr, error) {
	host, service, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	port, err := net.DefaultResolver.LookupPort(ctx, "udp", service)
	if err != nil {
		return nil, err
	}
	zone := ""
	if index := strings.LastIndexByte(host, '%'); index >= 0 {
		zone, host = host[index+1:], host[:index]
	}
	if ip := net.ParseIP(host); ip != nil {
		if _, err := choosePacketIP([]net.IPAddr{{IP: ip}}, family); err != nil {
			return nil, err
		}
		return &net.UDPAddr{IP: ip, Port: port, Zone: zone}, nil
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("no IP address for packet destination")
	}
	ip, err := choosePacketIP(ips, family)
	if err != nil {
		return nil, err
	}
	return &net.UDPAddr{IP: ip.IP, Port: port, Zone: ip.Zone}, nil
}

func choosePacketIP(ips []net.IPAddr, family string) (net.IPAddr, error) {
	for _, ip := range ips {
		if len(ip.IP) > 0 && (family == "ip" || family == "ip4" && ip.IP.To4() != nil || family == "ip6" && ip.IP.To4() == nil) {
			return ip, nil
		}
	}
	return net.IPAddr{}, fmt.Errorf("no compatible IP address for packet destination")
}
