// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package signing

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"testing"
)

func TestRootFirstPEMChain(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := func(id int64, ca bool) []byte {
		tpl := &x509.Certificate{SerialNumber: big.NewInt(id), IsCA: ca, BasicConstraintsValid: true}
		der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
		if err != nil {
			t.Fatal(err)
		}
		return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	}
	root, mid, app := cert(1, true), cert(2, true), cert(3, false)
	for _, chain := range [][]byte{bytes.Join([][]byte{root, mid, app}, nil), bytes.Join([][]byte{app, mid, root}, nil)} {
		leaf, err := Leaf(chain)
		if err != nil || leaf.SerialNumber.Int64() != 3 {
			t.Fatal("wrong signing identity", err)
		}
	}
	if _, err := Leaf(bytes.Join([][]byte{app, cert(4, false)}, nil)); err == nil {
		t.Fatal("ambiguous certificates accepted")
	}
	if _, err := Leaf(root); err == nil {
		t.Fatal("CA accepted as an app certificate")
	}
}
