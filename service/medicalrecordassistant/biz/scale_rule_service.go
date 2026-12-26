package biz

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"slices"
	"sort"
	"strings"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

const demoRiskScaleRuleVersion = "DEMO_CASE_V1"

type inpatientScaleRuleConfig struct {
	ScoreMin            int                       `json:"score_min"`
	ScoreMax            int                       `json:"score_max"`
	ItemMin             int                       `json:"item_min"`
	ItemMax             int                       `json:"item_max"`
	RequiredItems       int                       `json:"required_items"`
	Levels              []inpatientScaleRuleLevel `json:"levels"`
	ReassessmentMinutes map[string]int64          `json:"reassessment_minutes,omitempty"`
}

type inpatientScaleRuleLevel struct {
	Level    string `json:"level"`
	MinScore int    `json:"min_score"`
	MaxScore int    `json:"max_score"`
}

type riskScaleEvaluation struct {
	total          int
	riskLevel      string
	intervalMillis int64
	ruleID         string
	ruleVersion    string
	ruleHash       string
}

func (s *Service) CreateInpatientScaleRule(
	ctx context.Context, req *mra.CreateInpatientScaleRuleReq,
) (*mra.CreateInpatientScaleRuleResp, error) {
	if req == nil || !slices.Contains(riskScaleTypes, req.ScaleType) ||
		!validText(req.Version, 64) || !validText(req.OperatorId, 64) ||
		!validText(req.RequestId, 128) ||
		len(req.ConfigJson) == 0 || len(req.ConfigJson) > 32_768 {
		return nil, errno.ErrInvalidParam.WithMsg("invalid inpatient scale rule")
	}
	config, configJSON, hash, err := normalizeScaleRuleConfig(req.ConfigJson)
	if err != nil {
		return nil, err
	}
	_ = config
	if err := s.authorizeStaff(
		ctx, req.OperatorId, "", "", "WARD_STANDARD_MANAGE",
	); err != nil {
		return nil, err
	}
	now := s.now().UnixMilli()
	rule, err := s.scaleRules.CreateInpatientScaleRule(ctx, &mra.InpatientScaleRuleDTO{
		RuleId: s.id("SCALE_"), ScaleType: req.ScaleType,
		Version: strings.TrimSpace(req.Version), Status: "PUBLISHED",
		ConfigJson: configJSON, ConfigHash: hash, CreatedBy: req.OperatorId,
		CreatedAtMs: now,
	}, req.OperatorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.CreateInpatientScaleRuleResp{
		Base: errno.OkBaseResp(), Rule: rule,
	}, nil
}

func (s *Service) RetireInpatientScaleRule(
	ctx context.Context, req *mra.RetireInpatientScaleRuleReq,
) (*mra.RetireInpatientScaleRuleResp, error) {
	if req == nil || !validText(req.RuleId, 64) ||
		!validText(req.Reason, 500) || !validText(req.RequestId, 128) ||
		!validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid scale rule retirement")
	}
	if err := s.authorizeStaff(
		ctx, req.OperatorId, "", "", "WARD_STANDARD_MANAGE",
	); err != nil {
		return nil, err
	}
	rule, err := s.scaleRules.RetireInpatientScaleRule(
		ctx, req.RuleId, strings.TrimSpace(req.Reason), req.OperatorId, req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	return &mra.RetireInpatientScaleRuleResp{
		Base: errno.OkBaseResp(), Rule: rule,
	}, nil
}

func (s *Service) ListInpatientScaleRules(
	ctx context.Context, req *mra.ListInpatientScaleRulesReq,
) (*mra.ListInpatientScaleRulesResp, error) {
	if req == nil || !validText(req.OperatorId, 64) || req.Offset < 0 ||
		(req.ScaleType != "" && !slices.Contains(riskScaleTypes, req.ScaleType)) {
		return nil, errno.ErrInvalidParam
	}
	if err := s.authorizeStaff(
		ctx, req.OperatorId, "", "", "WARD_STANDARD_VIEW",
	); err != nil {
		return nil, err
	}
	rules, err := s.scaleRules.ListInpatientScaleRules(
		ctx, req.ScaleType, req.IncludeRetired,
		normalizedLimit(req.Limit), req.Offset,
	)
	if err != nil {
		return nil, err
	}
	return &mra.ListInpatientScaleRulesResp{
		Base: errno.OkBaseResp(), Rules: rules,
	}, nil
}

func normalizeScaleRuleConfig(raw string) (*inpatientScaleRuleConfig, string, string, error) {
	var config inpatientScaleRuleConfig
	if err := json.Unmarshal([]byte(raw), &config); err != nil {
		return nil, "", "", errno.ErrInvalidParam.WithMsg(
			"scale rule config must be a JSON object",
		)
	}
	if config.ScoreMin >= config.ScoreMax ||
		config.ItemMin < 0 || config.ItemMin > config.ItemMax ||
		config.RequiredItems < 1 || config.RequiredItems > 100 ||
		len(config.Levels) == 0 || len(config.Levels) > 8 {
		return nil, "", "", errno.ErrInvalidParam.WithMsg(
			"scale rule score and item bounds are invalid",
		)
	}
	validLevels := []string{"LOW", "MODERATE", "HIGH", "CRITICAL"}
	levels := append([]inpatientScaleRuleLevel(nil), config.Levels...)
	for _, level := range levels {
		if !slices.Contains(validLevels, level.Level) ||
			level.MinScore > level.MaxScore ||
			level.MinScore < config.ScoreMin || level.MaxScore > config.ScoreMax {
			return nil, "", "", errno.ErrInvalidParam.WithMsg("invalid scale risk level")
		}
	}
	sort.Slice(levels, func(i, j int) bool {
		return levels[i].MinScore < levels[j].MinScore
	})
	expected := config.ScoreMin
	for _, level := range levels {
		if level.MinScore != expected {
			return nil, "", "", errno.ErrInvalidParam.WithMsg(
				"scale risk levels must cover the score range without gaps or overlaps",
			)
		}
		expected = level.MaxScore + 1
	}
	if expected != config.ScoreMax+1 {
		return nil, "", "", errno.ErrInvalidParam.WithMsg(
			"scale risk levels must cover the complete score range",
		)
	}
	config.Levels = levels
	if config.ReassessmentMinutes == nil {
		config.ReassessmentMinutes = map[string]int64{}
	}
	for key, minutes := range config.ReassessmentMinutes {
		if !slices.Contains(validLevels, key) || minutes <= 0 ||
			minutes > 7*24*60 {
			return nil, "", "", errno.ErrInvalidParam.WithMsg(
				"invalid scale reassessment interval",
			)
		}
	}
	canonical, err := json.Marshal(config)
	if err != nil {
		return nil, "", "", err
	}
	sum := sha256.Sum256(canonical)
	return &config, string(canonical), hex.EncodeToString(sum[:]), nil
}

func (s *Service) evaluateRiskScale(
	ctx context.Context, scaleType, version string, answers map[string]any,
) (riskScaleEvaluation, error) {
	if s.scaleRules != nil {
		rule, err := s.scaleRules.GetActiveInpatientScaleRule(ctx, scaleType, version)
		if err == nil {
			config, _, hash, configErr := normalizeScaleRuleConfig(rule.ConfigJson)
			if configErr != nil {
				return riskScaleEvaluation{}, errno.ErrInvalidParam.WithMsg(
					"stored scale rule configuration is invalid",
				)
			}
			total, scoreErr := configuredScaleTotal(answers, config)
			if scoreErr != nil {
				return riskScaleEvaluation{}, scoreErr
			}
			riskLevel := configuredScaleLevel(total, config.Levels)
			minutes, ok := config.ReassessmentMinutes[riskLevel]
			if !ok {
				minutes = defaultReassessmentMinutes(riskLevel)
			}
			return riskScaleEvaluation{
				total: total, riskLevel: riskLevel,
				intervalMillis: minutes * 60 * 1000,
				ruleID:         rule.RuleId, ruleVersion: rule.Version,
				ruleHash: hash,
			}, nil
		} else if errno.CodeOf(err) != errno.ErrNotFound.Code {
			return riskScaleEvaluation{}, err
		}
	}
	if version != demoRiskScaleRuleVersion {
		return riskScaleEvaluation{}, errno.ErrNotFound.WithMsg(
			"configured risk scale version was not found",
		)
	}
	total, err := riskScaleTotal(scaleType, answers)
	if err != nil {
		return riskScaleEvaluation{}, err
	}
	riskLevel := riskScaleLevel(scaleType, total)
	return riskScaleEvaluation{
		total: total, riskLevel: riskLevel,
		intervalMillis: defaultReassessmentMinutes(riskLevel) * 60 * 1000,
		ruleVersion:    version,
	}, nil
}

func configuredScaleTotal(
	answers map[string]any, config *inpatientScaleRuleConfig,
) (int, error) {
	if len(answers) < config.RequiredItems {
		return 0, errno.ErrInvalidParam.WithMsg(
			"scale answers do not meet required_items",
		)
	}
	total := 0
	for _, raw := range answers {
		number, ok := raw.(float64)
		if !ok || number != math.Trunc(number) {
			return 0, errno.ErrInvalidParam.WithMsg(
				"risk answers must contain integer scores",
			)
		}
		value := int(number)
		if value < config.ItemMin || value > config.ItemMax {
			return 0, errno.ErrInvalidParam.WithMsg(
				"risk item score is outside the configured range",
			)
		}
		total += value
	}
	if total < config.ScoreMin || total > config.ScoreMax {
		return 0, errno.ErrInvalidParam.WithMsg(
			"risk total score is outside the configured range",
		)
	}
	return total, nil
}

func configuredScaleLevel(
	total int, levels []inpatientScaleRuleLevel,
) string {
	for _, level := range levels {
		if total >= level.MinScore && total <= level.MaxScore {
			return level.Level
		}
	}
	return "CRITICAL"
}

func defaultReassessmentMinutes(riskLevel string) int64 {
	switch riskLevel {
	case "CRITICAL":
		return 60
	case "HIGH":
		return 4 * 60
	case "MODERATE":
		return 12 * 60
	default:
		return 24 * 60
	}
}
