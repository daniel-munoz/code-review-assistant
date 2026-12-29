package reporter

// htmlTemplateBlame is the section with the authors of the issues, for each
// view. A name links to the author's issues.
const htmlTemplateBlame = `        {{if .Authors}}
        <details class="section" id="authors" data-says-empty open>
            <summary><h2 class="section-title">👤 Issues by Author</h2></summary>
            {{range $view := .Views}}
            <div class="view" data-view="{{.View}}"{{if .View}} hidden{{end}}>
            {{if .Authors}}
            <p style="color: var(--text-secondary);">{{blameNote}}</p>
            <table data-sortable data-group>
                <thead>
                    <tr>{{range authorColumns}}<th>{{.}}</th>{{end}}</tr>
                </thead>
                <tbody>
                    {{range .Authors}}
                    <tr data-item>
                        <td><a href="{{authorLink $view (index . 0)}}">{{index . 0}}</a></td>
                        {{range slice . 1}}<td data-sort="{{sortValue .}}">{{.}}</td>{{end}}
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

`
