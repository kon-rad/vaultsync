package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"net"
	"os"
	"time"
)

// Pairing pins one ephemeral TLS certificate and authenticates the client with
// a random bearer secret. A replacement listener cannot collect the secret.
type pairing struct {
	Port        int    `json:"port"`
	Fingerprint string `json:"fingerprint"`
	Token       string `json:"token"`
}

func newListener() (net.Listener, pairing, error) {
	var pair pairing
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, pair, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return nil, pair, err
	}
	now := time.Now()
	template := x509.Certificate{SerialNumber: serial, NotBefore: now.Add(-time.Minute), NotAfter: now.AddDate(1, 0, 0), IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	if err != nil {
		return nil, pair, err
	}
	var token [32]byte
	if _, err := rand.Read(token[:]); err != nil {
		return nil, pair, err
	}
	config := &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	listener, err := tls.Listen("tcp4", "127.0.0.1:0", config)
	if err != nil {
		return nil, pair, err
	}
	digest := sha256.Sum256(der)
	pair = pairing{listener.Addr().(*net.TCPAddr).Port, hex.EncodeToString(digest[:]), base64.StdEncoding.EncodeToString(token[:])}
	return listener, pair, nil
}

func writePairFile(path string, pair pairing) (func(), error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, fmt.Errorf("create new pairing file: %w", err)
	}
	info, err := file.Stat()
	if err == nil {
		err = json.NewEncoder(file).Encode(pair)
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	remove := func() {
		if current, e := os.Lstat(path); e == nil && info != nil && os.SameFile(info, current) {
			_ = os.Remove(path)
		}
	}
	if err != nil {
		remove()
		return nil, err
	}
	return remove, nil
}
