// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package reports

import (
	"context"
	"errors"
	"github.com/xuri/excelize/v2"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestHuaweiWorkbookMatchesCSV(t *testing.T) {
	f := excelize.NewFile()
	defer f.Close()
	for i, row := range [][]any{{"查询字段", "查询值"}, {"应用ID", "123"}, nil, {"日期", "新增用户数", "活跃用户数"}, {"20261129", "3", "5"}} {
		axis, _ := excelize.CoordinatesToCellName(1, i+1)
		if err := f.SetSheetRow("Sheet1", axis, &row); err != nil {
			t.Fatal(err)
		}
	}
	data, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	h, r, err := parse(data.Bytes(), "EXCEL")
	if err != nil {
		t.Fatal(err)
	}
	ch, cr, err := parse([]byte("日期,新增用户数,活跃用户数\n20261129,3,5\n"), "CSV")
	if err != nil || !reflect.DeepEqual(h, ch) || !reflect.DeepEqual(r, cr) {
		t.Fatal(h, r, err)
	}
	sums := Totals([]Window{{Columns: h, Rows: r}})
	if len(sums) != 1 || sums["新增用户数"] != 3 {
		t.Fatal(sums)
	}
	_, r, err = parse([]byte("日期,安装失败次数\n"), "CSV")
	if err != nil || len(r) != 0 {
		t.Fatal("header-only report", r, err)
	}
}

type exportProbe struct{ windows []string }

func (p *exportProbe) Request(_ context.Context, _ string, _ string, q url.Values, h http.Header, _ io.Reader, _ string) ([]byte, error) {
	if h.Get("appId") != "known" {
		return nil, errors.New("wrong app")
	}
	p.windows = append(p.windows, q.Get("startTime")+"-"+q.Get("endTime"))
	return []byte(`{"ret":{"code":0},"fileURL":"https://storage.example/export"}`), nil
}
func (p *exportProbe) Download(_ context.Context, _ string, _ int64) ([]byte, error) {
	return []byte("日期,新增用户数,活跃用户数\n2026-01-01,2,10\n"), nil
}
func TestExportWindows(t *testing.T) {
	for _, kind := range []string{"users", "downloads", "failures", "fa"} {
		p := new(exportProbe)
		from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		ws, err := Read(t.Context(), p, Options{Kind: kind, AppID: "known", Format: "CSV", Language: "zh-CN", Dimension: "account", From: from, To: from.AddDate(0, 0, 180)})
		if err != nil || strings.Join(p.windows, ",") != "20260101-20260629,20260630-20260630" || len(ws) != 2 {
			t.Fatalf("%s %v %v", kind, p.windows, err)
		}
		totals := Totals(ws)
		if totals["新增用户数"] != 4 || len(totals) != 1 {
			t.Fatal(totals)
		}
	}
}
