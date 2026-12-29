package reporter

// htmlTemplateChurn is the section with the code churn, for each view
const htmlTemplateChurn = `        {{if .Churn}}
        <details class="section" id="churn" data-says-empty open>
            <summary><h2 class="section-title">🔥 Code Churn</h2></summary>
            {{range .Views}}
            <div class="view" data-view="{{.View}}"{{if .View}} hidden{{end}}>
            {{template "stat-cards" .Cards.Churn}}
            {{if .Churn.TopFiles}}
            <p style="margin-top: 1rem; color: var(--text-secondary);">The files with the highest churn. Churn is the added and removed lines as a percentage of the lines in the file now.</p>
            <table data-sortable data-group>
                <thead>
                    <tr>
                        <th>Rank</th>
                        <th>File</th>
                        <th>Churn</th>
                        <th>Commits</th>
                        <th>Added</th>
                        <th>Removed</th>
                    </tr>
                </thead>
                <tbody>
                    {{range $index, $file := .Churn.TopFiles}}
                    <tr data-item>
                        <td>{{add $index 1}}</td>
                        <td><code>{{$file.Path}}</code></td>
                        <td data-sort="{{$file.Percent}}">{{formatChurn $file.FileChurn}}</td>
                        <td data-sort="{{$file.Commits}}">{{formatNumber $file.Commits}}</td>
                        <td data-sort="{{$file.LinesAdded}}">+{{formatNumber $file.LinesAdded}}</td>
                        <td data-sort="{{$file.LinesRemoved}}">-{{formatNumber $file.LinesRemoved}}</td>
                    </tr>
                    {{end}}
                </tbody>
            </table>
            {{else}}
            <p class="notice">{{noChurn}}</p>
            {{end}}
            </div>
            {{end}}
        </details>
        {{end}}

`
