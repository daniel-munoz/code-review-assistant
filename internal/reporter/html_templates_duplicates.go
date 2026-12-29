package reporter

// htmlTemplateDuplicates is the section with the largest groups of duplicates,
// for each view. All of them are in the list of issues.
const htmlTemplateDuplicates = `        {{if .Duplicates}}
        <details class="section" id="duplicates" data-says-empty open>
            <summary><h2 class="section-title">📑 Duplicate Code</h2></summary>
            {{range .Views}}
            <div class="view" data-view="{{.View}}"{{if .View}} hidden{{end}}>
            {{template "stat-cards" .Cards.Duplicates}}
            {{if .Duplicates.Groups}}
            <p style="margin-top: 1rem; color: var(--text-secondary);">Code with the same structure in more than one place, the largest first. Exact copies differ only in comments and formatting. Similar ones have other names, strings or numbers.</p>
            <table data-sortable data-group>
                <thead>
                    <tr>
                        <th>Rank</th>
                        <th>Kind</th>
                        <th>Lines</th>
                        <th>Tokens</th>
                        <th>Places</th>
                    </tr>
                </thead>
                <tbody>
                    {{range $index, $group := largestDuplicates .Duplicates}}
                    <tr data-item>
                        <td>{{add $index 1}}</td>
                        <td>{{$group.Kind}}</td>
                        <td>{{$group.Lines}}</td>
                        <td>{{$group.Tokens}}</td>
                        <td>{{range $group.Places}}<div><code>{{formatPlace .}}</code>{{with .Function}} in <code>{{.}}</code>{{end}}</div>{{end}}</td>
                    </tr>
                    {{end}}
                </tbody>
            </table>
            {{else}}
            <p class="notice">{{describeDuplicates .Duplicates}}</p>
            {{end}}
            </div>
            {{end}}
        </details>
        {{end}}

`
