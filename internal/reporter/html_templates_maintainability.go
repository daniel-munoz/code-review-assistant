package reporter

// htmlTemplateScore shows an index in the color of its category.
const htmlTemplateScore = `{{define "maintainability-score"}}<span class="maintainability-{{maintainabilityCategory .}}">{{describeScore .}}</span>{{end}}`

// htmlTemplateMaintainability is the section with the maintainability index. It
// has the lowest functions and the packages for each view, and then the files,
// which follow the language tabs and the project menu.
const htmlTemplateMaintainability = `        {{if .Maintainability}}
        <details class="section" id="maintainability" data-says-empty open>
            <summary><h2 class="section-title">🛠️ Maintainability</h2></summary>
            {{range .Views}}
            <div class="view" data-view="{{.View}}"{{if .View}} hidden{{end}}>
            {{if .Maintainability}}
            {{template "stat-cards" .Cards.Maintainability}}
            <p style="margin-top: 1rem; color: var(--text-secondary);">{{maintainabilityNote}}</p>
            {{if .Maintainability.LowestFunctions}}
            <table data-sortable data-group>
                <thead>
                    <tr>
                        <th>Rank</th>
                        <th>Function</th>
                        <th>Index</th>
                        <th>Complexity</th>
                        <th>Lines</th>
                        <th>Location</th>
                    </tr>
                </thead>
                <tbody>
                    {{range $index, $fn := .Maintainability.LowestFunctions}}
                    <tr data-item>
                        <td>{{add $index 1}}</td>
                        <td><code>{{$fn.Function}}</code></td>
                        <td data-sort="{{$fn.Score}}">{{template "maintainability-score" $fn.Score}}</td>
                        <td>{{$fn.Complexity}}</td>
                        <td>{{$fn.Lines}}</td>
                        <td><code>{{$fn.File}}:{{$fn.Line}}</code></td>
                    </tr>
                    {{end}}
                </tbody>
            </table>
            {{else}}
            <p class="notice">{{allMaintainable}}</p>
            {{end}}
            <details style="margin-top: 1.5rem;">
                <summary style="cursor: pointer; font-weight: 600;">Packages</summary>
                <table data-sortable data-group>
                    <thead>
                        <tr><th>Package</th><th>Index</th><th>Files</th></tr>
                    </thead>
                    <tbody>
                        {{range .Maintainability.Packages}}
                        <tr data-item>
                            <td><code>{{.Path}}</code></td>
                            <td data-sort="{{.Score}}">{{template "maintainability-score" .Score}}</td>
                            <td>{{.Files}}</td>
                        </tr>
                        {{end}}
                    </tbody>
                </table>
            </details>
            {{else}}
            <p class="notice">{{.ViewName}} has no functions.</p>
            {{end}}
            </div>
            {{end}}
            <details style="margin-top: 1.5rem;">
                <summary style="cursor: pointer; font-weight: 600;">Files</summary>
                <table data-sortable data-group>
                    <thead>
                        <tr><th>File</th><th>Index</th><th>Functions</th></tr>
                    </thead>
                    <tbody>
                        {{range .Files}}{{if .Maintainability}}
                        <tr data-item{{with .Language}} data-language="{{.}}"{{end}}{{with .Projects}} data-projects="{{jsonList .}}"{{end}}>
                            <td><code>{{.Path}}</code></td>
                            <td data-sort="{{.Maintainability}}">{{template "maintainability-score" .Maintainability}}</td>
                            <td>{{len .Metrics.Functions}}</td>
                        </tr>
                        {{end}}{{end}}
                    </tbody>
                </table>
            </details>
        </details>
        {{end}}

`
