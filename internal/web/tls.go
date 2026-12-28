package web

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"
	"sync"
	"time"
)

// ServerTLS reads the certificate again when its file changes, so a renewal needs no restart.
func ServerTLS(cert, key, ca string) (*tls.Config, error) {
	first, err := tls.LoadX509KeyPair(cert, key)
	if err != nil {
		return nil, err
	}
	var mu sync.Mutex
	cur, mod := &first, modTime(cert)
	c := &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		mu.Lock()
		defer mu.Unlock()
		if m := modTime(cert); !m.Equal(mod) {
			if x, err := tls.LoadX509KeyPair(cert, key); err == nil {
				cur, mod = &x, m
			}
		}
		return cur, nil
	}}
	if ca != "" {
		b, err := os.ReadFile(ca)
		if err != nil {
			return nil, err
		}
		c.ClientCAs = x509.NewCertPool()
		if !c.ClientCAs.AppendCertsFromPEM(b) {
			return nil, fmt.Errorf("%s holds no certificate", ca)
		}
		c.ClientAuth = tls.VerifyClientCertIfGiven
	}
	return c, nil
}

func modTime(p string) time.Time {
	fi, err := os.Stat(p)
	if err != nil {
		return time.Time{}
	}
	return fi.ModTime()
}
