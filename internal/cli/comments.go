// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"harmony-ops/internal/comments"
	"harmony-ops/internal/operations"
)

var commentsNow = func() time.Time { return time.Now().UTC() }

func commentsQueryCommand(op operations.Operation) *cobra.Command {
	var values []string
	var appID, from, to, country, output string
	var days int

	longHelp := fmt.Sprintf(
		"%s\n%s %s\n\n"+
			"Recommended high-level flags (automatically converted to 13-digit UTC millisecond timestamps and split into <=90-day windows when needed):\n"+
			"  --days N           Query the last N UTC days ending now (default 7 when no time range is specified)\n"+
			"  --from YYYY-MM-DD  Start UTC date (inclusive, mutually exclusive with --days)\n"+
			"  --to YYYY-MM-DD    End UTC date (inclusive, default now UTC)\n"+
			"  --country CN       ISO 3166-1 alpha-2 country/region code(s), comma-separated (default CN)\n\n"+
			"Raw Connect API parameters (-p key=value):\n"+
			"  beginTime! / endTime!  13-digit Unix millisecond timestamps (UTC), max 90 days per request (rtnCode=50010034 if exceeded)\n"+
			"  countries!             ISO 3166-1 alpha-2 country/region code(s), e.g. CN or CN,US\n"+
			"  Other supported query fields: %s\n"+
			"Authentication: %s\n%s",
		op.Title, op.Method, op.Path, strings.Join(op.Parameters(), ", "), op.Auth, op.Doc,
	)

	cmd := &cobra.Command{
		Use:   op.Name,
		Short: op.Title + " (supports --days/--from/--to/--country with auto 90-day splitting)",
		Long:  longHelp,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			params, err := parseKeyValues(values)
			if err != nil {
				return err
			}

			effectiveAppID := appID
			if effectiveAppID == "" && !params.Has("appId") {
				effectiveAppID = defaultProjectAppID()
			}
			if effectiveAppID != "" {
				if params.Has("appId") {
					return errors.New("duplicate appId")
				}
				params.Set("appId", effectiveAppID)
			}

			hasDateFlag := cmd.Flags().Changed("days") || cmd.Flags().Changed("from") || cmd.Flags().Changed("to")
			hasRawBegin := params.Has("beginTime")
			hasRawEnd := params.Has("endTime")
			if hasDateFlag && (hasRawBegin || hasRawEnd) {
				return errors.New("cannot combine --days/--from/--to with -p beginTime/endTime")
			}

			var beginMs, endMs int64
			if hasRawBegin || hasRawEnd {
				if !hasRawBegin || !hasRawEnd {
					return errors.New("provide both -p beginTime and -p endTime, or use --days/--from/--to")
				}
				beginMs, err = comments.ValidateRawMillis("beginTime", params.Get("beginTime"))
				if err != nil {
					return err
				}
				endMs, err = comments.ValidateRawMillis("endTime", params.Get("endTime"))
				if err != nil {
					return err
				}
				if endMs < beginMs {
					return errors.New("beginTime must be less than or equal to endTime")
				}
			} else {
				beginMs, endMs, err = comments.ResolveTimeRange(days, from, to, commentsNow())
				if err != nil {
					return err
				}
			}

			if !params.Has("countries") {
				normCountries, normErr := comments.NormalizeCountries(country)
				if normErr != nil {
					return normErr
				}
				params.Set("countries", normCountries)
			} else if cmd.Flags().Changed("country") {
				return errors.New("cannot combine --country with -p countries")
			}

			client, err := clientFor(cmd, op.Auth)
			if err != nil {
				return err
			}

			var receipt *os.File
			if output != "" {
				receipt, err = os.OpenFile(output, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
				if err != nil {
					return err
				}
			}

			windows := comments.SplitWindows(beginMs, endMs, comments.MaxWindowSpan)
			var finalRaw []byte
			if len(windows) == 1 {
				params.Set("beginTime", strconv.FormatInt(windows[0].BeginTime, 10))
				params.Set("endTime", strconv.FormatInt(windows[0].EndTime, 10))
				finalRaw, err = op.Call(cmd.Context(), client, params, nil)
			} else {
				results := make([]comments.WindowResult, 0, len(windows))
				for _, w := range windows {
					wq := cloneValues(params)
					wq.Set("beginTime", strconv.FormatInt(w.BeginTime, 10))
					wq.Set("endTime", strconv.FormatInt(w.EndTime, 10))
					raw, callErr := op.Call(cmd.Context(), client, wq, nil)
					if callErr != nil {
						finalRaw = raw
						err = fmt.Errorf("window %s..%s: %w", w.From, w.To, callErr)
						break
					}
					results = append(results, comments.WindowResult{Window: w, Raw: raw})
				}
				if err == nil {
					finalRaw, err = comments.MergeResponses(results)
				}
			}

			return writeOperationResult(cmd, receipt, output, finalRaw, err)
		},
	}

	f := cmd.Flags()
	f.StringVar(&appID, "app-id", "", "application ID (defaults to project config app-id)")
	f.IntVar(&days, "days", 7, "number of UTC days ending now (or --to); splits automatically when >90 days")
	f.StringVar(&from, "from", "", "start UTC date YYYY-MM-DD (mutually exclusive with --days)")
	f.StringVar(&to, "to", "", "end UTC date YYYY-MM-DD (default now UTC)")
	f.StringVar(&country, "country", comments.DefaultCountry, "ISO 3166-1 alpha-2 country/region code(s), comma-separated")
	f.StringArrayVarP(&values, "param", "p", nil, "official query field as key=value (beginTime/endTime require 13-digit Unix ms timestamps); repeat for lists")
	f.StringVar(&output, "out", "", "save response in a new private file")
	cmd.MarkFlagsMutuallyExclusive("from", "days")
	return cmd
}

func commentsReplyCommand(op operations.Operation) *cobra.Command {
	var values []string
	var appID, reviewID, content, country, lang, toReplyID, input, output string

	longHelp := fmt.Sprintf(
		"%s\n%s %s\n\n"+
			"Recommended shortcut flags (no need to hand-craft --body JSON):\n"+
			"  --review-id ID     Target review ID to reply to\n"+
			"  --content TEXT     Developer reply content (devReplyContent)\n"+
			"  --country CN       ISO 3166-1 alpha-2 country/region code (default CN)\n"+
			"  --lang zh          Reply language enum: %s (default zh; zh-CN/zh_CN auto-normalized to zh, en-US to en)\n"+
			"  --to-reply-id ID   Optional target reply ID (toReplyId)\n\n"+
			"Example:\n"+
			"  harmony-ops comments reply --review-id 123456 --content \"感谢反馈，我们已在最新版修复。\" --country CN --lang zh\n\n"+
			"JSON body fields (! required by the reference): %s\n"+
			"  lang valid values: %s\n"+
			"Authentication: %s\n%s",
		op.Title, op.Method, op.Path,
		strings.Join(comments.ValidLangs, "|"),
		strings.Join(op.BodyFields, ", "),
		strings.Join(comments.ValidLangs, ", "),
		op.Auth, op.Doc,
	)

	cmd := &cobra.Command{
		Use:   op.Name,
		Short: op.Title + " (supports --review-id/--content/--country/--lang shortcuts)",
		Long:  longHelp,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			params, err := parseKeyValues(values)
			if err != nil {
				return err
			}
			hasShortcut := cmd.Flags().Changed("review-id") || cmd.Flags().Changed("content") || cmd.Flags().Changed("to-reply-id") || cmd.Flags().Changed("country") || cmd.Flags().Changed("lang")
			if input != "" && hasShortcut {
				return errors.New("cannot combine --body with --review-id/--content/--country/--lang/--to-reply-id")
			}

			var body []byte
			if input != "" {
				if strings.HasPrefix(input, "@") {
					body, err = os.ReadFile(input[1:])
				} else {
					body = []byte(input)
				}
				if err != nil {
					return err
				}
			}

			effectiveAppID := appID
			if effectiveAppID == "" && !hasExplicitAppID(op, params, body) {
				effectiveAppID = defaultProjectAppID()
			}

			if input == "" {
				if strings.TrimSpace(reviewID) == "" || strings.TrimSpace(content) == "" {
					return errors.New("provide --review-id and --content, or pass --body JSON")
				}
				// Validate lang and country before authenticating/calling network.
				if _, err = comments.NormalizeLang(lang); err != nil {
					return err
				}
				if normCountry, normErr := comments.NormalizeCountries(country); normErr != nil {
					return normErr
				} else if strings.Contains(normCountry, ",") {
					return fmt.Errorf("--country for reply must be a single country code (got %q)", country)
				}
			}

			client, err := clientFor(cmd, op.Auth)
			if err != nil {
				return err
			}

			if input == "" {
				if effectiveAppID == "" {
					effectiveAppID, err = resolveAppID("")
					if err != nil {
						return err
					}
				}
				body, err = comments.BuildReplyBody(effectiveAppID, reviewID, content, country, lang, toReplyID)
				if err != nil {
					return err
				}
			} else if effectiveAppID != "" {
				body, err = applyAppID(op, params, body, effectiveAppID)
				if err != nil {
					return err
				}
			}

			var receipt *os.File
			if output != "" {
				receipt, err = os.OpenFile(output, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
				if err != nil {
					return err
				}
			}
			raw, err := op.Call(cmd.Context(), client, params, body)
			return writeOperationResult(cmd, receipt, output, raw, err)
		},
	}

	f := cmd.Flags()
	f.StringVar(&appID, "app-id", "", "application ID (defaults to project config app-id)")
	f.StringVar(&reviewID, "review-id", "", "target review ID to reply to")
	f.StringVar(&content, "content", "", "developer reply content (devReplyContent)")
	f.StringVar(&country, "country", comments.DefaultCountry, "ISO 3166-1 alpha-2 country/region code")
	f.StringVar(&lang, "lang", comments.DefaultLang, "reply language enum: zh|en|bo|ug (normalizes zh-CN/zh_CN to zh)")
	f.StringVar(&toReplyID, "to-reply-id", "", "optional target reply ID (toReplyId)")
	f.StringArrayVarP(&values, "param", "p", nil, "official header, query or path field as key=value; repeat for lists")
	f.StringVar(&input, "body", "", "JSON or @file.json (alternative to shortcut flags)")
	f.StringVar(&output, "out", "", "save response in a new private file")
	return cmd
}

func parseKeyValues(pairs []string) (url.Values, error) {
	params := url.Values{}
	for _, pair := range pairs {
		k, v, ok := strings.Cut(pair, "=")
		if !ok || k == "" {
			return nil, errors.New("--param requires key=value")
		}
		params.Add(k, v)
	}
	return params, nil
}

func cloneValues(in url.Values) url.Values {
	out := make(url.Values, len(in))
	for k, vs := range in {
		cp := make([]string, len(vs))
		copy(cp, vs)
		out[k] = cp
	}
	return out
}

func writeOperationResult(cmd *cobra.Command, receipt *os.File, output string, raw []byte, err error) error {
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
}
