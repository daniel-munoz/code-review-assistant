package reporter

// htmlTemplateBody contains the main HTML body structure with all dashboard sections
const htmlTemplateBody = htmlTemplateScore + `{{define "stat-cards"}}<div class="stats-grid">
                {{range .}}
                {{if .Target}}<a class="stat-card{{with .Tone}} tone-{{.}}{{end}}" href="#{{.Target}}"{{with .Severity}} data-severity="{{.}}"{{end}}{{with .Detector}} data-detector="{{.}}"{{end}}>{{else}}<div class="stat-card{{with .Tone}} tone-{{.}}{{end}}">{{end}}
                    <div class="stat-label">{{.Label}}</div>
                    <div class="stat-value">{{.Value}}</div>
                    {{with .Secondary}}<div class="stat-secondary">{{.}}</div>{{end}}
                {{if .Target}}</a>{{else}}</div>{{end}}
                {{end}}
            </div>{{end}}<body>
    <div class="dashboard">
        <header>
            <h1>📊 Code Review Dashboard</h1>
            <div class="meta">
                <div class="meta-item">
                    <span>📁 Project:</span>
                    <strong>{{.ProjectPath}}</strong>
                </div>
                {{if .Scope}}
                <div class="meta-item">
                    <span>🔍 Scope:</span>
                    <strong>{{.Scope}}</strong>
                </div>
                {{end}}
                {{if .Preset}}
                <div class="meta-item">
                    <span>🎚️ Preset:</span>
                    <strong>{{.Preset}}</strong>
                </div>
                {{end}}
                {{if .Ignored}}
                <div class="meta-item">
                    <span>🙈 Ignored:</span>
                    <strong>{{.Ignored}}</strong>
                </div>
                {{end}}
                <div class="meta-item">
                    <span>🕐 Analyzed:</span>
                    <strong>{{.Timestamp}}</strong>
                </div>
            </div>
        </header>

        <noscript>
            <p class="notice">JavaScript is off, so the charts, search, filters and sorting are not available. Every table and section below still works.</p>
        </noscript>

        <div class="toolbar" id="toolbar" role="search" data-needs-js hidden>
            <div class="toolbar-row">
                <label class="filter-field">Search
                    <input type="search" id="search" placeholder="Issues, files, functions, packages" autocomplete="off" autocapitalize="off" spellcheck="false">
                </label>
                <button type="button" class="button" id="expand-all">Expand all</button>
                <button type="button" class="button" id="collapse-all">Collapse all</button>
            </div>
            {{if .LanguageNames}}
            <div class="toolbar-row language-tabs" role="group" aria-label="Language">
                {{range .Views}}{{if not .Project}}
                <button type="button" class="language-tab" data-language-tab="{{.Language}}" aria-pressed="{{if .Language}}false{{else}}true{{end}}">{{if .Language}}{{.ViewName}}{{else}}All{{end}}</button>
                {{end}}{{end}}
            </div>
            {{end}}
            {{if .HasProjects}}
            <div class="toolbar-row">
                <label class="filter-field">Project
                    <select id="project-menu" autocomplete="off">
                        <option value="">All projects</option>
                        {{range .Views}}{{with .Project}}<option value="{{.}}">{{.}}</option>{{end}}{{end}}
                    </select>
                </label>
            </div>
            {{end}}
            <div class="toolbar-row">
                <span id="filter-status" role="status"></span>
                <span id="active-filters"></span>
                <button type="button" class="button" id="clear-filters" hidden>Clear all filters</button>
            </div>
        </div>

        {{if .Comparison}}
        <details class="section comparison-section" id="comparison" open>
            <summary><h2 class="section-title">📊 Comparison with Previous Report</h2></summary>
            <p><strong>Previous Report:</strong> {{.Comparison.PreviousTimestamp.Format "2006-01-02 15:04:05"}}</p>
            {{with .Comparison.ProjectMismatchNote}}
            <p><strong>Note:</strong> {{.}}</p>
            {{end}}
            {{with .Comparison.LanguageMismatchNote}}
            <p><strong>Note:</strong> {{.}}</p>
            {{end}}
            {{with .Comparison.CoverageIncompleteNote}}
            <p><strong>Note:</strong> {{.}}</p>
            {{end}}

            <div style="margin-top: 1rem;">
                <h3 style="font-size: 1.1rem; margin-bottom: 0.5rem;">Trends</h3>
                <div style="display: flex; gap: 2rem; flex-wrap: wrap;">
                    <div class="trend-indicator {{trendClass .Comparison.Trends.Complexity}}">
                        {{trendIcon .Comparison.Trends.Complexity}} Complexity: {{.Comparison.Trends.Complexity.String}}
                    </div>
                    <div class="trend-indicator {{trendClass .Comparison.Trends.Coverage}}">
                        {{trendIcon .Comparison.Trends.Coverage}} Coverage: {{.Comparison.Trends.Coverage.String}}
                    </div>
                    <div class="trend-indicator {{trendClass .Comparison.Trends.IssueCount}}">
                        {{trendIcon .Comparison.Trends.IssueCount}} Issues: {{.Comparison.Trends.IssueCount.String}}
                    </div>
                </div>
            </div>

            <table data-sortable>
                <thead>
                    <tr>
                        <th>Metric</th>
                        <th>Previous</th>
                        <th>Current</th>
                        <th>Change</th>
                    </tr>
                </thead>
                <tbody>
                    <tr>
                        <td>Files</td>
                        <td data-sort="{{.Comparison.Deltas.TotalFiles.Previous}}">{{formatNumber .Comparison.Deltas.TotalFiles.Previous}}</td>
                        <td data-sort="{{.Comparison.Deltas.TotalFiles.Current}}">{{formatNumber .Comparison.Deltas.TotalFiles.Current}}</td>
                        <td data-sort="{{.Comparison.Deltas.TotalFiles.Percent}}">{{formatDelta .Comparison.Deltas.TotalFiles.Change .Comparison.Deltas.TotalFiles.Percent}}</td>
                    </tr>
                    <tr>
                        <td>Lines</td>
                        <td data-sort="{{.Comparison.Deltas.TotalLines.Previous}}">{{formatNumber .Comparison.Deltas.TotalLines.Previous}}</td>
                        <td data-sort="{{.Comparison.Deltas.TotalLines.Current}}">{{formatNumber .Comparison.Deltas.TotalLines.Current}}</td>
                        <td data-sort="{{.Comparison.Deltas.TotalLines.Percent}}">{{formatDelta .Comparison.Deltas.TotalLines.Change .Comparison.Deltas.TotalLines.Percent}}</td>
                    </tr>
                    <tr>
                        <td>Functions</td>
                        <td data-sort="{{.Comparison.Deltas.TotalFunctions.Previous}}">{{formatNumber .Comparison.Deltas.TotalFunctions.Previous}}</td>
                        <td data-sort="{{.Comparison.Deltas.TotalFunctions.Current}}">{{formatNumber .Comparison.Deltas.TotalFunctions.Current}}</td>
                        <td data-sort="{{.Comparison.Deltas.TotalFunctions.Percent}}">{{formatDelta .Comparison.Deltas.TotalFunctions.Change .Comparison.Deltas.TotalFunctions.Percent}}</td>
                    </tr>
                    <tr>
                        <td>Avg Complexity</td>
                        <td data-sort="{{.Comparison.Deltas.AvgComplexity.Previous}}">{{formatFloat .Comparison.Deltas.AvgComplexity.Previous}}</td>
                        <td data-sort="{{.Comparison.Deltas.AvgComplexity.Current}}">{{formatFloat .Comparison.Deltas.AvgComplexity.Current}}</td>
                        <td data-sort="{{.Comparison.Deltas.AvgComplexity.Percent}}">{{printf "%+.2f (%+.1f%%)" .Comparison.Deltas.AvgComplexity.Change .Comparison.Deltas.AvgComplexity.Percent}}</td>
                    </tr>
                    <tr>
                        <td>Avg Coverage</td>
                        <td data-sort="{{.Comparison.Deltas.AvgCoverage.Previous}}">{{formatFloat .Comparison.Deltas.AvgCoverage.Previous}}%</td>
                        <td data-sort="{{.Comparison.Deltas.AvgCoverage.Current}}">{{formatFloat .Comparison.Deltas.AvgCoverage.Current}}%</td>
                        <td data-sort="{{.Comparison.Deltas.AvgCoverage.Percent}}">{{printf "%+.2f (%+.1f%%)" .Comparison.Deltas.AvgCoverage.Change .Comparison.Deltas.AvgCoverage.Percent}}</td>
                    </tr>
                    <tr>
                        <td>Issues</td>
                        <td data-sort="{{.Comparison.Deltas.IssueCount.Previous}}">{{formatNumber .Comparison.Deltas.IssueCount.Previous}}</td>
                        <td data-sort="{{.Comparison.Deltas.IssueCount.Current}}">{{formatNumber .Comparison.Deltas.IssueCount.Current}}</td>
                        <td data-sort="{{.Comparison.Deltas.IssueCount.Percent}}">{{formatDelta .Comparison.Deltas.IssueCount.Change .Comparison.Deltas.IssueCount.Percent}}</td>
                    </tr>
                </tbody>
            </table>
        </details>
        {{end}}

        <details class="section" id="summary" open>
            <summary><h2 class="section-title">📈 Summary Metrics</h2></summary>
            {{range .Views}}
            <div class="view" data-view="{{.View}}"{{if .View}} hidden{{end}}>{{template "stat-cards" .Cards.Summary}}</div>
            {{end}}
        </details>

        {{range .Breakdowns}}
        <details class="section" id="{{.ID}}" open>
            <summary><h2 class="section-title">{{.Icon}} {{.Title}}</h2></summary>
            <table data-sortable>
                <thead>
                    <tr>{{range .Columns}}<th>{{.}}</th>{{end}}</tr>
                </thead>
                <tbody>
                    {{range .Parts}}
                    <tr>{{range .}}<td data-sort="{{sortValue .}}">{{.}}</td>{{end}}</tr>
                    {{end}}
                </tbody>
                <tfoot>
                    <tr>{{range .Total}}<td><strong>{{.}}</strong></td>{{end}}</tr>
                </tfoot>
            </table>
        </details>
        {{end}}

        {{if .Metrics}}
        <details class="section" id="aggregate-metrics" open>
            <summary><h2 class="section-title">📊 Aggregate Metrics</h2></summary>
            {{range .Views}}
            <div class="view" data-view="{{.View}}"{{if .View}} hidden{{end}}>{{template "stat-cards" .Cards.Metrics}}</div>
            {{end}}
        </details>
        {{end}}

        {{if .Coverage}}
        <details class="section" id="coverage" data-says-empty open>
            <summary><h2 class="section-title">🧪 Test Coverage</h2></summary>
            {{range .Views}}
            <div class="view" data-view="{{.View}}"{{if .View}} hidden{{end}}>
            {{if .Coverage}}
            {{template "stat-cards" .Cards.Coverage}}
            {{with .Coverage.Incomplete}}{{if .MissingModules}}
            <p><strong>Modules without coverage:</strong></p>
            <ul style="padding-left: 1.5rem;">
                {{range .MissingModules}}
                <li><code>{{.Name}}</code>: {{.Reason}}</li>
                {{end}}
            </ul>
            {{end}}{{end}}
            {{else}}
            <p class="notice">No coverage results for {{.ViewName}}.</p>
            {{end}}
            </div>
            {{end}}

            {{if .Verbose}}
            <table data-sortable data-group id="coverage-packages">
                <thead>
                    <tr>
                        <th>Package</th>
                        <th>Coverage</th>
                    </tr>
                </thead>
                <tbody>
                    {{range .Coverage.Packages}}
                    <tr data-item{{with .Language}} data-language="{{.}}"{{end}}{{with .Project}} data-projects="{{jsonList .}}"{{end}}>
                        <td>{{with .Project}}{{.}} · {{end}}<code>{{.PackagePath}}</code></td>
                        <td data-sort="{{if not (or .Error .Skipped)}}{{.Coverage}}{{end}}">
                            {{if .Error}}
                                <span style="color: var(--danger);">Error: {{.Error}}</span>
                            {{else if .Skipped}}
                                <span style="color: var(--text-secondary);">No tests</span>
                            {{else}}
                                {{formatFloat .Coverage}}%
                            {{end}}
                        </td>
                    </tr>
                    {{end}}
                </tbody>
            </table>
            {{end}}
        </details>
        {{end}}

        {{if .Dependencies}}
        <details class="section" id="dependencies" data-says-empty open>
            <summary><h2 class="section-title">📦 Dependencies</h2></summary>
            {{range .Views}}
            <div class="view" data-view="{{.View}}"{{if .View}} hidden{{end}}>
            {{if .Dependencies}}{{template "stat-cards" .Cards.Dependencies}}{{else}}<p class="notice">No dependency results for {{.ViewName}}.</p>{{end}}
            </div>
            {{end}}

            {{if .Dependencies.DeclaredDependencies}}
            <div id="declared-dependencies">
                {{range .Views}}
                <div class="view" data-view="{{.View}}"{{if .View}} hidden{{end}}>
                {{if .Dependencies}}{{if .Dependencies.DeclaredDependencies}}
                <p style="margin-top: 1rem; color: var(--text-secondary);">Declared: {{range $i, $name := .Dependencies.DeclaredDependencies}}{{if $i}}, {{end}}{{$name}}{{end}}</p>
                {{end}}{{end}}
                </div>
                {{end}}
            </div>
            {{end}}

            {{if gt (len .Dependencies.CircularDependencies) 0}}
            <div id="circular-dependencies">
                {{range .Views}}
                <div class="view" data-view="{{.View}}"{{if .View}} hidden{{end}}>
                {{if .Dependencies}}{{if .Dependencies.CircularDependencies}}
                <div style="margin-top: 1.5rem; padding: 1rem; background: #fee2e2; border-left: 4px solid var(--danger); border-radius: 0.25rem;">
                    <h3 style="color: var(--danger); margin-bottom: 0.5rem;">⚠️ Circular Dependencies Detected</h3>
                    <ul style="margin-left: 1.5rem;">
                        {{range $index, $cd := .Dependencies.CircularDependencies}}
                        <li style="margin-top: 0.5rem;">
                            <code>{{index $cd.Cycle 0}}</code>
                            {{range $i, $pkg := slice $cd.Cycle 1}}
                            → <code>{{$pkg}}</code>
                            {{end}}
                        </li>
                        {{end}}
                    </ul>
                </div>
                {{end}}{{end}}
                </div>
                {{end}}
            </div>
            {{end}}

            {{if .Verbose}}
            <details id="package-details" style="margin-top: 1.5rem;">
                <summary style="cursor: pointer; font-weight: 600;">Package Dependency Details</summary>
                <div style="margin-top: 1rem;" data-group>
                    {{range .Dependencies.Packages}}
                    <div data-item{{with .Language}} data-language="{{.}}"{{end}}{{with .Project}} data-projects="{{jsonList .}}"{{end}} style="margin-bottom: 1rem;">
                        {{with .Project}}{{.}} · {{end}}<strong>{{.PackageName}}:</strong>
                        <div style="margin-left: 1rem; color: var(--text-secondary); font-size: 0.9rem;">
                            Total Imports: {{.TotalImports}} (Stdlib: {{len .StdlibImports}}, Internal: {{len .InternalImports}}, External: {{len .ExternalImports}})
                        </div>
                    </div>
                    {{end}}
                </div>
            </details>
            {{end}}
        </details>
        {{end}}

        {{if gt .IssueCount 0}}
        <details class="section" id="issues" open>
            <summary><h2 class="section-title">🔍 Issues Found {{range .Views}}<span data-view="{{.View}}"{{if .View}} hidden{{end}}>({{.IssueCount}})</span>{{end}}</h2></summary>
            {{range .Views}}
            <div class="view" data-view="{{.View}}"{{if .View}} hidden{{end}}>{{template "stat-cards" .Cards.Issues}}</div>
            {{end}}

            <div class="filters" id="issue-filters" data-needs-js hidden>
                <fieldset>
                    <legend>Severity</legend>
                    <label><input type="checkbox" name="severity" value="error" autocomplete="off"> Error</label>
                    <label><input type="checkbox" name="severity" value="warning" autocomplete="off"> Warning</label>
                    <label><input type="checkbox" name="severity" value="info" autocomplete="off"> Info</label>
                </fieldset>
                <label class="filter-field">Detector
                    <select id="filter-detector" autocomplete="off">
                        <option value="">All detectors</option>
                        {{range .Detectors}}
                        <option value="{{.Type}}">{{.Label}} ({{.Count}})</option>
                        {{end}}
                    </select>
                </label>
                {{if .AuthorOptions}}
                <label class="filter-field">Introduced by
                    <select id="filter-author" autocomplete="off">
                        <option value="">Anyone</option>
                        {{range .AuthorOptions}}
                        <option value="{{.Name}}">{{.Name}} ({{.Count}})</option>
                        {{end}}
                    </select>
                </label>
                {{end}}
                <label class="filter-field">File path
                    <input type="text" id="filter-file" placeholder="reporter or internal/**/*_test.go" autocomplete="off" autocapitalize="off" spellcheck="false">
                </label>
            </div>

            <details>
                <summary>View All Issues</summary>
                <div id="issue-list" data-group>
                    {{range .Issues}}
                    <div class="issue-item {{severityClass .Severity}}" data-item data-severity="{{.Severity}}" data-detector="{{.Type}}" data-file="{{.File}}"{{if $.HasBlame}} data-author="{{introducedBy .}}"{{end}}{{with .Language}} data-language="{{.}}"{{end}}{{with .Projects}} data-projects="{{jsonList .}}"{{end}}>
                        <div class="issue-header">
                            <span>{{severityIcon .Severity}}</span>
                            <span class="badge badge-{{.Severity}}">{{.Severity}}</span>
                            <span class="issue-message">{{.Message}}</span>
                            <span class="issue-detector">{{with .Projects}}{{joinNames .}} · {{end}}{{if $.LanguageNames}}{{with index $.LanguageNames .Language}}{{.}} · {{end}}{{end}}{{detectorLabel .Type}}</span>
                        </div>
                        <div class="issue-details">
                            {{if .File}}
                            <div class="issue-detail-item">
                                <strong>File:</strong> <code>{{.File}}{{if gt .Line 0}}:{{.Line}}{{end}}</code>
                            </div>
                            {{end}}
                            {{if .Function}}
                            <div class="issue-detail-item">
                                <strong>Function:</strong> <code>{{.Function}}</code>
                            </div>
                            {{end}}
                            {{if ne .Type "magic_number"}}
                            {{if eq .Type "duplicate_error_handling"}}
                            <div class="issue-detail-item">
                                <strong>Error checks:</strong> {{.Value}} (threshold: {{.Threshold}})
                            </div>
                            {{else if eq .Type "low_comment_ratio"}}
                            <div class="issue-detail-item">
                                <strong>Current:</strong> {{.Value}}% (recommended: >{{.Threshold}}%)
                            </div>
                            {{else if eq .Type "high_churn"}}
                            <div class="issue-detail-item">
                                <strong>Churn:</strong> {{.Value}}% (threshold: {{.Threshold}}%)
                            </div>
                            {{else if eq .Type "duplicate_code"}}
                            <div class="issue-detail-item">
                                <strong>Lines:</strong> {{.Value}} (minimum: {{.Threshold}})
                            </div>
                            {{else if and (issueTypeLabel .Type) (hasValue .)}}
                            <div class="issue-detail-item">
                                <strong>{{issueTypeLabel .Type}}:</strong> {{issueNumbers .}}
                            </div>
                            {{end}}
                            {{end}}
                            {{range .Suggestions}}
                            <div class="issue-detail-item issue-suggestion">
                                <strong>Suggestion:</strong> {{SuggestionTitle .}}
                                {{range SuggestionDetails .}}<div>{{.}}</div>{{end}}
                            </div>
                            {{end}}
                            {{range BlameDetails .}}
                            <div class="issue-detail-item">
                                <strong>{{.Label}}:</strong> {{with .Commit}}<code title="{{.}}">{{end}}{{.Short}}{{if .Commit}}</code> {{end}}{{.Rest}}
                            </div>
                            {{end}}
                        </div>
                    </div>
                    {{end}}
                </div>
            </details>
        </details>
        {{else}}
        <div class="section">
            <div class="empty-state">
                <div class="empty-state-icon">✅</div>
                <h3>No Issues Found</h3>
                <p>Great job! No code quality issues were detected.</p>
            </div>
        </div>
        {{end}}

` + htmlTemplateBlame + htmlTemplateAuthors + `        {{if .ChartData}}
` + htmlTemplateVisualizations + `        {{end}}

        {{if and .Metrics .Metrics.LargestFiles}}
        <details class="section" id="largest-files" open>
            <summary><h2 class="section-title">📄 Largest Files</h2></summary>
            {{range .Views}}
            <div class="view" data-view="{{.View}}"{{if .View}} hidden{{end}}>
            {{if and .Metrics .Metrics.LargestFiles}}
            <table data-sortable data-group>
                <thead>
                    <tr>
                        <th>Rank</th>
                        <th>File</th>
                        <th>Lines</th>
                    </tr>
                </thead>
                <tbody>
                    {{range $index, $file := .Metrics.LargestFiles}}
                    <tr data-item>
                        <td>{{add $index 1}}</td>
                        <td><code>{{$file.Path}}</code></td>
                        <td data-sort="{{$file.Lines}}">{{formatNumber $file.Lines}}</td>
                    </tr>
                    {{end}}
                </tbody>
            </table>
            {{else}}
            <p class="notice">Nothing to list for {{.ViewName}}.</p>
            {{end}}
            </div>
            {{end}}
        </details>
        {{end}}

        {{if and .Metrics .Metrics.MostComplexFunctions}}
        <details class="section" id="complex-functions" open>
            <summary><h2 class="section-title">🎯 Most Complex Functions</h2></summary>
            {{range .Views}}
            <div class="view" data-view="{{.View}}"{{if .View}} hidden{{end}}>
            {{if and .Metrics .Metrics.MostComplexFunctions}}
            <table data-sortable data-group>
                <thead>
                    <tr>
                        <th>Rank</th>
                        <th>Function</th>
                        <th>Complexity</th>
                        <th>Lines</th>
                        <th>File</th>
                    </tr>
                </thead>
                <tbody>
                    {{range $index, $fn := .Metrics.MostComplexFunctions}}
                    <tr data-item>
                        <td>{{add $index 1}}</td>
                        <td><code>{{$fn.Function}}</code></td>
                        <td><strong>{{$fn.Complexity}}</strong></td>
                        <td>{{$fn.Lines}}</td>
                        <td><code>{{$fn.File}}</code></td>
                    </tr>
                    {{end}}
                </tbody>
            </table>
            {{else}}
            <p class="notice">Nothing to list for {{.ViewName}}.</p>
            {{end}}
            </div>
            {{end}}
        </details>
        {{end}}

` + htmlTemplateMaintainability + htmlTemplateHotspots + htmlTemplateChurn + htmlTemplateDuplicates + htmlTemplateCustomMetrics + `        <footer>
            <p>Generated by Code Review Assistant</p>
        </footer>
    </div>
`
