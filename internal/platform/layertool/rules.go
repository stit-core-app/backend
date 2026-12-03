package layertool

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
)

// Rule — правило реестра утилиты слоя: код, тяжесть словом утилиты и признак act — находку правила закрывает действие
// или отметка в самой записи, а не решение человека.
type Rule struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Act      bool   `json:"act"`
}

// Rules — реестр правил утилиты образа вместе с правилами CTX-… общей проверки (rules --json). Реестр у образа один:
// первый удачный ответ запоминается, отказ — нет.
func (t *Tool) Rules(ctx context.Context) ([]Rule, error) {
	t.rulesMu.Lock()
	defer t.rulesMu.Unlock()
	if t.rules != nil {
		return t.rules, nil
	}
	out, err := t.utility(ctx, t.cfg.ToolsDir, "rules", filepath.Join(t.cfg.ToolsDir, "xpm-deep-dive", "scripts", "xpm.py"),
		"rules", "--json")
	if err != nil {
		return nil, err
	}
	rules, err := parseRules(out)
	if err != nil {
		return nil, err
	}
	t.rules = rules
	return rules, nil
}

// parseRules — один непустой список правил; у каждого — код и тяжесть утилиты. Поля реестра, которые приложению не
// нужны (что проверяет правило, тяжесть у устойчивой карты), пропускаются.
func parseRules(out []byte) ([]Rule, error) {
	dec := json.NewDecoder(bytes.NewReader(out))
	var rules []Rule
	if err := dec.Decode(&rules); err != nil {
		return nil, fmt.Errorf("%w: rules: %w", ErrLayerUtilityFailed, err)
	}
	if _, err := dec.Token(); len(rules) == 0 || !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: rules: output is not one list of rules", ErrLayerUtilityFailed)
	}
	for _, r := range rules {
		if r.Code == "" || !severities[r.Severity] {
			return nil, fmt.Errorf("%w: rules: rule %q, severity %q: no code or unknown severity", ErrLayerUtilityFailed,
				r.Code, r.Severity)
		}
	}
	return rules, nil
}
