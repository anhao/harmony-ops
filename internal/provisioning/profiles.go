// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package provisioning

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/smallstep/pkcs7"

	"harmony-ops/internal/operations"
	"harmony-ops/internal/project"
	"harmony-ops/internal/signing"
)

type ProfileArtifact struct {
	ID                  string    `json:"profileId"`
	AppID               string    `json:"appId"`
	Bundle              string    `json:"bundleName"`
	Type                string    `json:"profileType"`
	Product             string    `json:"product"`
	CertID              string    `json:"certId,omitempty"`
	ExpiresAt           time.Time `json:"expiresAt"`
	CertificateSHA256   string    `json:"certificateSHA256"`
	SHA256              string    `json:"sha256"`
	embeddedCertificate []byte
	Data                []byte `json:"-"`
}

type ProfileClient interface {
	operations.Caller
	Download(context.Context, string, int64) ([]byte, error)
}

func FetchProfile(ctx context.Context, c ProfileClient, appID, id string, products project.Products, requestedProduct string) (ProfileArtifact, error) {
	var result ProfileArtifact
	op, _ := operations.Find("provision", "profiles")
	raw, err := op.Call(ctx, c, url.Values{"appId": {appID}, "provisionId": {id}}, nil)
	if err != nil {
		return result, err
	}
	var records struct {
		ProvisionList []struct {
			ID, AppID, CertID, ProvisionDownloadURL string
			ExpireTime                              int64
		}
	}
	if json.Unmarshal(raw, &records) != nil || len(records.ProvisionList) != 1 {
		return result, errors.New("profile query must return exactly one matching record")
	}
	p := records.ProvisionList[0]
	if p.ID != id || p.AppID != appID || p.ExpireTime <= time.Now().UnixMilli() {
		return result, errors.New("profile ID, application or expiry mismatch")
	}
	data, err := c.Download(ctx, p.ProvisionDownloadURL, 16<<20)
	if err != nil {
		return result, err
	}
	cms, err := pkcs7.Parse(data)
	if err != nil || len(cms.Signers) == 0 || cms.Verify() != nil {
		return result, errors.New("invalid profile CMS signature")
	}
	var doc struct {
		Type     string `json:"type"`
		Validity struct {
			Start int64 `json:"not-before"`
			End   int64 `json:"not-after"`
		}
		Bundle struct {
			AppID   string `json:"app-identifier"`
			Name    string `json:"bundle-name"`
			Release string `json:"distribution-certificate"`
			Debug   string `json:"development-certificate"`
		} `json:"bundle-info"`
	}
	now := time.Now().Unix()
	if json.Unmarshal(cms.Content, &doc) != nil || doc.Bundle.AppID != appID || doc.Bundle.Name == "" || doc.Validity.Start > now || doc.Validity.End <= now {
		return result, errors.New("invalid signed profile identity or validity")
	}
	product, err := products.Match(requestedProduct, doc.Type, doc.Bundle.Name)
	if err != nil {
		return result, err
	}
	embedded := doc.Bundle.Release
	if embedded == "" {
		embedded = doc.Bundle.Debug
	}
	cert, err := signing.Leaf([]byte(embedded))
	if err != nil {
		return result, err
	}
	if now < cert.NotBefore.Unix() || now >= cert.NotAfter.Unix() {
		return result, errors.New("Profile signing certificate is outside its validity period")
	}
	expires := min(time.Unix(doc.Validity.End, 0).UnixMilli(), p.ExpireTime, cert.NotAfter.UnixMilli())
	return ProfileArtifact{
		ID: id, AppID: appID, Bundle: doc.Bundle.Name, Type: doc.Type, Product: product,
		CertID: p.CertID, ExpiresAt: time.UnixMilli(expires).UTC(),
		CertificateSHA256: fmt.Sprintf("%x", sha256.Sum256(cert.Raw)),
		SHA256:            fmt.Sprintf("%x", sha256.Sum256(data)),
		Data:              data, embeddedCertificate: []byte(embedded),
	}, nil
}

func CheckProfileRequest(ctx context.Context, c operations.Caller, raw []byte) error {
	var p struct {
		AppID, CertID, ProvisionName string
		ProvisionType                int
		ACLPermissionList            []string
	}
	if json.Unmarshal(raw, &p) != nil || p.AppID == "" || p.CertID == "" || p.ProvisionName == "" {
		return errors.New("provide appId, certId, provisionName and provisionType")
	}
	switch p.ProvisionType {
	case 1, 2, 3, 6:
	default:
		return errors.New("invalid provisionType")
	}
	if len(p.ACLPermissionList) == 0 {
		return nil
	}
	op, _ := operations.Find("provision", "acl-status")
	data, err := op.Call(ctx, c, url.Values{"appId": {p.AppID}}, nil)
	if err != nil {
		return err
	}
	var states struct {
		ACLPermissionList []struct {
			Name   string
			Status *int
		}
	}
	if err = json.Unmarshal(data, &states); err != nil {
		return err
	}
	approved := map[string]bool{}
	for _, v := range states.ACLPermissionList {
		approved[v.Name] = v.Status != nil && *v.Status == 1
	}
	for _, name := range p.ACLPermissionList {
		if !approved[name] || name == "" {
			return fmt.Errorf("ACL %q has no approved application for this app", name)
		}
	}
	return nil
}
