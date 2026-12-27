package main

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"
)

var certDir string

type issuer struct {
	cert *x509.Certificate
	key  crypto.Signer
}

var serial = int64(100)

func pemFile(name, kind string, der ...[]byte) {
	var out []byte
	for _, d := range der {
		out = append(out, pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: d})...)
	}
	must(os.WriteFile(filepath.Join(certDir, name), out, 0o600))
}

func cf(name string) string { return filepath.Join(certDir, name) }

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func issue(name string, by *issuer, useRSA bool, edit func(*x509.Certificate)) *issuer {
	serial++
	t := &x509.Certificate{
		SerialNumber: big.NewInt(serial), Subject: pkix.Name{CommonName: name, Organization: []string{"Wire, Test"}, Country: []string{"IT"}},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
	}
	edit(t)
	var key crypto.Signer
	var err error
	if useRSA {
		key, err = rsa.GenerateKey(rand.Reader, 2048)
	} else {
		key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	}
	must(err)
	parent, signer := t, key
	if by != nil {
		parent, signer = by.cert, by.key
	}
	der, err := x509.CreateCertificate(rand.Reader, t, parent, key.Public(), signer)
	must(err)
	c, err := x509.ParseCertificate(der)
	must(err)
	kb, err := x509.MarshalPKCS8PrivateKey(key)
	must(err)
	pemFile(name+".key", "PRIVATE KEY", kb)
	pemFile(name+".crt", "CERTIFICATE", der)
	return &issuer{c, key}
}

func isCA(c *x509.Certificate) {
	c.IsCA = true
	c.KeyUsage = x509.KeyUsageCertSign | x509.KeyUsageCRLSign
	c.ExtKeyUsage = nil
}

func local(c *x509.Certificate) {
	c.DNSNames = []string{"localhost", "*.wire.test"}
	c.IPAddresses = []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback}
}

func makeCerts(dir string) {
	certDir = dir
	ca := issue("ca", nil, false, isCA)
	other := issue("otherca", nil, false, isCA)
	issue("server", ca, false, local)
	issue("server2", ca, false, local)
	issue("rsaserver", ca, true, local)
	issue("wrongname", ca, false, func(c *x509.Certificate) { c.DNSNames = []string{"elsewhere.test"} })
	issue("nosan", ca, false, func(c *x509.Certificate) {})
	issue("expiredserver", ca, false, func(c *x509.Certificate) {
		local(c)
		c.NotBefore, c.NotAfter = time.Now().Add(-48*time.Hour), time.Now().Add(-24*time.Hour)
	})
	issue("client", ca, false, func(c *x509.Certificate) {})
	issue("client2", other, false, func(c *x509.Certificate) {})
	issue("expired", ca, false, func(c *x509.Certificate) {
		c.NotBefore, c.NotAfter = time.Now().Add(-48*time.Hour), time.Now().Add(-24*time.Hour)
	})
	issue("serveronly", ca, false, func(c *x509.Certificate) { c.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth} })
	issue("clientonly", ca, false, func(c *x509.Certificate) {
		local(c)
		c.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
	})
	inter := issue("inter", ca, false, isCA)
	leaf := issue("chained", inter, false, local)
	pemFile("chain.crt", "CERTIFICATE", leaf.cert.Raw, inter.cert.Raw)
	pemFile("bothca.crt", "CERTIFICATE", ca.cert.Raw, other.cert.Raw)
	must(os.WriteFile(cf("garbage.crt"), []byte("not a pem\n"), 0o600))
}

func tlsText(v uint16, certs []*x509.Certificate, sni string) string {
	cn, subject := "", ""
	if len(certs) > 0 {
		cn, subject = certs[0].Subject.CommonName, certs[0].Subject.String()
	}
	return fmt.Sprintf("%s cn=%s subject=%s sni=%s", versionText(v), cn, subject, sni)
}

func versionText(v uint16) string { return "tls " + tls.VersionName(v) }
