// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

// Package reports downloads Huawei exports and keeps their UTC dates and units.
package reports

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"

	"harmony-ops/internal/operations"
)

const Date = "20060102"

type Options struct {
	AppID, Kind, Dimension, Format, Group, Language string
	From, To                                        time.Time
	Filters                                         url.Values
}
type Window struct {
	From    string     `json:"from"`
	To      string     `json:"to"`
	Columns []string   `json:"columns"`
	Rows    [][]string `json:"rows"`
	Raw     []byte     `json:"-"`
}

type Client interface {
	operations.Caller
	Download(context.Context, string, int64) ([]byte, error)
}

func Read(ctx context.Context, client Client, o Options) ([]Window, error) {
	op, ok := operations.Find("reports", o.Kind+"-export")
	if !ok {
		return nil, errors.New("kind must be users, downloads, failures or fa")
	}
	if o.AppID == "" || o.To.Before(o.From) {
		return nil, errors.New("provide app ID and an ordered date range")
	}
	if o.Format != "CSV" && o.Format != "EXCEL" {
		return nil, errors.New("format must be CSV or EXCEL")
	}
	if o.Kind == "failures" && o.Group == "" {
		o.Group = "dateAndCodeAndReason"
	}
	q := url.Values{"appId": {o.AppID}, "exportType": {o.Format}, "timeType": {"day"}, "language": {o.Language}}
	if o.Kind == "users" {
		if o.Dimension != "account" && o.Dimension != "device" {
			return nil, errors.New("user dimension must be account or device")
		}
		q.Set("userDimension", o.Dimension)
	}
	if o.Group != "" {
		q.Set("groupBy", o.Group)
	}
	for _, k := range []string{"filterCondition", "filterConditionValue"} {
		q[k] = o.Filters[k]
	}
	var result []Window
	for from := o.From; !from.After(o.To); {
		to := from.AddDate(0, 0, 179)
		if o.To.Before(to) {
			to = o.To
		}
		w := Window{From: from.Format(Date), To: to.Format(Date)}
		q.Set("startTime", w.From)
		q.Set("endTime", w.To)
		raw, err := op.Call(ctx, client, q, nil)
		if err != nil {
			return nil, fmt.Errorf("%s %s..%s: %w", o.Kind, w.From, w.To, err)
		}
		var ticket struct {
			URL string `json:"fileURL"`
		}
		if json.Unmarshal(raw, &ticket) != nil || ticket.URL == "" {
			return nil, errors.New("export response missing fileURL")
		}
		w.Raw, err = client.Download(ctx, ticket.URL, 128<<20)
		if err != nil {
			return nil, err
		}
		w.Columns, w.Rows, err = parse(w.Raw, o.Format)
		if err != nil {
			return nil, err
		}
		result = append(result, w)
		from = to.AddDate(0, 0, 1)
	}
	return result, nil
}

func parse(data []byte, format string) ([]string, [][]string, error) {
	var rows [][]string
	var err error
	if format == "CSV" {
		data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
		if !utf8.Valid(data) {
			return nil, nil, errors.New("unexpected CSV encoding")
		}
		rows, err = csv.NewReader(bytes.NewReader(data)).ReadAll()
	} else {
		book, e := excelize.OpenReader(bytes.NewReader(data), excelize.Options{UnzipSizeLimit: 256 << 20})
		if e != nil {
			return nil, nil, e
		}
		defer book.Close()
		sheets := book.GetSheetList()
		if len(sheets) == 0 {
			return nil, nil, errors.New("empty workbook")
		}
		rows, err = book.GetRows(sheets[0])
		// Huawei workbooks put a two-column query summary before a blank row
		// and the actual table. Locate the separator, independent of language.
		if len(rows) > 0 && len(rows[0]) == 2 {
			for i := 1; i+1 < len(rows); i++ {
				if len(rows[i]) == 0 && len(rows[i+1]) >= 2 {
					rows = rows[i+1:]
					break
				}
			}
		}
	}
	if err != nil {
		return nil, nil, err
	}
	if len(rows) == 0 || len(rows[0]) < 2 {
		return nil, nil, errors.New("report has no recognizable header")
	}
	return rows[0], rows[1:], nil
}

// Only additive counters have a period sum. Daily active users and cumulative
// user counts remain in the original rows, so they are never summed across days.
func Totals(windows []Window) map[string]int64 {
	allowed := map[string]bool{}
	for _, k := range strings.Fields("有效曝光次数 ICON点击次数 详情页访问次数 总下载成功次数 更新下载成功次数 新下载成功次数 安装成功次数 新安装成功次数 卸载次数 新增用户数 新增设备数 安装失败次数") {
		allowed[k] = true
	}
	sums := map[string]int64{}
	invalid := map[string]bool{}
	for _, w := range windows {
		for _, row := range w.Rows {
			for i, k := range w.Columns {
				if !allowed[k] {
					continue
				}
				if i >= len(row) {
					invalid[k] = true
					continue
				}
				n, err := strconv.ParseInt(strings.ReplaceAll(strings.TrimSpace(row[i]), ",", ""), 10, 64)
				if err != nil {
					invalid[k] = true
					continue
				}
				sums[k] += n
			}
		}
	}
	for k := range invalid {
		delete(sums, k)
	}
	return sums
}
