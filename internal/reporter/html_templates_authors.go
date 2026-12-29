package reporter

// htmlTemplateAuthors is the section with what each author did, and the owners
// of each file. The authors are over the whole run; the files follow the
// language tabs and the project menu.
const htmlTemplateAuthors = `        {{if and .Contributors .Contributors.Authors}}
        <details class="section" id="contributors" open>
            <summary><h2 class="section-title">👥 {{contributorTitle .Contributors}}</h2></summary>
            {{range contributorFacts .Contributors}}<p>{{.}}</p>
            {{end}}
            <p style="color: var(--text-secondary);">{{contributorNote}}{{if gt (len .Views) 1}} The table covers all of the code, whichever part is chosen above.{{end}}</p>
            <table data-sortable>
                <thead>
                    <tr>{{range contributorColumns}}<th>{{.}}</th>{{end}}</tr>
                </thead>
                <tbody>
                    {{range contributorRows .Contributors}}
                    <tr>{{range .}}<td data-sort="{{sortValue .}}">{{.}}</td>{{end}}</tr>
                    {{end}}
                </tbody>
            </table>
            <details style="margin-top: 1.5rem;">
                <summary style="cursor: pointer; font-weight: 600;">Owners of each file</summary>
                <table data-sortable data-group>
                    <thead>
                        <tr><th>File</th><th>Owners</th></tr>
                    </thead>
                    <tbody>
                        {{range .Files}}{{if .Owners}}
                        <tr data-item{{with .Language}} data-language="{{.}}"{{end}}{{with .Projects}} data-projects="{{jsonList .}}"{{end}}>
                            <td><code>{{.Path}}</code></td>
                            <td>{{describeOwners .}}</td>
                        </tr>
                        {{end}}{{end}}
                    </tbody>
                </table>
            </details>
        </details>
        {{end}}

`
