// Filter and sort logic for the HTML report. Nothing here touches the page,
// so that TestFilterLogic can run this file in Node.

const SEVERITIES = ['error', 'warning', 'info'];
const FILTER_KEYS = ['q', 'severity', 'detector', 'file', 'language', 'project', 'author'];

function emptyFilters() {
    return { q: '', severity: [], detector: '', file: '', language: '', project: '', author: '' };
}

// hasFilterParams tells a filter hash (#severity=error) from an anchor (#issues).
function hasFilterParams(hash) {
    const params = new URLSearchParams(hash.replace(/^#/, ''));
    return FILTER_KEYS.some(key => params.has(key));
}

function parseFilterHash(hash) {
    const params = new URLSearchParams(hash.replace(/^#/, ''));
    const chosen = params.getAll('severity');
    return {
        q: params.get('q') || '',
        severity: SEVERITIES.filter(severity => chosen.includes(severity)),
        detector: params.get('detector') || '',
        file: params.get('file') || '',
        // They don't combine: the page shows one language or one project.
        language: params.get('project') ? '' : params.get('language') || '',
        project: params.get('project') || '',
        author: params.get('author') || ''
    };
}

function formatFilterHash(filters) {
    const params = new URLSearchParams();
    if (filters.q) params.append('q', filters.q);
    filters.severity.forEach(severity => params.append('severity', severity));
    if (filters.detector) params.append('detector', filters.detector);
    if (filters.file) params.append('file', filters.file);
    if (filters.author) params.append('author', filters.author);
    if (filters.language) params.append('language', filters.language);
    if (filters.project) params.append('project', filters.project);
    return params.toString().replace(/%2F/g, '/');
}

// isNarrowed reports whether any filter is set. The language and
// the project don't count: they stay when the filters are cleared.
function isNarrowed(filters) {
    return formatFilterHash(Object.assign({}, filters, { language: '', project: '' })) !== '';
}

// viewOf names the view that the filters choose, as in the data-view attributes.
// '' is the view of everything.
function viewOf(filters) {
    return filters.project ? 'project:' + filters.project : filters.language;
}

// inView reports whether an item is part of what the filters' language or
// project covers. An item has the language and the projects that it belongs to,
// or the view that it is in, or neither.
function inView(item, filters) {
    if (item.view !== undefined) return item.view === viewOf(filters);
    if (filters.project) return item.projects === undefined || item.projects.includes(filters.project);
    return !filters.language || item.language === undefined || item.language === filters.language;
}

// filePatternToRegExp turns a file filter into a regular expression. Text
// without * or ? matches anywhere in the path. A glob matches from the start of
// a directory or file name to the end of the path: * and ? stay within one
// directory, and ** crosses directories. An empty pattern gives null.
function filePatternToRegExp(pattern) {
    const text = pattern.trim();
    if (!text) return null;
    const escape = part => part.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
    if (!/[*?]/.test(text)) return new RegExp(escape(text), 'i');

    const source = text.split(/(\*\*\/|\*\*|\*|\?)/).map(part => {
        switch (part) {
            case '**/': return '(?:.*/)?';
            case '**': return '.*';
            case '*': return '[^/]*';
            case '?': return '[^/]';
            default: return escape(part);
        }
    }).join('');
    return new RegExp('(?:^|/)' + source + '$', 'i');
}

function matchesFile(file, pattern) {
    return !pattern || pattern.test(file);
}

function searchWords(q) {
    return q.toLowerCase().split(/\s+/).filter(Boolean);
}

// matchesWords expects lowercase text and looks for every word, in any order.
function matchesWords(text, words) {
    return words.every(word => text.includes(word));
}

function issueMatcher(filters) {
    const pattern = filePatternToRegExp(filters.file);
    const words = searchWords(filters.q);
    return issue =>
        inView(issue, filters) &&
        (filters.severity.length === 0 || filters.severity.includes(issue.severity)) &&
        (!filters.detector || filters.detector === issue.detector) &&
        (!filters.author || filters.author === issue.author) &&
        matchesFile(issue.file, pattern) &&
        matchesWords(issue.text, words);
}

function matchesIssue(issue, filters) {
    return issueMatcher(filters)(issue);
}

// sortedOrder returns the positions of the keys in sorted order. direction is 1
// for ascending or -1 for descending. Keys compare as numbers if they all are
// numbers, blank keys go last either way, and equal keys keep their order.
function sortedOrder(keys, direction) {
    const numeric = keys.every(key => key === '' || Number.isFinite(Number(key)));
    const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' });
    return keys.map((_, index) => index).sort((a, b) => {
        const x = keys[a], y = keys[b];
        if (x === '' || y === '') return (x === '') - (y === '');
        return direction * (numeric ? x - y : collator.compare(x, y));
    });
}
