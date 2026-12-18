// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

// Package provisioning handles Huawei signing assets independently of CLI I/O.
package provisioning

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

const (
	CertTypeDebug       = 1
	CertTypeRelease     = 2
	CertTypeInHouse     = 3
	CertTypeBinary      = 4
	CertTypeDeveloperID = 6

	ProvisionTypeDebug          = 1
	ProvisionTypeRelease        = 2
	ProvisionTypeInHouse        = 3
	ProvisionTypeSpecificDevice = 6
	ProvisionTypeDeveloperID    = 9

	MaxDeveloperIDCertificates = 5

	DeveloperIDWhitelistEmail = "agconnect@huawei.com"
	DeveloperIDWhitelistDoc   = "https://developer.huawei.com/consumer/cn/doc/doccenter-getting-started/hdc-developerid-cert-0000002794640291"
	DeveloperIDProfileDoc     = "https://developer.huawei.com/consumer/cn/doc/doccenter-getting-started/hdc-developerid-profile-0000002765044148"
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

func ParseCertKind(kind string) (int, error) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "", "release", "2":
		return CertTypeRelease, nil
	case "developer-id", "developer_id", "devid", "6":
		return CertTypeDeveloperID, nil
	default:
		return 0, fmt.Errorf("unsupported certificate type %q (supported: release, developer-id)", kind)
	}
}

func CertKindLabel(certType int) string {
	switch certType {
	case CertTypeDeveloperID:
		return "Developer ID"
	case CertTypeRelease:
		return "release"
	case CertTypeDebug:
		return "debug"
	case CertTypeInHouse:
		return "in-house"
	case CertTypeBinary:
		return "binary"
	default:
		return fmt.Sprintf("type %d", certType)
	}
}

func FormatDeveloperIDError(err error, scope string) error {
	if err == nil {
		return nil
	}
	msg := strings.ToLower(err.Error())
	switch scope {
	case "certificate":
		if strings.Contains(msg, "204144856") || strings.Contains(msg, "no permission") {
			return fmt.Errorf("%w (Developer ID certificates are currently restricted by whitelist; send an application email to %s following %s)", err, DeveloperIDWhitelistEmail, DeveloperIDWhitelistDoc)
		}
	case "profile":
		if strings.Contains(msg, "204144803") || strings.Contains(msg, "not an internal developer") || strings.Contains(msg, "204144856") || strings.Contains(msg, "no permission") {
			return fmt.Errorf("%w (Developer ID Profiles are whitelisted per APP ID; ensure this APP ID has Developer ID permission approved via %s following %s)", err, DeveloperIDWhitelistEmail, DeveloperIDWhitelistDoc)
		}
	}
	return err
}

func ListReleaseCertificates(ctx context.Context, api API) ([]Certificate, error) {
	return ListCertificates(ctx, api, CertTypeRelease)
}

func ListCertificates(ctx context.Context, api API, certType int) ([]Certificate, error) {
	entries, err := certEntries(ctx, api, certType)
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

func releaseEntries(ctx context.Context, api API) ([]certEntry, error) {
	return certEntries(ctx, api, CertTypeRelease)
}

func certEntries(ctx context.Context, api API, certType int) ([]certEntry, error) {
	var response struct {
		Info *[]certEntry `json:"certInfo"`
		List *[]certEntry `json:"certList"`
	}
	err := api.Post(ctx, "/api/publish/v3/cert/list", map[string]int{"certType": certType}, &response)
	if err != nil {
		if certType == CertTypeDeveloperID {
			return nil, FormatDeveloperIDError(err, "certificate")
		}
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
		if cert.ID == "" || cert.Type != certType {
			return nil, fmt.Errorf("invalid %s certificate in response", CertKindLabel(certType))
		}
	}
	return *list, nil
}
