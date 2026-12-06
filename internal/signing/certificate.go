// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

// Package signing reads Huawei DER and PEM certificate artifacts.
package signing

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"errors"
)

// Leaf returns the sole end-entity certificate in the file. Huawei can put
// root and intermediate certificates before the app's signing certificate.
func Leaf(data []byte) (*x509.Certificate, error) {
	var certs []*x509.Certificate
	if rest := bytes.TrimSpace(data); bytes.HasPrefix(rest, []byte("-----BEGIN ")) {
		for len(rest) > 0 {
			block, tail := pem.Decode(rest)
			if block == nil || block.Type != "CERTIFICATE" || !bytes.HasPrefix(rest, []byte("-----BEGIN CERTIFICATE-----")) {
				return nil, errors.New("invalid certificate chain PEM")
			}
			cert, err := x509.ParseCertificate(block.Bytes)
			if err != nil {
				return nil, err
			}
			certs = append(certs, cert)
			rest = bytes.TrimSpace(tail)
		}
	} else {
		var err error
		certs, err = x509.ParseCertificates(data)
		if err != nil {
			return nil, errors.New("invalid DER certificate")
		}
	}
	var leaf *x509.Certificate
	for _, cert := range certs {
		if !cert.IsCA {
			if leaf != nil {
				return nil, errors.New("multiple signing certificates in one artifact")
			}
			leaf = cert
		}
	}
	if leaf == nil {
		return nil, errors.New("certificate file has no end-entity signing certificate")
	}
	return leaf, nil
}
