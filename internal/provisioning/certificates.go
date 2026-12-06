// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

// Package provisioning handles Huawei signing assets independently of CLI I/O.
package provisioning

import (
	"context"
	"errors"
)

type API interface {
	Post(context.Context, string, any, any) error
}

type Certificate struct {
	ID        string `json:"id"`
	Name      string `json:"certName"`
	Type      int    `json:"certType"`
	ExpiresAt int64  `json:"expireTime"`
}

func ListReleaseCertificates(ctx context.Context, api API) ([]Certificate, error) {
	entries, err := releaseEntries(ctx, api)
	if err != nil {
		return nil, err
	}
	certs := make([]Certificate, len(entries))
	for i, e := range entries {
		certs[i] = e.Certificate
	}
	return certs, nil
}

type certEntry struct {
	Certificate
	DownloadURL string `json:"certDownloadUrl"`
}

const release = 2

func releaseEntries(ctx context.Context, api API) ([]certEntry, error) {
	var response struct {
		Info *[]certEntry `json:"certInfo"`
		List *[]certEntry `json:"certList"`
	}
	err := api.Post(ctx, "/api/publish/v3/cert/list", map[string]int{"certType": release}, &response)
	if err != nil {
		return nil, err
	}
	if response.Info != nil && response.List != nil {
		return nil, errors.New("ambiguous certificate lists in response")
	}
	list := response.Info
	if list == nil {
		list = response.List
	}
	if list == nil {
		return nil, errors.New("certificate list missing from response")
	}
	for _, cert := range *list {
		if cert.ID == "" || cert.Type != release {
			return nil, errors.New("invalid release certificate in response")
		}
	}
	return *list, nil
}
