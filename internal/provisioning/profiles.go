// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package provisioning

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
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
	DistributionType    string    `json:"distributionType,omitempty"`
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
	doc, err := readSignedProfile(data)
	if err != nil {
		return result, err
	}
	if doc.Bundle.AppID != appID {
		return result, errors.New("invalid signed profile identity or validity")
	}
	now := time.Now().Unix()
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
		ID: id, AppID: appID, Bundle: doc.Bundle.Name, Type: doc.Type, DistributionType: doc.Distribution, Product: product,
		CertID: p.CertID, ExpiresAt: time.UnixMilli(expires).UTC(),
		CertificateSHA256: fmt.Sprintf("%x", sha256.Sum256(cert.Raw)),
		SHA256:            fmt.Sprintf("%x", sha256.Sum256(data)),
		Data:              data, embeddedCertificate: []byte(embedded),
	}, nil
}

type profileDocument struct {
	Distribution string `json:"app-distribution-type"`
	Type         string `json:"type"`
	Validity     struct {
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

func readSignedProfile(data []byte) (profileDocument, error) {
	var doc profileDocument
	cms, err := pkcs7.Parse(data)
	if err != nil || len(cms.Signers) == 0 || cms.Verify() != nil {
		return doc, errors.New("invalid profile CMS signature")
	}
	now := time.Now().Unix()
	if json.Unmarshal(cms.Content, &doc) != nil || doc.Bundle.Name == "" || doc.Validity.Start > now || doc.Validity.End <= now {
		return doc, errors.New("invalid signed profile identity or validity")
	}
	return doc, nil
}

func ParseProvisionKind(kind string) (int, error) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "debug", "1":
		return ProvisionTypeDebug, nil
	case "release", "2":
		return ProvisionTypeRelease, nil
	case "in-house", "inhouse", "3":
		return ProvisionTypeInHouse, nil
	case "specific-device", "specific_device", "device", "6":
		return ProvisionTypeSpecificDevice, nil
	case "developer-id", "developer_id", "devid", "9":
		return ProvisionTypeDeveloperID, nil
	default:
		return 0, fmt.Errorf("unsupported provision type %q (supported: debug, release, in-house, specific-device, developer-id)", kind)
	}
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
	case ProvisionTypeDebug, ProvisionTypeRelease, ProvisionTypeInHouse, ProvisionTypeSpecificDevice, ProvisionTypeDeveloperID:
	default:
		return errors.New("invalid provisionType (supported: 1=debug, 2=release, 3=in-house, 6=specific-device, 9=developer-id)")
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

// DeveloperIDCertificate validates the signed local-install Profile without
// looking up (or changing) the user's AppGallery signing defaults.
func DeveloperIDCertificate(data []byte, bundle string) (*x509.Certificate, error) {
	doc, err := readSignedProfile(data)
	if err != nil {
		return nil, err
	}
	if doc.Type != "release" || doc.Distribution != "developer_id" {
		return nil, errors.New("local installation requires a Developer ID release Profile (developer_id)")
	}
	if doc.Bundle.Name != bundle {
		return nil, errors.New("Developer ID Profile does not match bundleName")
	}
	cert, err := signing.Leaf([]byte(doc.Bundle.Release))
	if err != nil {
		return nil, errors.New("missing or invalid Developer ID distribution certificate")
	}
	now := time.Now()
	if now.Before(cert.NotBefore) || !now.Before(cert.NotAfter) {
		return nil, errors.New("Developer ID certificate outside validity period")
	}
	return cert, nil
}
