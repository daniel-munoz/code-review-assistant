package reporter

// htmlTemplateHotspots is the section with the hotspots, for each view. The
// chart needs no script: a <title> shows the numbers of a dot.
const htmlTemplateHotspots = `        {{if .Hotspots}}
        <details class="section" id="hotspots" data-says-empty open>
            <summary><h2 class="section-title">🧨 Hotspots</h2></summary>
            {{range .Views}}
            <div class="view" data-view="{{.View}}"{{if .View}} hidden{{end}}>
            {{if .Hotspots.TopFiles}}
            {{template "stat-cards" .Cards.Hotspots}}
            <p style="margin-top: 1rem; color: var(--text-secondary);">Files that change often and are complex. The score, up to 100, combines the commits and the total complexity of a file, each compared with the highest in this run ({{hotspotBasis .Hotspots}}).</p>
            {{with .HotspotChart}}
            <div class="hotspot-chart">
                <div class="hotspot-legend"><span class="hotspot-key listed"></span> In the list below <span class="hotspot-key"></span> Other files that changed</div>
                <svg viewBox="0 0 {{.Width}} {{.Height}}" role="img" aria-label="Files by commits and total complexity. The table below has the numbers.">
                    {{$left := .Left}}{{$right := .Right}}{{$bottom := .Bottom}}
                    {{range .YTicks}}
                    <line class="hotspot-grid" x1="{{$left}}" x2="{{$right}}" y1="{{.At}}" y2="{{.At}}"/>
                    <text x="{{$left}}" y="{{.At}}" dx="-8" dy="4" text-anchor="end">{{formatNumber .Value}}</text>
                    {{end}}
                    {{range .XTicks}}
                    <text x="{{.At}}" y="{{$bottom}}" dy="18" text-anchor="middle">{{formatNumber .Value}}</text>
                    {{end}}
                    <text x="{{.Right}}" y="{{.Bottom}}" dy="40" text-anchor="end">Commits →</text>
                    <text transform="translate(16 {{.Top}}) rotate(-90)" text-anchor="end">Total complexity →</text>
                    {{range .Dots}}
                    <circle class="hotspot-dot{{if .Listed}} listed{{end}}" cx="{{printf "%.1f" .X}}" cy="{{printf "%.1f" .Y}}" r="{{hotspotDotRadius}}"><title>{{.Path}}&#10;Score: {{formatFloat .Score}}&#10;Commits: {{formatNumber .Commits}}&#10;Total complexity: {{formatNumber .Complexity}}</title></circle>
                    {{end}}
                    {{range .Labels}}
                    <text class="hotspot-label" x="{{printf "%.1f" .X}}" y="{{printf "%.1f" .Y}}" dy="4" text-anchor="{{.Anchor}}">{{.Text}}</text>
                    {{end}}
                </svg>
                {{if .Hidden}}<p class="notice">The chart leaves out the {{formatNumber .Hidden}} files with the lowest scores.</p>{{end}}
            </div>
            {{end}}
            <table data-sortable data-group>
                <thead>
                    <tr>
                        <th>Rank</th>
                        <th>File</th>
                        <th>Score</th>
                        <th>Churn</th>
                        <th>Total Complexity</th>
                        <th>Recommendation</th>
                    </tr>
                </thead>
                <tbody>
                    {{range $index, $file := .Hotspots.TopFiles}}
                    <tr data-item>
                        <td>{{add $index 1}}</td>
                        <td><code>{{$file.Path}}</code></td>
                        <td data-sort="{{$file.Score}}">{{formatFloat $file.Score}}</td>
                        <td class="hotspot-number" data-sort="{{$file.ChurnRank}}">{{formatChurnRank $file}}</td>
                        <td data-sort="{{$file.ComplexityRank}}">{{formatComplexityRank $file}}</td>
                        <td>{{$file.Recommendation}}</td>
                    </tr>
                    {{end}}
                </tbody>
            </table>
            {{else}}
            <p class="notice">{{noHotspots}}</p>
            {{end}}
            </div>
            {{end}}
        </details>
        {{end}}

`
