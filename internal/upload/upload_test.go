// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package upload

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeAPI func(string, url.Values, http.Header, io.Reader, string) ([]byte, error)

func (f fakeAPI) Request(_ context.Context, _ string, path string, q url.Values, h http.Header, b io.Reader, typ string) ([]byte, error) {
	return f(path, q, h, b, typ)
}
func TestSignedTransfers(t *testing.T) {
	for _, mode := range []string{"ordinary", "multipart", "failed-part", "symbols", "symbols-parts", "symbols-part-fails", "asset", "product"} {
		t.Run(mode, func(t *testing.T) {
			const content = "abcdef"
			name := filepath.Join(t.TempDir(), "symbols.map")
			if err := os.WriteFile(name, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			sent := strings.Builder{}
			final := 0
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Storage signed" || r.Header.Get("client_id") != "" {
					t.Error("wrong storage authentication")
				}
				b, _ := io.ReadAll(r.Body)
				if r.ContentLength != int64(len(b)) {
					t.Error("wrong length")
				}
				sent.Write(b)
				if mode == "failed-part" || mode == "symbols-part-fails" && r.URL.Path == "/2" {
					http.Error(w, "failure", 503)
					return
				}
				w.Header().Set("ETag", `"tag"`)
				w.Header().Set("x-goog-generation", "generation")
			}))
			defer server.Close()
			ticket := map[string]any{"url": server.URL, "method": "PUT", "headers": map[string]string{"Authorization": "Storage signed"}, "objectId": "obj", "partObjectId": "part"}
			respond := func(v map[string]any) ([]byte, error) { v["ret"] = map[string]int{"code": 0}; return json.Marshal(v) }
			api := fakeAPI(func(path string, q url.Values, h http.Header, body io.Reader, ct string) ([]byte, error) {
				switch {
				case strings.HasSuffix(path, "/multipart/init"):
					return respond(map[string]any{"objectId": "obj", "nspUploadId": "u", "nspPartMinSize": 2, "nspPartMaxSize": 5})
				case strings.HasSuffix(path, "/multipart/parts"):
					var doc map[string]struct {
						Length int64
						SHA256 string
					}
					json.NewDecoder(body).Decode(&doc)
					part := fmt.Sprintf("additionalProp%d", sent.Len()/3+1)
					if q.Get("nspUploadId") != "u" || doc[part].Length != 3 || len(doc[part].SHA256) != 64 {
						t.Fatalf("bad ticket request %v", doc)
					}
					return respond(map[string]any{"uploadInfoMap": map[string]any{part: ticket}})
				case strings.Contains(path, "/multipart/"):
					final++
					var doc map[string]map[string]string
					json.NewDecoder(body).Decode(&doc)
					if len(doc) != 2 || doc["additionalProp2"]["etag"] != "tag" {
						t.Fatal(doc)
					}
					return respond(map[string]any{})
				case strings.HasSuffix(path, "/upload-url/"):
					if mode == "symbols-parts" || mode == "symbols-part-fails" {
						chunks := map[string]any{}
						for i := 1; i <= 2; i++ {
							key := fmt.Sprint(i)
							chunks[key] = map[string]any{"url": server.URL + "/" + key, "method": "PUT", "headers": ticket["headers"], "partSize": 3, "part_object_id": "part-" + key}
						}
						return respond(map[string]any{"reason": "success", "objectId": "symbols", "uploadId": "multipart", "uploadPartsHeaders": "etag;x-goog-generation", "data": chunks})
					}
					return respond(map[string]any{"reason": "success", "objectId": "symbols", "uploadId": "no multipart upload", "data": map[string]any{"1": ticket}})
				case strings.HasSuffix(path, "/upload-notify/"):
					final++
					wantSHA := fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
					if h.Get("x-file-sha256") != wantSHA || h.Get("x-upload-request-sha256") != wantSHA || h.Get("x-file-size") != fmt.Sprint(len(content)) {
						t.Fatal("APMS notification must include the complete file digest and byte length")
					}
					var doc struct{ Parts map[string]map[string]string }
					json.NewDecoder(body).Decode(&doc)
					if mode == "symbols-parts" {
						if h.Get("x-upload-id") != "multipart" || h.Get("x-upload-parts-headers") != "etag;x-goog-generation" || len(doc.Parts) != 2 || doc.Parts["2"]["part_object_id"] != "part-2" || doc.Parts["2"]["etag"] != "tag" {
							t.Fatal("missing APMS multipart receipt")
						}
					} else if h.Get("x-upload-id") != "no multipart upload" || doc.Parts["1"]["x-google-generation"] != "generation" {
						t.Fatal(doc)
					}
					return respond(map[string]any{"reason": "success", "data": map[string]string{"recordId": "record"}})
				case strings.HasSuffix(path, "/package-file/apply"):
					if h.Get("requestId") != "apply" {
						t.Fatal(h)
					}
					return respond(map[string]any{"data": map[string]any{"fileId": "9223372036854775806", "filePartUploadInfos": []any{map[string]any{"partNo": "1", "uploadInfo": map[string]any{"uploadUrl": server.URL, "uploadMethod": "PUT", "uploadHeaders": []any{map[string]string{"key": "Authorization", "value": "Storage signed"}}}}}}})
				case strings.HasSuffix(path, "/package-file/confirm"):
					final++
					b, _ := io.ReadAll(body)
					if h.Get("requestId") != "confirm" || !strings.Contains(string(b), `"fileId":9223372036854775806`) {
						t.Fatalf("wrong confirm %s", b)
					}
					return respond(map[string]any{})
				case strings.HasSuffix(path, "/manage/resource"):
					_, p, err := mime.ParseMediaType(ct)
					if err != nil {
						t.Fatal(err)
					}
					form, err := multipart.NewReader(body, p["boundary"]).ReadForm(1 << 20)
					if err != nil {
						t.Fatal(err)
					}
					if form.Value["requestId"][0] != "request" || form.File["file"][0].Size != 6 {
						t.Fatal("lost multipart fields")
					}
					return []byte(`{"error":{"errorCode":0},"resourceId":"resource"}`), nil
				case strings.Contains(path, "upload") && mode == "ordinary":
					if q.Get("contentLength") != "6" {
						t.Fatal(q)
					}
					return respond(map[string]any{"urlInfo": ticket})
				}
				return nil, fmt.Errorf("unexpected %s", path)
			})
			s := Sender{API: api, Storage: server.Client()}
			var err error
			switch mode {
			case "asset":
				_, err = s.Asset(t.Context(), AssetOptions{AppID: "a", DeveloperID: "dev", ApplyID: "apply", ConfirmID: "confirm", VersionID: 1, File: name})
			case "symbols", "symbols-parts", "symbols-part-fails":
				_, err = s.SymbolsUpload(t.Context(), Symbols{AppID: "a", File: name, Account: "account", StateDir: t.TempDir()})
			case "product":
				_, err = s.ProductImage(t.Context(), "a", "request", name)
			default:
				part := int64(3)
				if mode == "ordinary" {
					part = 0
				}
				_, err = s.Upload(t.Context(), Options{File: name, AppID: "a", PartSize: part})
			}
			if mode == "failed-part" || mode == "symbols-part-fails" {
				if err == nil || final != 0 {
					t.Fatal("failed part finalized")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if mode != "product" && sent.String() != content {
				t.Fatal("lost upload data")
			}
			if mode != "ordinary" && mode != "product" && final != 1 {
				t.Fatal("missing final receipt")
			}
		})
	}
}
func TestBindingPoll(t *testing.T) {
	polls := 0
	s := Sender{API: fakeAPI(func(p string, q url.Values, _ http.Header, r io.Reader, _ string) ([]byte, error) {
		if q.Get("appId") != "target" {
			return nil, errors.New("wrong app")
		}
		if strings.HasSuffix(p, "app-package-info") {
			return []byte(`{"ret":{"code":0},"packageId":"pkg"}`), nil
		}
		polls++
		state := 0
		if polls == 1 {
			state = 1
		}
		return []byte(fmt.Sprintf(`{"ret":{"code":0},"pkgStateList":[{"pkgId":"pkg","successStatus":%d}]}`, state)), nil
	})}
	pkg, err := s.BindAndWait(t.Context(), "target", Result{ObjectID: "obj", FileName: "x.app"}, 0)
	if err != nil || pkg.PackageID != "pkg" || polls != 2 {
		t.Fatal(pkg, polls, err)
	}
}
