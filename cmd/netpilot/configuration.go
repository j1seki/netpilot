package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"netpilot/internal/branding"
	"netpilot/internal/db"
	"netpilot/internal/logger"
	"netpilot/internal/netmerge"
)

// Configuration backup & restore

// ConfigBundleSchema identifies a portable NetPilot configuration export.
const ConfigBundleSchema = "netpilot.config/v1"

// ConfigBundle is a portable snapshot of user configuration.
type ConfigBundle struct {
	Schema        string                  `json:"schema"`
	Version       int                     `json:"version"`
	ExportedAt    time.Time               `json:"exportedAt"`
	AppVersion    string                  `json:"appVersion"`
	Rules         []db.RuleRecord         `json:"rules"`
	AdapterCaps   []db.AdapterCapRecord   `json:"adapterCaps"`
	AdapterLabels []db.AdapterLabelRecord `json:"adapterLabels,omitempty"`
	SpeedLimits   map[string]float64      `json:"speedLimits,omitempty"`
	NetMerge      *netmerge.Config        `json:"netMerge,omitempty"`
}

// ConfigImportResult reports what a restore changed.
type ConfigImportResult struct {
	RulesImported       int  `json:"rulesImported"`
	AdapterCapsImported int  `json:"adapterCapsImported"`
	LabelsImported      int  `json:"labelsImported"`
	SpeedLimitsImported int  `json:"speedLimitsImported"`
	NetMergeImported    bool `json:"netMergeImported"`
}

// ExportConfigBundle returns all user configuration as a portable JSON document.
func (s *NetPilotService) ExportConfigBundle() (ConfigBundle, error) {
	rules, err := s.database.ListRules()
	if err != nil {
		return ConfigBundle{}, err
	}
	caps, err := s.database.GetAdapterCaps()
	if err != nil {
		return ConfigBundle{}, err
	}
	labels, err := s.database.ListAdapterLabels()
	if err != nil {
		return ConfigBundle{}, err
	}
	bundle := ConfigBundle{
		Schema:        ConfigBundleSchema,
		Version:       1,
		ExportedAt:    time.Now(),
		AppVersion:    branding.AppVersion,
		Rules:         rules,
		AdapterCaps:   caps,
		AdapterLabels: labels,
	}
	if s.netmergeCtrl != nil {
		cfg, limits, err := s.netmergeCtrl.BackupSettings()
		if err != nil {
			return ConfigBundle{}, fmt.Errorf("read speed caps: %w", err)
		}
		bundle.NetMerge, bundle.SpeedLimits = &cfg, limits
	}
	if bundle.Rules == nil {
		bundle.Rules = []db.RuleRecord{}
	}
	if bundle.AdapterCaps == nil {
		bundle.AdapterCaps = []db.AdapterCapRecord{}
	}
	if bundle.AdapterLabels == nil {
		bundle.AdapterLabels = []db.AdapterLabelRecord{}
	}
	return bundle, nil
}

func normalizeRule(rule *db.RuleRecord) {
	rule.ID = strings.TrimSpace(rule.ID)
	rule.AppName = strings.TrimSpace(rule.AppName)
	rule.AppPath = strings.TrimSpace(rule.AppPath)
	rule.DomainPattern = strings.TrimSpace(rule.DomainPattern)
	rule.PreferredInterface = strings.TrimSpace(rule.PreferredInterface)
	rule.FallbackInterface = strings.TrimSpace(rule.FallbackInterface)
	rule.CustomDNS = strings.TrimSpace(rule.CustomDNS)
}

func (s *NetPilotService) prepareConfigBundle(bundle *ConfigBundle) error {
	if bundle.Schema != ConfigBundleSchema || bundle.Version != 1 {
		return fmt.Errorf("unsupported configuration schema %q (version %d)", bundle.Schema, bundle.Version)
	}
	if bundle.Rules == nil && bundle.AdapterCaps == nil && bundle.AdapterLabels == nil && bundle.NetMerge == nil && bundle.SpeedLimits == nil {
		return fmt.Errorf("select a NetPilot configuration export")
	}
	bundle.Rules = slices.Clone(bundle.Rules)
	bundle.AdapterCaps = slices.Clone(bundle.AdapterCaps)
	bundle.AdapterLabels = slices.Clone(bundle.AdapterLabels)
	ids := map[string]bool{}
	for i := range bundle.Rules {
		rule := &bundle.Rules[i]
		normalizeRule(rule)
		if err := s.ruleEngine.ValidateRule(*rule); err != nil {
			return fmt.Errorf("invalid rule %q: %w", rule.ID, err)
		}
		if ids[rule.ID] {
			return fmt.Errorf("duplicate rule %q", rule.ID)
		}
		ids[rule.ID] = true
	}
	clear(ids)
	for i := range bundle.AdapterCaps {
		cap := &bundle.AdapterCaps[i]
		cap.InterfaceName = strings.TrimSpace(cap.InterfaceName)
		if cap.InterfaceName == "" || ids[cap.InterfaceName] {
			return fmt.Errorf("missing or duplicate adapter cap name %q", cap.InterfaceName)
		}
		ids[cap.InterfaceName] = true
		if cap.RxLimitMbps < 0 || cap.TxLimitMbps < 0 || cap.DataQuotaMB < 0 || cap.DataUsedMB < 0 {
			return fmt.Errorf("adapter cap %q contains a negative value", cap.InterfaceName)
		}
	}
	clear(ids)
	for i := range bundle.AdapterLabels {
		label := &bundle.AdapterLabels[i]
		label.InterfaceName = strings.TrimSpace(label.InterfaceName)
		label.Label = strings.TrimSpace(label.Label)
		if label.InterfaceName == "" || ids[label.InterfaceName] {
			return fmt.Errorf("missing or duplicate adapter label name %q", label.InterfaceName)
		}
		ids[label.InterfaceName] = true
	}
	if (bundle.NetMerge != nil || len(bundle.SpeedLimits) > 0) && s.netmergeCtrl == nil {
		return fmt.Errorf("tunnel controller not initialized")
	}
	return nil
}

// Review the same typed document the user will approve. Do not change local
// settings, counters or routing just because a file was opened.
func (s *NetPilotService) previewConfigBundle(bundle ConfigBundle) (ConfigBundle, error) {
	if err := s.prepareConfigBundle(&bundle); err != nil {
		return ConfigBundle{}, err
	}
	if bundle.NetMerge != nil || len(bundle.SpeedLimits) > 0 {
		if err := s.netmergeCtrl.CheckRestoreSettings(bundle.NetMerge, bundle.SpeedLimits); err != nil {
			return ConfigBundle{}, err
		}
	}
	return bundle, nil
}

// ImportConfigBundle merges by rule ID and adapter name. Validate every item
// before changing the database, files or running scheduler.
func (s *NetPilotService) ImportConfigBundle(bundle ConfigBundle) (ConfigImportResult, error) {
	var result ConfigImportResult
	if err := s.prepareConfigBundle(&bundle); err != nil {
		return result, err
	}
	commit := func() error { return s.database.ImportSettings(bundle.Rules, bundle.AdapterCaps, bundle.AdapterLabels) }
	if bundle.NetMerge != nil || len(bundle.SpeedLimits) > 0 {
		if err := s.netmergeCtrl.RestoreSettings(bundle.NetMerge, bundle.SpeedLimits, commit); err != nil {
			return result, err
		}
	} else if err := commit(); err != nil {
		return result, err
	}
	result = ConfigImportResult{
		RulesImported: len(bundle.Rules), AdapterCapsImported: len(bundle.AdapterCaps),
		LabelsImported: len(bundle.AdapterLabels), NetMergeImported: bundle.NetMerge != nil, SpeedLimitsImported: len(bundle.SpeedLimits),
	}
	if err := s.ruleEngine.Reload(); err != nil {
		return result, err
	}
	s.ringLog.Log(logger.LogEntry{
		Level:     logger.LevelInfo,
		Component: "Config",
		Message:   fmt.Sprintf("Imported configuration: %d rules, %d adapter caps, %d labels", result.RulesImported, result.AdapterCapsImported, result.LabelsImported),
	})
	return result, nil
}
