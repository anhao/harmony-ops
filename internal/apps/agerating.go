// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package apps

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed agerating_cn_app.json
var cnAppAgeRatingData []byte

// AgeRatingQuestionnaireIDCNApp is Huawei's fixed Chinese App age-rating questionnaire ID.
const AgeRatingQuestionnaireIDCNApp = "171592594061778711"

// AgeRatingOption describes one selectable option in the Huawei age-rating questionnaire.
type AgeRatingOption struct {
	OptionNo    int    `json:"optionNo"`
	OptionID    string `json:"optionId"`
	Label       string `json:"label"`
	RatingLevel int    `json:"ratingLevel"`
}

// AgeRatingDependency describes a visibility precondition for a conditional sub-question.
type AgeRatingDependency struct {
	QuestionNo int `json:"questionNo"`
	OptionNo   int `json:"optionNo"`
}

// AgeRatingQuestion describes one question in the Huawei age-rating questionnaire.
type AgeRatingQuestion struct {
	QuestionNo int                   `json:"questionNo"`
	QuestionID string                `json:"questionId"`
	Group      string                `json:"group"`
	Text       string                `json:"text"`
	Options    []AgeRatingOption     `json:"options"`
	DependsOn  []AgeRatingDependency `json:"dependsOn,omitempty"`
}

// AgeRatingQuestionnaire holds the embedded Huawei questionnaire schema.
type AgeRatingQuestionnaire struct {
	QuestionnaireID string              `json:"questionnaireId"`
	Title           string              `json:"title"`
	Questions       []AgeRatingQuestion `json:"questions"`
}

var cnAppQuestionnaire AgeRatingQuestionnaire

func init() {
	if err := json.Unmarshal(cnAppAgeRatingData, &cnAppQuestionnaire); err != nil {
		panic(err)
	}
}

// CNAppAgeRatingQuestionnaire returns a copy of the embedded Chinese app age-rating questionnaire.
func CNAppAgeRatingQuestionnaire() AgeRatingQuestionnaire {
	out := cnAppQuestionnaire
	out.Questions = append([]AgeRatingQuestion(nil), cnAppQuestionnaire.Questions...)
	return out
}

// AgeRatingOptions configures high-level Chinese app age-rating payload generation.
type AgeRatingOptions struct {
	Preset          string
	CollectInfo     bool
	Location        bool
	IAP             bool
	UnrestrictedWeb bool
	FinanceOnly     bool
	Answers         []string
	ExpectedRating  int
	HasExpected     bool
	RatingRule      int
	HasRatingRule   bool
	ChildOnly       bool
	Now             time.Time
}

// AgeRatingAnswerSummary records one answered question in a human-readable summary.
type AgeRatingAnswerSummary struct {
	QuestionNo  int    `json:"questionNo"`
	Group       string `json:"group"`
	Question    string `json:"question"`
	OptionNo    int    `json:"optionNo"`
	Answer      string `json:"answer"`
	RatingLevel int    `json:"ratingLevel,omitempty"`
}

// BuiltAgeRating holds the computed rating, summary, and exact Connect API request JSON.
type BuiltAgeRating struct {
	QuestionnaireID string                   `json:"questionnaireId"`
	ComputedRating  int                      `json:"computedRating"`
	ComputedLabel   string                   `json:"computedLabel"`
	EffectiveRating int                      `json:"effectiveRating"`
	EffectiveLabel  string                   `json:"effectiveLabel"`
	ExpectedRating  int                      `json:"expectedRating"`
	RatingRule      int                      `json:"ratingRule"`
	ChildFlag       int                      `json:"childFlag"`
	AnsweredCount   int                      `json:"answeredCount"`
	Answers         []AgeRatingAnswerSummary `json:"answers"`
	RequestBody     json.RawMessage          `json:"requestBody"`
}

type ageRatingFeedbackDetail struct {
	QuestionID string `json:"questionId"`
	QuestionNo int    `json:"questionNo"`
	OptionID   string `json:"optionId"`
	OptionNo   int    `json:"optionNo"`
	ValueType  int    `json:"valueType"`
}

type ageRatingFeedbackEnvelope struct {
	FeedbackID      string                    `json:"feedbackId"`
	QuestionnaireID string                    `json:"questionnaireId"`
	UserID          any                       `json:"userId"`
	TeamID          any                       `json:"teamId"`
	TeamName        any                       `json:"teamName"`
	AppID           any                       `json:"appId"`
	RecordID        string                    `json:"recordId"`
	Action          string                    `json:"action"`
	ExtInfo         string                    `json:"extInfo"`
	AgreePrivacy    int                       `json:"agreePrivacy"`
	EnrollAppIds    any                       `json:"enrollAppIds"`
	EnrollAppNames  string                    `json:"enrollAppNames"`
	Status          int                       `json:"status"`
	CreateTime      int64                     `json:"createTime"`
	Details         []ageRatingFeedbackDetail `json:"details"`
}

type ageRatingAPIRequest struct {
	Feedback       string `json:"feedback"`
	ExpectedRating int    `json:"expectedRating"`
	RatingRule     int    `json:"ratingRule"`
	ChildFlag      int    `json:"childFlag"`
}

// ParseAgeRatingAnswers parses repeatable/comma-separated overrides like "Q31=1,Q32=1" or "37=1".
func ParseAgeRatingAnswers(items []string) (map[int]int, error) {
	out := map[int]int{}
	for _, item := range items {
		for _, part := range strings.Split(item, ",") {
			token := strings.TrimSpace(part)
			if token == "" {
				continue
			}
			k, v, ok := strings.Cut(token, "=")
			if !ok {
				return nil, fmt.Errorf("invalid --answer %q (expected Q<no>=<optionNo>, e.g. Q31=1)", token)
			}
			k = strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(k)), "Q")
			qno, err := strconv.Atoi(k)
			if err != nil || qno < 1 {
				return nil, fmt.Errorf("invalid question number in --answer %q", token)
			}
			optNo, err := strconv.Atoi(strings.TrimSpace(v))
			if err != nil || optNo < 1 {
				return nil, fmt.Errorf("invalid option number in --answer %q", token)
			}
			out[qno] = optNo
		}
	}
	return out, nil
}

// BuildAgeRatingRequest validates answers against Huawei's 41-question dependency tree
// and builds the exact POST /api/publish/v2/app-age-rating JSON request body.
func BuildAgeRatingRequest(opts AgeRatingOptions) (BuiltAgeRating, error) {
	preset := strings.ToLower(strings.TrimSpace(opts.Preset))
	if preset == "" {
		preset = "standard"
	}
	if preset != "standard" {
		return BuiltAgeRating{}, fmt.Errorf("unknown --preset %q (supported: standard)", opts.Preset)
	}

	byNo := make(map[int]AgeRatingQuestion, len(cnAppQuestionnaire.Questions))
	for _, q := range cnAppQuestionnaire.Questions {
		byNo[q.QuestionNo] = q
	}

	// Start with standard preset: all 13 root questions answered "2" (否).
	answers := map[int]int{}
	for _, q := range cnAppQuestionnaire.Questions {
		if len(q.DependsOn) == 0 {
			answers[q.QuestionNo] = 2
		}
	}

	// Apply high-level functional flags (Q37..Q41).
	if opts.CollectInfo {
		answers[37] = 1
	}
	if opts.Location {
		answers[38] = 1
	}
	if opts.IAP {
		answers[39] = 1
	}
	if opts.UnrestrictedWeb {
		answers[40] = 1
	}
	if opts.FinanceOnly {
		answers[41] = 1
	}

	// Apply explicit --answer overrides.
	overrides, err := ParseAgeRatingAnswers(opts.Answers)
	if err != nil {
		return BuiltAgeRating{}, err
	}
	for qno, optNo := range overrides {
		q, ok := byNo[qno]
		if !ok {
			return BuiltAgeRating{}, fmt.Errorf("unknown question Q%d (valid range: Q1..Q%d)", qno, len(cnAppQuestionnaire.Questions))
		}
		if _, found := findOption(q, optNo); !found {
			return BuiltAgeRating{}, fmt.Errorf("invalid option %d for Q%d (%s); valid options: %s", optNo, qno, q.Text, formatOptions(q.Options))
		}
		answers[qno] = optNo
	}

	// Evaluate visibility transitively in question order (parents always precede children).
	visible := map[int]bool{}
	var missing []AgeRatingQuestion
	for _, q := range cnAppQuestionnaire.Questions {
		vis := true
		for _, dep := range q.DependsOn {
			if !visible[dep.QuestionNo] || answers[dep.QuestionNo] != dep.OptionNo {
				if selected, explicit := overrides[q.QuestionNo]; explicit {
					return BuiltAgeRating{}, fmt.Errorf("--answer Q%d=%d requires Q%d=%d. Check the parent answer or remove Q%d (see --questions)", q.QuestionNo, selected, dep.QuestionNo, dep.OptionNo, q.QuestionNo)
				}
				vis = false
				break
			}
		}
		visible[q.QuestionNo] = vis
		if vis {
			if _, ok := answers[q.QuestionNo]; !ok {
				missing = append(missing, q)
			}
		}
	}
	if len(missing) > 0 {
		var b strings.Builder
		fmt.Fprintf(&b, "missing required follow-up answers (%d questions unlocked by your selections); provide them via --answer:", len(missing))
		for _, q := range missing {
			fmt.Fprintf(&b, "\n  - Q%d [%s]: %s (%s)", q.QuestionNo, q.Group, q.Text, formatOptions(q.Options))
		}
		return BuiltAgeRating{}, errors.New(b.String())
	}

	details := make([]ageRatingFeedbackDetail, 0, len(answers))
	summaries := make([]AgeRatingAnswerSummary, 0, len(answers))
	computedRating := 1
	var prohibited []string

	for _, q := range cnAppQuestionnaire.Questions {
		if !visible[q.QuestionNo] {
			continue
		}
		optNo := answers[q.QuestionNo]
		opt, ok := findOption(q, optNo)
		if !ok {
			return BuiltAgeRating{}, fmt.Errorf("invalid option %d for Q%d", optNo, q.QuestionNo)
		}
		if opt.RatingLevel < 0 {
			prohibited = append(prohibited, fmt.Sprintf("Q%d [%s]: %s -> %d=%s", q.QuestionNo, q.Group, q.Text, opt.OptionNo, opt.Label))
		} else if opt.RatingLevel > computedRating {
			computedRating = opt.RatingLevel
		}
		details = append(details, ageRatingFeedbackDetail{
			QuestionID: q.QuestionID,
			QuestionNo: q.QuestionNo,
			OptionID:   opt.OptionID,
			OptionNo:   opt.OptionNo,
			ValueType:  0,
		})
		summaries = append(summaries, AgeRatingAnswerSummary{
			QuestionNo:  q.QuestionNo,
			Group:       q.Group,
			Question:    q.Text,
			OptionNo:    opt.OptionNo,
			Answer:      opt.Label,
			RatingLevel: opt.RatingLevel,
		})
	}

	if len(prohibited) > 0 {
		return BuiltAgeRating{}, fmt.Errorf("selected answers trigger Huawei prohibited rating (-1, rejected for release):\n  - %s", strings.Join(prohibited, "\n  - "))
	}

	expected := computedRating
	ratingRule := 0
	if opts.HasExpected {
		if opts.ExpectedRating < 1 || opts.ExpectedRating > 5 {
			return BuiltAgeRating{}, fmt.Errorf("--expected-rating must be between 1 and 5 (got %d)", opts.ExpectedRating)
		}
		expected = opts.ExpectedRating
		ratingRule = 1
	}
	if opts.HasRatingRule {
		if opts.RatingRule != 0 && opts.RatingRule != 1 {
			return BuiltAgeRating{}, fmt.Errorf("--rating-rule must be 0 or 1 (got %d)", opts.RatingRule)
		}
		ratingRule = opts.RatingRule
	}

	effective := computedRating
	if ratingRule == 1 && expected > effective {
		effective = expected
	}

	childFlag := 0
	if opts.ChildOnly {
		childFlag = 1
	}

	now := opts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	env := ageRatingFeedbackEnvelope{
		FeedbackID:      "",
		QuestionnaireID: cnAppQuestionnaire.QuestionnaireID,
		UserID:          nil,
		TeamID:          nil,
		TeamName:        nil,
		AppID:           nil,
		RecordID:        "",
		Action:          "submit",
		ExtInfo:         "",
		AgreePrivacy:    1,
		EnrollAppIds:    nil,
		EnrollAppNames:  "",
		Status:          0,
		CreateTime:      now.UTC().UnixMilli(),
		Details:         details,
	}
	feedbackJSON, err := json.Marshal(env)
	if err != nil {
		return BuiltAgeRating{}, err
	}
	apiReq := ageRatingAPIRequest{
		Feedback:       string(feedbackJSON),
		ExpectedRating: expected,
		RatingRule:     ratingRule,
		ChildFlag:      childFlag,
	}
	body, err := json.Marshal(apiReq)
	if err != nil {
		return BuiltAgeRating{}, err
	}

	return BuiltAgeRating{
		QuestionnaireID: cnAppQuestionnaire.QuestionnaireID,
		ComputedRating:  computedRating,
		ComputedLabel:   AgeRatingLabel(computedRating),
		EffectiveRating: effective,
		EffectiveLabel:  AgeRatingLabel(effective),
		ExpectedRating:  expected,
		RatingRule:      ratingRule,
		ChildFlag:       childFlag,
		AnsweredCount:   len(details),
		Answers:         summaries,
		RequestBody:     body,
	}, nil
}

// AgeRatingLabel converts Huawei's numeric age rating level into a human-readable label.
func AgeRatingLabel(level int) string {
	switch level {
	case -1:
		return "拒绝评级"
	case 1:
		return "3+"
	case 2:
		return "8+ (中国区) / 7+ (海外)"
	case 3:
		return "12+"
	case 4:
		return "16+"
	case 5:
		return "18+"
	default:
		return fmt.Sprintf("level-%d", level)
	}
}

var ageRatingRejectGroups = map[string]string{
	// Official Connect API rejectReason group IDs.
	"389265604458119891": "暴力内容",
	"389265604458119892": "令人恐惧的内容",
	"389265604458119893": "性相关的内容",
	"389265604458119894": "不良语言",
	"389265604458119895": "受管制物品与活动",
	"389265604458119896": "模拟赌博、真实赌博或法定货币支付",
	"389265604458119897": "法律与道德",
	"389265604458119898": "用户间交互",
	"389265604458119899": "用户信息收集",
	"389265604458119900": "其他",
	"389265604458119901": "金融类",
	// Questionnaire groupArray IDs (in case returned directly).
	"173711123846567908": "暴力内容",
	"173711123846567909": "令人恐惧的内容",
	"173711123846567910": "性相关的内容",
	"173711123846567911": "不良语言",
	"173711123846567912": "受管制物品与活动",
	"173711123846567913": "模拟赌博、真实赌博或法定货币支付",
	"173711123846567914": "法律与道德",
	"173711123846567915": "用户间交互",
	"173711123846567916": "用户信息收集",
	"173711123846567917": "其他",
	"173711123846567918": "金融类",
}

// EnrichAgeRatingResponse appends human-readable ratingLabel and rejectReasonNames
// to Huawei's app-age-rating response JSON while preserving all original fields.
func EnrichAgeRatingResponse(raw []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil || doc == nil {
		return raw, nil
	}
	if v, ok := doc["ratingResult"]; ok {
		if num, ok := v.(json.Number); ok {
			if n, err := num.Int64(); err == nil {
				doc["ratingLabel"] = AgeRatingLabel(int(n))
			}
		}
	}
	if rawReasons, ok := doc["rejectReason"]; ok {
		if arr, ok := rawReasons.([]any); ok && len(arr) > 0 {
			names := make([]string, 0, len(arr))
			for _, item := range arr {
				id := fmt.Sprint(item)
				if name, found := ageRatingRejectGroups[id]; found {
					names = append(names, name)
				} else {
					names = append(names, id)
				}
			}
			doc["rejectReasonNames"] = names
		}
	}
	return json.Marshal(doc)
}

func findOption(q AgeRatingQuestion, optNo int) (AgeRatingOption, bool) {
	for _, o := range q.Options {
		if o.OptionNo == optNo {
			return o, true
		}
	}
	return AgeRatingOption{}, false
}

func formatOptions(opts []AgeRatingOption) string {
	sorted := append([]AgeRatingOption(nil), opts...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].OptionNo < sorted[j].OptionNo })
	parts := make([]string, 0, len(sorted))
	for _, o := range sorted {
		parts = append(parts, fmt.Sprintf("%d=%s", o.OptionNo, o.Label))
	}
	return strings.Join(parts, ", ")
}
