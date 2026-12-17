// Package pki creates offline development certificates. Only grid-cert needs
// access to the signing key. Controllers and workers load their own leaves.
package pki

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"net"
	"os"
	"path/filepath"
	"time"

	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/tailnet"
)

func write(dir, name string, data []byte) error {
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Close())
}

func create(dir, name string, leaf *x509.Certificate, issuer *tls.Certificate) ([]byte, error) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	parent, signer := leaf, any(key)
	if issuer != nil {
		parent, err = x509.ParseCertificate(issuer.Certificate[0])
		if err != nil {
			return nil, err
		}
		signer = issuer.PrivateKey
		if parent.NotAfter.Before(leaf.NotAfter) {
			leaf.NotAfter = parent.NotAfter
		}
	}
	leaf.NotBefore = time.Now().Add(-time.Minute)
	der, err := x509.CreateCertificate(rand.Reader, leaf, parent, pub, signer)
	if err != nil {
		return nil, err
	}
	raw, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	if err = write(dir, name+".key", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: raw})); err != nil {
		return nil, err
	}
	return der, write(dir, name+".pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func Init(dir string) error {
	return initCA(dir, nil)
}

func InitLAN(dir string, ip net.IP) error {
	if ip.To4() == nil || !ip.IsPrivate() {
		return errors.New("expected a private IPv4 SAN")
	}
	return initCA(dir, ip.To4())
}

func InitTailscale(dir, host string) error {
	if !tailnet.IPv4(host) {
		return errors.New("expected a literal Tailscale IPv4 SAN")
	}
	return initCA(dir, net.ParseIP(host).To4())
}

func initCA(dir string, lan net.IP) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	ca := &x509.Certificate{Subject: pkix.Name{CommonName: "GRID local CA"}, IsCA: true, BasicConstraintsValid: true, MaxPathLenZero: true,
		KeyUsage: x509.KeyUsageCertSign, NotAfter: time.Now().AddDate(2, 0, 0)}
	if _, err := create(dir, "ca", ca, nil); err != nil {
		return err
	}
	signer, err := Pair(dir, "ca")
	if err != nil {
		return err
	}
	server := &x509.Certificate{Subject: pkix.Name{CommonName: "GRID controller"}, DNSNames: []string{"localhost"},
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
		KeyUsage:    x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, NotAfter: time.Now().AddDate(0, 6, 0)}
	if lan != nil {
		server.IPAddresses = append(server.IPAddresses, lan)
	}
	if _, err = create(dir, "controller", server, &signer); err != nil {
		return err
	}
	token := make([]byte, 32)
	if _, err = rand.Read(token); err != nil {
		return err
	}
	return write(dir, "operator.token", []byte(hex.EncodeToString(token)))
}

func Issue(dir, bundle, id string) ([]byte, error) {
	if !scheduler.ValidID(id) {
		return nil, errors.New("invalid worker ID")
	}
	signer, err := Pair(dir, "ca")
	if err != nil {
		return nil, err
	}
	if err = os.Mkdir(bundle, 0700); err != nil {
		return nil, err
	}
	if err = write(bundle, "ca.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: signer.Certificate[0]})); err != nil {
		return nil, err
	}
	leaf := &x509.Certificate{Subject: pkix.Name{CommonName: id}, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}, NotAfter: time.Now().AddDate(0, 0, 30)}
	der, err := create(bundle, "worker", leaf, &signer)
	if err != nil {
		return nil, err
	}
	fp := sha256.Sum256(der)
	return fp[:], nil
}

func Pair(dir, name string) (tls.Certificate, error) {
	return tls.LoadX509KeyPair(filepath.Join(dir, name+".pem"), filepath.Join(dir, name+".key"))
}

func Roots(dir string) (*x509.CertPool, error) {
	data, err := os.ReadFile(filepath.Join(dir, "ca.pem"))
	if err != nil {
		return nil, err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(data) {
		return nil, errors.New("invalid GRID CA")
	}
	return roots, nil
}
