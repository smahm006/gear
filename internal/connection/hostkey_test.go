package connection

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"slices"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestSSHHostKeys(t *testing.T) {
	ecdsa_key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generating ecdsa key: %v", err)
	}
	rsa_key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generating rsa key: %v", err)
	}
	ecdsa_signer := testSigner(t, ecdsa_key)
	rsa_signer := testSigner(t, rsa_key)
	srv := startTestSSHServer(t, testSSHPassword, ecdsa_signer, rsa_signer)

	// A server usually holds several host keys while known_hosts records only
	// one of them, so the client has to ask for a type it can verify.
	t.Run("recorded types", func(t *testing.T) {
		tests := []struct {
			name string
			line string
		}{
			{name: "ed25519", line: srv.hostKeyLine(srv.signer)},
			{name: "ecdsa", line: srv.hostKeyLine(ecdsa_signer)},
			{name: "rsa", line: srv.hostKeyLine(rsa_signer)},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				host, cfg := newTestSSHHostWithKey(t, srv, tt.line)
				conn := NewSSH(host, cfg)

				err := conn.Connect(t.Context())
				defer conn.Close(t.Context())

				if err != nil {
					t.Errorf("Connect() error = %v", err)
				}
			})
		}
	})

	t.Run("recorded rsa prefers sha2", func(t *testing.T) {
		host, cfg := newTestSSHHostWithKey(t, srv, srv.hostKeyLine(rsa_signer))
		callback, err := hostKeyCallback(host, cfg)
		if err != nil {
			t.Fatalf("hostKeyCallback: %v", err)
		}

		algorithms := hostKeyAlgorithms(callback, srv.addr, srv.listener.Addr())

		// Certificates have their own priority. Compare only plain keys.
		var plain []string
		for _, algorithm := range algorithms {
			if !strings.Contains(algorithm, "-cert") {
				plain = append(plain, algorithm)
			}
		}
		for _, algorithm := range []string{ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSASHA512} {
			if i := slices.Index(plain, algorithm); i < 0 || i > 1 {
				t.Errorf("plain host keys = %v, want %s in the first two", plain, algorithm)
			}
		}
	})

	t.Run("changed key", func(t *testing.T) {
		host, cfg := newTestSSHHostWithKey(t, srv, srv.hostKeyLine(newTestEd25519Signer(t)))
		conn := NewSSH(host, cfg)

		err := conn.Connect(t.Context())
		defer conn.Close(t.Context())

		if err == nil {
			t.Error("Connect() error = nil, want a host key mismatch")
		}
	})

	// Preferring the recorded key types must not demote certificates, or a host
	// trusted through @cert-authority would present a plain key and be refused.
	t.Run("certificate authority", func(t *testing.T) {
		ca := newTestEd25519Signer(t)
		certified := newTestEd25519Signer(t)
		cert := &ssh.Certificate{
			Key:             certified.PublicKey(),
			CertType:        ssh.HostCert,
			ValidPrincipals: []string{"127.0.0.1"},
			ValidBefore:     ssh.CertTimeInfinity,
		}
		if err := cert.SignCert(rand.Reader, ca); err != nil {
			t.Fatalf("signing host certificate: %v", err)
		}
		cert_signer, err := ssh.NewCertSigner(cert, certified)
		if err != nil {
			t.Fatalf("building certificate signer: %v", err)
		}
		srv := startTestSSHServer(t, testSSHPassword, cert_signer)
		host, cfg := newTestSSHHostWithKey(t, srv, "@cert-authority "+srv.hostKeyLine(ca))
		conn := NewSSH(host, cfg)

		err = conn.Connect(t.Context())
		defer conn.Close(t.Context())

		if err != nil {
			t.Fatalf("Connect() error = %v", err)
		}
	})

	t.Run("insecure override", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			enable bool
		}{
			{name: "default"},
			{name: "enabled in inventory", enable: true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				host, cfg := newTestSSHHostWithKey(t, srv, srv.hostKeyLine(newTestEd25519Signer(t)))
				cfg.InsecureHostKeys = true
				if tc.enable {
					host.Variables["gear_ssh_host_key_checking"] = true
				}
				conn := NewSSH(host, cfg)

				err := conn.Connect(t.Context())
				defer conn.Close(t.Context())

				if err != nil {
					t.Fatalf("Connect() error = %v, want --insecure-host-keys to bypass the mismatch", err)
				}
			})
		}
	})
}
