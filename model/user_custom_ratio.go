package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
)

var (
	ErrUserCustomRatioInvalid      = errors.New("用户专属倍率必须大于等于 0（0 表示不启用）")
	ErrUserCustomGroupRatioInvalid = errors.New("用户按分组专属倍率 JSON 格式不合法或倍率未大于 0")
)

// ParseCustomGroupRatios 解析并校验单用户按分组专属倍率 JSON（如 {"vip":0.85}）。
func ParseCustomGroupRatios(raw string) (map[string]float64, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "{}" {
		return map[string]float64{}, nil
	}
	var parsed map[string]float64
	if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
		return nil, ErrUserCustomGroupRatioInvalid
	}
	cleaned := make(map[string]float64, len(parsed))
	for k, v := range parsed {
		group := strings.TrimSpace(k)
		if group == "" {
			continue
		}
		if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
			return nil, fmt.Errorf("%w（分组 %s）", ErrUserCustomGroupRatioInvalid, group)
		}
		cleaned[group] = v
	}
	return cleaned, nil
}

// NormalizeUserCustomPricing 校验并规整用户的全局专属倍率与按分组覆盖 JSON。
// customRatio == 0 表示不启用全局专属折扣；> 0 表示折上折乘数。
func NormalizeUserCustomPricing(customRatio float64, customGroupRatiosRaw string) (float64, string, map[string]float64, error) {
	if math.IsNaN(customRatio) || math.IsInf(customRatio, 0) || customRatio < 0 {
		return 0, "", nil, ErrUserCustomRatioInvalid
	}
	groupMap, err := ParseCustomGroupRatios(customGroupRatiosRaw)
	if err != nil {
		return 0, "", nil, err
	}
	if len(groupMap) == 0 {
		return customRatio, "", groupMap, nil
	}
	encoded, err := json.Marshal(groupMap)
	if err != nil {
		return 0, "", nil, ErrUserCustomGroupRatioInvalid
	}
	return customRatio, string(encoded), groupMap, nil
}

// ResolveUserCustomMultiplier 返回某用户在指定分组下生效的单用户专属倍率乘数。
// 优先级：按分组覆盖 custom_group_ratios[group] > 全局 custom_ratio > 未配置(1.0, false)。
func ResolveUserCustomMultiplier(customRatio float64, customGroupRatiosRaw, group string) (float64, bool) {
	if group != "" && strings.TrimSpace(customGroupRatiosRaw) != "" {
		if groupMap, err := ParseCustomGroupRatios(customGroupRatiosRaw); err == nil {
			if r, ok := groupMap[group]; ok && r > 0 {
				return r, true
			}
		}
	}
	if customRatio > 0 && !math.IsNaN(customRatio) && !math.IsInf(customRatio, 0) {
		return customRatio, true
	}
	return 1, false
}

func (user *User) EffectiveCustomRatio(group string) (float64, bool) {
	if user == nil {
		return 1, false
	}
	return ResolveUserCustomMultiplier(user.CustomRatio, user.CustomGroupRatios, group)
}

func (user *UserBase) EffectiveCustomRatio(group string) (float64, bool) {
	if user == nil {
		return 1, false
	}
	return ResolveUserCustomMultiplier(user.CustomRatio, user.CustomGroupRatios, group)
}

// GetUserCustomRatioForGroup 查询指定用户在某分组下的单用户专属折扣倍率（优先走用户缓存）。
func GetUserCustomRatioForGroup(userId int, group string) (float64, bool) {
	if userId <= 0 || DB == nil {
		return 1, false
	}
	if base, err := GetUserCache(userId); err == nil && base != nil {
		return base.EffectiveCustomRatio(group)
	}
	user, err := GetUserById(userId, false)
	if err != nil || user == nil {
		return 1, false
	}
	return user.EffectiveCustomRatio(group)
}

// UpdateUserCustomPricing 更新指定用户的全局及按分组专属倍率折扣。
func UpdateUserCustomPricing(userId int, customRatio float64, customGroupRatios string) error {
	if userId <= 0 {
		return errors.New("用户 ID 不合法")
	}
	return DB.Model(&User{}).Where("id = ?", userId).Updates(map[string]any{
		"custom_ratio":        customRatio,
		"custom_group_ratios": customGroupRatios,
	}).Error
}
