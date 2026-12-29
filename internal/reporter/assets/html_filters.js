// Filter and sort logic for the HTML report. Nothing here touches the page,
// so that TestFilterLogic can run this file in Node.

const SEVERITIES = ['error', 'warning', 'info'];
const FILTER_KEYS = ['q', 'severity', 'detector', 'file', 'language'];

function emptyFilters() {
    return { q: '', severity: [], detector: '', file: '', language: '' };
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
        language: params.get('language') || ''
    };
}

function formatFilterHash(filters) {
    const params = new URLSearchParams();
    if (filters.q) params.append('q', filters.q);
    filters.severity.forEach(severity => params.append('severity', severity));
    if (filters.detector) params.append('detector', filters.detector);
    if (filters.file) params.append('file', filters.file);
    if (filters.language) params.append('language', filters.language);
    return params.toString().replace(/%2F/g, '/');
}

// isNarrowed reports whether any filter is set. The language doesn't count: it
// is a tab that stays when the filters are cleared.
function isNarrowed(filters) {
    return formatFilterHash(Object.assign({}, filters, { language: '' })) !== '';
}

// inLanguage reports whether an item is part of a language tab, where '' is the
// tab for all languages. An item has the language it belongs to, or the view it
// is in, or neither.
function inLanguage(item, language) {
    if (item.view !== undefined) return item.view === language;
    return !language || item.language === undefined || item.language === language;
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
        inLanguage(issue, filters.language) &&
        (filters.severity.length === 0 || filters.severity.includes(issue.severity)) &&
        (!filters.detector || filters.detector === issue.detector) &&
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
