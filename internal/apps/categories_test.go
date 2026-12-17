// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package apps

import "testing"

func TestSearchAndSummarizeCategories(t *testing.T) {
	allApps, err := SearchCategories("app", "")
	if err != nil || len(allApps) != 269 {
		t.Fatalf("expected 269 app category entries, got %d (%v)", len(allApps), err)
	}
	games, err := SearchCategories("game", "")
	if err != nil || len(games) != 58 {
		t.Fatalf("expected 58 new game entries, got %d (%v)", len(games), err)
	}
	atomic, err := SearchCategories("atomic", "")
	if err != nil || len(atomic) != 399 {
		t.Fatalf("expected 399 atomic service entries, got %d (%v)", len(atomic), err)
	}

	hits, err := SearchCategories("app", "效率")
	if err != nil || len(hits) == 0 || hits[0].ParentType != 13 || hits[0].HarmonyChildType != 10000002 {
		t.Fatalf("unexpected 效率 search result: %+v %v", hits, err)
	}
	byID, err := SearchCategories("app", "15000007")
	if err != nil || len(byID) != 1 || byID[0].TagName != "AI" {
		t.Fatalf("unexpected ID lookup: %+v %v", byID, err)
	}
	summary, err := SummarizeCategoryChildren("app")
	if err != nil || len(summary) < 20 || summary[0].HarmonyChildType != 10000000 {
		t.Fatalf("unexpected summary: %d %+v %v", len(summary), summary[:min(3, len(summary))], err)
	}
	if _, err := SearchCategories("bogus", ""); err == nil {
		t.Fatal("expected invalid scope error")
	}
}
