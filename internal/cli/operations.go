package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"harmony-ops/internal/operations"
	"harmony-ops/internal/provisioning"
)

func addOperations(root *cobra.Command) {
	groups := map[string]*cobra.Command{}
	for _, op := range operations.Catalog {
		group := groups[op.Group]
		if group == nil {
			group = &cobra.Command{Use: op.Group, Short: "Huawei " + op.Group + " operations"}
			groups[op.Group] = group
			root.AddCommand(group)
		}
		if op.Group == "app" && op.Name == "submit" {
			var id string
			verified := releaseAction("submit", &id)
			verified.Flags().StringVar(&id, "app-id", "", "application ID")
			verified.MarkFlagRequired("app-id")
			group.AddCommand(verified)
			continue
		}
		var values []string
		var appID, input, output string
		cmd := &cobra.Command{Use: op.Name, Short: op.Title, Args: cobra.NoArgs, Long: fmt.Sprintf("%s\n%s %s\nParameters (! required): %s\nAuthentication: %s\n%s", op.Title, op.Method, op.Path, strings.Join(op.Parameters(), ", "), op.Auth, op.Doc), RunE: func(cmd *cobra.Command, _ []string) error {
			params := url.Values{}
			for _, pair := range values {
				k, v, ok := strings.Cut(pair, "=")
				if !ok || k == "" {
					return errors.New("--param requires key=value")
				}
				params.Add(k, v)
			}
			var body []byte
			var err error
			if strings.HasPrefix(input, "@") {
				body, err = os.ReadFile(input[1:])
			} else {
				body = []byte(input)
			}
			if err != nil {
				return err
			}
			if appID != "" {
				body, err = applyAppID(op, params, body, appID)
				if err != nil {
					return err
				}
			}
			if op.Result == "file" && output == "" {
				return errors.New("this operation requires --out for the downloaded file")
			}
			client, err := clientFor(cmd, op.Auth)
			if err != nil {
				return err
			}
			if op.Group == "provision" && op.Name == "cert-create" {
				var b struct{ CertType int }
				if json.Unmarshal(body, &b) != nil || b.CertType == 0 {
					return errors.New("provide a valid certType")
				}
				if b.CertType == 2 {
					return errors.New("use cert ensure to reuse or create the first release certificate")
				}
			}
			if op.Group == "provision" && op.Name == "profile-create" {
				if err = provisioning.CheckProfileRequest(cmd.Context(), client, body); err != nil {
					return err
				}
			}
			var receipt *os.File
			if output != "" {
				// Claim the receipt path before the API can change remote state.
				receipt, err = os.OpenFile(output, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
				if err != nil {
					return err
				}
			}
			raw, err := op.Call(cmd.Context(), client, params, body)
			if receipt != nil {
				if len(raw) == 0 && err != nil {
					closeErr := receipt.Close()
					return errors.Join(err, closeErr, os.Remove(output))
				}
				if writeErr := finishOutput(receipt, raw); writeErr != nil {
					return errors.Join(err, fmt.Errorf("could not save API receipt; check the remote state before retrying: %w", writeErr))
				}
				if err != nil {
					return err
				}
				return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{"path": output, "bytes": len(raw)})
			}
			if err != nil {
				return err
			}
			raw, err = publicJSON(raw)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(bytes.TrimSpace(raw)))
			return err
		}}
		cmd.Flags().StringArrayVarP(&values, "param", "p", nil, "official header, query or path field as key=value; repeat for lists")
		if appParameter(op) != "" || bodyContainsAppID(op) {
			cmd.Flags().StringVar(&appID, "app-id", "", "application ID")
		}
		if len(op.BodyFields) > 0 {
			cmd.Long += "\nJSON body fields (! required by the reference): " + strings.Join(op.BodyFields, ", ")
		}
		cmd.Flags().StringVar(&input, "body", "", "JSON or @file.json")
		cmd.Flags().StringVar(&output, "out", "", "save response in a new private file")
		group.AddCommand(cmd)
	}
	additionalTransfers(groups)
	groups["app"].AddCommand(appList())
	groups["provision"].AddCommand(profileFetch())
	groups["upload"].AddCommand(uploadFile())
	groups["reports"].AddCommand(reportRead())
}

func saveOutput(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	return finishOutput(f, data)
}

func finishOutput(f *os.File, data []byte) error {
	_, writeErr := f.Write(data)
	closeErr := f.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		os.Remove(f.Name())
		return err
	}
	return nil
}

func appParameter(op operations.Operation) string {
	for _, p := range op.Parameters() {
		key := strings.TrimSuffix(p, "!")
		if key == "appId" || key == "x-app-id" {
			return key
		}
	}
	return ""
}

func bodyContainsAppID(op operations.Operation) bool {
	return slices.Contains(op.BodyFields, "appId!") || slices.Contains(op.BodyFields, "appId")
}

func applyAppID(op operations.Operation, params url.Values, body json.RawMessage, id string) (json.RawMessage, error) {
	if key := appParameter(op); key != "" {
		if params.Has(key) {
			return nil, errors.New("duplicate appId")
		}
		params.Set(key, id)
	}
	if !bodyContainsAppID(op) {
		return body, nil
	}
	fields := map[string]json.RawMessage{}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &fields); err != nil || fields == nil {
			return nil, errors.New("expected a JSON object for the application request")
		}
	}
	if value, ok := fields["appId"]; ok {
		var current string
		if json.Unmarshal(value, &current) != nil || current != id {
			return nil, errors.New("request body appId differs from --app-id")
		}
		return body, nil
	}
	value, err := json.Marshal(id)
	if err != nil {
		return nil, err
	}
	fields["appId"] = value
	return json.Marshal(fields)
}
