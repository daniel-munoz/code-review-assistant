package reporter

// htmlTemplateBody contains the main HTML body structure with all dashboard sections
const htmlTemplateBody = `{{define "stat-cards"}}<div class="stats-grid">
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
                {{range .Views}}
                <button type="button" class="language-tab" data-language-tab="{{.Language}}" aria-pressed="{{if .Language}}false{{else}}true{{end}}">{{if .Language}}{{.LanguageName}}{{else}}All{{end}}</button>
                {{end}}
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
            <div class="view" data-view="{{.Language}}"{{if .Language}} hidden{{end}}>{{template "stat-cards" .Cards.Summary}}</div>
            {{end}}
        </details>

        {{with .LanguageTable}}
        <details class="section" id="languages" open>
            <summary><h2 class="section-title">🌐 Languages</h2></summary>
            <table data-sortable>
                <thead>
                    <tr>{{range .Columns}}<th>{{.}}</th>{{end}}</tr>
                </thead>
                <tbody>
                    {{range .Rows}}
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
            <div class="view" data-view="{{.Language}}"{{if .Language}} hidden{{end}}>{{template "stat-cards" .Cards.Metrics}}</div>
            {{end}}
        </details>
        {{end}}

        {{if .Coverage}}
        <details class="section" id="coverage" data-says-empty open>
            <summary><h2 class="section-title">🧪 Test Coverage</h2></summary>
            {{range .Views}}
            <div class="view" data-view="{{.Language}}"{{if .Language}} hidden{{end}}>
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
            <p class="notice">No coverage results for {{.LanguageName}}.</p>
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
                    <tr data-item{{with .Language}} data-language="{{.}}"{{end}}>
                        <td><code>{{.PackagePath}}</code></td>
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
            <div class="view" data-view="{{.Language}}"{{if .Language}} hidden{{end}}>
            {{if .Dependencies}}{{template "stat-cards" .Cards.Dependencies}}{{else}}<p class="notice">No dependency results for {{.LanguageName}}.</p>{{end}}
            </div>
            {{end}}

            {{if .Dependencies.DeclaredDependencies}}
            <div id="declared-dependencies">
                {{range .Views}}
                <div class="view" data-view="{{.Language}}"{{if .Language}} hidden{{end}}>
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
                <div class="view" data-view="{{.Language}}"{{if .Language}} hidden{{end}}>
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
                    <div data-item{{with .Language}} data-language="{{.}}"{{end}} style="margin-bottom: 1rem;">
                        <strong>{{.PackageName}}:</strong>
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
            <summary><h2 class="section-title">🔍 Issues Found {{range .Views}}<span data-view="{{.Language}}"{{if .Language}} hidden{{end}}>({{.IssueCount}})</span>{{end}}</h2></summary>
            {{range .Views}}
            <div class="view" data-view="{{.Language}}"{{if .Language}} hidden{{end}}>{{template "stat-cards" .Cards.Issues}}</div>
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
                <label class="filter-field">File path
                    <input type="text" id="filter-file" placeholder="reporter or internal/**/*_test.go" autocomplete="off" autocapitalize="off" spellcheck="false">
                </label>
            </div>

            <details>
                <summary>View All Issues</summary>
                <div id="issue-list" data-group>
                    {{range .Issues}}
                    <div class="issue-item {{severityClass .Severity}}" data-item data-severity="{{.Severity}}" data-detector="{{.Type}}" data-file="{{.File}}"{{with .Language}} data-language="{{.}}"{{end}}>
                        <div class="issue-header">
                            <span>{{severityIcon .Severity}}</span>
                            <span class="badge badge-{{.Severity}}">{{.Severity}}</span>
                            <span class="issue-message">{{.Message}}</span>
                            <span class="issue-detector">{{with .Language}}{{index $.LanguageNames .}} · {{end}}{{detectorLabel .Type}}</span>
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
                            {{else if and (issueTypeLabel .Type) (hasValue .)}}
                            <div class="issue-detail-item">
                                <strong>{{issueTypeLabel .Type}}:</strong> {{.Value}} (threshold: {{.Threshold}})
                            </div>
                            {{end}}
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

        {{if .ChartData}}
        <details class="section" id="visualizations" open>
            <summary><h2 class="section-title">📊 Visualizations</h2></summary>

            <div class="charts-grid">
                {{if .ChartData.ComplexityDist}}
                <div class="chart-container">
                    <h3 class="chart-title">Complexity Distribution</h3>
                    <canvas id="complexityChart"></canvas>
                </div>
                {{end}}

                {{if .ChartData.CoverageBreakdown}}
                <div class="chart-container" id="coverage-by-package">
                    <h3 class="chart-title">Coverage by Package</h3>
                    <canvas id="coverageChart"></canvas>
                </div>
                {{end}}

                {{if .ChartData.IssueCounts}}
                <div class="chart-container" id="issues-by-type">
                    <h3 class="chart-title">Issues by Type</h3>
                    <canvas id="issuesChart"></canvas>
                </div>
                {{end}}
            </div>

            {{if .ChartData.Treemap}}
            <div id="treemap" hidden>
                <h3 class="chart-title">🗺️ Complexity by Directory</h3>
                <p style="color: var(--text-secondary); font-size: 0.9rem; margin-bottom: 1rem;">
                    Each tile is the files directly in one directory. Its size is the lines of code and its color the average complexity. Dark outlines group the directories below the open one. Click a directory to open it and see its files.
                </p>
                <nav aria-label="Open directory"><ol id="treemap-path"></ol></nav>
                <div class="filters">
                    <span id="treemap-status" role="status"></span>
                    <button type="button" class="button" id="treemap-svg">Download SVG</button>
                    <button type="button" class="button" id="treemap-png">Download PNG</button>
                </div>
                <div id="treemap-canvas"></div>
                <div class="treemap-tooltip" id="treemap-tooltip" hidden></div>
            </div>
            {{end}}

            {{if .ChartData.Heatmap}}
            <div style="margin-top: 2rem;">
                <h3 class="chart-title">📁 Complexity Heatmap</h3>
                <p style="color: var(--text-secondary); font-size: 0.9rem; margin-bottom: 1rem;">
                    Each cell represents a file. Color indicates complexity, from green to red at the limit for one function{{with .ChartData.Treemap}} ({{.Scale.Limit}}){{end}}, size indicates lines of code. Hover for details.
                </p>
                <div class="heatmap-grid" data-group>
                    {{range .ChartData.Heatmap}}
                    <div class="heatmap-cell size-{{.Size}}" data-item{{with .Language}} data-language="{{.}}"{{end}} data-text="{{.FilePath}}"
                         style="background-color: {{.Color}};"
                         title="{{.FileName}}&#10;Complexity: {{printf "%.1f" .Complexity}}&#10;Lines: {{.LOC}}&#10;Functions: {{.Functions}}">
                        <span class="heatmap-filename">{{.FileName}}</span>
                        <span class="heatmap-complexity">{{printf "%.1f" .Complexity}}</span>
                    </div>
                    {{end}}
                </div>
            </div>
            {{end}}

            {{if .ChartData.DependencyGraph}}
            <div id="dependency-graph" style="margin-top: 2rem;">
                <h3 class="chart-title">🔗 Dependency Graph</h3>
                <p style="color: var(--text-secondary); font-size: 0.9rem; margin-bottom: 1rem;">
                    Interactive package dependency visualization. Circular dependencies highlighted in red. Drag to move, scroll to zoom.
                </p>
                <div class="filters" id="graph-controls" hidden>
                    <fieldset>
                        <legend>Show</legend>
                        {{range .ChartData.DependencyGraph.Types}}
                        <label><input type="checkbox" name="graph-type" value="{{.Kind}}"{{if eq .Kind "internal"}} checked{{end}}{{if eq .Count 0}} disabled{{end}} autocomplete="off"> <span class="graph-dot" style="background: {{.Color}};"></span>{{.Label}} ({{.Count}})</label>
                        {{end}}
                    </fieldset>
                    <span id="graph-status" role="status"></span>
                </div>
                <div id="dependencyGraph" style="width: 100%; height: 600px; background: var(--bg); border-radius: 0.5rem;"></div>
            </div>
            {{end}}

            {{with .ChartData.Trends}}
            <div id="trends">
                <h3 class="chart-title">📈 Historical Trends</h3>
                {{if .Error}}
                <p class="notice">The stored runs could not be read: {{.Error}}</p>
                {{else}}
                {{$all := index .Periods 0}}
                <p style="color: var(--text-secondary); font-size: 0.9rem; margin-bottom: 1rem;">
                    The stored runs of this project, and this report as the latest one. A trend compares the first and the latest run of the period that measured the metric. A gap in a line is a run that didn't.{{if $.LanguageNames}} The trends cover all languages together.{{end}}
                </p>
                <div class="filters" id="trend-controls" hidden>
                    <label class="filter-field trend-period">Period
                        <select id="trend-period" autocomplete="off">
                            {{range .Periods}}<option value="{{.Days}}">{{.Label}}</option>{{end}}
                        </select>
                    </label>
                    <fieldset>
                        <legend>Show</legend>
                        {{range .Metrics}}
                        <label><input type="checkbox" name="trend-metric" value="{{.Key}}" checked autocomplete="off"> {{.Label}}</label>
                        {{end}}
                        <label><input type="checkbox" id="trend-thresholds" checked autocomplete="off"> Threshold lines</label>
                    </fieldset>
                    <button type="button" class="button" id="trend-csv">Download CSV</button>
                    <span id="trend-status" role="status"></span>
                </div>
                <p class="notice" id="trend-offline" hidden>The charts need Chart.js, which could not be loaded. The numbers and the CSV file are complete.</p>
                <div id="trend-notes">{{range $all.Notes}}<p class="notice">Note: {{.}}</p>{{end}}</div>
                <div class="trend-grid">
                    {{range .Metrics}}
                    {{$trend := index $all.Trends .Key}}
                    <div class="trend-card" data-trend="{{.Key}}">
                        <h4>{{.Label}}</h4>
                        <div class="trend-latest" data-field="latest">{{$trend.Latest}}</div>
                        <div class="trend-direction {{$trend.Class}}" data-field="direction">{{$trend.Direction}}</div>
                        <div class="trend-change" data-field="change">{{$trend.Change}}</div>
                        <div class="trend-canvas" hidden><canvas role="img"></canvas></div>
                        {{if .ThresholdLabel}}<div class="trend-threshold" data-field="threshold">{{.ThresholdLabel}}</div>{{end}}
                    </div>
                    {{end}}
                </div>
                {{end}}
            </div>
            {{end}}
        </details>
        {{end}}

        {{if and .Metrics .Metrics.LargestFiles}}
        <details class="section" id="largest-files" open>
            <summary><h2 class="section-title">📄 Largest Files</h2></summary>
            {{range .Views}}
            <div class="view" data-view="{{.Language}}"{{if .Language}} hidden{{end}}>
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
            <p class="notice">Nothing to list for {{.LanguageName}}.</p>
            {{end}}
            </div>
            {{end}}
        </details>
        {{end}}

        {{if and .Metrics .Metrics.MostComplexFunctions}}
        <details class="section" id="complex-functions" open>
            <summary><h2 class="section-title">🎯 Most Complex Functions</h2></summary>
            {{range .Views}}
            <div class="view" data-view="{{.Language}}"{{if .Language}} hidden{{end}}>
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
            <p class="notice">Nothing to list for {{.LanguageName}}.</p>
            {{end}}
            </div>
            {{end}}
        </details>
        {{end}}

        <footer>
            <p>Generated by Code Review Assistant</p>
        </footer>
    </div>
`
