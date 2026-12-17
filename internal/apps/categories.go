// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package apps

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

//go:embed categories_huawei.json
var huaweiCategoriesData []byte

// CategoryEntry represents one row of Huawei's official Connect API app/game/atomic category table.
type CategoryEntry struct {
	Scope            string `json:"scope"`
	ParentName       string `json:"parentName"`
	ParentType       int    `json:"parentType"`
	ChildName        string `json:"childName"`
	HarmonyChildType int    `json:"harmonyChildType"`
	TagName          string `json:"tagName"`
	TagID            int    `json:"tagId"`
}

// CategoryChildSummary groups all tag entries under one secondary category (harmonyChildType).
type CategoryChildSummary struct {
	Scope            string `json:"scope"`
	ParentName       string `json:"parentName"`
	ParentType       int    `json:"parentType"`
	ChildName        string `json:"childName"`
	HarmonyChildType int    `json:"harmonyChildType"`
	TagCount         int    `json:"tagCount"`
}

var huaweiCategories []CategoryEntry

func init() {
	if err := json.Unmarshal(huaweiCategoriesData, &huaweiCategories); err != nil {
		panic(err)
	}
}

// SearchCategories filters Huawei's official app/game/atomic category table by optional scope
// ("app", "game", "game-legacy", "atomic", or "all") and optional keyword/ID query.
func SearchCategories(scope, query string) ([]CategoryEntry, error) {
	scope = strings.ToLower(strings.TrimSpace(scope))
	if scope == "" {
		scope = "app"
	}
	switch scope {
	case "app", "game", "game-legacy", "atomic", "all":
	default:
		return nil, fmt.Errorf("invalid --type %q (use app, game, game-legacy, atomic, or all)", scope)
	}

	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]CategoryEntry, 0, 32)
	for _, item := range huaweiCategories {
		if scope != "all" && item.Scope != scope {
			continue
		}
		if q != "" && !categoryMatches(item, q) {
			continue
		}
		out = append(out, item)
	}
	return out, nil
}

// SummarizeCategoryChildren returns unique secondary categories (harmonyChildType) for a scope.
func SummarizeCategoryChildren(scope string) ([]CategoryChildSummary, error) {
	items, err := SearchCategories(scope, "")
	if err != nil {
		return nil, err
	}
	order := make([]string, 0, 32)
	byKey := map[string]*CategoryChildSummary{}
	for _, item := range items {
		key := fmt.Sprintf("%s:%d", item.Scope, item.HarmonyChildType)
		cur, ok := byKey[key]
		if !ok {
			cur = &CategoryChildSummary{
				Scope:            item.Scope,
				ParentName:       item.ParentName,
				ParentType:       item.ParentType,
				ChildName:        item.ChildName,
				HarmonyChildType: item.HarmonyChildType,
			}
			byKey[key] = cur
			order = append(order, key)
		}
		cur.TagCount++
	}
	out := make([]CategoryChildSummary, 0, len(order))
	for _, k := range order {
		out = append(out, *byKey[k])
	}
	return out, nil
}

func categoryMatches(item CategoryEntry, q string) bool {
	return strings.Contains(strings.ToLower(item.ChildName), q) ||
		strings.Contains(strings.ToLower(item.TagName), q) ||
		strings.Contains(strings.ToLower(item.ParentName), q) ||
		strconv.Itoa(item.HarmonyChildType) == q ||
		strconv.Itoa(item.TagID) == q
}
