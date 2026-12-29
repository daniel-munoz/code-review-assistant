package config

// mergeDuplicateSettings merges the settings of duplicate code.
func (c *Config) mergeDuplicateSettings(overrides map[string]interface{}) {
	mergeBool(&c.Analysis.EnableDuplicates, overrides, "enable_duplicates")
	mergeIntIfPositive(&c.Analysis.DuplicateMinLines, overrides, "duplicate_min_lines")
	mergeIntIfPositive(&c.Analysis.DuplicateMinTokens, overrides, "duplicate_min_tokens")
}

// mergeChurnSettings merges the settings of code churn and of the hotspots that
// are found with it. 0 is a valid choice for each number but the count.
func (c *Config) mergeChurnSettings(overrides map[string]interface{}) {
	mergeBool(&c.Analysis.EnableChurn, overrides, "enable_churn")
	mergeIntIfNotNegative(&c.Analysis.ChurnDays, overrides, "churn_days")
	mergeIntIfNotNegative(&c.Analysis.ChurnMaxCommits, overrides, "churn_max_commits")
	mergeIntIfNotNegative(&c.Analysis.ChurnThreshold, overrides, "churn_threshold")
	mergeIntIfNotNegative(&c.Analysis.HotspotThreshold, overrides, "hotspot_threshold")
	mergeIntIfPositive(&c.Analysis.HotspotCount, overrides, "hotspot_count")
}

// mergeIntIfPositive updates target with override value if it exists and is positive
func mergeIntIfPositive(target *int, overrides map[string]interface{}, key string) {
	if val, ok := overrides[key].(int); ok && val > 0 {
		*target = val
	}
}

// mergeIntIfNotNegative updates target with override value if it exists and is 0 or more
func mergeIntIfNotNegative(target *int, overrides map[string]interface{}, key string) {
	if val, ok := overrides[key].(int); ok && val >= 0 {
		*target = val
	}
}

// mergeBool updates target with override value if it exists
func mergeBool(target *bool, overrides map[string]interface{}, key string) {
	if val, ok := overrides[key].(bool); ok {
		*target = val
	}
}

// mergeFloatIfPositive updates target with override value if it exists and is positive
func mergeFloatIfPositive(target *float64, overrides map[string]interface{}, key string) {
	if val, ok := overrides[key].(float64); ok && val > 0 {
		*target = val
	}
}

// mergeStringIfNonEmpty updates target with override value if it exists and is non-empty
func mergeStringIfNonEmpty(target *string, overrides map[string]interface{}, key string) {
	if val, ok := overrides[key].(string); ok && val != "" {
		*target = val
	}
}

// mergeAuthorSettings merges the settings of the parts of a report that name people.
func (c *Config) mergeAuthorSettings(overrides map[string]interface{}) {
	mergeBool(&c.Analysis.Suggestions, overrides, "suggestions")
	mergeBool(&c.Analysis.IncludeBlame, overrides, "include_blame")
	mergeBool(&c.Analysis.IncludeAuthors, overrides, "include_authors")
	mergeBool(&c.Analysis.AnonymizeAuthors, overrides, "anonymize_authors")
}
