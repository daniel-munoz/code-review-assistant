package reporter

// htmlTemplateVisualizations contains the section with the charts, the treemap,
// the heatmap, the dependency graph and the trends. It is part of
// htmlTemplateBody.
const htmlTemplateVisualizations = `        <details class="section" id="visualizations" open>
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
                    <div class="heatmap-cell size-{{.Size}}" data-item{{with .Language}} data-language="{{.}}"{{end}}{{with .Projects}} data-projects="{{jsonList .}}"{{end}} data-text="{{.FilePath}}"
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
                    The stored runs of this project, and this report as the latest one. A trend compares the first and the latest run of the period that measured the metric. A gap in a line is a run that didn't.{{if $.HasProjects}} The trends cover all projects together.{{else if $.LanguageNames}} The trends cover all languages together.{{end}}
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
`
