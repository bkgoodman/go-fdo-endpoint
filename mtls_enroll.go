// SPDX-FileCopyrightText: (C) 2026 Dell Technologies
// SPDX-License-Identifier: Apache 2.0

package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"

	"github.com/fido-device-onboard/go-fdo/fsim"
)

// MTLSEnrollConfig asks the owner, through fdo.credentials Enrolled Credentials, to sign a
// CSR for a client certificate (e.g. the DAP agent's mTLS identity). The private key is
// generated on the device and never leaves it.
type MTLSEnrollConfig struct {
	Enabled      bool   `yaml:"enabled"`
	CredentialID string `yaml:"credential_id"` // default "device-mtls-cert"
	KeyPath      string `yaml:"key_path"`      // EC private key (PEM); generated if missing
	CertPath     string `yaml:"cert_path"`     // signed client certificate (PEM) written here
	CAPath       string `yaml:"ca_path"`       // CA certificate(s) (PEM) written here, if the owner returns them
	SubjectCN    string `yaml:"subject_cn"`    // CSR subject common name
}

func loadOrCreateECKey(path string) (*ecdsa.PrivateKey, error) {
	if b, err := os.ReadFile(path); err == nil {
		blk, _ := pem.Decode(b)
		if blk == nil {
			return nil, fmt.Errorf("no PEM block in %s", path)
		}
		if k, err := x509.ParseECPrivateKey(blk.Bytes); err == nil {
			return k, nil
		}
		k, err := x509.ParsePKCS8PrivateKey(blk.Bytes)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
		ec, ok := k.(*ecdsa.PrivateKey)
		if !ok {
			return nil, fmt.Errorf("%s is not an EC key", path)
		}
		return ec, nil
	}
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalECPrivateKey(k)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der}), 0o600); err != nil {
		return nil, err
	}
	return k, nil
}

// setupMTLSEnroll adds the enrollment request to the credentials module and installs the
// handler that writes the signed certificate (and CA) when the owner responds.
func setupMTLSEnroll(dev *fsim.CredentialsDevice, cfg MTLSEnrollConfig) error {
	if !cfg.Enabled {
		return nil
	}
	if cfg.CredentialID == "" {
		cfg.CredentialID = "device-mtls-cert"
	}
	if cfg.KeyPath == "" || cfg.CertPath == "" {
		return fmt.Errorf("mtls_enroll: key_path and cert_path are required")
	}
	key, err := loadOrCreateECKey(cfg.KeyPath)
	if err != nil {
		return fmt.Errorf("mtls_enroll: %w", err)
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: cfg.SubjectCN}}, key)
	if err != nil {
		return fmt.Errorf("mtls_enroll: create CSR: %w", err)
	}
	dev.EnrollmentRequests = append(dev.EnrollmentRequests, fsim.EnrollmentRequest{
		CredentialID:   cfg.CredentialID,
		CredentialType: fsim.CredentialTypeX509Cert,
		RequestData:    pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: csr}),
	})
	prev := dev.OnEnrolledCredentialReceived
	dev.OnEnrolledCredentialReceived = func(id string, credType int, data []byte, md map[string]any) error {
		// Workaround: go-fdo's owner side currently sends the credential type in place of the
		// credential id, so also accept a response that carries a certificate when ours is the
		// only enrollment request.
		if id != cfg.CredentialID && !(len(dev.EnrollmentRequests) == 1 && bytes.Contains(data, []byte("BEGIN CERTIFICATE"))) {
			if prev != nil {
				return prev(id, credType, data, md)
			}
			return nil
		}
		// data: leaf certificate PEM, optionally followed by the CA chain.
		var leaf, chain []byte
		for rest := data; ; {
			var blk *pem.Block
			blk, rest = pem.Decode(rest)
			if blk == nil {
				break
			}
			if blk.Type != "CERTIFICATE" {
				continue
			}
			if leaf == nil {
				leaf = pem.EncodeToMemory(blk)
			} else {
				chain = append(chain, pem.EncodeToMemory(blk)...)
			}
		}
		if leaf == nil {
			return fmt.Errorf("mtls_enroll: response has no certificate")
		}
		if err := os.WriteFile(cfg.CertPath, leaf, 0o644); err != nil {
			return err
		}
		if cfg.CAPath != "" && len(chain) > 0 {
			if err := os.WriteFile(cfg.CAPath, chain, 0o644); err != nil {
				return err
			}
		}
		fmt.Printf("[MTLS ENROLL] certificate written to %s (CA: %d bytes)\n", cfg.CertPath, len(chain))
		return nil
	}
	fmt.Printf("[MTLS ENROLL] requesting %q (CN=%s, key %s)\n", cfg.CredentialID, cfg.SubjectCN, cfg.KeyPath)
	return nil
}
