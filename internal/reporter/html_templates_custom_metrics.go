package reporter

// htmlTemplateCustomMetrics is the section with the custom metrics, for each
// view. Those with one value for the project are cards, and the others tables.
const htmlTemplateCustomMetrics = `        {{if .CustomMetrics}}
        <details class="section" id="custom-metrics" data-says-empty open>
            <summary><h2 class="section-title">🧮 Custom Metrics</h2></summary>
            {{range .Views}}
            <div class="view" data-view="{{.View}}"{{if .View}} hidden{{end}}>
            {{with .Cards.CustomMetrics}}{{template "stat-cards" .}}{{end}}
            {{range .CustomMetrics}}{{if not .Total}}
            <h3 style="margin-top: 1.5rem;">{{.Title}}</h3>
            <p style="color: var(--text-secondary);">{{.Description}}. <code>{{.Formula}}</code>{{with .Limit}}. {{.}}.{{end}}</p>
            {{if .Rows}}
            <table data-sortable data-group>
                <thead>
                    <tr><th>Rank</th><th>Value</th><th>{{.Per}}</th></tr>
                </thead>
                <tbody>
                    {{range $index, $row := .Rows}}
                    <tr data-item>
                        <td>{{add $index 1}}</td>
                        <td data-sort="{{$row.Number}}"{{if $row.Severity}} class="metric-flagged"{{end}}>{{$row.Value}}</td>
                        <td><code>{{$row.Name}}</code></td>
                    </tr>
                    {{end}}
                </tbody>
            </table>
            {{end}}
            {{with .Note}}<p class="notice">{{.}}</p>{{end}}
            {{end}}{{else}}
            <p class="notice">{{.ViewName}} has no custom metrics of its own.</p>
            {{end}}
            </div>
            {{end}}
        </details>
        {{end}}

`
