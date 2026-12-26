// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package apps

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestCNAppAgeRatingQuestionnaireIntegrity(t *testing.T) {
	q := CNAppAgeRatingQuestionnaire()
	if q.QuestionnaireID != AgeRatingQuestionnaireIDCNApp || len(q.Questions) != 41 {
		t.Fatalf("unexpected questionnaire: id=%s count=%d", q.QuestionnaireID, len(q.Questions))
	}
	roots := 0
	for i, item := range q.Questions {
		if item.QuestionNo != i+1 || item.QuestionID == "" || len(item.Options) < 2 {
			t.Fatalf("invalid question at index %d: %+v", i, item)
		}
		if len(item.DependsOn) == 0 {
			roots++
		}
	}
	if roots != 13 {
		t.Fatalf("expected 13 root questions, got %d", roots)
	}
}

func TestBuildAgeRatingStandardAndFunctionalFlags(t *testing.T) {
	now := time.Date(2026, 12, 17, 11, 0, 0, 0, time.UTC)

	// Default standard preset: 13 root questions all "否" -> 3+ (level 1).
	built, err := BuildAgeRatingRequest(AgeRatingOptions{Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if built.ComputedRating != 1 || built.ComputedLabel != "3+" || built.AnsweredCount != 13 || built.RatingRule != 0 || built.ChildFlag != 0 {
		t.Fatalf("unexpected standard result: %+v", built)
	}

	var req struct {
		Feedback       string `json:"feedback"`
		ExpectedRating int    `json:"expectedRating"`
		RatingRule     int    `json:"ratingRule"`
		ChildFlag      int    `json:"childFlag"`
	}
	if err := json.Unmarshal(built.RequestBody, &req); err != nil {
		t.Fatal(err)
	}
	if req.ExpectedRating != 1 || req.RatingRule != 0 || req.ChildFlag != 0 {
		t.Fatalf("unexpected outer request: %+v", req)
	}

	var fb struct {
		FeedbackID      string `json:"feedbackId"`
		QuestionnaireID string `json:"questionnaireId"`
		Action          string `json:"action"`
		AgreePrivacy    int    `json:"agreePrivacy"`
		CreateTime      int64  `json:"createTime"`
		Details         []struct {
			QuestionID string `json:"questionId"`
			QuestionNo int    `json:"questionNo"`
			OptionID   string `json:"optionId"`
			OptionNo   int    `json:"optionNo"`
			ValueType  int    `json:"valueType"`
		} `json:"details"`
	}
	if err := json.Unmarshal([]byte(req.Feedback), &fb); err != nil {
		t.Fatal(err)
	}
	if fb.FeedbackID != "" || fb.QuestionnaireID != AgeRatingQuestionnaireIDCNApp || fb.Action != "submit" || fb.AgreePrivacy != 1 || fb.CreateTime != now.UnixMilli() || len(fb.Details) != 13 {
		t.Fatalf("unexpected feedback envelope: %+v", fb)
	}
	if fb.Details[0].QuestionNo != 1 || fb.Details[0].QuestionID != "171592594061783799" || fb.Details[0].OptionNo != 2 || fb.Details[0].OptionID != "171592594061783841" {
		t.Fatalf("unexpected Q1 detail: %+v", fb.Details[0])
	}

	// CollectInfo + Location + IAP stay 3+.
	built, err = BuildAgeRatingRequest(AgeRatingOptions{CollectInfo: true, Location: true, IAP: true, Now: now})
	if err != nil || built.ComputedRating != 1 {
		t.Fatalf("expected 3+ with collect-info/location/iap, got %+v %v", built, err)
	}

	// UnrestrictedWeb or FinanceOnly raises computed rating to 4 (16+).
	built, err = BuildAgeRatingRequest(AgeRatingOptions{UnrestrictedWeb: true, Now: now})
	if err != nil || built.ComputedRating != 4 || built.ComputedLabel != "16+" {
		t.Fatalf("expected 16+ for unrestricted-web, got %+v %v", built, err)
	}

	// ExpectedRating higher than computed sets ratingRule=1 and effectiveRating=expected.
	built, err = BuildAgeRatingRequest(AgeRatingOptions{ExpectedRating: 3, HasExpected: true, ChildOnly: true, Now: now})
	if err != nil || built.ComputedRating != 1 || built.EffectiveRating != 3 || built.RatingRule != 1 || built.ChildFlag != 1 {
		t.Fatalf("unexpected expected-rating override: %+v %v", built, err)
	}
}

func TestBuildAgeRatingDependenciesAndProhibited(t *testing.T) {
	// Q31=1 unlocks Q32..Q36; omitting them must fail listing all 5 missing sub-questions.
	if _, err := BuildAgeRatingRequest(AgeRatingOptions{Answers: []string{"Q31=1"}}); err == nil || !strings.Contains(err.Error(), "Q32") || !strings.Contains(err.Error(), "Q36") {
		t.Fatalf("expected missing Q32..Q36 error, got %v", err)
	}

	// Answering Q31=1 and Q32..Q36 yields 18 details and rating 3 (12+ for community Q32=1).
	built, err := BuildAgeRatingRequest(AgeRatingOptions{Answers: []string{"Q31=1,Q32=1,Q33=2,Q34=2,Q35=2,Q36=2"}})
	if err != nil || built.AnsweredCount != 18 || built.ComputedRating != 3 || built.ComputedLabel != "12+" {
		t.Fatalf("unexpected UGC rating: %+v %v", built, err)
	}

	// Multi-level transitive dependency: Q17=1,Q20=1 unlocks Q21; Q17=1,Q20=2 does NOT unlock Q21.
	if _, err := BuildAgeRatingRequest(AgeRatingOptions{Answers: []string{"Q17=1,Q18=2,Q19=2,Q20=1,Q22=2,Q23=2,Q24=2"}}); err == nil || !strings.Contains(err.Error(), "Q21") {
		t.Fatalf("expected missing transitive Q21 error, got %v", err)
	}
	built, err = BuildAgeRatingRequest(AgeRatingOptions{Answers: []string{"Q17=1,Q18=2,Q19=2,Q20=2,Q22=2,Q23=2,Q24=2"}})
	if err != nil || built.AnsweredCount != 19 || built.ComputedRating != 4 {
		t.Fatalf("unexpected Q17=1 Q20=2 result: %+v %v", built, err)
	}

	// Prohibited red-line (-1) is blocked locally.
	if _, err := BuildAgeRatingRequest(AgeRatingOptions{Answers: []string{"Q30=1"}}); err == nil || !strings.Contains(err.Error(), "prohibited") {
		t.Fatalf("expected prohibited error for Q30=1, got %v", err)
	}
}

func TestAgeRatingRejectsHiddenOverrides(t *testing.T) {
	for _, tc := range []struct{ input, child, parent string }{
		{"Q33=1", "Q33=1", "Q31=1"},
		{"Q31=2,Q33=2", "Q33=2", "Q31=1"},
		{"Q17=1,Q20=2,Q21=1", "Q21=1", "Q20=1"},
	} {
		_, err := BuildAgeRatingRequest(AgeRatingOptions{Answers: []string{tc.input}})
		if err == nil || !strings.Contains(err.Error(), tc.child) || !strings.Contains(err.Error(), tc.parent) {
			t.Errorf("%s needs an actionable dependency error, got %v", tc.input, err)
		}
	}
	// An explicit child may precede its parent on the command line.
	built, err := BuildAgeRatingRequest(AgeRatingOptions{Answers: []string{"Q33=1", "Q31=1,Q32=2,Q34=2,Q35=2,Q36=2"}})
	if err != nil || built.ComputedLabel != "18+" || built.AnsweredCount != 18 {
		t.Fatalf("expected the complete questionnaire to include Q33, got %s (%d answers), %v", built.ComputedLabel, built.AnsweredCount, err)
	}
}

func TestEnrichAgeRatingResponse(t *testing.T) {
	raw := []byte(`{"ret":{"code":0,"msg":"success"},"ratingResult":-1,"rejectReason":["389265604458119897","389265604458119898"]}`)
	out, err := EnrichAgeRatingResponse(raw)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		RatingResult      int      `json:"ratingResult"`
		RatingLabel       string   `json:"ratingLabel"`
		RejectReasonNames []string `json:"rejectReasonNames"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.RatingResult != -1 || doc.RatingLabel != "拒绝评级" || len(doc.RejectReasonNames) != 2 || doc.RejectReasonNames[0] != "法律与道德" || doc.RejectReasonNames[1] != "用户间交互" {
		t.Fatalf("unexpected enriched response: %s", string(out))
	}
}
