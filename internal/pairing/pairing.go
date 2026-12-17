// Package pairing exchanges a single approved worker bundle through a
// short-lived operator invitation. Discovery hints never establish trust.
package pairing

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"grid.local/grid/internal/config"
	"grid.local/grid/internal/pki"
	"grid.local/grid/internal/tailnet"
)

const Port = "55053"
const beacon = "GRID-pair-v1 "

var encoding = base32.StdEncoding.WithPadding(base32.NoPadding)
var invalid = errors.New("Pairing failed. Check the private address, invitation code and expiry.")
var unavailable = errors.New("Cannot reach the invitation. Check the private network, device access and TCP 55053.")

func Code() string { return rand.Text() }
func host(rpc string) string {
	h, p, e := net.SplitHostPort(rpc)
	n, err := strconv.Atoi(p)
	if e != nil || err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != p || (!config.PrivateIPv4(h) && !tailnet.IPv4(h) && h != "127.0.0.1") {
		return ""
	}
	return h
}
func Valid(rpc string) bool { return host(rpc) != "" }
func mac(code, domain string, data []byte) []byte {
	m := hmac.New(sha256.New, []byte(code))
	io.WriteString(m, "GRID-pair-v1 "+domain+"\x00")
	m.Write(data)
	return m.Sum(nil)
}

type bundle struct{ Cert, Key []byte }

// Serve is deliberately serial. The first authenticated exchange consumes
// the invitation even if writing the response fails.
func Serve(ctx context.Context, l net.Listener, rpc, dir, code string, issue func(string) error) error {
	return ServePeer(ctx, l, rpc, dir, code, "", issue)
}

// ServePeer additionally scopes an overlay invitation to the approved worker IP.
func ServePeer(ctx context.Context, l net.Listener, rpc, dir, code, peer string, issue func(string) error) error {
	defer l.Close()
	if !Valid(rpc) || len(code) != 26 || !ValidPeer(rpc, peer) {
		return invalid
	}
	cert, e := pki.Pair(dir, "controller")
	if e != nil {
		return invalid
	}
	ca, e := os.ReadFile(filepath.Join(dir, "ca.pem"))
	if e != nil || len(ca) > 4096 {
		return invalid
	}
	header := binary.BigEndian.AppendUint16(nil, uint16(len(ca)))
	header = append(header, ca...)
	header = append(header, mac(code, "authority "+rpc, ca)...)
	stop := context.AfterFunc(ctx, func() { l.Close() })
	defer stop()
	for {
		c, e := l.Accept()
		if e != nil {
			return errors.New("invitation closed or expired")
		}
		ip, _, _ := net.SplitHostPort(c.RemoteAddr().String())
		if !allowedPeer(rpc, peer, ip) {
			c.Close()
			continue
		}
		c.SetDeadline(time.Now().Add(5 * time.Second))
		used, err := func() (bool, error) {
			defer c.Close()
			if _, err := c.Write(header); err != nil {
				return false, invalid
			}
			conn := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13})
			proof := make([]byte, 32)
			if _, err := io.ReadFull(conn, proof); err != nil {
				return false, invalid
			}
			state := conn.ConnectionState()
			binding, err := state.ExportKeyingMaterial("GRID-pair-v1", nil, 32)
			if err != nil || !hmac.Equal(proof, mac(code, "claim "+rpc, binding)) || ctx.Err() != nil {
				return false, invalid
			}
			tmp, err := os.MkdirTemp(dir, ".invite-")
			if err != nil {
				return true, invalid
			}
			defer os.RemoveAll(tmp)
			path := filepath.Join(tmp, "bundle")
			if err = issue(path); err != nil {
				return true, err
			}
			cert, err := os.ReadFile(filepath.Join(path, "worker.pem"))
			if err != nil {
				return true, invalid
			}
			key, err := os.ReadFile(filepath.Join(path, "worker.key"))
			if err != nil || ctx.Err() != nil {
				return true, invalid
			}
			return true, json.NewEncoder(conn).Encode(bundle{cert, key})
		}()
		if used {
			return err
		}
	}
}

func ValidPeer(rpc, peer string) bool {
	if h := host(rpc); tailnet.IPv4(h) {
		return tailnet.IPv4(peer) && peer != h
	}
	return peer == ""
}

func allowedPeer(rpc, peer, ip string) bool {
	if tailnet.IPv4(host(rpc)) {
		return ip == peer
	}
	return ip == "127.0.0.1" || config.PrivateIPv4(ip)
}

func Claim(ctx context.Context, rpc, code, dest string) error {
	return claim(ctx, rpc, net.JoinHostPort(host(rpc), Port), code, dest)
}
func claim(ctx context.Context, rpc, endpoint, code, dest string) error {
	code = strings.ToUpper(strings.TrimSpace(code))
	if _, e := encoding.DecodeString(code); e != nil || len(code) != 26 || !Valid(rpc) {
		return invalid
	}
	if _, e := os.Lstat(dest); !os.IsNotExist(e) {
		return errors.New("A bundle already exists. Use Connection to enroll it or contact your administrator.")
	}
	dialer, e := tailnet.Dialer(ctx, endpoint, 4*time.Second)
	if e != nil {
		return e
	}
	c, e := dialer.DialContext(ctx, "tcp4", endpoint)
	if e != nil {
		return unavailable
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	c.SetDeadline(time.Now().Add(8 * time.Second))
	var size uint16
	if binary.Read(c, binary.BigEndian, &size) != nil || size == 0 || size > 4096 {
		return invalid
	}
	ca, tag := make([]byte, size), make([]byte, 32)
	if _, e = io.ReadFull(c, ca); e != nil {
		return invalid
	}
	roots := x509.NewCertPool()
	if _, e = io.ReadFull(c, tag); e != nil || !hmac.Equal(tag, mac(code, "authority "+rpc, ca)) || !roots.AppendCertsFromPEM(ca) {
		return invalid
	}
	conn := tls.Client(c, &tls.Config{RootCAs: roots, ServerName: host(rpc), MinVersion: tls.VersionTLS13})
	if conn.HandshakeContext(ctx) != nil {
		return errors.New("Controller certificate check failed. Verify the address, date and certificate.")
	}
	state := conn.ConnectionState()
	binding, e := state.ExportKeyingMaterial("GRID-pair-v1", nil, 32)
	if e != nil {
		return invalid
	}
	if _, e = conn.Write(mac(code, "claim "+rpc, binding)); e != nil {
		return invalid
	}
	var b bundle
	if json.NewDecoder(io.LimitReader(conn, 16384)).Decode(&b) != nil {
		return invalid
	}
	pair, e := tls.X509KeyPair(b.Cert, b.Key)
	if e != nil {
		return invalid
	}
	leaf, e := x509.ParseCertificate(pair.Certificate[0])
	if e != nil {
		return invalid
	}
	if _, e = leaf.Verify(x509.VerifyOptions{Roots: roots, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); e != nil {
		return invalid
	}
	stage, e := os.MkdirTemp(filepath.Dir(dest), ".pair-")
	if e != nil {
		return invalid
	}
	defer os.RemoveAll(stage)
	for name, data := range map[string][]byte{"worker.pem": b.Cert, "worker.key": b.Key, "ca.pem": ca} {
		if os.WriteFile(filepath.Join(stage, name), data, 0600) != nil {
			return invalid
		}
	}
	if ctx.Err() != nil || os.Rename(stage, dest) != nil {
		return invalid
	}
	return nil
}

// Announce sends only the private gRPC endpoint on the selected LAN.
func Announce(ctx context.Context, rpc string) {
	h := host(rpc)
	if !config.PrivateIPv4(h) {
		return
	}
	ip := net.ParseIP(h).To4()
	addrs, _ := net.InterfaceAddrs()
	for _, addr := range addrs {
		n, ok := addr.(*net.IPNet)
		if !ok || !n.IP.Equal(ip) || len(n.Mask) != 4 {
			continue
		}
		dst := make(net.IP, 4)
		for i := range dst {
			dst[i] = ip[i] | ^n.Mask[i]
		}
		if !dst.IsPrivate() {
			return
		}
		c, err := net.DialUDP("udp4", &net.UDPAddr{IP: ip}, &net.UDPAddr{IP: dst, Port: 55054})
		if err != nil {
			return
		}
		defer c.Close()
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				c.Write([]byte(beacon + rpc))
			}
		}
	}
}
func hint(data, ip string) string {
	rpc, ok := strings.CutPrefix(data, beacon)
	if !ok || !config.PrivateIPv4(ip) || host(rpc) != ip {
		return ""
	}
	return rpc
}
func Discover(ctx context.Context) string {
	c, e := net.ListenUDP("udp4", &net.UDPAddr{Port: 55054})
	if e != nil {
		return ""
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	c.SetReadDeadline(time.Now().Add(3500 * time.Millisecond))
	var buf [128]byte
	for i := 0; i < 256; i++ {
		n, addr, e := c.ReadFromUDP(buf[:])
		if e != nil {
			return ""
		}
		if rpc := hint(string(buf[:n]), addr.IP.String()); rpc != "" {
			return rpc
		}
	}
	return ""
}
